package standin

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"swarm/internal/provider"
	"swarm/internal/provider/script"
)

// ElevenLabs, by https://elevenlabs.io/docs/api-reference/speech-to-text/v-1-speech-to-text-realtime,
// /text-to-dialogue/ttd-websocket, /text-to-speech/stream, /voices/search and /docs/eleven-api/resources/errors.
// Its rights have the names that the API gives them. Which right the two requests below /text-to-voice want is not documented:
// voice_generation and voices_write are what their names say.

// NoAnswer is a service that says nothing to a commit without anything new. The documentation leaves that open.
const NoAnswer = "no answer to an empty commit"

// What comes in place of PCM when voices are made: a whole MP3 file with a tone, or one that nobody can read.
const (
	AsMP3     = "mp3"
	BrokenMP3 = "broken mp3"
)

// tone440 is 0.6 seconds of 440 Hz, by LAME as ElevenLabs sends it without a wish: 44.1 kHz with 192 kbit.
//
//go:embed tone.mp3
var tone440 []byte

// Tone is that file.
func Tone() []byte { return bytes.Clone(tone440) }

// NoPlan is an account whose plan does not have what is asked for.
const NoPlan = "no plan"

// ElevenVoices are on two pages, and then the voices that were made and saved.
var ElevenVoices = []provider.Voice{{ID: "voice-one", Name: "One", About: "female, middle aged, irish"}, {ID: "voice-two", Name: "Two"}}

func elevenlabs(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	v, key := s.VoiceOf(service), r.Header.Get("xi-api-key")
	fail := func(status int, kind, code, text string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"detail": map[string]any{"type": kind, "code": code, "message": text, "status": code, "request_id": "made-up"}})
	}
	lacks := func(right string) string {
		if strings.Contains(" "+v.Lacks+" ", " "+right+" ") {
			return "The API key you used is missing the permission " + right + " to execute this operation."
		}
		return ""
	}
	q := r.URL.Query()
	voice, stream := strings.CutPrefix(r.URL.Path, "/v1/text-to-speech/")
	switch {
	case r.URL.Path == "/v1/speech-to-text/realtime":
		if q.Get("audio_format") != "pcm_16000" || q.Get("commit_strategy") != "vad" && q.Get("commit_strategy") != "manual" || q.Get("model_id") != "scribe_v3_live" && q.Get("model_id") != "scribe_v2_realtime" {
			s.Wrong("%s: hearing is asked for with %s", service, r.URL.RawQuery)
		}
		elevenHears(s, service, v, key, lacks("speech_to_text"), w, r)
		return
	case r.URL.Path == "/v1/text-to-dialogue/stream-input":
		if q.Get("output_format") != "pcm_24000" || q.Get("sync_alignment") != "true" || !strings.HasPrefix(q.Get("model_id"), "eleven_v3") && !strings.HasPrefix(q.Get("model_id"), "eleven_v4") {
			s.Wrong("%s: a dialogue is asked for with %s", service, r.URL.RawQuery)
		}
		elevenSpeaks(s, service, v, key, lacks("text_to_speech"), w, r)
		return
	}
	if key != s.Key(service) {
		fail(401, "authentication_error", "invalid_api_key", "Invalid API key: "+key)
		return
	}
	if r.URL.Path == "/v2/voices" {
		if why := lacks("voices_read"); why != "" {
			fail(403, "authorization_error", "insufficient_permissions", why)
			return
		}
		one := func(v provider.Voice) map[string]any {
			m := map[string]any{"voice_id": v.ID, "name": v.Name, "category": "premade", "labels": map[string]string{}}
			if v.About != "" {
				m["labels"] = map[string]string{"gender": "female", "age": "middle_aged", "accent": "irish", "use_case": "narration"}
			}
			return m
		}
		switch q.Get("next_page_token") {
		case "":
			if v.Empty {
				list := []any{}
				s.mu.Lock()
				for _, v := range s.saved {
					list = append(list, one(v))
				}
				s.mu.Unlock()
				json.NewEncoder(w).Encode(map[string]any{"voices": list, "has_more": false, "total_count": 0, "next_page_token": nil})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"voices": []any{one(ElevenVoices[0])}, "has_more": true, "total_count": 0, "next_page_token": "page&2"})
		case "page&2":
			rest := []any{one(ElevenVoices[1])}
			s.mu.Lock()
			for _, v := range s.saved {
				rest = append(rest, one(v))
			}
			s.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"voices": rest, "has_more": false, "total_count": 0, "next_page_token": nil})
		default:
			s.Wrong("%s: there is no such page of voices", service)
		}
		return
	}
	if r.Method == "POST" && (r.URL.Path == "/v1/text-to-voice/design" || r.URL.Path == "/v1/text-to-voice") {
		elevenMakes(s, service, v, lacks, fail, w, r)
		return
	}
	voice, stream = strings.CutSuffix(voice, "/stream")
	if !stream || r.Method != "POST" {
		s.Wrong("%s: %s %s is not there", service, r.Method, r.URL.Path)
		fail(404, "not_found", "not_found", "Not found")
		return
	}
	if why := lacks("text_to_speech"); why != "" {
		fail(403, "authorization_error", "insufficient_permissions", why)
		return
	}
	switch v.Fault {
	case script.WrongKey:
		fail(401, "authentication_error", "invalid_api_key", "Invalid API key: "+key)
		return
	case script.Unpaid:
		fail(402, "payment_required", "insufficient_credits", "Your account does not have enough credits for this operation.")
		return
	case script.Limit:
		fail(429, "rate_limit_error", "concurrent_limit_exceeded", "Maximum number of concurrent requests exceeded.")
		return
	case script.Busy:
		fail(503, "service_unavailable", "service_unavailable", "The service is temporarily unavailable.")
		return
	}
	defer s.Line(service)()
	var in struct {
		Text  string
		Model string `json:"model_id"`
	}
	if !s.body(service, r, &in) || in.Text == "" || in.Model != "eleven_flash_v2_5" || q.Get("output_format") != "pcm_24000" {
		s.Wrong("%s: a request to speak has not all it needs", service)
	}
	s.Asked(service, voice+": "+in.Text)
	if v.Fault == script.Silent {
		<-r.Context().Done()
		return
	}
	time.Sleep(v.Late)
	pcm := v.sound(in.Text)
	for i := 0; i < len(pcm) && r.Context().Err() == nil; i += 9601 { // not whole samples
		w.Write(pcm[i:min(i+9601, len(pcm))])
		http.NewResponseController(w).Flush()
		if v.Fault == script.Break || v.Fault == string(Trouble) { // it has no other way to say it
			Hang()
		}
	}
}

// elevenMakes makes three voices from words, or saves one of them.
func elevenMakes(s *Server, service string, v Voice, lacks func(string) string, fail func(int, string, string, string), w http.ResponseWriter, r *http.Request) {
	makes := strings.HasSuffix(r.URL.Path, "/design")
	right := "voices_write"
	s.mu.Lock()
	if makes {
		right = "voice_generation"
		s.makes++
	} else {
		s.saves++
	}
	s.mu.Unlock()
	if v.Fault == script.Silent {
		io.Copy(io.Discard, r.Body) // or it is not seen that the other side went away
		<-r.Context().Done()
		return
	}
	switch why := lacks(right); {
	case why != "":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401) // as people report it
		json.NewEncoder(w).Encode(map[string]any{"detail": map[string]any{"type": "authentication_error", "code": "unauthorized", "message": why, "status": "missing_permissions"}})
		return
	case v.Fault == script.Unpaid:
		fail(402, "payment_required", "insufficient_credits", "Your account does not have enough credits for this operation.")
		return
	case v.Fault == NoPlan:
		fail(403, "authorization_error", "subscription_required", "A paid subscription is required to access this feature.")
		return
	}
	var in struct {
		Model       string `json:"model_id"`
		Description string `json:"voice_description"`
		Name        string `json:"voice_name"`
		ID          string `json:"generated_voice_id"`
		Text        string
	}
	letters := func(t string, least int) bool { n := utf8.RuneCountInString(t); return n >= least && n <= 1000 }
	if !s.body(service, r, &in) || !letters(in.Description, 20) {
		s.Wrong("%s: a request for a voice has not all it needs", service)
	}
	if makes {
		if in.Model != "eleven_ttv_v4" || !letters(in.Text, 100) || r.URL.Query().Get("output_format") != "pcm_24000" {
			s.Wrong("%s: voices are asked for with %s and %+v", service, r.URL.RawQuery, in)
		}
		var list []any
		sound, kind := v.sound(in.Text), "audio/pcm"
		switch v.Fault {
		case AsMP3:
			sound, kind = tone440, "audio/mpeg"
		case BrokenMP3:
			sound, kind = []byte("ID3\x04\x00\x00\x00\x00\x00\x00 and nothing that is one"), "audio/mpeg"
		}
		s.mu.Lock()
		s.wishes = append(s.wishes, "make: "+in.Description+" It says: "+in.Text)
		gives := v.Gives
		if gives == nil {
			gives = make([]Given, 3)
		}
		for _, g := range gives {
			s.previews++
			id := cmp.Or(g.ID, fmt.Sprintf("made-%d", s.previews))
			if v.Count {
				sound = v.sound(fmt.Sprintf("%d. %s", s.previews, in.Text))
			}
			says := sound
			if g.Sound != nil {
				says = g.Sound
			}
			list = append(list, map[string]any{"generated_voice_id": id, "audio_base_64": says, "media_type": kind, "duration_secs": 1.5, "language": "en"})
		}
		s.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"previews": list, "text": in.Text})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	if fmt.Sscanf(in.ID, "made-%d", &n); n < 1 || n > s.previews || in.Name == "" {
		fail(404, "not_found", "voice_not_found", "The specified voice ID does not exist.")
		return
	}
	saved := provider.Voice{ID: "saved-" + in.ID, Name: in.Name}
	s.wishes = append(s.wishes, "save: "+in.ID+" as "+in.Name)
	s.saved = append(s.saved, saved)
	json.NewEncoder(w).Encode(map[string]any{"voice_id": saved.ID, "name": saved.Name, "category": "generated"})
}

// elevenLine is a socket whose first word can be an error, and which then ends.
type elevenLine struct {
	*websocket.Conn
	r *http.Request
}

func (l elevenLine) send(m any) {
	b, _ := json.Marshal(m)
	l.Write(l.r.Context(), websocket.MessageText, b)
}

func elevenHears(s *Server, service string, v Voice, key, lacks string, w http.ResponseWriter, r *http.Request) {
	time.Sleep(v.Slow)
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.Wrong("%s: %v", service, err)
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	line := elevenLine{conn, r}
	fail := func(kind, text string) {
		line.send(map[string]any{"message_type": kind, "error": text})
		line.Close(websocket.StatusPolicyViolation, "")
	}
	switch {
	case key != s.Key(service) || v.Fault == script.WrongKey:
		fail("auth_error", "Invalid API key: "+key)
		return
	case lacks != "":
		fail("auth_error", lacks)
		return
	case v.Fault == script.Unpaid:
		fail("quota_exceeded", "You have exceeded your usage quota.")
		return
	case v.Fault == script.Limit:
		fail("rate_limited", "You are rate limited.")
		return
	case v.Fault == script.Busy:
		fail("resource_exhausted", "Server resources are at capacity.")
		return
	}
	if v.Fault != script.Silent {
		line.send(map[string]any{"message_type": "session_started", "session_id": "made-up", "config": map[string]any{"sample_rate": 16000}})
	}
	ear, end := v.Ear(), func() {}
	guess := ""    // of v.Says
	var all []byte // for v.Own
	if r.URL.Query().Get("commit_strategy") == "manual" {
		ear.Rest = time.Hour
	}
	defer func() { end() }()
	for n := 0; ; n++ {
		_, b, err := line.Read(r.Context())
		if err != nil {
			return
		}
		if n == 0 {
			end = s.Line(service) // one that was only opened is a try of the key
		}
		var in struct {
			Type   string  `json:"message_type"`
			Sound  *[]byte `json:"audio_base_64"`
			Commit *bool
			Rate   int `json:"sample_rate"`
		}
		if json.Unmarshal(b, &in) != nil || in.Type != "input_audio_chunk" || in.Sound == nil || in.Commit == nil || in.Rate != 16000 || len(*in.Sound)%2 != 0 {
			s.Wrong("%s: a piece of sound has not all it needs", service)
			fail("input_error", "The chunk is not valid.")
			return
		}
		if len(*in.Sound) < 3200 && !*in.Commit {
			s.Wrong("%s: a piece of sound has only %d bytes", service, len(*in.Sound))
		}
		if v.Fault == script.Silent {
			continue
		}
		said := ear.Hear(*in.Sound)
		if v.Own {
			all = append(all, *in.Sound...)
		}
		select {
		case x := <-v.Says:
			if guess = x.Text; x.Final {
				guess = ""
			}
			said = []provider.Heard{{Text: x.Text, Final: x.Final}}
		default:
		}
		if *in.Commit {
			time.Sleep(v.Ends)
			rest := ear.End()
			if text := toned(all); text != "" {
				rest, all = []provider.Heard{{Text: text, Final: true}}, nil
			}
			if guess != "" {
				rest, guess = []provider.Heard{{Text: guess, Final: true}}, ""
			}
			if len(rest) == 0 && v.Fault != NoAnswer {
				rest = []provider.Heard{{Final: true}}
			}
			said = append(said, rest...)
		}
		for _, h := range said {
			kind := "partial_transcript"
			if h.Final {
				kind = "committed_transcript"
				s.final()
			}
			line.send(map[string]any{"message_type": kind, "text": strings.TrimSpace(h.Text), "turn_probability": 0.1})
			switch v.Fault {
			case script.Break:
				return
			case string(Trouble):
				fail("transcriber_error", "It broke, with the key "+key)
				return
			}
		}
	}
}

func elevenSpeaks(s *Server, service string, v Voice, key, lacks string, w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.Wrong("%s: %v", service, err)
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	line := elevenLine{conn, r}
	fail := func(kind, text string, code websocket.StatusCode) {
		line.send(map[string]any{"message": text, "error": kind, "code": code})
		line.Close(code, kind)
	}
	defer s.Line(service)()
	voice, open := "", ""
	speak := func() bool { // all that is open
		time.Sleep(v.Late)
		pcm, letters := v.sound(open), strings.Split(open, "")
		open = ""
		one := len(pcm) / max(1, len(letters)) // bytes of a letter
		begun := func(bytes int) int { return min((bytes+one-1)/one, len(letters)) }
		for i := 0; i < len(pcm) && r.Context().Err() == nil; i += 9601 { // not whole samples
			end := min(i+9601, len(pcm))
			said := letters[begun(i):begun(end)] // those that begin in it
			line.send(map[string]any{"audio": pcm[i:end], "alignment": map[string]any{"chars": said}})
			switch v.Fault {
			case script.Break:
				return false
			case string(Trouble):
				fail("internal_error", "It broke, with the key "+key, websocket.StatusInternalError)
				return false
			}
		}
		return true
	}
	if v.Tires > 0 {
		defer time.AfterFunc(v.Tires, func() {
			if asked := s.VoiceOf(service).Tires; asked > 0 && open == "" {
				fail("session_time_limit_exceeded", "The session was open for too long.", websocket.StatusPolicyViolation)
			}
		}).Stop()
	}
	for first := true; ; first = false {
		b, err := elevenWaits(line)
		if err != nil {
			return
		}
		var in struct {
			Voices []string
			Inputs []struct {
				Text  *string
				Voice string `json:"voice_id"`
			}
			Close bool `json:"close_socket"`
			Alive bool `json:"keep_alive"`
		}
		if json.Unmarshal(b, &in) != nil || first != (len(in.Voices) == 1) || first && len(in.Inputs) > 0 {
			s.Wrong("%s: the message %d bytes long is not one of a dialogue", service, len(b))
			fail("invalid_message", "The message is not valid.", websocket.StatusPolicyViolation)
			return
		}
		if first {
			voice = in.Voices[0]
			switch {
			case key != s.Key(service) || v.Fault == script.WrongKey:
				fail("authentication_required", "Invalid API key: "+key, websocket.StatusPolicyViolation)
				return
			case lacks != "":
				fail("insufficient_permissions", lacks, websocket.StatusPolicyViolation)
				return
			case v.Fault == script.Unpaid:
				fail("insufficient_credits", "Your account does not have enough credits.", websocket.StatusPolicyViolation)
				return
			case v.Fault == script.Limit:
				fail("too_many_concurrent_requests", "All dialogue sessions are in use.", websocket.StatusPolicyViolation)
				return
			case v.Fault == script.Busy:
				fail("service_unavailable", "The service is temporarily unavailable.", websocket.StatusTryAgainLater)
				return
			}
			continue
		}
		for _, i := range in.Inputs {
			if i.Text == nil || strings.TrimSpace(*i.Text) == "" && open == "" || i.Voice != voice {
				s.Wrong("%s: a line of a dialogue has not all it needs", service)
				return
			}
			s.Asked(service, voice+": "+*i.Text)
			open += *i.Text
		}
		if v.Fault == script.Silent {
			continue
		}
		if utf8.RuneCountInString(open) >= 40 && len(strings.Fields(open)) >= 8 || in.Close {
			if !speak() {
				return
			}
		}
		if in.Close {
			line.send(map[string]any{"is_final": true})
			line.Close(websocket.StatusNormalClosure, "")
			return
		}
	}
}

// elevenWaits hangs up after 20 seconds without a message.
func elevenWaits(line elevenLine) ([]byte, error) {
	late := time.AfterFunc(20*time.Second, func() { line.CloseNow() })
	defer late.Stop()
	_, b, err := line.Read(line.r.Context())
	if err != nil {
		return nil, fmt.Errorf("no message: %w", err)
	}
	return b, nil
}
