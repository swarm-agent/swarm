package google

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/wire"
)

type chat struct {
	*plain.Service
	set   provider.Setup
	said  []any             // the whole conversation, as steps of Google
	last  provider.Role     // who said the end of it
	ids   map[string]string // of calls: ours, which are unique, to those of Google
	holds int64
}

// state is what Swarm keeps of an answer: its steps as they came. The thoughts in them are
// signed and have to come back unchanged, also to another model of Google.
type state struct {
	Steps []json.RawMessage `json:"steps"`
}

func open(s *plain.Service, set provider.Setup) *chat {
	c := &chat{Service: s, set: set, ids: map[string]string{}, holds: prices.List()[seller].Models[set.Model].Context}
	c.hear(set.History)
	return c
}

func (c *chat) Close() {}

type object = map[string]any

func text(s string) []object { return []object{{"type": "text", "text": s}} }

// shown is a text with the pictures and files that belong to it.
func shown(s string, pictures []provider.Picture) []object {
	parts := text(s)
	for _, p := range pictures {
		if p.PDF {
			parts = append(parts, object{"type": "document", "mime_type": "application/pdf", "data": p.Base64()})
			continue
		}
		if p.Media != "" {
			kind, _, _ := strings.Cut(p.Media, "/")
			part := object{"type": kind, "mime_type": plain.Media[seller][p.Media], "data": p.Base64()}
			if kind == wire.KindVideo {
				// Else some models look at parts of a longer one by themselves, and count that in another place.
				part["processing"] = "static"
			}
			parts = append(parts, part)
			continue
		}
		parts = append(parts, object{"type": "image", "mime_type": "image/png", "data": p.Base64()})
	}
	return parts
}

func (c *chat) hear(news []provider.Message) {
	for _, m := range news {
		switch m.Role {
		case provider.User:
			c.said = append(c.said, object{"type": "user_input", "content": shown(m.Text, m.Pictures)})
		case provider.Assistant:
			if !c.again(m) { // another provider made it, so there is no thinking
				if m.Text != "" {
					c.said = append(c.said, object{"type": "model_output", "content": text(m.Text)})
				}
				for _, k := range m.Calls {
					c.ids[k.ID] = k.ID
					c.said = append(c.said, object{"type": "function_call", "id": k.ID, "name": k.Name, "arguments": k.Input})
				}
			}
		case provider.Tools:
			for _, r := range m.Results {
				step := object{"type": "function_result", "call_id": c.ids[r.ID], "name": r.Name, "result": shown(r.Text, r.Pictures)}
				if r.Failed {
					step["is_error"] = true
				}
				c.said = append(c.said, step)
			}
		}
		c.last = m.Role
	}
}

// again adds an answer of Google as it was, if its state is there.
func (c *chat) again(m provider.Message) bool {
	var st state
	if json.Unmarshal(m.State, &st) != nil || len(st.Steps) == 0 {
		return false
	}
	var ids []string
	for _, raw := range st.Steps {
		var step struct{ Type, ID string }
		if json.Unmarshal(raw, &step) != nil {
			return false
		}
		if step.Type == "function_call" {
			ids = append(ids, step.ID)
		}
	}
	if len(ids) != len(m.Calls) {
		return false
	}
	for i, k := range m.Calls {
		c.ids[k.ID] = ids[i]
	}
	for _, raw := range st.Steps {
		c.said = append(c.said, raw)
	}
	return true
}

func (c *chat) Step(ctx context.Context, news []provider.Message, out provider.Out) (r provider.Reply, err error) {
	c.hear(news)
	r.Seller, r.Paid = seller, wire.Money
	said := c.said
	if c.last != provider.User && c.last != provider.Tools {
		said = append(slices.Clone(said), object{"type": "user_input", "content": text("Carry on from there.")})
	}
	how := object{"thinking_summaries": "auto"}
	if c.set.Effort != "" {
		how["thinking_level"] = c.set.Effort
	}
	// Without store Google would keep each conversation for weeks.
	body := object{"model": c.set.Model, "input": said, "stream": true, "store": false, "generation_config": how}
	if c.set.System != "" {
		body["system_instruction"] = c.set.System
	}
	if len(c.set.Tools) > 0 {
		var tools []object
		for _, t := range c.set.Tools {
			tools = append(tools, object{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Schema})
		}
		body["tools"] = tools
	}
	var a *answer
	err = plain.Step(ctx, out, func(out provider.Out) error {
		a = &answer{chat: c, out: out}
		err := c.Stream(ctx, "/interactions", nil, body, a.event)
		if err == nil || a.status != "" { // all that counts was there
			err = a.end()
		}
		if u := a.used.count(); u != (provider.Usage{}) { // also a bad answer was paid for
			r.Requests = append(r.Requests, provider.Request{Model: c.served(a.model), Usage: u})
			r.Usage.Input += u.Input
			r.Usage.CacheRead += u.CacheRead
			r.Usage.Output += u.Output
			r.Usage.Audio += u.Audio
			r.Usage.AudioRead += u.AudioRead
			r.Usage.Video += u.Video
			r.Used = u.Input + u.Output
		}
		if e, ok := err.(*provider.Error); ok && e.Kind == provider.Cut && c.holds > 0 && r.Used >= c.holds*98/100 {
			return &provider.Error{Kind: provider.Full, Text: "The conversation no longer fits into the model: there was no room for the answer"}
		}
		return err
	})
	r.Model = c.served(a.model)
	if e, ok := err.(*provider.Error); ok && e.Kind == provider.Cut && a.kept() {
		r.State, _ = a.state()
	}
	if err != nil {
		return r, err
	}
	m := provider.Message{Role: provider.Assistant, Text: a.text.String()}
	if m.State, err = a.state(); err != nil {
		return r, err
	}
	for _, s := range a.steps {
		if s.kind != "function_call" {
			continue
		}
		id := s.id
		for c.ids[id] != "" { // Google only has to tell them apart in one answer
			id = "call_" + strings.ToLower(rand.Text()[:20])
		}
		c.ids[id] = s.id
		m.Calls = append(m.Calls, provider.Call{ID: id, Name: s.name, Input: s.input})
	}
	r.Calls, r.State = m.Calls, m.State
	c.hear([]provider.Message{m})
	return r, nil
}

// served is the model to count for: Google can answer with a newer one in place of an old one.
func (c *chat) served(name string) string {
	if _, known := prices.Cost(seller, name, time.Now(), provider.Usage{}); !known {
		return c.set.Model
	}
	return name
}
