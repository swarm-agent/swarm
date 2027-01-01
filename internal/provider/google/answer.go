package google

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/wire"
)

// answer is one stream.
type answer struct {
	*chat
	out    provider.Out
	model  string
	status string // at the end
	text   strings.Builder
	steps  []*step
	used   usage
}

// step is one that arrives in pieces. All that it began with stays in raw.
type step struct {
	index          int
	kind, id, name string
	raw            map[string]json.RawMessage
	parts          []object // of what it says, or of the summary of a thought
	signature      string
	arguments      strings.Builder
	input          json.RawMessage
}

type usage struct {
	Input   int64 `json:"total_input_tokens"`
	Cached  int64 `json:"total_cached_tokens"`
	Output  int64 `json:"total_output_tokens"`
	Thought int64 `json:"total_thought_tokens"` // not in Output, and paid for like it
	Kinds   kinds `json:"input_tokens_by_modality"`
	Kept    kinds `json:"cached_tokens_by_modality"`
}

// kinds says of what the tokens are.
type kinds []struct {
	Modality string
	Tokens   int64
}

func (k kinds) of(kind string) (n int64) {
	for _, m := range k {
		if strings.EqualFold(m.Modality, kind) {
			n += m.Tokens
		}
	}
	return
}

func (u usage) count() provider.Usage {
	c := provider.Usage{Input: u.Input, CacheRead: min(u.Cached, u.Input), Output: u.Output + u.Thought}
	c.Audio = min(u.Kinds.of(wire.KindAudio), c.Input)
	c.AudioRead = min(u.Kept.of(wire.KindAudio), c.Audio, c.CacheRead)
	c.Video = min(u.Kinds.of(wire.KindVideo), c.Input-c.Audio)
	return c
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (a *answer) event(_ string, data []byte) error {
	if string(data) == "[DONE]" {
		return io.EOF
	}
	var e struct {
		Type        string `json:"event_type"`
		Index       int
		Step        map[string]json.RawMessage
		Usage       *usage
		Error       failure
		Interaction struct {
			Model, Status string
			Usage         *usage
			Errors        []failure
		}
		Metadata struct {
			Usage *usage `json:"total_usage"`
		}
		Delta struct {
			Type, Text, Signature, Arguments string
			Content                          object
		}
	}
	if err := json.Unmarshal(data, &e); err != nil {
		var kind struct {
			Delta struct{ Type string }
		}
		if json.Unmarshal(data, &kind); kind.Delta.Type != "" && !slices.Contains([]string{"text", "thought_summary", "thought_signature", "arguments_delta"}, kind.Delta.Type) {
			return nil // of a kind that is not known here
		}
		return a.Broken()
	}
	for _, u := range []*usage{e.Metadata.Usage, e.Usage, e.Interaction.Usage} { // each counts from the start
		if u != nil {
			a.used = *u
		}
	}
	if e.Interaction.Model != "" {
		a.model = e.Interaction.Model
	}
	switch e.Type {
	case "error":
		return a.failed(e.Error)
	case "interaction.completed":
		if e.Interaction.Status == "failed" && len(e.Interaction.Errors) > 0 {
			return a.failed(e.Interaction.Errors[0])
		}
		a.status = e.Interaction.Status
	case "step.start":
		s := &step{index: e.Index, raw: e.Step}
		for field, into := range map[string]any{"type": &s.kind, "id": &s.id, "name": &s.name, "signature": &s.signature} {
			json.Unmarshal(e.Step[field], into)
		}
		a.steps = append(a.steps, s)
		var parts []object
		if json.Unmarshal(e.Step[s.says()], &parts) == nil {
			for _, p := range parts {
				a.add(s, p)
			}
		}
	case "step.delta":
		i := slices.IndexFunc(a.steps, func(s *step) bool { return s.index == e.Index })
		if i < 0 {
			return a.Broken()
		}
		switch s, d := a.steps[i], e.Delta; d.Type {
		case "text":
			a.add(s, object{"type": "text", "text": d.Text})
		case "thought_summary":
			a.add(s, d.Content)
		case "thought_signature":
			s.signature = d.Signature
		case "arguments_delta":
			s.arguments.WriteString(d.Arguments)
		}
	}
	return nil
}

// says is the field with what a step says.
func (s *step) says() string {
	if s.kind == "thought" {
		return "summary"
	}
	return "content"
}

// add takes a piece of what a step says. Text goes on where it was, a summary has a new part.
func (a *answer) add(s *step, part object) {
	if part == nil {
		return
	}
	said, _ := part["text"].(string)
	if s.kind == "thought" {
		if said != "" {
			a.out.Think(said)
		}
	} else if said != "" {
		a.text.WriteString(said)
		a.out.Text(said)
		if n := len(s.parts) - 1; n >= 0 && s.parts[n]["type"] == "text" {
			before, _ := s.parts[n]["text"].(string)
			s.parts[n]["text"] = before + said
			return
		}
	}
	s.parts = append(s.parts, part)
}

// whole is the step as it would have come in one piece.
func (s *step) whole() map[string]json.RawMessage {
	set := func(field string, to any) { s.raw[field], _ = json.Marshal(to) }
	if len(s.parts) > 0 {
		set(s.says(), s.parts)
	}
	if s.signature != "" {
		set("signature", s.signature)
	}
	if s.input != nil {
		s.raw["arguments"] = s.input
	}
	return s.raw
}

func (a *answer) state() (json.RawMessage, error) {
	var st state
	for _, s := range a.steps {
		raw, err := json.Marshal(s.whole())
		if err != nil {
			return nil, err
		}
		st.Steps = append(st.Steps, raw)
	}
	return json.Marshal(st)
}

// kept says whether an answer that was cut can come back as it is: with text, without a
// call that nobody runs, and with no thought that was cut before its signature.
func (a *answer) kept() bool {
	return a.text.Len() > 0 && !slices.ContainsFunc(a.steps, func(s *step) bool {
		return s.kind == "function_call" || s.kind == "thought" && s.signature == ""
	})
}

// failed sorts an error in the stream. It has a word, but no number.
func (a *answer) failed(f failure) error {
	switch f.Code {
	case "malformed_function_call", "malformed_tool_call", "unexpected_tool_call", "too_many_tool_calls", "missing_thought_signature":
		return plain.Garbled("the model wrote an answer that cannot be read, several times: " + f.Message)
	}
	return f.of(a.Service)
}

func (f failure) of(s *plain.Service) error {
	body, _ := json.Marshal(map[string]failure{"error": f})
	return s.Failure(number(f.Code), http.Header{}, body)
}

// number is the HTTP status that belongs to the code of an error. One that is not in the
// documentation is the name of its status.
func number(code string) int {
	switch code {
	case "invalid_request", "failed_precondition", "parameter_unknown":
		return 400
	case "authentication":
		return 401
	case "permission_denied":
		return 403
	case "model_not_found":
		return 404
	case "already_exists", "aborted":
		return 409
	case "out_of_range":
		return 416
	case "rate_limit_exceeded", "quota_exceeded":
		return 429
	case "cancelled":
		return 499
	}
	for n := 400; n < 500; n++ {
		if code != "" && strings.ReplaceAll(strings.ToLower(http.StatusText(n)), " ", "_") == code {
			return n
		}
	}
	return 500
}

// end says whether the answer is whole, and reads its calls.
func (a *answer) end() error {
	switch a.status {
	case "completed", "requires_action":
	case "incomplete", "requires_continuation":
		return &provider.Error{Kind: provider.Cut, Text: "The answer was cut, because it reached the most that the model writes at once. A message such as \"go on\" continues."}
	default:
		return a.Broken()
	}
	something := false
	for _, s := range a.steps {
		something = something || len(s.parts) > 0
		if s.kind != "function_call" {
			continue
		}
		something = true
		input := strings.TrimSpace(s.arguments.String())
		if input == "" { // it was there from the start, or it has none
			input = string(s.raw["arguments"])
		}
		if input == "" || input == "null" {
			input = "{}"
		}
		if s.name == "" || s.id == "" || input[0] != '{' || !json.Valid([]byte(input)) {
			return plain.Garbled(fmt.Sprintf("the model wrote a call of the tool %q that cannot be read, several times", s.name))
		}
		s.input = json.RawMessage(input)
	}
	if !something {
		return plain.Garbled("the model wrote nothing")
	}
	return nil
}
