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

	planPage  = "https://elevenlabs.io/app/subscription"
	voicePage = "https://elevenlabs.io/app/voice-lab"
)

// The rights that only a new voice needs. The API calls them voice_generation and voices_write. Nothing asks for them before,
// so a key without them is as good as ever for all else.
const (
	toMake = "Voice Generation"
	toSave = "Voices (Write)"
)

func (e ElevenLabs) MakeVoices(ctx context.Context, description, text string) (list []provider.NewVoice, err error) {
	for _, x := range []struct {
		what, is string
		least    int
	}{{"description", description, 20}, {"text", text, 100}} {
		if n := utf8.RuneCountInString(x.is); n < x.least || n > 1000 {
			return nil, &provider.Error{Kind: provider.Bad, Text: fmt.Sprintf("nothing was made: the %s has %d letters, and ElevenLabs takes %d to 1000", x.what, n, x.least)}
		}
	}
	// A voice that could not speak afterwards would be paid for nothing.
	if st := e.Status(ctx); len(st.Speaks) == 0 && !couldSpeak(st) {
		return nil, &provider.Error{Kind: provider.SignIn, Text: st.Problem}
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
		return nil, unmade(toMake, err)
	}
	for _, p := range out.Previews {
		v := provider.NewVoice{ID: p.ID, Sound: p.Sound[:len(p.Sound)&^1], Rate: speakRate}
		if isMP3(p.Sound) { // the page says both; they are paid for, so the person gets them in any case
			if v.Sound, v.Rate = pcmOf(p.Sound); v.Rate == 0 {
				v.Sound = p.Sound
			}
		}
		if v.ID != "" && len(v.Sound) > 0 {
			list = append(list, v)
		}
	}
	if len(list) == 0 {
		return nil, &provider.Error{Kind: provider.Bad, Text: "ElevenLabs answered without a voice"}
	}
	return list, nil
}

func (e ElevenLabs) SaveVoice(ctx context.Context, id, name, description string) (v provider.Voice, err error) {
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

// pcmOf turns an MP3 into sound with one channel. The rate is 0 if it cannot. At 22050 a second the decoder gives a wrong tone,
// so it is only used with the rates that were tried: that of ElevenLabs without a wish, and the one that Swarm asks for.
func pcmOf(file []byte) (pcm []byte, rate int) {
	defer func() {
		if recover() != nil { // the decoder can stumble over a broken file
			pcm, rate = nil, 0
		}
	}()
	d, err := mp3.NewDecoder(bytes.NewReader(file))
	if err != nil || d.SampleRate() != 44100 && d.SampleRate() != speakRate {
		return nil, 0
	}
	both, err := io.ReadAll(d) // always two channels
	if err != nil || len(both) < 4 {
		return nil, 0
	}
	le := binary.LittleEndian
	for ; len(both) >= 4; both = both[4:] {
		pcm = le.AppendUint16(pcm, uint16((int(int16(le.Uint16(both)))+int(int16(le.Uint16(both[2:]))))/2))
	}
	return pcm, d.SampleRate()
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
