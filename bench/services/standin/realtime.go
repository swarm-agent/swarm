package standin

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"swarm/internal/provider/script"
)

// Expire is a fault of Voice: a session ends after six seconds, not after an hour. Each has words of its own, such as
// s3w1 for the first one of the third, so it can be seen whether one is missing or there twice.
const Expire = "expire"

const (
	realtimeRate = 24000
	finalTime    = 300 * time.Millisecond // until a turn that ended is final; words of the next one come meanwhile
)

var sessions atomic.Int64

// realtime is a transcription session of OpenAI, by https://developers.openai.com/api/docs/guides/realtime-transcription and
// https://developers.openai.com/api/reference/resources/realtime/client-events and /server-events. Which errors come before the
// connection is there, and which as an event, is not documented: here it is some of each.
func realtime(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	v := s.VoiceOf(service)
	fail := func(status int, kind, code, text string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": text, "type": kind, "code": code, "param": nil}})
	}
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch v.Fault {
	case script.WrongKey:
		fail(401, "invalid_request_error", "invalid_api_key", "Incorrect API key provided: "+key)
		return
	case script.Limit:
		w.Header().Set("Retry-After", fmt.Sprint(int(LimitTime.Seconds())))
		fail(429, "rate_limit_error", "rate_limit_exceeded", "Rate limit reached for requests")
		return
	case script.Busy:
		fail(503, "server_error", "server_error", "The engine is currently overloaded, please try again later")
		return
	}
	if r.URL.RawQuery != "intent=transcription" {
		s.Wrong("%s: a session to transcribe is opened with %q", service, r.URL.RawQuery)
	}
	line, err := websocket.Accept(w, r, nil)
	if err != nil {
		s.Wrong("%s: %v", service, err)
		return
	}
	defer s.Line(service)()
	defer line.CloseNow()
	line.SetReadLimit(16 << 20)
	me := sessions.Add(1)
	events := atomic.Int64{}
	send := func(kind string, m map[string]any) {
		m["type"], m["event_id"] = kind, fmt.Sprintf("event_%d_%d", me, events.Add(1))
		b, _ := json.Marshal(m)
		line.Write(r.Context(), websocket.MessageText, b)
	}
	wrong := func(kind, code, text string) {
		send("error", map[string]any{"error": map[string]any{"type": kind, "code": code, "message": text, "param": nil}})
	}
	if v.Fault == script.Unpaid {
		wrong("insufficient_quota", "credit_balance_exhausted", "Your credit balance is exhausted")
		return
	}
	lasts := time.Hour
	if v.Fault == Expire {
		lasts = 6 * time.Second
		v.Words = ""
		for i := range 50 {
			v.Words += fmt.Sprintf("s%dw%d ", me, i+1)
		}
	}
	defer time.AfterFunc(lasts, func() { line.CloseNow() }).Stop()
	session := map[string]any{"type": "transcription", "object": "realtime.transcription_session", "id": fmt.Sprint("sess_", me), "expires_at": time.Now().Add(lasts).Unix()}
	send("session.created", map[string]any{"session": session})

	const about = "conversation.item.input_audio_transcription."
	ear := v.Ear()
	ready := false
	turn, last := 1, any(nil)
	samples := 0          // of the turn
	said, whole := "", "" // what went out of the turn, and its words before the last pause
	third := 0
	item := func() string { return fmt.Sprintf("item_%d_%d", me, turn) }
	for {
		_, b, err := line.Read(r.Context())
		if err != nil {
			return
		}
		var in struct {
			Type    string
			Audio   []byte
			Session struct {
				Type  string
				Audio struct {
					Input struct {
						Format struct {
							Type string
							Rate int
						}
						Transcription struct{ Model string }
						Turns         json.RawMessage `json:"turn_detection"`
					}
				}
			}
		}
		if err := json.Unmarshal(b, &in); err != nil {
			s.Wrong("%s: an event cannot be read: %v", service, err)
			return
		}
		switch in.Type {
		case "session.update":
			set := in.Session.Audio.Input
			if in.Session.Type != "transcription" || set.Format.Type != "audio/pcm" || set.Format.Rate != realtimeRate || set.Transcription.Model != "gpt-live-transcribe" || len(set.Turns) > 0 && string(set.Turns) != "null" {
				s.Wrong("%s: the session is to be %s", service, b)
				wrong("invalid_request_error", "invalid_value", "Invalid session")
				continue
			}
			ready = true
			send("session.updated", map[string]any{"session": session})
		case "input_audio_buffer.append":
			if !ready || len(in.Audio)%2 != 0 || len(in.Audio) == 0 || len(in.Audio) > 15<<20 {
				s.Wrong("%s: %d bytes of sound came, and the session was ready: %v", service, len(in.Audio), ready)
			}
			samples += len(in.Audio) / 2
			if v.Fault == script.Silent {
				continue
			}
			var pcm []byte // at script.HearRate, which is two thirds
			for i := 0; i+1 < len(in.Audio); i += 2 {
				if third++; third%3 != 0 {
					pcm = append(pcm, in.Audio[i:i+2]...)
				}
			}
			for _, h := range ear.Hear(pcm) {
				if h.Final { // the ear made a pause, but the turn goes on
					whole += h.Text
					continue
				}
				now := strings.TrimSpace(strings.ReplaceAll(whole+h.Text, "ü", "u")) // only the final words are right
				send(about+"delta", map[string]any{"item_id": item(), "content_index": 0, "delta": strings.TrimPrefix(now, said)})
				said = now
				switch v.Fault {
				case script.Break:
					return
				case string(Trouble):
					wrong("server_error", "server_error", "It broke, with the key "+key)
					return
				}
			}
		case "input_audio_buffer.commit":
			if samples == 0 {
				s.Wrong("%s: an empty turn was ended", service)
				wrong("invalid_request_error", "invalid_value", "The input audio buffer is empty")
				continue
			}
			if v.Fault == script.Silent {
				continue
			}
			for _, h := range ear.End() {
				whole += h.Text
			}
			send("input_audio_buffer.committed", map[string]any{"item_id": item(), "previous_item_id": last})
			done := map[string]any{"item_id": item(), "content_index": 0, "transcript": strings.TrimSpace(whole),
				"usage": map[string]any{"type": "duration", "seconds": float64(samples) / realtimeRate}}
			time.AfterFunc(cmp.Or(v.Ends, finalTime), func() { send(about+"completed", done) })
			last, samples, said, whole = item(), 0, "", ""
			turn++
		default:
			s.Wrong("%s: there is no event %q", service, in.Type)
		}
	}
}
