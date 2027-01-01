// Package completions speaks the protocol "chat completions", which many services take. It
// follows https://openrouter.ai/docs/api-reference/overview and
// https://docs.fireworks.ai/api-reference/post-chatcompletions.
package completions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/wire"
)

// Dialect is what a service does in its own way.
type Dialect struct {
	Seller string // in the price list
	// Ask adds to a request what only this service knows. talk is the same for all requests
	// of one conversation, so that they can go where its beginning is still in the cache.
	Ask func(r map[string]any, head http.Header, effort, talk string)
	// Thinking is the field with the thinking that has to come back unchanged in the next
	// request: "reasoning_details", which are pieces, or "reasoning_content", which is a text.
	Thinking string
	// PDF is what OpenRouter makes of a PDF: "native", or a name for turning it into text, which costs money. See pdf.go.
	PDF string
}

type chat struct {
	*plain.Service
	Dialect
	set   provider.Setup
	said  []map[string]any // the whole conversation as the service reads it
	ids   map[string]bool  // of calls
	talk  string
	holds int64
	pdfs  []pdf
}

// state is what Swarm keeps of a step for the next ones.
type state struct {
	Model    string          `json:"model"` // whose thinking it is; another one may not take it
	Thinking json.RawMessage `json:"thinking"`
}

func Open(s *plain.Service, d Dialect, set provider.Setup) provider.Chat {
	c := &chat{Service: s, Dialect: d, set: set, ids: map[string]bool{}, holds: prices.List()[d.Seller].Models[set.Model].Context}
	if set.System != "" {
		c.said = append(c.said, map[string]any{"role": "system", "content": set.System})
	}
	c.hear(set.History)
	return c
}

func (c *chat) Close() {}

func (c *chat) hear(news []provider.Message) {
	for _, m := range news {
		switch m.Role {
		case provider.User:
			if c.talk == "" {
				sum := sha256.Sum256([]byte(c.set.Model + "\x00" + c.set.System + "\x00" + m.Text))
				c.talk = hex.EncodeToString(sum[:16])
			}
			var content any = m.Text
			if len(m.Pictures) > 0 {
				content = shown(m.Text, m.Pictures, plain.Media[c.Seller])
				c.keep(m.Pictures)
			}
			c.said = append(c.said, map[string]any{"role": "user", "content": content})
		case provider.Assistant:
			if m.Text == "" && len(m.Calls) == 0 {
				continue
			}
			say := map[string]any{"role": "assistant", "content": m.Text}
			var calls []map[string]any
			for _, k := range m.Calls {
				c.ids[k.ID] = true
				calls = append(calls, map[string]any{"id": k.ID, "type": "function", "function": map[string]any{"name": k.Name, "arguments": string(k.Input)}})
			}
			if calls != nil {
				say["tool_calls"] = calls
			}
			var st state
			if json.Unmarshal(m.State, &st) == nil && st.Model == c.set.Model && len(st.Thinking) > 0 {
				say[c.Thinking] = st.Thinking
			}
			c.said = append(c.said, say)
		case provider.Tools:
			for _, r := range m.Results {
				text := r.Text
				if r.Failed {
					text = "This failed: " + text
				}
				var content any = text
				if len(r.Pictures) > 0 {
					content = shown(text, r.Pictures, nil)
				}
				c.said = append(c.said, map[string]any{"role": "tool", "tool_call_id": r.ID, "content": content})
			}
		}
	}
}

// shown is a text with the pictures and files that belong to it. media has the names of a service for sound and video.
func shown(text string, pictures []provider.Picture, media provider.Media) []map[string]any {
	parts := []map[string]any{{"type": "text", "text": text}}
	for _, p := range pictures {
		if p.PDF {
			parts = append(parts, map[string]any{"type": "file", "file": map[string]any{"filename": p.Name, "file_data": p.URL()}})
			continue
		}
		if strings.HasPrefix(p.Media, "audio/") {
			parts = append(parts, map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": p.Base64(), "format": media[p.Media]}})
			continue
		}
		if p.Media != "" {
			parts = append(parts, map[string]any{"type": "video_url", "video_url": map[string]any{"url": "data:" + media[p.Media] + ";base64," + p.Base64()}})
			continue
		}
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": p.URL()}})
	}
	return parts
}

func (c *chat) Step(ctx context.Context, news []provider.Message, out provider.Out) (r provider.Reply, err error) {
	c.hear(news)
	r.Seller, r.Paid = c.Seller, wire.Money
	body := map[string]any{"model": c.set.Model, "stream": true}
	if len(c.pdfs) > 0 {
		body["plugins"] = []any{map[string]any{"id": "file-parser", "pdf": map[string]any{"engine": c.PDF}}}
	}
	if len(c.set.Tools) > 0 {
		var tools []map[string]any
		for _, t := range c.set.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
		}
		body["tools"] = tools
	}
	head := http.Header{}
	c.Ask(body, head, c.set.Effort, c.talk)
	var a *answer
	err = plain.Step(ctx, out, func(out provider.Out) error {
		a = &answer{chat: c, out: out}
		said := c.withRead() // each time, because a try that failed can have read a PDF
		if n := len(said); n == 0 || said[n-1]["role"] == "assistant" || said[n-1]["role"] == "system" {
			said = append(said, map[string]any{"role": "user", "content": "Carry on from there."})
		}
		body["messages"] = said
		pays := c.unread() >= 0
		err := c.Stream(ctx, "/chat/completions", head, body, a.event)
		if err == nil || a.finish != "" { // all that counts was there
			err = a.end()
		}
		c.took(a.notes, err)
		if u := a.usage(); u != (provider.Usage{}) { // also a bad answer was paid for
			q := provider.Request{Model: c.served(a.model), Usage: u}
			if pays || u.Audio+u.Video > 0 { // it does not say how much of the sound came from the cache, which has another price
				q.Charged = a.charged()
			}
			r.Requests = append(r.Requests, q)
			r.Usage.Input += u.Input
			r.Usage.CacheRead += u.CacheRead
			r.Usage.CacheWrite += u.CacheWrite
			r.Usage.Output += u.Output
			r.Usage.Audio += u.Audio
			r.Usage.Video += u.Video
			r.Used = u.Input + u.Output
		}
		if e, ok := err.(*provider.Error); ok && e.Kind == provider.Cut && c.holds > 0 && r.Used >= c.holds*98/100 {
			return &provider.Error{Kind: provider.Full, Text: "The conversation no longer fits into the model: there was no room for the answer"}
		}
		return err
	})
	r.Model = c.served(a.model)
	if err != nil {
		return r, err
	}
	m := provider.Message{Role: provider.Assistant, Text: a.text.String(), Calls: a.calls}
	if t := a.thinking(); t != nil {
		m.State, _ = json.Marshal(state{c.set.Model, t})
	}
	r.Calls, r.State = m.Calls, m.State
	c.hear([]provider.Message{m})
	return r, nil
}

// served is the model to count for. A name that is asked for can have more in it than the
// one in the answer, such as ":tee", which has another price.
func (c *chat) served(name string) string {
	plainly, _, more := strings.Cut(c.set.Model, ":")
	if _, known := prices.Cost(c.Seller, name, time.Now(), provider.Usage{}); !known || more && prices.Undated(name) == plainly {
		return c.set.Model
	}
	return name
}

// answer is one stream.
type answer struct {
	*chat
	out     provider.Out
	model   string
	text    strings.Builder
	refusal strings.Builder
	think   strings.Builder
	details []map[string]any
	parts   []*call
	calls   []provider.Call
	finish  string
	notes   []json.RawMessage // what was read from PDFs
	used    struct {
		Prompt     int64 `json:"prompt_tokens"`
		Completion int64 `json:"completion_tokens"`
		Cost       float64
		Own        bool `json:"is_byok"`
		Costs      struct {
			Upstream float64 `json:"upstream_inference_cost"`
		} `json:"cost_details"`
		Details struct {
			Cached  int64 `json:"cached_tokens"`
			Written int64 `json:"cache_write_tokens"`
			Audio   int64 `json:"audio_tokens"`
			Video   int64 `json:"video_tokens"`
		} `json:"prompt_tokens_details"`
	}
}

type call struct {
	index    int
	id, name string
	input    strings.Builder
}

func (a *answer) event(_ string, data []byte) error {
	if string(data) == "[DONE]" {
		return io.EOF
	}
	var e struct {
		Model   string
		Error   json.RawMessage
		Usage   json.RawMessage
		Choices []struct {
			Finish string `json:"finish_reason"`
			Error  json.RawMessage
			Delta  struct {
				Content, Refusal string
				Reasoning        string
				ReasoningContent string           `json:"reasoning_content"`
				Details          []map[string]any `json:"reasoning_details"`
				Annotations      []json.RawMessage
				Calls            []struct {
					Index    int
					ID       string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return a.Broken()
	}
	if e.Model != "" {
		a.model = e.Model
	}
	if len(e.Usage) > 0 && string(e.Usage) != "null" {
		json.Unmarshal(e.Usage, &a.used)
	}
	failed := e.Error
	for _, k := range e.Choices {
		if len(k.Error) > 0 && string(k.Error) != "null" {
			failed = k.Error
		}
		d := k.Delta
		a.notes = append(a.notes, d.Annotations...)
		if t := d.Reasoning + d.ReasoningContent; t != "" { // a service has only one of them
			a.think.WriteString(t)
			a.out.Think(t)
		}
		if a.Thinking == "reasoning_details" {
			a.add(d.Details)
		}
		if d.Content != "" {
			a.text.WriteString(d.Content)
			a.out.Text(d.Content)
		}
		a.refusal.WriteString(d.Refusal)
		for _, p := range d.Calls {
			i := slices.IndexFunc(a.parts, func(k *call) bool { return k.index == p.Index })
			if i < 0 {
				i, a.parts = len(a.parts), append(a.parts, &call{index: p.Index})
			}
			if p.ID != "" {
				a.parts[i].id = p.ID
			}
			if p.Function.Name != "" {
				a.parts[i].name = p.Function.Name
			}
			a.parts[i].input.WriteString(p.Function.Arguments)
		}
		if k.Finish != "" {
			a.finish = k.Finish
		}
	}
	if len(failed) > 0 && string(failed) != "null" {
		a.finish = ""
		var in struct{ Code any }
		json.Unmarshal(failed, &in)
		status := 500
		if n, ok := in.Code.(float64); ok {
			status = int(n)
		}
		whole, _ := json.Marshal(map[string]json.RawMessage{"error": failed})
		err := a.Failure(status, http.Header{}, whole)
		err.Said = whole
		return err
	}
	return nil
}

// add joins pieces of thinking that belong together, as they come: the service wants the
// whole back as it was.
func (a *answer) add(pieces []map[string]any) {
	for _, p := range pieces {
		if n := len(a.details) - 1; n >= 0 && a.details[n]["index"] == p["index"] && a.details[n]["type"] == p["type"] {
			for k, v := range p {
				old, _ := a.details[n][k].(string)
				if more, ok := v.(string); ok && (k == "text" || k == "summary" || k == "data") {
					a.details[n][k] = old + more
				} else if v != nil {
					a.details[n][k] = v
				}
			}
			continue
		}
		a.details = append(a.details, p)
	}
}

func (a *answer) thinking() json.RawMessage {
	var t json.RawMessage
	switch {
	case len(a.details) > 0:
		t, _ = json.Marshal(a.details)
	case a.think.Len() > 0 && a.Thinking != "reasoning_details":
		t, _ = json.Marshal(a.think.String())
	}
	return t
}

func (a *answer) usage() provider.Usage {
	u := provider.Usage{Input: a.used.Prompt, CacheRead: a.used.Details.Cached, CacheWrite: a.used.Details.Written, Output: a.used.Completion}
	u.CacheRead = min(u.CacheRead, u.Input)
	u.CacheWrite = min(u.CacheWrite, u.Input-u.CacheRead)
	u.Audio = min(a.used.Details.Audio, u.Input)
	u.Video = min(a.used.Details.Video, u.Input-u.Audio)
	return u
}

// end says whether the answer is whole, and makes its calls.
func (a *answer) end() error {
	switch {
	case a.finish == "" || a.finish == "error":
		return a.Broken()
	case a.finish == "content_filter" || a.refusal.Len() > 0:
		e := &provider.Error{Kind: provider.Refused, Text: "The model does not want to answer this"}
		if a.refusal.Len() > 0 {
			e.Text += ": " + a.refusal.String()
		}
		return e
	case a.finish == "length":
		return &provider.Error{Kind: provider.Cut, Text: "The answer was cut, because it reached the most that the model writes at once. A message such as \"go on\" continues."}
	case len(a.parts) == 0 && a.text.Len() == 0 && a.think.Len() == 0:
		return plain.Garbled("the model wrote nothing")
	}
	for _, p := range a.parts {
		input := strings.TrimSpace(p.input.String())
		if input == "" {
			input = "{}"
		}
		if p.name == "" || input[0] != '{' || !json.Valid([]byte(input)) {
			return plain.Garbled(fmt.Sprintf("the model wrote a call of the tool %q that cannot be read, several times", p.name))
		}
		if p.id == "" || a.ids[p.id] { // some models count from the start again
			p.id = "call_" + strings.ToLower(rand.Text()[:20])
		}
		a.ids[p.id] = true
		a.calls = append(a.calls, provider.Call{ID: p.id, Name: p.name, Input: json.RawMessage(input)})
	}
	return nil
}
