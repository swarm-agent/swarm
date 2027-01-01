package standin

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
)

// gemini is what Google has with sound, all of it at v1beta: the Live API, by
// https://aistudio.google.com/docs/live-api/live-transcribe, /docs/live-api/session-management and
// /api-reference/live, and speaking over the Interactions API, by /docs/speech-generation. Not written
// there, so a guess: the words with which a connection is closed (the codes are written there), when the counts of
// tokens come, and that the counts of each turn are only its own. After the end of the sound it says nothing
// if nothing was open, because no answer to that is documented either.
func gemini(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("X-Goog-Api-Key")
	if r.Header.Get("Authorization") != "" || key != "" && strings.Contains(r.URL.String(), key) {
		s.Wrong("%s: the key is not only in its place", service)
	}
	fail := func(status int, code, text string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": text}})
	}
	v := s.VoiceOf(service)
	good := key == s.Key(service) && v.Fault != script.WrongKey
	switch path := r.URL.Path; {
	case path == "/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent":
		transcribe(s, service, w, r, v, good, key)
	case path == "/v1beta/interactions" && !good:
		fail(401, "authentication", "API key not valid: "+key)
	case path == "/v1beta/interactions":
		tts(s, service, w, r, v, fail, key)
	case key != s.Key(service):
		fail(401, "authentication", "API key not valid: "+key)
	case path == "/v1beta/models":
		var list []any
		for _, from := range []map[string]bool{speaks(service), hears(service)} {
			for id := range from {
				list = append(list, map[string]any{"name": "models/" + id})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"models": list})
	case path == "/v1beta/voices":
		if q := r.URL.Query(); !slices.Equal(q["type"], []string{"prompted", "replicated"}) || q.Get("page_size") != "1000" {
			s.Wrong("%s: the voices are asked for with %s", service, r.URL.RawQuery)
		}
		json.NewEncoder(w).Encode(map[string]any{"voices": []any{map[string]any{"type": "prompted", "id": "voice_made1up", "display_name": "Narrator"}}, "next_page_token": ""})
	default:
		s.Wrong("%s: %s is not there", service, path)
		fail(404, "not_found", "Not found")
	}
}

func hears(service string) map[string]bool {
	ids := map[string]bool{}
	for id := range prices.List()[service].Hear.Models {
		ids[id] = true
	}
	return ids
}

func speaks(service string) map[string]bool {
	ids := map[string]bool{}
	for id := range prices.List()[service].Speak.Models {
		ids[id] = true
	}
	return ids
}

// strict reads JSON that may only have the fields of into.
func (s *Server) strict(service string, b []byte, into any) bool {
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	err := d.Decode(into)
	if err != nil {
		s.Wrong("%s: a message is not right: %v", service, err)
	}
	return err == nil
}

func transcribe(s *Server, service string, w http.ResponseWriter, r *http.Request, v Voice, good bool, key string) {
	line, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.Wrong("%s: %v", service, err)
		return
	}
	defer s.Line(service)()
	defer line.CloseNow()
	line.SetReadLimit(1 << 20)
	send := func(m map[string]any) { // Google sends its JSON as bytes
		b, _ := json.Marshal(m)
		line.Write(r.Context(), websocket.MessageBinary, b)
	}
	content := func(c map[string]any) { send(map[string]any{"serverContent": c}) }
	_, b, err := line.Read(r.Context())
	if err != nil {
		return
	}
	var first struct {
		Setup *struct {
			Model            string `json:"model"`
			GenerationConfig struct {
				ResponseModalities []string `json:"responseModalities"`
			} `json:"generationConfig"`
			InputAudioTranscription *struct{} `json:"inputAudioTranscription"`
		} `json:"setup"`
	}
	if !s.strict(service, b, &first) || first.Setup == nil || first.Setup.InputAudioTranscription == nil || !slices.Equal(first.Setup.GenerationConfig.ResponseModalities, []string{"TEXT"}) {
		s.Wrong("%s: the setup is %.300s", service, b)
		line.Close(websocket.StatusInvalidFramePayloadData, "Request contains an invalid argument.")
		return
	}
	model, _ := strings.CutPrefix(first.Setup.Model, "models/")
	switch {
	case !good:
		line.Close(websocket.StatusPolicyViolation, "API key not valid. Please pass a valid API key. "+key)
		return
	case v.Fault == script.Unpaid:
		line.Close(websocket.StatusInternalError, "Your Prepay credit balance is depleted.")
		return
	case v.Fault == script.Limit:
		line.Close(websocket.StatusInternalError, "You exceeded your current quota. It is a limit.")
		return
	case v.Fault == script.Busy:
		line.Close(websocket.StatusInternalError, "The service is currently unavailable.")
		return
	case !hears(service)[model] || !strings.Contains(model, "-live"):
		s.Wrong("%s: the model %q does not hear over the Live API", service, model)
		line.Close(websocket.StatusPolicyViolation, model+" is not found for API version v1beta")
		return
	}
	send(map[string]any{"setupComplete": map[string]any{}})
	if v.Lasts > 0 { // as after ten minutes
		warn := time.AfterFunc(v.Lasts/2, func() {
			send(map[string]any{"goAway": map[string]any{"timeLeft": fmt.Sprintf("%.3fs", (v.Lasts / 2).Seconds())}})
		})
		over := time.AfterFunc(v.Lasts, func() { line.Close(websocket.StatusPolicyViolation, "The operation was aborted.") })
		defer warn.Stop()
		defer over.Stop()
	}
	ear, heard, counted := v.Ear(), 0, 0
	sound := s.newSound(service)
	for {
		_, b, err := line.Read(r.Context())
		if err != nil {
			return
		}
		var m struct {
			Input *struct {
				Audio *struct {
					Data []byte `json:"data"`
					Mime string `json:"mimeType"`
				} `json:"audio"`
				End bool `json:"audioStreamEnd"`
			} `json:"realtimeInput"`
		}
		if !s.strict(service, b, &m) || m.Input == nil || (m.Input.Audio == nil) != m.Input.End {
			s.Wrong("%s: a message has not one thing in it: %.200s", service, b)
			return
		}
		if v.Fault == script.Silent {
			continue
		}
		var said []provider.Heard
		if a := m.Input.Audio; a != nil {
			if len(a.Data)%2 != 0 || len(a.Data) == 0 || len(a.Data) > 3200 || a.Mime != "audio/pcm;rate=16000" {
				s.Wrong("%s: %d bytes of %q came as sound", service, len(a.Data), a.Mime)
			}
			heard += len(a.Data) / 2
			said = s.listen(service, sound, ear, a.Data)
		} else {
			time.Sleep(v.Ends) // more sound can follow
			said = ear.End()
		}
		for _, w := range said {
			text := map[string]any{"text": strings.TrimSpace(w.Text)}
			if !w.Final {
				content(map[string]any{"interimInputTranscription": text})
			}
			switch v.Fault {
			case script.Break:
				return
			case string(Trouble):
				line.Close(websocket.StatusInternalError, "Internal error encountered. "+key)
				return
			}
			if w.Final {
				in, out := (heard-counted)*25/script.HearRate, len(strings.Fields(w.Text))
				counted = heard
				usage := func(in, out int) map[string]any {
					return map[string]any{"promptTokenCount": in, "responseTokenCount": out, "totalTokenCount": in + out,
						"promptTokensDetails": []any{map[string]any{"modality": "AUDIO", "tokenCount": in}}}
				}
				send(map[string]any{"usageMetadata": usage(in/2, 0)}) // in the middle of the turn
				text["languageCode"] = "en-US"
				content(map[string]any{"inputTranscription": text})
				content(map[string]any{"generationComplete": true})
				send(map[string]any{"serverContent": map[string]any{"turnComplete": true}, "usageMetadata": usage(in, out)})
			}
		}
	}
}

// newSound begins the sound of a connection. If connections have an end, all of them hear one row of words.
func (s *Server) newSound(service string) *[]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sounds == nil {
		s.sounds = map[string][]*[]byte{}
	}
	sound := new([]byte)
	s.sounds[service] = append(s.sounds[service], sound)
	return sound
}

// listen takes some sound of a connection. That can be from before the last Play: then nobody asks for it any more.
func (s *Server) listen(service string, sound *[]byte, ear *script.Ear, pcm []byte) []provider.Heard {
	s.mu.Lock()
	defer s.mu.Unlock()
	*sound = append(*sound, pcm...)
	v := s.voice[service]
	if v.Lasts == 0 {
		return ear.Hear(pcm)
	}
	ear.Words = strings.Fields(v.Words)
	said := ear.Hear(pcm)
	v.Words = strings.Join(ear.Words, " ")
	s.voice[service] = v
	return said
}

// Sounds has the sound of each connection since Play.
func (s *Server) Sounds(service string) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list [][]byte
	for _, b := range s.sounds[service] {
		list = append(list, slices.Clone(*b))
	}
	return list
}

func tts(s *Server, service string, w http.ResponseWriter, r *http.Request, v Voice, fail func(int, string, string), key string) {
	var raw json.RawMessage
	if !s.body(service, r, &raw) {
		fail(400, "invalid_request", "Invalid JSON")
		return
	}
	var in struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
		Store  *bool  `json:"store"`
		Input  []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"input"`
		Format struct {
			Type string `json:"type"`
			Mime string `json:"mime_type"`
			Rate int    `json:"sample_rate"`
		} `json:"response_format"`
		Config struct {
			Speech []struct {
				Voice string `json:"voice"`
			} `json:"speech_config"`
		} `json:"generation_config"`
	}
	if !s.strict(service, raw, &in) || !in.Stream || in.Store == nil || *in.Store || len(in.Input) != 1 || in.Input[0].Type != "user_input" || len(in.Input[0].Content) != 1 ||
		in.Input[0].Content[0].Type != "text" || in.Input[0].Content[0].Text == "" || in.Format.Type != "audio" || in.Format.Mime != "audio/l16" || in.Format.Rate != script.SpeakRate ||
		len(in.Config.Speech) != 1 || in.Config.Speech[0].Voice == "" || !speaks(service)[in.Model] {
		s.Wrong("%s: a request to speak is %.500s", service, raw)
		fail(400, "invalid_request", "Request contains an invalid argument.")
		return
	}
	switch v.Fault {
	case script.Limit:
		fail(429, "rate_limit_exceeded", "You exceeded your current limit")
		return
	case script.Busy:
		fail(503, "service_unavailable", "The model is overloaded")
		return
	}
	defer s.Line(service)()
	text := in.Input[0].Content[0].Text
	s.Asked(service, in.Config.Speech[0].Voice+": "+text)
	send := func(kind string, e map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		e["event_type"] = kind
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		http.NewResponseController(w).Flush()
	}
	trouble := func(code, text string) {
		send("error", map[string]any{"error": map[string]any{"code": code, "message": text}})
	}
	if v.Fault == script.Unpaid {
		trouble("payment_required", "Your prepay credits are depleted")
		return
	}
	about := map[string]any{"id": "v1_1", "status": "in_progress", "object": "interaction", "model": in.Model}
	send("interaction.created", map[string]any{"interaction": about})
	if v.Fault == script.Silent {
		<-r.Context().Done()
		return
	}
	time.Sleep(v.Late)
	pcm := script.Sound(text)
	part := func(b []byte) map[string]any {
		return map[string]any{"type": "audio", "mime_type": "audio/l16", "sample_rate": script.SpeakRate, "channels": 1, "data": b}
	}
	send("step.start", map[string]any{"index": 0, "step": map[string]any{"type": "model_output"}})
	for i := 0; i < len(pcm) && r.Context().Err() == nil; i += 9601 { // not whole samples
		send("step.delta", map[string]any{"index": 0, "delta": part(pcm[i:min(i+9601, len(pcm))])})
		switch v.Fault {
		case script.Break:
			Hang()
		case string(Trouble):
			trouble("gateway_timeout", "Deadline expired before operation could complete, with the key "+key)
			return
		}
	}
	send("step.stop", map[string]any{"index": 0})
	read, spoke := SpeakTokens(text)
	about["status"] = "completed"
	about["usage"] = map[string]any{"total_input_tokens": read, "total_output_tokens": spoke, "total_tokens": read + spoke, "output_tokens_by_modality": []any{map[string]any{"modality": "audio", "tokens": spoke}}}
	send("interaction.completed", map[string]any{"interaction": about})
	fmt.Fprint(w, "event: done\ndata: [DONE]\n\n")
}

// SpeakTokens is what Google counts for a text: four letters are a token, and so is each 25th of a second of sound.
func SpeakTokens(text string) (in, out int64) {
	return int64(len([]rune(text))+3) / 4, int64(math.Ceil(float64(len(script.Sound(text))) / 2 / script.SpeakRate * 25))
}
