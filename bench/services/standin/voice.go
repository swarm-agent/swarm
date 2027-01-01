package standin

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"swarm/internal/provider"
	"swarm/internal/provider/script"
)

// Voice is what a service hears and how it fails, in no protocol. A protocol asks for it with VoiceOf,
// listens with Ear and speaks with script.Sound at script.SpeakRate, or the same at its own rate.
type Voice struct {
	Words string        // one for each script.Tone
	Says  chan Piece    // in place of Words: ElevenLabs hears just this, whatever the sound is
	Own   bool          // in place of Words: ElevenLabs speaks in tones, and hears the words in them when they come back, see tones.go
	Fault string        // one of package script, or Trouble
	Lasts time.Duration // of one connection to hear, if the service ends it; then the next one hears the words that are left
	Slow  time.Duration // before it takes a connection to hear
	Rest  time.Duration // from the end of a word until it is final, if it is not that of script.Ear
	Ends  time.Duration // from the end of a turn that the client says until its words are final
	Late  time.Duration // from a text to its first sound
	Drawl int           // each letter of what ElevenLabs says in answer to a request sounds so many times as long, with loud and soft words and pauses, see Drawn
	Tires time.Duration // of a dialogue: it hangs up after this long without a text
	Empty bool          // the account at ElevenLabs has only voices that were made and saved
	Count bool          // what a made voice says begins with its number, so that one can hear which it is
	Gives []Given       // in place of the three voices that are made from words
	Lacks string        // rights that the key does not have, as the service calls them
}

// Given is a voice as it comes back when it was made. Without an ID it gets the next one.
type Given struct {
	ID    string
	Sound []byte
}

// Piece is what a service hears next: a guess, which takes the place of the one before, or final words.
type Piece struct {
	Text  string
	Final bool
}

// Play says what a service does from now on when it is to hear or speak.
func (s *Server) Play(service string, v Voice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.voice == nil {
		s.voice = map[string]Voice{}
	}
	s.voice[service] = v
	delete(s.sounds, service)
}

func (s *Server) VoiceOf(service string) Voice {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.voice[service]
}

// rest is the pause after a comma or a sentence, in letters of script.Sound: 0.4 seconds.
const rest = 40

// Drawn is a text with a drawl: every so manieth letter is the text, and letters 0 are a pause.
func (v Voice) Drawn(text string) string {
	var slow strings.Builder
	for _, r := range text {
		slow.WriteString(strings.Repeat(string(r), max(1, v.Drawl)))
		if v.Drawl > 1 && strings.ContainsRune(",.?!", r) {
			slow.WriteString(strings.Repeat("\x00", rest))
		}
	}
	return slow.String()
}

// most is how many of the parts of a loud letter, of 4 samples, are alike one after the other. More would be one value for some
// milliseconds: no loudspeaker or microphone gives that, and without what is deep its echo would be twice as high.
const most = 3

// sound is what a text sounds like. With a drawl every other word is loud, and script.Spoken can still read it.
func (v Voice) sound(text string) []byte {
	if v.Own {
		return tones(text)
	}
	slow := v.Drawn(text)
	pcm := script.Sound(slow)
	if v.Drawl <= 1 {
		return pcm
	}
	letters := []rune(slow)
	one := len(pcm) / max(1, len(letters))
	loud, spaced, noise := true, false, uint64(77)
	below, alike := false, 0
	for i, r := range letters {
		if r == ' ' {
			spaced = true
			continue
		}
		if r == 0 {
			continue
		}
		if spaced {
			loud, spaced = !loud, false
		}
		high := int16(700)
		if loud {
			high = 9000
		}
		for at := i*one + 4; at < (i+1)*one; at += 2 { // the first two samples are what is read
			n := high
			if at/2%4 == 0 { // of all pitches, as a voice: a single one is nothing that an echo is known by
				noise ^= noise << 13
				noise ^= noise >> 7
				noise ^= noise << 17
				if was := below; alike == most {
					below, alike = !was, 1
				} else if below = noise&1 == 0; below == was {
					alike++
				} else {
					alike = 1
				}
			}
			if below {
				n = -n
			}
			binary.LittleEndian.PutUint16(pcm[at:], uint16(n))
		}
	}
	return pcm
}

func (v Voice) Ear() *script.Ear { return &script.Ear{Words: strings.Fields(v.Words), Rest: v.Rest} }

// Lines says how many connections to hear or speak are open at a service, and when the last one
// ended. A protocol calls Line for each, and what that gives at its end.
func (s *Server) Lines(service string) (open int, ended time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open[service], s.ended[service]
}

func (s *Server) Line(service string) (end func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open, s.ended = map[string]int{}, map[string]time.Time{}
	}
	s.open[service]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.open[service]--
		s.ended[service] = time.Now()
	}
}

// Asked notes a text that is to be spoken, and Texts gives them all.
func (s *Server) Asked(service, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.texts = append(s.texts, service+": "+text)
	s.askedAt = time.Now()
}

// Times says when the last final words were sent, and when the last text to speak came.
func (s *Server) Times() (final, asked time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finalAt, s.askedAt
}

func (s *Server) final() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finalAt = time.Now()
}

func (s *Server) Texts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.texts...)
}

// Wishes are the voices that were to be made and saved.
func (s *Server) Wishes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.wishes...)
}

// Tried says how many requests came to make voices, and to save one, also those that failed.
func (s *Server) Tried() (makes, saves int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.makes, s.saves
}

// voiced is the made-up protocol of script.Played. A real one gets a file of its own.
func voiced(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	fail := func(status int, code, text string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": text}})
	}
	if key != s.Key(service) {
		fail(401, "unauthorized", "Incorrect API key provided: "+key)
		return
	}
	if r.URL.Path == "/voices" {
		json.NewEncoder(w).Encode(map[string]any{"voices": []provider.Voice{{ID: "low", Name: "Low", About: "calm"}, {ID: "high", Name: "High"}}})
		return
	}
	v := s.VoiceOf(service)
	switch v.Fault {
	case script.WrongKey:
		fail(401, "unauthorized", "Incorrect API key provided: "+key)
		return
	case script.Unpaid:
		fail(402, "insufficient_quota", "No credits are left")
		return
	case script.Limit:
		w.Header().Set("Retry-After", fmt.Sprint(int(LimitTime.Seconds())))
		fail(429, "rate_limit_exceeded", "Too many at once")
		return
	case script.Busy:
		fail(503, "overloaded", "Service overloaded")
		return
	}
	trouble := map[string]any{"error": map[string]any{"code": "server_error", "message": "It broke, with the key " + key}}
	defer s.Line(service)()
	if r.URL.Path == "/speak" {
		var in struct{ Model, Voice, Text string }
		if !s.body(service, r, &in) || in.Model == "" || in.Text == "" {
			s.Wrong("%s: a request to speak has not all it needs", service)
		}
		s.Asked(service, in.Voice+": "+in.Text)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(m any) {
			b, _ := json.Marshal(m)
			fmt.Fprintf(w, "data: %s\n\n", b)
			http.NewResponseController(w).Flush()
		}
		if v.Fault == script.Silent {
			<-r.Context().Done()
			return
		}
		pcm := script.Sound(in.Text)
		for i := 0; i < len(pcm) && r.Context().Err() == nil; i += 9601 { // not whole samples
			send(map[string]any{"sound": pcm[i:min(i+9601, len(pcm))]})
			switch v.Fault {
			case script.Break:
				Hang()
			case string(Trouble):
				send(trouble)
				return
			}
		}
		n := utf8.RuneCountInString(in.Text)
		send(map[string]any{"tokens": map[string]int{"sound": n, "text": n}})
		return
	}
	if r.URL.Path != "/hear" || r.FormValue("model") == "" {
		s.Wrong("%s: %s is not there", service, r.URL)
	}
	line, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.Wrong("%s: %v", service, err)
		return
	}
	defer line.CloseNow()
	line.SetReadLimit(1 << 20)
	ear, heard, words := v.Ear(), 0, 0
	send := func(m any) {
		b, _ := json.Marshal(m)
		line.Write(r.Context(), websocket.MessageText, b)
	}
	for {
		kind, b, err := line.Read(r.Context())
		if err != nil {
			return
		}
		if v.Fault == script.Silent {
			continue
		}
		said := []provider.Heard{}
		if kind == websocket.MessageBinary {
			if len(b)%2 != 0 {
				s.Wrong("%s: half a sample came", service)
			}
			heard += len(b) / 2
			said = ear.Hear(b)
		} else {
			time.Sleep(v.Ends)
			said = ear.End()
		}
		for _, w := range said {
			send(map[string]any{"text": w.Text, "final": w.Final})
			switch v.Fault {
			case script.Break:
				return
			case string(Trouble):
				send(trouble)
				return
			}
			if w.Final {
				words += len(strings.Fields(w.Text))
			}
		}
		if kind == websocket.MessageText && !strings.Contains(string(b), "turn") {
			send(map[string]any{"tokens": map[string]int{"sound": heard * 25 / script.HearRate, "text": words}})
			line.Close(websocket.StatusNormalClosure, "")
			return
		}
	}
}
