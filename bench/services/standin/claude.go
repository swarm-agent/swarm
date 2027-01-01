package standin

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ClaudeModel is one of Claude Code's own list: what it is chosen by, and what that stands for.
type ClaudeModel struct{ Value, Name, Stands string }

// ClaudeLists are how versions of Claude Code list the same newest model.
var ClaudeLists = map[string][]ClaudeModel{
	"short": {{"default", "Default", "claude-opus-5-6[1m]"}, {"opus", "Opus 5.6", "claude-opus-5-6-20261201[1m]"}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
	"full":  {{"default", "Default", "claude-opus-5-6"}, {"claude-opus-5-6", "Opus 5.6", ""}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
	"older": {{"default", "Default", "claude-opus-5-5"}, {"opus", "Opus 5.5", "claude-opus-5-5"}, {"haiku", "Haiku 5.5", "claude-haiku-5-5"}},
}

// ClaudeHello is the line with which Claude Code answers Swarm's first one.
func ClaudeHello(list []ClaudeModel) string {
	models := []map[string]any{}
	for _, m := range list {
		models = append(models, map[string]any{"value": m.Value, "displayName": m.Name, "resolvedModel": m.Stands, "supportedEffortLevels": []string{"low", "medium", "high"}})
	}
	b, _ := json.Marshal(models)
	return fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"hello","response":{"models":%s}}}`+"\n", b)
}

// Claude plays the program claude, as far as Swarm uses it: signing in on a page, and work in the protocol of Anthropic's Agent
// SDK, where Swarm's tools are a server on the same pipe. It is written after what internal/provider/claudecode says of the real one,
// so it is no proof for that. The home folder, or the one in CLAUDE_CONFIG_DIR, has the sign-in and the conversations. A command that it does not know ends it.
func Claude(args []string, answers func(Request) Turn) {
	home := cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(os.Getenv("HOME"), ".claude"))
	signedIn := filepath.Join(home, ".made-up-sign-in")
	stop := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, "the stand-in for Claude Code:", err)
			os.Exit(1)
		}
	}
	stop(os.MkdirAll(home, 0o700))
	_, err := os.Stat(signedIn)
	switch {
	case slices.Equal(args, []string{"auth", "status"}):
		if err != nil {
			fmt.Println(`{"loggedIn": false}`)
		} else {
			fmt.Println(`{"loggedIn": true, "email": "ada@example.com"}`)
		}
	case len(args) > 1 && args[0] == "-p" && slices.Contains(args, "--output-format=json"): // one question, without Swarm
		fmt.Printf("{\"is_error\": %t, \"result\": \"Yes.\"}\n", err != nil)
	case slices.Equal(args, []string{"auth", "login"}):
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		stop(err)
		done := make(chan bool, 1)
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "This plays the page of Claude. You are signed in.")
			w.(http.Flusher).Flush()
			select {
			case done <- true:
			default:
			}
		}))
		stop(exec.Command("xdg-open", "http://"+ln.Addr().String()+"/made-up-sign-in").Run())
		<-done
		time.Sleep(100 * time.Millisecond) // the browser gets the end of the page
		stop(os.WriteFile(signedIn, nil, 0o600))
	case slices.Contains(args, "--input-format=stream-json"):
		if err != nil {
			stop(errors.New("nobody is signed in"))
		}
		c := &claude{in: bufio.NewReader(os.Stdin), home: home, session: rand.Text(), answers: answers}
		stop(c.run(args))
	default:
		stop(fmt.Errorf("it does not know %q", args))
	}
}

type claude struct {
	in            *bufio.Reader
	home, session string
	model, effort string
	answers       func(Request) Turn
	tools         []string
	said          []claudeSaid
	asked         int
	waiting       []Message // what the person wrote meanwhile
}

type claudeSaid struct {
	ID string
	Message
}

type claudeLine struct {
	Type    string
	ID      string `json:"request_id"`
	Request struct{ Subtype string }
	Message struct {
		Content []struct {
			Type, Text string
			Source     struct {
				Kind string `json:"media_type"`
				Data []byte
			}
		}
	}
	Response struct {
		ID       string `json:"request_id"`
		Response struct {
			MCP struct {
				Result struct {
					Tools   []struct{ Name string }
					Content []struct{ Text string }
				}
			} `json:"mcp_response"`
		}
	}
}

type fields = map[string]any

func (c *claude) say(v fields) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func (c *claude) run(args []string) error {
	at := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--model="); ok {
			c.model = v
		} else if v, ok := strings.CutPrefix(a, "--effort="); ok {
			c.effort = v
		} else if v, ok := strings.CutPrefix(a, "--resume="); ok {
			c.session = v
		} else if v, ok := strings.CutPrefix(a, "--resume-session-at="); ok {
			at = v
		}
	}
	if at != "" {
		b, err := os.ReadFile(c.file())
		if err == nil {
			err = json.Unmarshal(b, &c.said)
		}
		end := slices.IndexFunc(c.said, func(m claudeSaid) bool { return m.ID == at })
		if err != nil || end < 0 {
			return fmt.Errorf("the conversation to go on with is not there: %v", err)
		}
		c.said = c.said[:end+1]
	}
	for {
		for len(c.waiting) > 0 {
			if err := c.turn(); err != nil {
				return ended(err)
			}
		}
		if _, err := c.read(); err != nil {
			return ended(err)
		}
	}
}

func ended(err error) error {
	if err == io.EOF { // Swarm needs it no more
		return nil
	}
	return err
}

func (c *claude) file() string { return filepath.Join(c.home, filepath.Base(c.session)+".json") }

// read takes one line, and does at once what does not need the model.
func (c *claude) read() (l claudeLine, err error) {
	b, err := c.in.ReadBytes('\n')
	if err != nil {
		return l, err
	}
	if err = json.Unmarshal(b, &l); err != nil {
		return l, err
	}
	switch {
	case l.Type == "control_request" && l.Request.Subtype == "initialize":
		fmt.Print(ClaudeHello(ClaudeLists["short"]))
	case l.Type == "control_request" && l.Request.Subtype == "get_context_usage":
		c.say(fields{"type": "control_response", "response": fields{"subtype": "success", "request_id": l.ID, "response": fields{"maxTokens": 200_000}}})
	case l.Type == "user":
		m := Message{Role: "user"}
		for _, p := range l.Message.Content {
			switch is := p.Type + " " + p.Source.Kind; is {
			case "text ":
				m.Text += p.Text
			case "image image/png":
				sum := Sum(p.Source.Data)
				shown.Store(sum, p.Source.Data)
				m.Pictures = append(m.Pictures, sum)
			case "document application/pdf":
				m.PDFs = append(m.PDFs, string(p.Source.Data))
			default:
				return l, fmt.Errorf("it does not know the content %q", is)
			}
		}
		c.waiting = append(c.waiting, m)
	case l.Type != "control_response":
		err = fmt.Errorf("it does not know the line %.200s", b)
	}
	return l, err
}

// asks sends something to the server with Swarm's tools, and waits for the answer.
func (c *claude) asks(method string, params fields) (l claudeLine, err error) {
	c.asked++
	id := fmt.Sprint("ask-", c.asked)
	c.say(fields{"type": "control_request", "request_id": id, "request": fields{"subtype": "mcp_message", "server_name": "swarm",
		"message": fields{"jsonrpc": "2.0", "id": c.asked, "method": method, "params": params}}})
	for l.Type != "control_response" || l.Response.ID != id {
		if l, err = c.read(); err != nil {
			return
		}
	}
	return
}

func (c *claude) hears() {
	for _, m := range c.waiting {
		c.said = append(c.said, claudeSaid{Message: m})
	}
	c.waiting = nil
}

// turn goes on until the model wants no more tools.
func (c *claude) turn() error {
	if c.tools == nil {
		if _, err := c.asks("initialize", fields{"protocolVersion": "2025-06-18"}); err != nil {
			return err
		}
		l, err := c.asks("tools/list", fields{})
		if err != nil {
			return err
		}
		c.tools = []string{}
		for _, t := range l.Response.Response.MCP.Result.Tools {
			c.tools = append(c.tools, t.Name)
		}
	}
	c.say(fields{"type": "system", "subtype": "init", "session_id": c.session, "apiKeySource": "none"})
	model := c.model
	for _, m := range ClaudeLists["short"] {
		if m.Value == c.model {
			model = m.Stands
		}
	}
	for {
		c.hears()
		r := Request{Service: "claude", Model: c.model, Effort: c.effort, Tools: c.tools}
		for _, m := range c.said {
			r.Messages = append(r.Messages, m.Message)
		}
		t := c.answers(r)
		event := func(kind string, v fields) {
			v["type"] = kind
			c.say(fields{"type": "stream_event", "session_id": c.session, "event": v})
		}
		event("message_start", fields{"message": fields{"model": model, "usage": fields{"input_tokens": 1000, "output_tokens": 1}}})
		event("content_block_start", fields{"index": 0, "content_block": fields{"type": "text"}})
		event("content_block_delta", fields{"index": 0, "delta": fields{"type": "text_delta", "text": t.Text}})
		event("content_block_stop", fields{"index": 0})
		said := claudeSaid{rand.Text(), Message{Role: "assistant", Text: t.Text}}
		content, why := []fields{{"type": "text", "text": t.Text}}, "end_turn"
		for i, k := range t.Calls {
			id := "toolu_" + rand.Text()
			said.Calls, why = append(said.Calls, id), "tool_use"
			block := fields{"type": "tool_use", "id": id, "name": "mcp__swarm__" + k.Name, "input": k.Input}
			event("content_block_start", fields{"index": i + 1, "content_block": block})
			event("content_block_stop", fields{"index": i + 1})
			content = append(content, block)
		}
		c.said = append(c.said, said)
		b, err := json.Marshal(c.said)
		if err == nil {
			err = os.WriteFile(c.file(), b, 0o600) // before Swarm hears of it, as it can go on from here
		}
		if err != nil {
			return err
		}
		c.say(fields{"type": "assistant", "uuid": said.ID, "session_id": c.session, "message": fields{"role": "assistant", "model": model, "content": content}})
		event("message_delta", fields{"delta": fields{"stop_reason": why}, "usage": fields{"output_tokens": 10}})
		event("message_stop", fields{})
		if len(t.Calls) == 0 {
			c.say(fields{"type": "result", "subtype": "success", "is_error": false, "result": t.Text, "session_id": c.session,
				"modelUsage": fields{model: fields{"contextWindow": 200_000}}})
			return nil
		}
		for i, k := range t.Calls {
			l, err := c.asks("tools/call", fields{"name": k.Name, "arguments": k.Input, "_meta": fields{"claudecode/toolUseId": said.Calls[i]}})
			if err != nil {
				return err
			}
			text := ""
			for _, p := range l.Response.Response.MCP.Result.Content {
				text += p.Text
			}
			c.said = append(c.said, claudeSaid{Message: Message{Role: "tool", Text: text, Answers: said.Calls[i]}})
		}
	}
}
