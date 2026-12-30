package standin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"swarm/internal/prices"
)

// interactions is the protocol of Google Gemini without a memory on its side (store is false), by
// https://aistudio.google.com/docs/streaming, /docs/thinking#stateless-mode, /docs/api-errors and
// /api-reference/interactions-api/create-interaction for v1. Three things are not written there,
// so they are a guess: what it says when the key is wrong for the models (that is from
// google/api/error_reason.proto), what it says when the conversation is too long, and which errors
// of a stream come before it begins. So some come before it here and some in it.
func interactions(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v1beta/") || strings.HasPrefix(r.URL.Path, "/ws/") {
		gemini(s, service, w, r)
		return
	}
	fail := func(status int, e map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": e})
	}
	flush := http.NewResponseController(w)
	send := func(kind string, e map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		e["event_type"] = kind
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		flush.Flush()
	}
	trouble := func(code, text string) {
		send("error", map[string]any{"error": map[string]any{"code": code, "message": text}})
	}
	key := r.Header.Get("X-Goog-Api-Key")
	if r.URL.RawQuery != "" && r.URL.RawQuery != "pageSize=1000" || r.Header.Get("Authorization") != "" {
		s.Wrong("%s: the key is not only in its place", service)
	}
	good := key == s.Key(service)
	switch {
	case r.Method == "GET" && r.URL.Path == "/models":
		if !good {
			fail(400, map[string]any{"code": 400, "message": "API key not valid: " + key, "status": "INVALID_ARGUMENT",
				"details": []any{map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "API_KEY_INVALID", "domain": "googleapis.com"}}})
			return
		}
		list := []any{map[string]any{"name": "models/gemini-embedding-2"}}
		for id := range prices.List()[service].Models {
			list = append(list, map[string]any{"name": "models/" + id})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": list})
		return
	case r.Method != "POST" || r.URL.Path != "/interactions":
		s.Wrong("%s: %s %s is not there", service, r.Method, r.URL.Path)
		fail(404, map[string]any{"code": "not_found", "message": "Not found"})
		return
	case !good:
		fail(401, map[string]any{"code": "authentication", "message": "API key not valid: " + key})
		return
	}
	var in struct {
		Model  string
		Stream bool
		Store  *bool
		System string `json:"system_instruction"`
		Config struct {
			Level     string `json:"thinking_level"`
			Summaries string `json:"thinking_summaries"`
		} `json:"generation_config"`
		Input []map[string]any
		Tools []struct {
			Type, Name, Description string
			Parameters              map[string]any
		}
	}
	var all map[string]json.RawMessage
	if !s.body(service, r, &all) {
		fail(400, map[string]any{"code": "invalid_request", "message": "Invalid JSON"})
		return
	}
	for field := range all {
		if !slices.Contains([]string{"model", "stream", "store", "system_instruction", "generation_config", "input", "tools"}, field) {
			s.Wrong("%s: a request has the field %q", service, field)
		}
	}
	b, _ := json.Marshal(all)
	if err := json.Unmarshal(b, &in); err != nil {
		s.Wrong("%s: a request is not right: %v", service, err)
		fail(400, map[string]any{"code": "invalid_request", "message": err.Error()})
		return
	}
	if _, ok := prices.List()[service].Models[in.Model]; !ok {
		fail(404, map[string]any{"code": "model_not_found", "message": "Model not found: " + in.Model})
		return
	}
	if !in.Stream || in.Store == nil || *in.Store || in.Config.Summaries != "auto" {
		s.Wrong("%s: a request has no stream or no summaries, or Google is to keep it", service)
	}
	ask := Request{Service: service, Model: in.Model, Effort: in.Config.Level, Size: r.ContentLength / 4, Whole: r.ContentLength}
	for _, t := range in.Tools {
		if t.Type != "function" || t.Parameters["type"] != "object" {
			s.Wrong("%s: the tool %q is not described well", service, t.Name)
		}
		ask.Tools = append(ask.Tools, t.Name)
	}
	ask.Messages = s.steps(&ask, in.Input)
	t := s.Next(ask)
	switch t.Fault {
	case Limit: // it does not say when that ends
		fail(429, map[string]any{"code": "rate_limit_exceeded", "message": "You exceeded your current limit"})
		return
	case Busy:
		fail(503, map[string]any{"code": "service_unavailable", "message": "The model is overloaded"})
		return
	case NoPDF:
		fail(400, map[string]any{"code": "invalid_request", "message": "Request contains an invalid argument."})
		return
	case Blind:
		fail(400, map[string]any{"code": "invalid_request", "message": "Image input is not enabled for this model"})
		return
	case Unpaid:
		trouble("payment_required", "Your prepay credits are depleted")
		return
	case Full:
		trouble("invalid_request", "The input token count (1048577) exceeds the maximum number of tokens allowed (1048576)")
		return
	}
	send("interaction.created", map[string]any{"interaction": map[string]any{"id": "v1_1", "status": "in_progress", "object": "interaction", "model": in.Model}})
	send("interaction.status_update", map[string]any{"interaction_id": "v1_1", "status": "in_progress"})
	var gave []map[string]any
	step := func(first, whole map[string]any, deltas ...map[string]any) {
		at := len(gave)
		gave = append(gave, whole)
		send("step.start", map[string]any{"index": at, "step": first})
		for _, d := range deltas {
			send("step.delta", map[string]any{"index": at, "delta": d})
		}
		send("step.stop", map[string]any{"index": at})
	}
	part := func(t string) map[string]any { return map[string]any{"type": "text", "text": t} }
	halves := func(t string) (string, string) { return t[:len(t)/2], t[len(t)/2:] }
	s.mu.Lock()
	n := len(s.gave)
	s.mu.Unlock()
	think := func(text, about string) { // always signed, also without a summary
		sign := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%s <&> %d %s", about, n, text))
		whole := map[string]any{"type": "thought", "signature": sign}
		signed := map[string]any{"type": "thought_signature", "signature": sign}
		if text == "" {
			step(map[string]any{"type": "thought"}, whole, signed)
			return
		}
		one, two := halves(text)
		whole["summary"] = []any{part(one), part(two)}
		step(map[string]any{"type": "thought", "signature": "", "summary": []any{part(one)}}, whole,
			map[string]any{"type": "thought_summary", "content": part(two)}, signed)
	}
	think(t.Think, "first")
	if t.Text != "" {
		one, two := halves(t.Text)
		switch t.Fault {
		case Break, Trouble:
			send("step.start", map[string]any{"index": 1, "step": map[string]any{"type": "model_output"}})
			send("step.delta", map[string]any{"index": 1, "delta": part(one)})
			if t.Fault == Break {
				Hang()
			}
			trouble("gateway_timeout", "Deadline expired before operation could complete.")
			return
		}
		step(map[string]any{"type": "model_output", "content": []any{part(one)}}, map[string]any{"type": "model_output", "content": []any{part(t.Text)}},
			map[string]any{"type": "something_new", "arguments": map[string]any{}}, part(two))
	}
	if t.Fault == Refused {
		trouble("prohibited_content", "The answer was blocked")
		return
	}
	status := "completed"
	if len(t.Calls) > 1 {
		think("", "second")
	}
	for i, k := range t.Calls {
		status = "requires_action"
		b, _ := json.Marshal(k.Input)
		one, two := halves(string(b))
		if t.Fault == Garbled {
			two = two[:len(two)-1]
		}
		// The same ID in every answer: Swarm has to make them different, and give this one back.
		id := fmt.Sprintf("google-%d", i)
		step(map[string]any{"type": "function_call", "id": id, "name": k.Name, "arguments": map[string]any{}},
			map[string]any{"type": "function_call", "id": id, "name": k.Name, "arguments": k.Input},
			map[string]any{"type": "arguments_delta", "arguments": one}, map[string]any{"type": "arguments_delta", "arguments": two})
	}
	if t.Fault == Cut {
		status = "incomplete"
	}
	if t.Fault != Garbled {
		s.mu.Lock()
		s.gave = append(s.gave, same(gave))
		s.mu.Unlock()
	}
	audio, cached, video := ask.heard()
	kinds := func(audio, video int) (list []any) {
		for kind, n := range map[string]int{"audio": audio, "video": video} {
			if n > 0 {
				list = append(list, map[string]any{"modality": kind, "tokens": n})
			}
		}
		return append(list, map[string]any{"modality": "text", "tokens": 1})
	}
	send("interaction.completed", map[string]any{"interaction": map[string]any{"id": "v1_1", "status": status, "object": "interaction", "model": in.Model,
		"usage": map[string]any{"total_tokens": s.read(ask) + 100, "total_input_tokens": s.read(ask), "total_cached_tokens": 600, "total_output_tokens": 60, "total_thought_tokens": 40, "total_tool_use_tokens": 0,
			"input_tokens_by_modality": kinds(audio, video), "cached_tokens_by_modality": kinds(cached, 0)}}})
	fmt.Fprint(w, "event: done\ndata: [DONE]\n\n")
}

// same makes two equal answers the same text.
func same(steps any) string {
	b, _ := json.Marshal(steps)
	var any any
	json.Unmarshal(b, &any)
	b, _ = json.Marshal(any)
	return string(b)
}

// steps reads a conversation. An answer with a thought in it has to be one that was given
// here, with all of its steps. One without is from another provider.
func (s *Server) steps(ask *Request, input []map[string]any) (list []Message) {
	service := ask.Service
	var answer []map[string]any
	end := func() {
		if answer == nil {
			return
		}
		m, thought, ours := Message{Role: "assistant"}, false, false
		for _, step := range answer {
			switch step["type"] {
			case "thought":
				thought = true
				m.Thinking += said(step["summary"])
			case "model_output":
				m.Text += said(step["content"])
			case "function_call":
				id, _ := step["id"].(string)
				name, _ := step["name"].(string)
				if _, ok := step["arguments"].(map[string]any); !ok || id == "" || name == "" {
					s.Wrong("%s: the call %q came back wrong", service, id)
				}
				ours = ours || strings.HasPrefix(id, "google-")
				m.Calls = append(m.Calls, id)
			}
		}
		s.mu.Lock()
		known := slices.Contains(s.gave, same(answer))
		s.mu.Unlock()
		if (thought || ours) && !known {
			s.Wrong("%s: an answer did not come back as it was: %s", service, same(answer))
		}
		list, answer = append(list, m), nil
	}
	for _, step := range input {
		switch step["type"] {
		case "thought", "model_output", "function_call":
			answer = append(answer, step)
		case "user_input":
			end()
			to := Message{Role: "user", Text: said(step["content"])}
			s.parts(ask, &to, step["content"])
			list = append(list, to)
		case "function_result":
			end()
			id, _ := step["call_id"].(string)
			to := Message{Role: "tool", Text: said(step["result"]), Answers: id}
			s.parts(ask, &to, step["result"])
			list = append(list, to)
		default:
			s.Wrong("%s: there is a step %q", service, step["type"])
		}
	}
	end()
	return list
}

// parts notes the pictures and files of a content.
func (s *Server) parts(ask *Request, to *Message, content any) {
	parts, _ := content.([]any)
	for _, p := range parts {
		p, _ := p.(map[string]any)
		if kind, _ := p["mime_type"].(string); p["type"] == "image" {
			data, _ := p["data"].(string)
			s.picture(ask, to, kind, data)
		} else if p["type"] == "document" {
			data, _ := p["data"].(string)
			s.pdf(ask, to, "document", "data:"+kind+";base64,"+data)
		} else if what, _ := p["type"].(string); what == "audio" || what == "video" {
			data, _ := p["data"].(string)
			s.media(ask, to, what, kind, data)
			if how := p["processing"]; how != nil && (how != "static" || what != "video") {
				s.Wrong("%s: %s is to be looked at as %v", ask.Service, what, how)
			}
		} else if p["type"] != "text" {
			s.Wrong("%s: a part of a %s is a %q", ask.Service, to.Role, p["type"])
		}
	}
}

func said(content any) (text string) {
	parts, _ := content.([]any)
	for _, p := range parts {
		if p, ok := p.(map[string]any); ok && p["type"] == "text" {
			t, _ := p["text"].(string)
			text += t
		}
	}
	return text
}
