package standin

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"swarm/internal/prices"
)

// completions is the protocol of OpenRouter and Fireworks, by
// https://openrouter.ai/docs/api-reference/streaming and /errors,
// https://docs.fireworks.ai/api-reference/post-chatcompletions and /guides/inference-error-codes.
func completions(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	router := service == "openrouter"
	fail := func(status int, kind, text string, more map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		e := map[string]any{"message": text, "code": status}
		if router {
			meta := map[string]any{"error_type": kind}
			for k, v := range more {
				meta[k] = v
			}
			e["metadata"] = meta
		} else {
			e["code"], e["type"], e["param"] = strings.ToUpper(kind), "error", nil
		}
		json.NewEncoder(w).Encode(map[string]any{"error": e})
	}
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key != s.Key(service) {
		// Some services show a part of the key. This one shows all: it must not get further.
		fail(401, "unauthorized", "Incorrect API key provided: "+key, nil)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/key" && router:
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"label": key, "limit": nil}})
		return
	case r.Method == "GET" && r.URL.Path == "/models":
		var list []map[string]any
		for id := range prices.List()[service].Models {
			list = append(list, map[string]any{"id": id, "supported_parameters": []string{"tools"}, "reasoning": map[string]any{"supported_efforts": []string{"high", "low", "none"}}})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": list})
		return
	case r.Method != "POST" || r.URL.Path != "/chat/completions":
		s.Wrong("%s: %s %s is not there", service, r.Method, r.URL.Path)
		fail(404, "not_found", "Not found", nil)
		return
	}
	var in struct {
		Model   string
		Stream  bool
		Session string                  `json:"session_id"`
		Effort  string                  `json:"reasoning_effort"`
		Reason  struct{ Effort string } `json:"reasoning"`
		Plugins []struct {
			ID  string
			PDF struct{ Engine string }
		}
		Messages []struct {
			Role    string
			Notes   []struct{ File struct{ Hash string } } `json:"annotations"`
			Content json.RawMessage
			Call    string          `json:"tool_call_id"`
			Text    string          `json:"reasoning_content"`
			Details json.RawMessage `json:"reasoning_details"`
			Calls   []struct {
				ID, Type string
				Function struct{ Name, Arguments string }
			} `json:"tool_calls"`
		}
		Tools []struct {
			Type     string
			Function struct {
				Name       string
				Parameters map[string]any
			}
		}
	}
	if !s.body(service, r, &in) {
		fail(400, "invalid_request", "Invalid JSON", nil)
		return
	}
	ask := Request{Service: service, Model: in.Model, Effort: in.Effort + in.Reason.Effort, Talk: in.Session + r.Header.Get("X-Session-Affinity"), Size: r.ContentLength / 4, Whole: r.ContentLength}
	if _, ok := prices.List()[service].Models[in.Model]; !ok {
		fail(404, "not_found", "Model not found: "+in.Model, nil)
		return
	}
	if !in.Stream || ask.Talk == "" {
		s.Wrong("%s: a request has no stream, or does not say which conversation it is", service)
	}
	for _, t := range in.Tools {
		if t.Type != "function" || t.Function.Parameters["type"] != "object" {
			s.Wrong("%s: the tool %q is not described well", service, t.Function.Name)
		}
		ask.Tools = append(ask.Tools, t.Function.Name)
	}
	names := map[string]string{} // of the PDFs, by what is in them
	for _, p := range in.Plugins {
		ask.Engine += p.PDF.Engine
	}
	for _, m := range in.Messages {
		if !slices.Contains([]string{"system", "user", "assistant", "tool"}, m.Role) || (m.Role == "tool") != (m.Call != "") {
			s.Wrong("%s: a message has the role %q", service, m.Role)
		}
		var text string
		var parts []struct {
			Type, Text string
			Image      struct{ URL string } `json:"image_url"`
			File       struct {
				Name string `json:"filename"`
				Data string `json:"file_data"`
			}
			Audio struct{ Data, Format string } `json:"input_audio"`
			Video struct{ URL string }          `json:"video_url"`
		}
		if json.Unmarshal(m.Content, &text) != nil && json.Unmarshal(m.Content, &parts) != nil {
			s.Wrong("%s: the content of a message is not right: %.80s", service, m.Content)
		}
		to := Message{Role: m.Role, Text: text, Answers: m.Call, Thinking: m.Text}
		for _, n := range m.Notes {
			if m.Role != "assistant" || n.File.Hash == "" {
				s.Wrong("%s: an annotation is in a message of the role %s", service, m.Role)
			}
			to.Notes = append(to.Notes, n.File.Hash)
		}
		if router && m.Details != nil {
			var pieces []struct{ Type, Text, Signature string }
			json.Unmarshal(m.Details, &pieces)
			if len(pieces) == 1 && pieces[0].Type == "reasoning.text" && pieces[0].Signature == "signed" {
				to.Thinking = pieces[0].Text
			}
		}
		for _, k := range m.Calls {
			if k.Type != "function" || !json.Valid([]byte(k.Function.Arguments)) {
				s.Wrong("%s: the call %q came back wrong", service, k.ID)
			}
			to.Calls = append(to.Calls, k.ID)
		}
		for _, p := range parts {
			switch p.Type {
			case "text":
				to.Text += p.Text
			case "image_url":
				s.url(&ask, &to, p.Image.URL)
			case "file":
				s.pdf(&ask, &to, p.File.Name, p.File.Data)
				names[Hash(to.PDFs[len(to.PDFs)-1])] = p.File.Name
			case "input_audio":
				s.media(&ask, &to, "audio", "audio/"+p.Audio.Format, p.Audio.Data)
			case "video_url":
				kind, data, _ := strings.Cut(strings.TrimPrefix(p.Video.URL, "data:"), ";base64,")
				s.media(&ask, &to, "video", kind, data)
			default:
				s.Wrong("%s: a part of a message is a %q", service, p.Type)
			}
		}
		ask.Messages = append(ask.Messages, to)
	}
	notes, pages := s.reads(ask, names)
	t := s.Next(ask)
	switch t.Fault {
	case Unpaid:
		fail(402, "payment_required", "Insufficient credits", map[string]any{"limit_source": "openrouter_credits"})
		return
	case Limit:
		w.Header().Set("Retry-After", fmt.Sprint(int(LimitTime.Seconds())))
		fail(429, "rate_limit_exceeded", "Rate limit exceeded", nil)
		return
	case Busy:
		var more map[string]any
		if len(notes) > 0 { // what was read is not lost
			more = map[string]any{"file_annotations": notes}
		}
		fail(503, "provider_overloaded", "Service overloaded", more)
		return
	case NoPDF:
		fail(400, "invalid_request", "Provider returned error", nil)
		return
	case Blind:
		fail(404, "not_found", "No endpoints found that support image input", nil)
		return
	case Full:
		fail(400, "context_length_exceeded", "The prompt is too long: 1048577, model maximum context length: 1048576", nil)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	send := func(delta map[string]any, finish any, more map[string]any) {
		e := map[string]any{"id": "gen-1", "object": "chat.completion.chunk", "model": in.Model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
		for k, v := range more {
			e[k] = v
		}
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flush.Flush()
	}
	if router {
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
	}
	halves := func(t string) []string { return []string{t[:len(t)/2], t[len(t)/2:]} }
	if t.Think != "" {
		for _, p := range halves(t.Think) {
			if router {
				send(map[string]any{"reasoning": p, "reasoning_details": []any{map[string]any{"type": "reasoning.text", "text": p, "index": 0}}}, nil, nil)
			} else {
				send(map[string]any{"reasoning_content": p}, nil, nil)
			}
		}
		if router { // the signature comes last
			send(map[string]any{"reasoning_details": []any{map[string]any{"type": "reasoning.text", "signature": "signed", "index": 0}}}, nil, nil)
		}
	}
	text := halves(t.Text)
	send(map[string]any{"role": "assistant", "content": text[0]}, nil, nil)
	if len(notes) > 0 {
		send(map[string]any{"annotations": notes}, nil, nil)
	}
	switch t.Fault {
	case Break:
		Hang()
	case Trouble:
		send(map[string]any{"content": ""}, "error", map[string]any{"error": map[string]any{"code": 502, "message": "Provider disconnected unexpectedly", "metadata": map[string]any{"error_type": "provider_unavailable"}}})
		return
	}
	send(map[string]any{"content": text[1]}, nil, nil)
	finish := "stop"
	for i, k := range t.Calls {
		finish = "tool_calls"
		b, _ := json.Marshal(k.Input)
		input := string(b)
		if t.Fault == Garbled {
			input = input[:len(input)-1]
		}
		// The same ID in every answer: Swarm has to make them different.
		send(map[string]any{"tool_calls": []any{map[string]any{"index": i, "id": fmt.Sprintf("functions.%s:%d", k.Name, i), "type": "function", "function": map[string]any{"name": k.Name, "arguments": ""}}}}, nil, nil)
		for _, p := range halves(input) {
			send(map[string]any{"tool_calls": []any{map[string]any{"index": i, "function": map[string]any{"arguments": p}}}}, nil, nil)
		}
	}
	switch t.Fault {
	case Cut:
		finish = "length"
	case Refused:
		finish = "content_filter"
	}
	read := s.read(ask)
	audio, _, video := ask.heard()
	used := map[string]any{"usage": map[string]any{"prompt_tokens": read, "completion_tokens": 100, "total_tokens": read + 100, "prompt_tokens_details": map[string]any{"cached_tokens": 600, "audio_tokens": audio, "video_tokens": video}, "cost": Tokens + PerPDF*float64(pages)}}
	if router { // the end comes twice, and the tokens with the second
		send(map[string]any{}, finish, nil)
	}
	send(map[string]any{}, finish, used)
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// What the stand-in of OpenRouter says that it takes, in dollars: for the tokens of a request, and for each PDF that it reads.
const (
	Tokens = 0.001
	PerPDF = 0.25
)

// Hash names what was read from a PDF.
func Hash(pdf string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(pdf))) }

// reads is what OpenRouter makes of PDFs for a model that does not read them itself, by
// https://openrouter.ai/docs/guides/overview/multimodal/pdfs. What came back with an answer after the PDF costs nothing.
func (s *Server) reads(ask Request, names map[string]string) (notes []any, paid int) {
	m := prices.List()[ask.Service].Models[ask.Model]
	if len(names) == 0 {
		return nil, 0
	}
	if want := map[bool]string{true: "native", false: "mistral-ocr"}[m.PDF]; ask.Engine != want {
		s.Wrong("%s: a PDF goes to %s through %q", ask.Service, ask.Model, ask.Engine)
	}
	if m.PDF {
		return nil, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known := map[string]bool{}
	for _, m := range slices.Backward(ask.Messages) {
		for _, h := range m.Notes {
			known[h] = true
		}
		for _, p := range m.PDFs {
			h := Hash(p)
			if known[h] {
				continue
			}
			known[h] = true
			paid++
			if !s.mute {
				notes = append(notes, map[string]any{"type": "file", "file": map[string]any{"hash": h, "name": names[h], "content": []any{map[string]any{"type": "text", "text": "read"}}}})
			}
		}
	}
	s.paid += paid
	return notes, paid
}
