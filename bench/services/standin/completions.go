package standin

import (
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
		Model    string
		Stream   bool
		Session  string                  `json:"session_id"`
		Effort   string                  `json:"reasoning_effort"`
		Reason   struct{ Effort string } `json:"reasoning"`
		Messages []struct {
			Role    string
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
	if !s.Read(service, r, &in) {
		fail(400, "invalid_request", "Invalid JSON", nil)
		return
	}
	ask := Request{Service: service, Model: in.Model, Effort: in.Effort + in.Reason.Effort, Talk: in.Session + r.Header.Get("X-Session-Affinity"), Size: r.ContentLength / 4}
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
	for _, m := range in.Messages {
		if !slices.Contains([]string{"system", "user", "assistant", "tool"}, m.Role) || (m.Role == "tool") != (m.Call != "") {
			s.Wrong("%s: a message has the role %q", service, m.Role)
		}
		var text string
		var parts []struct {
			Type, Text string
			Image      struct{ URL string } `json:"image_url"`
		}
		if json.Unmarshal(m.Content, &text) != nil && json.Unmarshal(m.Content, &parts) != nil {
			s.Wrong("%s: the content of a message is not right: %.80s", service, m.Content)
		}
		to := Message{Role: m.Role, Text: text, Answers: m.Call, Thinking: m.Text}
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
			default:
				s.Wrong("%s: a part of a message is a %q", service, p.Type)
			}
		}
		ask.Messages = append(ask.Messages, to)
	}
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
		fail(503, "provider_overloaded", "Service overloaded", nil)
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
	used := map[string]any{"usage": map[string]any{"prompt_tokens": read, "completion_tokens": 100, "total_tokens": read + 100, "prompt_tokens_details": map[string]any{"cached_tokens": 600}}}
	if router { // the end comes twice, and the tokens with the second
		send(map[string]any{}, finish, nil)
	}
	send(map[string]any{}, finish, used)
	fmt.Fprint(w, "data: [DONE]\n\n")
}
