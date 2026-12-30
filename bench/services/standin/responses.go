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

// PlanModels are those of the account with a plan. The last one is not to be shown, and the one
// before is not in the price list.
var PlanModels = []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-made-up", "gpt-5.6-luna"}

// Unverified is a model whose thinking the account may not see. What the service really says then
// is not in its documentation.
const Unverified = "o3"

// refused are fields that a plan does not take, by
// https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations.
var refused = []string{"background", "conversation", "max_output_tokens", "max_tool_calls", "metadata", "moderation", "multi_agent", "previous_response_id", "prompt",
	"prompt_cache_retention", "safety_identifier", "temperature", "top_logprobs", "top_p", "truncation", "user"}

// responses is the protocol of OpenAI, by
// https://developers.openai.com/api/reference/resources/responses/methods/create and /streaming-events,
// and https://developers.openai.com/api/docs/guides/error-codes. With a plan it is below /v1, next to /auth.
func responses(s *Server, service string, w http.ResponseWriter, r *http.Request) {
	plan := service == "chatgpt"
	if plan {
		if strings.HasPrefix(r.URL.Path, "/auth/") {
			s.Account.serve(s, w, r)
			return
		}
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/v1")
	}
	fail := func(status int, kind, code, text string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": text, "type": kind, "code": code, "param": nil}})
	}
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if plan && !s.Account.takes(key) || !plan && key != s.Key(service) {
		fail(401, "invalid_request_error", "invalid_api_key", "Incorrect API key provided: "+key)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/realtime" && !plan: // a plan allows no sound
		realtime(s, service, w, r)
		return
	case r.Method == "GET" && r.URL.Path == "/models" && plan:
		var list []map[string]any
		for i, id := range PlanModels {
			see := "list"
			if i == len(PlanModels)-1 {
				see = "hide"
			}
			list = append(list, map[string]any{"slug": id, "display_name": "The " + id, "visibility": see})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": list})
		return
	case r.Method == "GET" && r.URL.Path == "/models":
		list := []map[string]any{{"id": "only-for-pictures", "object": "model"}}
		for id := range prices.List()[service].Models {
			list = append(list, map[string]any{"id": id, "object": "model"})
		}
		for id := range prices.List()[service].Hear.Models {
			list = append(list, map[string]any{"id": id, "object": "model"})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": list})
		return
	case r.Method != "POST" || r.URL.Path != "/responses":
		s.Wrong("%s: %s %s is not there", service, r.Method, r.URL.Path)
		fail(404, "invalid_request_error", "not_found", "Not found")
		return
	}
	var raw map[string]json.RawMessage
	if !s.body(service, r, &raw) {
		fail(400, "invalid_request_error", "", "Invalid JSON")
		return
	}
	for _, f := range refused {
		if raw[f] != nil && plan {
			s.Wrong("%s: a plan does not take the field %q", service, f)
		}
	}
	type tool struct {
		Type, Name string
		Parameters map[string]any
		Tools      []tool
	}
	var in struct {
		Model     string
		Stream    bool
		Store     *bool
		Key       string `json:"prompt_cache_key"`
		Reasoning struct{ Effort, Summary string }
		Input     []struct {
			Type, Role, Name, Namespace, Arguments string
			Output                                 json.RawMessage
			Content                                json.RawMessage
			Call                                   string `json:"call_id"`
			Secret                                 string `json:"encrypted_content"`
			ID, Phase                              string
		}
		Tools []tool
	}
	whole, _ := json.Marshal(raw)
	if err := json.Unmarshal(whole, &in); err != nil {
		s.Wrong("%s: a request cannot be read: %v", service, err)
		return
	}
	known := slices.Contains(PlanModels, in.Model)
	if !plan {
		_, known = prices.List()[service].Models[in.Model]
	}
	if !known {
		fail(404, "invalid_request_error", "model_not_found", "Model not found: "+in.Model)
		return
	}
	if in.Model == Unverified && in.Reasoning.Summary != "" {
		fail(400, "invalid_request_error", "unsupported_value", "Your organization must be verified to generate reasoning summaries")
		return
	}
	if !in.Stream || in.Store == nil || *in.Store || in.Reasoning.Summary != "auto" && in.Model != Unverified {
		s.Wrong("%s: a request has no stream, is stored, or wants no summary", service)
	}
	ask := Request{Service: service, Model: in.Model, Effort: in.Reasoning.Effort, Talk: in.Key, Size: r.ContentLength / 4, Whole: r.ContentLength}
	tools, space := in.Tools, ""
	if plan && len(tools) > 0 {
		if len(tools) != 1 || tools[0].Type != "namespace" || tools[0].Name == "" {
			s.Wrong("%s: the tools are not in a namespace", service)
		}
		tools, space = tools[0].Tools, tools[0].Name
	}
	for _, t := range tools {
		if t.Type != "function" || t.Parameters["type"] != "object" {
			s.Wrong("%s: the tool %q is not described well", service, t.Name)
		}
		ask.Tools = append(ask.Tools, t.Name)
	}
	owner := s.Account.name() // only this account can read its thinking
	said := false             // the last one is of the model, and its next item belongs to it
	for _, i := range in.Input {
		mine := i.Type == "reasoning" || i.Type == "function_call" || i.Role == "assistant"
		if mine && !said {
			ask.Messages = append(ask.Messages, Message{Role: "assistant"})
		}
		said = mine
		last := len(ask.Messages) - 1
		var text string
		var parts []struct {
			Type, Text string
			URL        string `json:"image_url"`
			Name       string `json:"filename"`
			Data       string `json:"file_data"`
			Audio      string `json:"audio_url"`
		}
		if json.Unmarshal(i.Content, &text) != nil && json.Unmarshal(i.Content, &parts) == nil {
			for _, p := range parts {
				text += p.Text
			}
		}
		switch {
		case i.Type == "reasoning":
			b, err := base64.StdEncoding.DecodeString(i.Secret)
			if err != nil || !strings.HasPrefix(i.ID, "rs_") {
				s.Wrong("%s: thinking came back changed", service)
			}
			think, of, _ := strings.Cut(string(b), "\x00")
			if of != owner {
				fail(400, "invalid_request_error", "invalid_encrypted_content", "The encrypted content could not be verified")
				return
			}
			ask.Messages[last].Thinking = think
		case i.Type == "function_call":
			if !json.Valid([]byte(i.Arguments)) || i.Namespace != space {
				s.Wrong("%s: the call %q came back wrong", service, i.Call)
			}
			ask.Messages[last].Calls = append(ask.Messages[last].Calls, i.Call)
		case i.Type == "function_call_output":
			to := Message{Role: "tool", Answers: i.Call}
			var parts []struct {
				Type, Text, Detail string
				URL                string `json:"image_url"`
			}
			if json.Unmarshal(i.Output, &to.Text) != nil && json.Unmarshal(i.Output, &parts) != nil {
				s.Wrong("%s: the output of a call is not right: %.80s", service, i.Output)
			}
			for _, p := range parts {
				switch p.Type {
				case "input_text":
					to.Text += p.Text
				case "input_image":
					s.url(&ask, &to, p.URL)
				default:
					s.Wrong("%s: a part of an output is a %q", service, p.Type)
				}
			}
			ask.Messages = append(ask.Messages, to)
		case i.Role == "assistant":
			if i.Type == "message" && i.Phase == "" {
				s.Wrong("%s: a message came back without its phase", service)
			}
			ask.Messages[last].Text += text
		case i.Role == "user" || i.Role == "developer":
			to := Message{Role: i.Role, Text: text}
			for _, p := range parts {
				if p.Type == "input_image" {
					s.url(&ask, &to, p.URL)
				} else if p.Type == "input_file" {
					s.pdf(&ask, &to, p.Name, p.Data)
				} else if p.Type == "input_audio" {
					kind, data, _ := strings.Cut(strings.TrimPrefix(p.Audio, "data:"), ";base64,")
					s.media(&ask, &to, "audio", kind, data)
				} else if p.Type != "input_text" {
					s.Wrong("%s: a part of a message is a %q", service, p.Type)
				}
			}
			ask.Messages = append(ask.Messages, to)
		default:
			s.Wrong("%s: an item has the type %q and the role %q", service, i.Type, i.Role)
		}
	}
	t := s.Next(ask)
	const limit = "subscription_sharing_usage_limit_exceeded"
	switch t.Fault {
	case NoPDF:
		fail(400, "invalid_request_error", "invalid_value", "The request is not right")
		return
	case Unpaid:
		if plan {
			fail(403, "invalid_request_error", "subscription_sharing_user_not_eligible", "ChatGPT plan usage is not available")
			return
		}
		// It says not to try again, which must not look like a conversation that is too long.
		w.Header().Set("X-Should-Retry", "false")
		fail(429, "insufficient_quota", "insufficient_quota", "You exceeded your current quota")
		return
	case Limit:
		if plan {
			fail(429, "rate_limit_error", limit, "Usage limit reached")
			return
		}
		w.Header().Set("Retry-After", fmt.Sprint(int(LimitTime.Seconds())))
		fail(429, "rate_limit_error", "rate_limit_exceeded", "Rate limit reached")
		return
	case Busy:
		fail(503, "service_unavailable_error", "server_is_overloaded", "The model is overloaded")
		return
	case Blind:
		fail(400, "invalid_request_error", "invalid_value", "Invalid value: 'input_image'. This model does not support image inputs")
		return
	case Full:
		fail(400, "invalid_request_error", "context_length_exceeded", "Your input exceeds the context window of this model")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	n := 0
	send := func(kind string, more map[string]any) {
		more["type"], more["sequence_number"] = kind, n
		n++
		b, _ := json.Marshal(more)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		flush.Flush()
	}
	end := func(kind string, more map[string]any) {
		more["id"], more["model"], more["status"] = "resp_1", in.Model, strings.TrimPrefix(kind, "response.")
		send(kind, map[string]any{"response": more})
	}
	halves := func(t string) []string { return []string{t[:len(t)/2], t[len(t)/2:]} }
	send("response.created", map[string]any{"response": map[string]any{"id": "resp_1", "model": in.Model, "usage": nil, "error": nil}})
	if t.Think != "" {
		send("response.output_item.added", map[string]any{"item": map[string]any{"type": "reasoning", "id": "rs_1", "summary": []any{}}})
		send("response.reasoning_summary_part.added", map[string]any{"summary_index": 0})
		for _, p := range halves(t.Think) {
			send("response.reasoning_summary_text.delta", map[string]any{"summary_index": 0, "delta": p})
		}
		send("response.output_item.done", map[string]any{"item": map[string]any{"type": "reasoning", "id": "rs_1", "encrypted_content": base64.StdEncoding.EncodeToString([]byte(t.Think + "\x00" + owner)),
			"summary": []any{map[string]any{"type": "summary_text", "text": t.Think}}}})
	}
	text := halves(t.Text)
	if t.Text != "" {
		send("response.output_item.added", map[string]any{"item": map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{}}})
		send("response.output_text.delta", map[string]any{"delta": text[0]})
	}
	switch t.Fault {
	case Break:
		Hang()
	case Trouble:
		end("response.failed", map[string]any{"error": map[string]any{"code": "server_error", "message": "The server had an error"}})
		return
	case LateLimit:
		end("response.failed", map[string]any{"error": map[string]any{"code": limit, "message": "Usage limit reached"}})
		return
	}
	if t.Text != "" {
		send("response.output_text.delta", map[string]any{"delta": text[1]})
		send("response.output_item.done", map[string]any{"item": map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "status": "completed", "phase": "commentary",
			"content": []any{map[string]any{"type": "output_text", "text": t.Text, "annotations": []any{}}}}})
	}
	for i, k := range t.Calls {
		b, _ := json.Marshal(k.Input)
		if t.Fault == Garbled {
			b = b[:len(b)-1]
		}
		// The same ID in every answer: Swarm has to make them different.
		call := map[string]any{"type": "function_call", "id": fmt.Sprintf("fc_%d", i), "call_id": fmt.Sprintf("call_%d", i), "name": k.Name, "arguments": string(b), "status": "completed"}
		if space != "" {
			call["namespace"] = space
		}
		send("response.output_item.done", map[string]any{"item": call})
	}
	used := map[string]any{"error": nil, "incomplete_details": nil, "usage": map[string]any{"input_tokens": s.read(ask), "output_tokens": 100, "total_tokens": s.read(ask) + 100,
		"input_tokens_details": map[string]any{"cached_tokens": 600, "cache_write_tokens": 100}}}
	switch t.Fault {
	case Cut:
		used["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
		end("response.incomplete", used)
	case Refused:
		used["incomplete_details"] = map[string]any{"reason": "content_filter"}
		end("response.incomplete", used)
	default:
		end("response.completed", used)
	}
}
