// Package responses speaks the Responses API of OpenAI, with a key and with a ChatGPT plan. It
// follows https://developers.openai.com/api/reference/resources/responses/methods/create and, for
// the plan, https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations.
package responses

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// Dialect is what differs between the two ways to pay.
type Dialect struct {
	Seller  string // in the price list
	Paid    string // wire.Plan or wire.Money
	Grouped bool   // the tools have to be in a namespace
	Reasons bool   // the model can think, so it takes an effort
	Talk    bool   // the cache works better if a request says which conversation it is
}

const group = "swarm" // the namespace

type item = map[string]any

type chat struct {
	*plain.Service
	Dialect
	set   provider.Setup
	said  []item          // the whole conversation as the service reads it
	ids   map[string]bool // of calls
	talk  string
	holds int64
	quiet bool // the account gets no summaries of the thinking
}

// state is what Swarm keeps of a step: all that the model gave, with its encrypted thinking. The
// service wants it back unchanged and in the same order.
type state struct {
	Model string `json:"model"` // another one may not be able to read it
	Items []item `json:"items"`
}

func Open(s *plain.Service, d Dialect, set provider.Setup) provider.Chat {
	c := &chat{Service: s, Dialect: d, set: set, ids: map[string]bool{}, holds: prices.List()[d.Seller].Models[set.Model].Context}
	if set.System != "" { // the newest models do not keep "instructions" in the cache, and a plan refuses "system"
		c.said = append(c.said, item{"role": "developer", "content": set.System})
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
				content = shown(m.Text, m.Pictures)
			}
			c.said = append(c.said, item{"role": "user", "content": content})
		case provider.Assistant:
			for _, k := range m.Calls {
				c.ids[k.ID] = true
			}
			var st state
			if json.Unmarshal(m.State, &st) == nil && st.Model == c.set.Model && len(st.Items) > 0 {
				c.said = append(c.said, st.Items...)
				continue
			}
			if m.Text != "" {
				c.said = append(c.said, item{"role": "assistant", "content": m.Text})
			}
			for _, k := range m.Calls {
				call := item{"type": "function_call", "call_id": k.ID, "name": k.Name, "arguments": string(k.Input)}
				if c.Grouped && len(c.set.Tools) > 0 {
					call["namespace"] = group
				}
				c.said = append(c.said, call)
			}
		case provider.Tools:
			for _, r := range m.Results {
				text := r.Text
				if r.Failed {
					text = "This failed: " + text
				}
				var output any = text
				if len(r.Pictures) > 0 {
					output = shown(text, r.Pictures)
				}
				c.said = append(c.said, item{"type": "function_call_output", "call_id": r.ID, "output": output})
			}
		}
	}
}

// shown is a text with the pictures and files that belong to it.
func shown(text string, pictures []provider.Picture) []item {
	parts := []item{{"type": "input_text", "text": text}}
	for _, p := range pictures {
		if p.PDF {
			parts = append(parts, item{"type": "input_file", "filename": p.Name, "file_data": p.URL()})
			continue
		}
		if p.Media != "" { // only sound: a video would need a tool
			parts = append(parts, item{"type": "input_audio", "audio_url": p.URL()})
			continue
		}
		parts = append(parts, item{"type": "input_image", "image_url": p.URL(), "detail": "auto"})
	}
	return parts
}

func (c *chat) tools() []item {
	var tools []item
	for _, t := range c.set.Tools {
		// Strict would change the schema: every field would have to be there.
		tools = append(tools, item{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Schema, "strict": false})
	}
	if c.Grouped && tools != nil {
		return []item{{"type": "namespace", "name": group, "description": "The tools to work with.", "tools": tools}}
	}
	return tools
}

func (c *chat) body() item {
	said := c.said
	if n := len(said); n == 0 || said[n-1]["role"] == "developer" || said[n-1]["type"] != "function_call_output" && said[n-1]["role"] != "user" {
		said = append(slices.Clone(said), item{"role": "user", "content": "Carry on from there."})
	}
	body := item{"model": c.set.Model, "input": said, "store": false, "stream": true}
	if tools := c.tools(); tools != nil {
		body["tools"] = tools
	}
	if c.Talk {
		body["prompt_cache_key"] = c.talk
	}
	if c.Reasons {
		think := item{}
		if !c.quiet && c.set.Effort != "none" {
			think["summary"] = "auto"
		}
		if c.set.Effort != "" {
			think["effort"] = c.set.Effort
		}
		body["reasoning"] = think
	}
	return body
}

func (c *chat) Step(ctx context.Context, news []provider.Message, out provider.Out) (r provider.Reply, err error) {
	c.hear(news)
	r.Seller, r.Paid = c.Seller, c.Paid
	var a *answer
	err = plain.Step(ctx, out, func(out provider.Out) error {
		var err error
		for {
			a = &answer{chat: c, out: out}
			err = c.Stream(ctx, "/responses", nil, c.body(), a.event)
			if err == nil {
				err = a.end()
			}
			if !c.without(err) {
				break
			}
		}
		if u := a.usage(); u != (provider.Usage{}) { // also a bad answer was paid for
			r.Requests = append(r.Requests, provider.Request{Model: cmp.Or(a.model, c.set.Model), Usage: u})
			r.Usage.Input += u.Input
			r.Usage.CacheRead += u.CacheRead
			r.Usage.CacheWrite += u.CacheWrite
			r.Usage.CacheWriteLong += u.CacheWriteLong
			r.Usage.Output += u.Output
			r.Used = u.Input + u.Output
		}
		if e, ok := err.(*provider.Error); ok && e.Kind == provider.Cut && c.holds > 0 && r.Used >= c.holds*98/100 {
			return &provider.Error{Kind: provider.Full, Text: "The conversation no longer fits into the model: there was no room for the answer"}
		}
		return err
	})
	r.Model = cmp.Or(a.model, c.set.Model)
	if err != nil {
		return r, err
	}
	r.Calls = a.calls
	r.State, _ = json.Marshal(state{c.set.Model, a.items})
	c.hear([]provider.Message{{Role: provider.Assistant, Text: a.text.String(), Calls: a.calls, State: r.State}})
	return r, nil
}

// without leaves out what the account cannot have, and says whether that changed something.
func (c *chat) without(err error) bool {
	e, ok := err.(*provider.Error)
	if !ok || e.Kind != provider.Bad {
		return false
	}
	thinks := func(i item) bool { return i["type"] == "reasoning" }
	switch text := strings.ToLower(e.Text); {
	case c.Reasons && !c.quiet && strings.Contains(text, "reasoning") && strings.Contains(text, "summar"):
		c.quiet = true // summaries need a verified organization
	case strings.Contains(text, "encrypted") && slices.ContainsFunc(c.said, thinks):
		c.said = slices.DeleteFunc(c.said, thinks) // it is of another account
	default:
		return false
	}
	return true
}

// answer is one stream.
type answer struct {
	*chat
	out     provider.Out
	model   string
	text    strings.Builder
	refusal strings.Builder
	items   []item
	calls   []provider.Call
	finish  string // completed, or why not
	used    struct {
		Input   int64 `json:"input_tokens"`
		Output  int64 `json:"output_tokens"`
		Details struct {
			Cached  int64 `json:"cached_tokens"`
			Written int64 `json:"cache_write_tokens"`
			Kept    struct {
				Long int64 `json:"ttl_12h_tokens"`
			} `json:"cache_write_tokens_details"`
		} `json:"input_tokens_details"`
	}
}

func (a *answer) event(_ string, data []byte) error {
	var e struct {
		Type     string
		Delta    json.RawMessage
		Item     item
		Part     int `json:"summary_index"`
		Code     any
		Message  string
		Error    json.RawMessage
		Response struct {
			Model      string
			Error      json.RawMessage
			Usage      json.RawMessage
			Incomplete struct{ Reason string } `json:"incomplete_details"`
		}
	}
	if json.Unmarshal(data, &e) != nil {
		return a.Broken()
	}
	delta := func() (t string) { json.Unmarshal(e.Delta, &t); return }
	if e.Response.Model != "" {
		a.model = e.Response.Model
	}
	if len(e.Response.Usage) > 0 && string(e.Response.Usage) != "null" {
		json.Unmarshal(e.Response.Usage, &a.used)
	}
	switch e.Type {
	case "response.output_item.added":
		if e.Item["type"] == "message" && a.text.Len() > 0 { // it can say something before its answer
			a.write("\n\n")
		}
	case "response.output_text.delta":
		a.write(delta())
	case "response.refusal.delta":
		a.refusal.WriteString(delta())
	case "response.reasoning_summary_part.added":
		if e.Part > 0 {
			a.out.Think("\n\n")
		}
	case "response.reasoning_summary_text.delta":
		a.out.Think(delta())
	case "response.output_item.done":
		a.items = append(a.items, e.Item)
	case "response.completed":
		a.finish = "completed"
		return io.EOF
	case "response.incomplete":
		a.finish = cmp.Or(e.Response.Incomplete.Reason, "unknown")
		return io.EOF
	case "response.failed":
		return a.failed(e.Response.Error)
	case "error":
		if len(e.Error) == 0 || string(e.Error) == "null" {
			e.Error, _ = json.Marshal(item{"code": e.Code, "message": e.Message})
		}
		return a.failed(e.Error)
	}
	return nil
}

func (a *answer) write(t string) {
	if t != "" {
		a.text.WriteString(t)
		a.out.Text(t)
	}
}

// failed sorts an error in the stream, where it has no status: the code says which it would be.
func (a *answer) failed(why json.RawMessage) error {
	var in struct{ Code string }
	json.Unmarshal(why, &in)
	is := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(in.Code, w) })
	}
	status := 400
	switch {
	case is("rate_limit", "slow_down", "usage_limit"):
		status = 429
	case is("not_eligible", "not_authorized", "authorization_context", "route_not_supported"):
		status = 403
	case is("invalid_user"):
		status = 401
	case in.Code == "" || is("server", "unavailable", "overloaded", "timeout"):
		status = 503
	}
	whole, _ := json.Marshal(map[string]json.RawMessage{"error": why})
	return a.Failure(status, nil, whole)
}

func (a *answer) usage() provider.Usage {
	u := provider.Usage{Input: a.used.Input, CacheRead: a.used.Details.Cached, CacheWrite: a.used.Details.Written, Output: a.used.Output}
	u.CacheRead = min(u.CacheRead, u.Input)
	u.CacheWrite = min(u.CacheWrite, u.Input-u.CacheRead)
	u.CacheWriteLong = min(a.used.Details.Kept.Long, u.CacheWrite)
	return u
}

// end says whether the answer is whole, and makes its calls.
func (a *answer) end() error {
	switch {
	case a.finish == "":
		return a.Broken()
	case a.finish == "content_filter" || a.refusal.Len() > 0:
		e := &provider.Error{Kind: provider.Refused, Text: "The model does not want to answer this"}
		if a.refusal.Len() > 0 {
			e.Text += ": " + a.refusal.String()
		}
		return e
	case a.finish != "completed":
		return &provider.Error{Kind: provider.Cut, Text: "The answer was cut, because it reached the most that the model writes at once. A message such as \"go on\" continues."}
	}
	for _, i := range a.items {
		if i["type"] != "function_call" {
			continue
		}
		id, _ := i["call_id"].(string)
		name, _ := i["name"].(string)
		input, _ := i["arguments"].(string)
		if input = strings.TrimSpace(input); input == "" {
			input = "{}"
		}
		if name == "" || input[0] != '{' || !json.Valid([]byte(input)) {
			return plain.Garbled(fmt.Sprintf("the model wrote a call of the tool %q that cannot be read, several times", name))
		}
		if id == "" || a.ids[id] {
			id = "call_" + strings.ToLower(rand.Text()[:20])
			i["call_id"] = id
		}
		a.ids[id] = true
		a.calls = append(a.calls, provider.Call{ID: id, Name: name, Input: json.RawMessage(input)})
	}
	if len(a.calls) == 0 && a.text.Len() == 0 {
		return plain.Garbled("the model wrote nothing")
	}
	return nil
}
