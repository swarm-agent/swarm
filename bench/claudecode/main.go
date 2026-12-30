// Command claudecode checks what happens to an agent when things go wrong
// between Claude Code and Anthropic:
//
//	go run ./bench/claudecode
//
// The installed Claude Code runs unchanged, but talks to a server in this
// program that breaks on purpose. No AI answers here, and nothing is spent.
// companion.go has what the companion still knows after its conversation got too long.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/claudecode"
)

type object = map[string]any

// server plays Anthropic. A case is named in the system prompt.
type server struct {
	mu   sync.Mutex
	seen map[string][]string // bodies by case
}

func (s *server) bodies(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[name]
}

type stream struct {
	w http.ResponseWriter
	n int
}

func (s *stream) event(kind string, v object) {
	v["type"] = kind
	b, _ := json.Marshal(v)
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", kind, b)
	s.w.(http.Flusher).Flush()
}

func (s *stream) block(start, delta object) {
	s.event("content_block_start", object{"index": s.n, "content_block": start})
	s.event("content_block_delta", object{"index": s.n, "delta": delta})
	s.event("content_block_stop", object{"index": s.n})
	s.n++
}

func (s *stream) text(t string) {
	s.block(object{"type": "text", "text": ""}, object{"type": "text_delta", "text": t})
}

func (s *stream) call(name string) {
	s.block(object{"type": "tool_use", "id": fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), s.n), "name": name, "input": object{}},
		object{"type": "input_json_delta", "partial_json": `{"item":"lamp"}`})
}

func (s *stream) end(why string) {
	s.event("message_delta", object{"delta": object{"stop_reason": why}, "usage": object{"output_tokens": 10}})
	s.event("message_stop", object{})
}

const stock = "mcp__swarm__stock"

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	body := string(b)
	_, rest, ok := strings.Cut(body, "case:")
	if r.URL.Path != "/v1/messages" || !ok {
		w.WriteHeader(404)
		return
	}
	name, _, _ := strings.Cut(rest, ";")
	s.mu.Lock()
	s.seen[name] = append(s.seen[name], body)
	s.mu.Unlock()
	if name == "refused" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"made up"}}`)
		return
	}
	if name == "toomuch" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: 250000 tokens > 200000 maximum"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	out := &stream{w: w}
	out.event("message_start", object{"message": object{"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-haiku-5-5", "content": []any{},
		"usage": object{"input_tokens": 1000, "cache_read_input_tokens": 200, "cache_creation_input_tokens": 30, "output_tokens": 1}}})
	answered := strings.Contains(body, `"tool_result"`)
	switch {
	case strings.Contains(body, "PERSON SAYS"):
		out.text("heard the person")
	case answered:
		out.text("read the answer")
	case name == "broken" && len(s.bodies(name)) == 1:
		out.call(stock)
		panic(http.ErrAbortHandler)
	case name == "ends" && len(s.bodies(name)) == 1:
		out.call(stock)
		return
	case name == "full":
		out.call(stock)
		out.end("max_tokens")
		return
	case name == "unknown":
		out.call("mcp__swarm__nosuch")
		out.end("tool_use")
		return
	case name == "stopped":
		out.text("some words")
		<-r.Context().Done()
		return
	case name == "system":
		out.text("ok")
	default:
		out.call(stock)
		out.end("tool_use")
		return
	}
	out.end("end_turn")
}

var (
	claude *claudecode.Provider
	mu     sync.Mutex
	failed bool
)

func say(ok bool, name, format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	mark := "ok   "
	if !ok {
		mark, failed = "WRONG", true
	}
	fmt.Printf("%s %-8s %s\n", mark, name, fmt.Sprintf(format, args...))
}

type text struct {
	strings.Builder
	got func()
}

func (t *text) Text(s string) {
	t.WriteString(s)
	if t.got != nil {
		t.got()
	}
}
func (t *text) Think(string) {}
func (t *text) Restart()     { t.Reset() }

func open(name, system string, history ...provider.Message) provider.Chat {
	return openAs(name, system, "haiku", 0, history...)
}

func openAs(name, system, model string, shorter int, history ...provider.Message) provider.Chat {
	c, err := provider.Set{"claude": claude}.Open(context.Background(), provider.Setup{Model: "claude/" + model, System: "case:" + name + "; " + system, History: history, Shorter: shorter,
		Tools: []provider.Tool{{Name: "stock", Description: "How many there are", Schema: json.RawMessage(`{"type":"object","properties":{"item":{"type":"string"}}}`)}}})
	if err != nil {
		say(false, name, "open: %v", err)
		os.Exit(1)
	}
	return c
}

func person(t string) provider.Message { return provider.Message{Role: provider.User, Text: t} }

func step(name string, c provider.Chat, news ...provider.Message) (provider.Reply, string) {
	ctx, cancel := context.WithTimeoutCause(context.Background(), 20*time.Second, errors.New("it hangs"))
	defer cancel()
	t := &text{}
	r, err := c.Step(ctx, news, t)
	if err != nil {
		say(false, name, "%v", err)
	}
	return r, t.String()
}

func result(r provider.Reply, text string) provider.Message {
	m := provider.Message{Role: provider.Tools}
	for _, k := range r.Calls {
		m.Results = append(m.Results, provider.Result{ID: k.ID, Name: k.Name, Text: text})
	}
	return m
}

// dot is a small picture as services want it.
func dot() string { return provider.Picture{PNG: small()}.Base64() }

func small() []byte {
	var b bytes.Buffer
	p := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	p.Set(3, 4, color.NRGBA{200, 10, 90, 255})
	png.Encode(&b, p)
	return b.Bytes()
}

func shows(r provider.Reply) provider.Message {
	m := result(r, "a dot")
	for i := range m.Results {
		m.Results[i].Pictures = []provider.Picture{{PNG: small()}}
	}
	return m
}

// inResult says whether the dot is in the answer of a tool of a request.
func inResult(body string) bool {
	var in struct {
		Messages []struct{ Content json.RawMessage }
	}
	json.Unmarshal([]byte(body), &in)
	for _, m := range in.Messages {
		var blocks []struct {
			Type    string
			Content json.RawMessage
		}
		json.Unmarshal(m.Content, &blocks)
		for _, b := range blocks {
			var parts []struct {
				Type   string
				Source struct{ Data string }
			}
			json.Unmarshal(b.Content, &parts)
			for _, p := range parts {
				if b.Type == "tool_result" && p.Type == "image" && p.Source.Data == dot() {
					return true
				}
			}
		}
	}
	return false
}

// inFront puts a small script in front of Claude Code, because Swarm passes no address or key on: with it Claude Code
// asks the server s. The home is an empty one, so the person's sign-in is out of reach.
func inFront(real, dir string, s http.Handler) *httptest.Server {
	at := httptest.NewServer(s)
	front := fmt.Sprintf("#!/bin/sh\nexport HOME=%s ANTHROPIC_API_KEY=fake ANTHROPIC_BASE_URL=%s\nunset CLAUDE_CONFIG_DIR\nexec %s \"$@\"\n", dir, at.URL, real)
	kit.Must(0, os.WriteFile(filepath.Join(dir, "claude"), []byte(front), 0o700))
	return at
}

func main() {
	real := kit.Must(exec.LookPath("claude"))
	if slices.Contains(os.Args[1:], "apart") { // only this
		if apart(real); failed {
			os.Exit(1)
		}
		return
	}
	if slices.Contains(os.Args[1:], "pdfs") { // only this
		if pdfs(real); failed {
			os.Exit(1)
		}
		return
	}
	dir, err := os.MkdirTemp("", "swarm-claudecode")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	s := &server{seen: map[string][]string{}}
	defer inFront(real, dir, s).Close()
	before := os.Getenv("PATH")
	os.Setenv("PATH", dir+":"+before)
	claude = claudecode.New(filepath.Join(dir, "work"))

	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { // the connection breaks right after a call
			c := open("broken", "")
			defer c.Close()
			r, _ := step("broken", c, person("go"))
			_, t := step("broken", c, result(r, "7"))
			say(len(r.Calls) == 1 && t == "read the answer", "broken", "%d call, then %q", len(r.Calls), t)
		},
		func() { // the answer just ends after a call
			c := open("ends", "")
			defer c.Close()
			r, _ := step("ends", c, person("go"))
			_, t := step("ends", c, result(r, "7"))
			say(len(r.Calls) == 1 && t == "read the answer", "ends", "%d call, then %q", len(r.Calls), t)
		},
		func() { // the model runs out of room right after a call
			c := open("full", "")
			defer c.Close()
			r, _ := step("full", c, person("go"))
			_, t := step("full", c, result(r, "7"))
			say(len(r.Calls) == 1 && t == "read the answer", "full", "%d call, then %q", len(r.Calls), t)
		},
		func() { // the model calls a tool that does not exist
			c := open("unknown", "")
			defer c.Close()
			r, a := step("unknown", c, person("go"))
			_, b := step("unknown", c, person("PERSON SAYS hi"))
			say(len(r.Calls) == 0 && a == "read the answer" && b == "heard the person", "unknown", "%d calls, %q, then %q", len(r.Calls), a, b)
		},
		func() { // a long result
			c := open("long", "")
			defer c.Close()
			r, _ := step("long", c, person("go"))
			step("long", c, result(r, strings.Repeat("word ", 40_000)+"THE END"))
			b := s.bodies("long")
			say(strings.Contains(b[len(b)-1], "word THE END"), "long", "200 KB of a result reach the model")
		},
		func() { // closing while tools run, and going on later
			c := open("closed", "")
			r, _ := step("closed", c, person("go"))
			c.Close()
			time.Sleep(time.Second)
			say(len(s.bodies("closed")) == 1, "closed", "%d requests", len(s.bodies("closed")))
			c = open("closed", "", person("go"), provider.Message{Role: provider.Assistant, Calls: r.Calls, State: r.State})
			defer c.Close()
			step("closed", c, result(r, "SEVEN"))
			b := s.bodies("closed")
			last := b[len(b)-1]
			say(len(b) == 2 && strings.Contains(last, "SEVEN") && strings.Contains(last, r.Calls[0].ID), "closed", "the result reaches the model later, %d requests", len(b))
		},
		func() { // the system prompt is long, and another one later
			c := open("system", "OLD "+strings.Repeat("rule ", 40_000))
			q := person("hi")
			r, t := step("system", c, q)
			c.Close()
			c = open("system", "NEW "+strings.Repeat("rule ", 40_000)+"THE END", q, provider.Message{Role: provider.Assistant, Text: t, State: r.State})
			defer c.Close()
			step("system", c, person("again"))
			b := s.bodies("system")
			last := b[len(b)-1]
			say(len(b) == 2 && strings.Contains(last, "NEW rule") && strings.Contains(last, "THE END") && !strings.Contains(last, "OLD rule"), "system", "200 KB, and a changed one counts")
		},
		func() { // another model or provider while tools are out, and a history that was made shorter
			const name = "moved"
			q := person("the first question")
			c := open(name, "", q, provider.Message{Role: provider.Assistant, Text: "another provider began"})
			r, _ := step(name, c, person("ask for stock"))
			time.Sleep(time.Second) // it writes its copy a moment later, and is killed at the close
			c.Close()
			call, answer := provider.Message{Role: provider.Assistant, Calls: r.Calls, State: r.State}, result(r, "stock was seven")
			back := func(what, model string, shorter int, want, not string, history ...provider.Message) provider.Message {
				c, hi := openAs(name, "", model, shorter, history...), person("PERSON SAYS hi")
				r, t := step(name, c, hi)
				c.Close()
				b := s.bodies(name)
				last := b[len(b)-1]
				say(t == "heard the person" && len(call.Calls) == 1 && strings.Contains(last, want) && !strings.Contains(last, not) &&
					strings.Contains(last, "stock was seven") && strings.Contains(last, `"model":"claude-`+model), name, "%s: the conversation is whole", what)
				return provider.Message{Role: provider.Assistant, Text: t, State: r.State}
			}
			other := provider.Message{Role: provider.Assistant, Text: "another provider went on"}
			said := back("another model", "sonnet", 0, "another provider began", "<your-tool-call-", q, call, answer)
			back("another provider and back", "haiku", 0, other.Text, "<your-tool-call-", q, call, answer, person("PERSON SAYS hi"), said, other)
			back("made shorter", "haiku", 1, "only notes", "ask for stock", person("only notes"), call, answer)
		},
		func() { // a tool answers with a picture
			c := open("picture", "")
			defer c.Close()
			r, _ := step("picture", c, person("go"))
			step("picture", c, shows(r))
			b := s.bodies("picture")
			say(len(b) == 2 && inResult(b[1]), "picture", "it reaches the model in the answer of the tool, as it was")
		},
		func() { // a picture from before, told to a new program
			q, call := person("go"), provider.Message{Role: provider.Assistant, Calls: []provider.Call{{ID: "one", Name: "stock", Input: []byte(`{}`)}}}
			c := open("retold", "", q, call, shows(provider.Reply{Calls: call.Calls}))
			defer c.Close()
			step("retold", c, person("PERSON SAYS hi"))
			b := s.bodies("retold")
			last := b[len(b)-1]
			before, after, ok := strings.Cut(last, dot())
			say(ok && strings.LastIndex(before, "<tool-result-") > strings.LastIndex(before, "</tool-result-") && strings.Contains(after, "</tool-result-") && strings.Contains(before, `"type":"image"`), "retold", "a picture from before is inside the marks of its tool")
		},
		func() { // the person sends a picture: to a program that runs, that goes on later, and that is told all anew
			sent := func(t string) provider.Message {
				return provider.Message{Role: provider.User, Text: t, Pictures: []provider.Picture{{PNG: small()}}}
			}
			c := open("sent", "")
			first := sent("PERSON SAYS look")
			r, t := step("sent", c, first)
			second := sent("PERSON SAYS and this")
			r2, t2 := step("sent", c, second)
			time.Sleep(time.Second) // it writes its copy a moment later
			c.Close()
			all := []provider.Message{first, {Role: provider.Assistant, Text: t, State: r.State}, second, {Role: provider.Assistant, Text: t2, State: r2.State}}
			c = open("sent", "", all...)
			step("sent", c, sent("PERSON SAYS once more"))
			c.Close()
			b := s.bodies("sent")
			say(len(b) == 3 && strings.Count(b[0], dot()) == 1 && strings.Count(b[1], dot()) == 2 && strings.Count(b[2], dot()) == 3, "sent", "pictures of the person arrive, also later")
			all[1].State, all[3].State = nil, nil
			c = open("sentbefore", "", all...)
			defer c.Close()
			step("sentbefore", c, sent("PERSON SAYS once more"))
			b = s.bodies("sentbefore")
			parts := strings.Split(b[len(b)-1], dot())
			in := func(n int) bool { // the marks of the person are open there
				text := strings.Join(parts[:n], "")
				return strings.LastIndex(text, "<person-") > strings.LastIndex(text, "</person-")
			}
			say(len(parts) == 4 && in(1) && in(2) && !in(3), "sent", "told anew, they stand with the words of the person")
		},
		func() { // what another provider did is too much for it
			c := open("toomuch", "")
			defer c.Close()
			_, err := c.Step(context.Background(), []provider.Message{person("go")}, &text{})
			var e *provider.Error
			say(errors.As(err, &e) && e.Kind == provider.Full, "toomuch", "%v", err)
		},
		func() { // a stop in the middle
			c := open("stopped", "")
			ctx, cancel := context.WithCancel(context.Background())
			r, _ := c.Step(ctx, []provider.Message{person("go")}, &text{got: cancel})
			c.Close()
			say(r.Usage.Input == 1230 && r.Usage.CacheRead == 200 && r.Usage.CacheWrite == 30, "stopped", "its tokens count: %+v", r.Usage)
		},
		func() { // the service says the request is wrong
			c := open("refused", "")
			defer c.Close()
			_, err := c.Step(context.Background(), []provider.Message{person("go")}, &text{})
			var e *provider.Error
			say(errors.As(err, &e) && e.Kind == provider.Bad, "refused", "%v", err)
		},
	} {
		wg.Go(f)
	}
	wg.Wait()
	os.Setenv("PATH", before)
	compacts(real)
	pdfs(real)
	apart(real)
	if failed {
		os.RemoveAll(dir)
		os.Exit(1)
	}
}
