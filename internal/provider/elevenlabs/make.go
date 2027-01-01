package elevenlabs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hajimehoshi/go-mp3"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

const (
	maker    = "eleven_ttv_v4" // its voices work with all models that speak
	makeTime = 3 * time.Minute
	saveTime = time.Minute

	// Of one answer with new voices.
	mostVoices = 10
	mostID     = 200      // letters
	mostSound  = 20 << 20 // bytes of one voice, as it came and as it is kept

	planPage  = "https://elevenlabs.io/app/subscription"
	voicePage = "https://elevenlabs.io/app/voice-lab"
)

// The rights that only a new voice needs. The API calls them voice_generation and voices_write. Nothing asks for them before,
// so a key without them is as good as ever for all else.
const (
	toMake = "Voice Generation"
	toSave = "Voices (Write)"
)

func (e ElevenLabs) MakeVoices(ctx context.Context, description, text string, sends func() error) (list []provider.NewVoice, left string, err error) {
	for _, x := range []struct {
		what, is string
		least    int
	}{{"description", description, 20}, {"text", text, 100}} {
		if n := utf8.RuneCountInString(x.is); n < x.least || n > 1000 {
			return nil, "", &provider.Error{Kind: provider.Bad, Text: fmt.Sprintf("nothing was made: the %s has %d letters, and ElevenLabs takes %d to 1000", x.what, n, x.least)}
		}
	}
	// A voice that could not speak afterwards would be paid for nothing.
	if st := e.Status(ctx); len(st.Speaks) == 0 && !couldSpeak(st) {
		return nil, "", &provider.Error{Kind: provider.SignIn, Text: st.Problem}
	}
	if err := sends(); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, makeTime, &provider.Error{Kind: provider.Busy, Text: "ElevenLabs did not answer in time. It can have used credits all the same"})
	defer cancel()
	var out struct {
		Previews []struct {
			ID    string `json:"generated_voice_id"`
			Sound []byte `json:"audio_base_64"`
		}
	}
	if err := e.Post(ctx, "/v1/text-to-voice/design?"+format, map[string]any{"model_id": maker, "voice_description": description, "text": text}, &out); err != nil {
		return nil, "", unmade(toMake, err)
	}
	var not []string
	if n := len(out.Previews); n > mostVoices {
		not = append(not, fmt.Sprintf("ElevenLabs sent %d voices, and Swarm takes only the first %d.", n, mostVoices))
		out.Previews = out.Previews[:mostVoices]
	}
	for i, p := range out.Previews {
		v := provider.NewVoice{ID: p.ID, Sound: p.Sound[:len(p.Sound)&^1], Rate: speakRate}
		var err error
		if utf8.RuneCountInString(p.ID) > mostID {
			err = fmt.Errorf("its ID has more than %d letters", mostID)
		} else if len(p.Sound) > mostSound {
			err = errLarge
		} else if isMP3(p.Sound) { // the page says both; they are paid for, so the person gets them if they are not too large
			if v.Sound, v.Rate, err = pcmOf(p.Sound); v.Rate == 0 {
				v.Sound = p.Sound
			}
		}
		if err != nil {
			not = append(not, fmt.Sprintf("Voice %d of the %d that came was left out: %v.", i+1, len(out.Previews), err))
			continue
		}
		if v.ID != "" && len(v.Sound) > 0 {
			list = append(list, v)
		}
	}
	if len(list)+len(not) == 0 {
		return nil, "", &provider.Error{Kind: provider.Bad, Text: "ElevenLabs answered without a voice"}
	}
	return list, strings.Join(not, " "), nil
}

func (e ElevenLabs) SaveVoice(ctx context.Context, id, name, description string, sends func() error) (v provider.Voice, err error) {
	if err := sends(); err != nil {
		return v, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, saveTime, &provider.Error{Kind: provider.Busy, Text: "ElevenLabs did not answer in time"})
	defer cancel()
	var out struct {
		ID string `json:"voice_id"`
	}
	err = e.Post(ctx, "/v1/text-to-voice", map[string]string{"voice_name": name, "voice_description": description, "generated_voice_id": id}, &out)
	if err == nil && out.ID == "" {
		err = &provider.Error{Kind: provider.Busy, Text: "ElevenLabs did not say which voice it saved"}
	}
	if err != nil {
		e.Change(func(*provider.Status) bool { return false })
		return v, unmade(toSave, err)
	}
	v = provider.Voice{ID: out.ID, Name: name}
	e.Change(func(st *provider.Status) bool { // the list of the service can be behind
		if couldSpeak(*st) { // this is the first
			st.Speaks = plain.Speaks(seller, func(string) bool { return true })
		}
		if !slices.ContainsFunc(st.Voices, func(o provider.Voice) bool { return o.ID == v.ID }) {
			st.Voices = append(slices.Clone(st.Voices), v)
		}
		return true
	})
	return v, nil
}

// couldSpeak says whether nothing but a first voice is missing, as in an account that has none.
func couldSpeak(st provider.Status) bool {
	return st.Ready && len(st.Voices) == 0 && !strings.Contains(st.Problem, toSpeak) && !strings.Contains(st.Problem, seesVoices)
}

func isMP3(b []byte) bool {
	return bytes.HasPrefix(b, []byte("ID3")) || len(b) > 1 && b[0] == 0xff && (b[1]&0xfe == 0xfa || b[1]&0xfe == 0xf2)
}

var (
	errLarge = fmt.Errorf("its sound is larger than %d MB", mostSound>>20)
	errClaim = errors.New("the header of its MP3 claims more than the file has")
)

// pcmOf turns an MP3 into sound with one channel. The rate is 0 if it cannot. At 22050 a second the decoder gives a wrong tone,
// so it is only used with the rates that were tried: that of ElevenLabs without a wish, and the one that Swarm asks for.
// An error says why the file is not to be kept either.
func pcmOf(file []byte) (pcm []byte, rate int, err error) {
	defer func() {
		if recover() != nil { // the decoder can stumble over a broken file
			pcm, rate, err = nil, 0, nil
		}
	}()
	if claimsMore(file) {
		return nil, 0, errClaim
	}
	// The decoder sees only a reader: a file that it can seek in it would go through as a whole first.
	d, e := mp3.NewDecoder(struct{ io.Reader }{bytes.NewReader(file)})
	if e != nil {
		return nil, 0, nil
	}
	le := binary.LittleEndian
	for part := make([]byte, 64<<10); e == nil; {
		var n int
		n, e = io.ReadFull(d, part) // always two channels
		for both := part[:n]; len(both) >= 4; both = both[4:] {
			pcm = le.AppendUint16(pcm, uint16((int(int16(le.Uint16(both)))+int(int16(le.Uint16(both[2:]))))/2))
		}
		if len(pcm) > mostSound {
			return nil, 0, errLarge
		}
	}
	if e != io.EOF && e != io.ErrUnexpectedEOF || len(pcm) == 0 || d.SampleRate() != 44100 && d.SampleRate() != speakRate {
		return nil, 0, nil
	}
	return pcm, d.SampleRate(), nil
}

// claimsMore says whether the ID3 header of a file, which has 10 bytes, gives a length that the file does not have. It counts as the
// decoder does.
func claimsMore(file []byte) bool {
	if !bytes.HasPrefix(file, []byte("ID3")) {
		return false
	}
	return len(file) < 10 || int(file[6])<<21|int(file[7])<<14|int(file[8])<<7|int(file[9]) > len(file)-10
}

// unmade tells a person what to do. right is what this most likely needs, if the service does not name another one.
func unmade(right string, err error) error {
	var e *provider.Error
	if !errors.As(err, &e) {
		return err
	}
	say := func(kind provider.Kind, text string) error {
		return &provider.Error{Kind: kind, Until: e.Until, Text: text}
	}
	switch {
	case plain.LacksRight(e.Text):
		if strings.Contains(e.Text, "voices_write") {
			right = toSave
		} else if strings.Contains(e.Text, "voice_generation") {
			right = toMake
		}
		return say(provider.SignIn, lacking(right).Text+" A new voice needs both "+toMake+" and "+toSave+". "+e.Text)
	case plain.Unpaid(e.Text):
		return say(e.Kind, "Your credits at ElevenLabs are not enough for this, or your key has a limit of its own that is used up. See "+planPage+" and "+keyPage+", then try again. "+e.Text)
	case plain.NotAllowed(e.Text):
		return say(e.Kind, "ElevenLabs does not let your account do this. It can need another plan: see "+planPage+", then try again. "+e.Text)
	case right == toSave && e.Kind == provider.Bad:
		return say(e.Kind, e.Text+". If your plan has no room for one more voice, remove one at "+voicePage+". If the voice was made too long ago, ElevenLabs may no longer have it: then have new ones made")
	case right == toSave && e.Kind == provider.Busy:
		return say(e.Kind, e.Text+". It is not known whether the voice was saved. Try again: Swarm looks first whether one with this name is there")
	}
	return err
}
