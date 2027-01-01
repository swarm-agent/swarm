package claudecode

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"swarm/internal/provider"
)

// maxResult is the most text of one tool result that Claude Code can be made to
// pass on. What is longer it puts in a file that no tool of Swarm can read.
const maxResult = 500_000

// What the model is told anew after Claude Code made the conversation shorter goes there as the answers of hooks:
// https://code.claude.com/docs/en/hooks. Of an answer with more than 10,000 characters the model gets only the
// beginning, so there are several, each with a piece.
const (
	hooks    = 20
	mostHook = 9_000 // bytes
)

// toolPrefix is what Claude Code puts before the names of Swarm's tools.
const toolPrefix = "mcp__swarm__"

// process is one running Claude Code. Both sides write one JSON object a line,
// the same way Anthropic's Agent SDK talks to it.
type process struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	tools []provider.Tool
	again func(most int) string // see provider.Setup
	left  map[string]string     // by hook, the pieces that it did not ask for yet; only read uses it

	hello  chan hello    // its first answer
	lines  chan line     // what the model does
	closed chan struct{} // nobody reads lines any more
	ended  chan struct{} // the program is gone
	errOut tail

	inMu sync.Mutex // one line at a time

	mu      sync.Mutex
	answers map[string]provider.Result // by call, until Claude Code asks for them
	asked   map[string]rpc             // calls it wants an answer to now
	closing sync.Once
}

type hello struct {
	err    error // it refused
	Models []struct {
		Value, DisplayName    string
		ResolvedModel         string // what the short name stands for now
		SupportedEffortLevels []string
	}
}

// line is everything Swarm reads from Claude Code's output.
type line struct {
	Type      string
	Subtype   string
	UUID      string
	Session   string  `json:"session_id"`
	Parent    *string `json:"parent_tool_use_id"`
	RequestID string  `json:"request_id"`
	Call      string  // set by Swarm: Claude Code now waits for the answer to this tool call

	Request struct { // control_request: it wants something from Swarm
		Subtype string
		Message rpc
		Hook    string `json:"callback_id"`
	}
	Response struct { // control_response: it answers Swarm
		Subtype  string
		ID       string `json:"request_id"`
		Error    string
		Response json.RawMessage
	}
	Event struct { // stream_event: the model writes
		Type         string
		ContentBlock struct{ Type string } `json:"content_block"`
		Delta        struct {
			Type, Text, Thinking string
			StopReason           string `json:"stop_reason"`
		}
		Message struct { // message_start
			Model string
			Usage usage
		}
		Usage usage // message_delta
	}
	Message struct { // assistant: a finished piece of the model's message
		Model   string
		Content json.RawMessage
	}
	Error  string // assistant: the kind of an error that is told as a message
	Limits struct {
		Status         string
		ResetsAt       int64
		IsUsingOverage bool // beyond the plan, for money
	} `json:"rate_limit_info"`
	KeySource string `json:"apiKeySource"` // system init: "none" is a sign-in with a plan

	// system status and compact_boundary: it makes the conversation shorter, and has done it
	Status        string
	CompactResult string `json:"compact_result"`
	Compact       struct {
		Before int64 `json:"pre_tokens"`
	} `json:"compact_metadata"`
	Room *room `json:"-"` // set by Swarm: the answer to askRoom

	// result: the turn is over
	Models map[string]struct {
		Window int64 `json:"contextWindow"`
	} `json:"modelUsage"`
	IsError bool `json:"is_error"`
	Result  string
	Errors  []string
	Queued  int `json:"queued_turn_count"`
}

// room is how Claude Code sees the window of the model. It can go by a smaller one than the model has: that is Smaller, or
// Ahead if it only comes with the next message.
type room struct {
	Window   int64  `json:"maxTokens"`
	Smaller  int64  `json:"autoWindow"`
	Ahead    int64  `json:"autoWindowAhead"`
	Shortens int64  `json:"autoCompactThreshold"`
	On       bool   `json:"isAutoCompactEnabled"`
	asked    string // which of the questions this answers
}

type usage struct {
	Input      int64 `json:"input_tokens"` // without the next two
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	Written    struct {
		Hour int64 `json:"ephemeral_1h_input_tokens"` // the part of it that is kept for an hour
	} `json:"cache_creation"`
	Output int64 `json:"output_tokens"`
	Speed  string
}

// rpc is a message to a tool server. Swarm is that server, over the same pipe:
// no port is opened.
type rpc struct {
	ID     json.RawMessage
	Method string
	Params struct {
		ProtocolVersion string
		Meta            struct {
			Call string `json:"claudecode/toolUseId"`
		} `json:"_meta"`
	}
	request string // the control request it came in
}

type object = map[string]any

func (p *Provider) start(s provider.Setup, from state) (*process, error) {
	path, err := find()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return nil, err
	}
	args := []string{
		"-p", "--input-format=stream-json", "--output-format=stream-json", "--verbose", "--include-partial-messages",
		"--setting-sources=", "--tools=", "--disable-slash-commands", // no rules, tools or skills of its own
		"--strict-mcp-config", `--mcp-config={"mcpServers":{"swarm":{"type":"sdk","name":"swarm"}}}`,
		"--allowedTools=mcp__swarm", "--permission-mode=dontAsk", // Swarm checks its tools itself
		"--thinking-display=summarized", "--system-prompt-snapshot=off", // or a conversation keeps its first prompt for ever
		"--system-prompt-file=/dev/fd/3",
	}
	if s.Model != "" {
		args = append(args, "--model="+s.Model)
	}
	if s.Effort != "" {
		args = append(args, "--effort="+s.Effort)
	}
	if from.At != "" {
		args = append(args, "--resume="+from.Session, "--resume-session-at="+from.At)
	}
	system, err := unnamed(p.dir, s.System)
	if err != nil {
		return nil, err
	}
	defer system.Close()
	q := &process{tools: s.Tools, again: s.Again, hello: make(chan hello, 1), lines: make(chan line, 256), closed: make(chan struct{}),
		ended: make(chan struct{}), answers: map[string]provider.Result{}, asked: map[string]rpc{}}
	q.cmd = exec.Command(path, args...)
	q.cmd.ExtraFiles = []*os.File{system}
	q.cmd.Dir, q.cmd.Env, q.cmd.Stderr = p.dir, environment(), &q.errOut
	q.cmd.SysProcAttr = ownGroup()
	if q.in, err = q.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := q.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := q.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Claude Code: %w", err)
	}
	go q.read(out)
	hi := object{"subtype": "initialize", "sdkMcpServers": []string{"swarm"}}
	if q.again != nil {
		var ids []string
		for i := range hooks {
			ids = append(ids, strconv.Itoa(i))
		}
		hi["hooks"] = object{"SessionStart": []object{{"matcher": "compact", "hookCallbackIds": ids}}}
	}
	return q, q.send(object{"type": "control_request", "request_id": helloID, "request": hi})
}

// What Swarm asks.
const helloID = "hello"

// When it asks for the room: before the first message, while the model writes, and after a turn.
const (
	roomBefore = "room before"
	roomWithin = "room within"
	roomAfter  = "room after"
)

// askRoom asks how full the model may get. The answer comes as a line, without a request to the service. An older Claude
// Code says that it does not know this.
func (q *process) askRoom(when string) error {
	return q.send(object{"type": "control_request", "request_id": when, "request": object{"subtype": "get_context_usage", "detail": "summary"}})
}

// hook answers one of the hooks that Claude Code asks after it made the conversation shorter. It asks all of them
// each time, and waits for the answers before it goes on.
func (q *process) hook(l line) error {
	id := l.Request.Hook
	if _, ok := q.left[id]; !ok && q.again != nil { // the first one of this time
		q.left = map[string]string{}
		list := pieces(q.again(hooks*mostHook/2), mostHook)
		for i := range hooks {
			q.left[strconv.Itoa(i)] = ""
			if i < len(list) {
				q.left[strconv.Itoa(i)] = list[i]
			}
		}
	}
	answer := object{}
	if q.left[id] != "" {
		answer["hookSpecificOutput"] = object{"hookEventName": "SessionStart", "additionalContext": q.left[id]}
	}
	delete(q.left, id)
	return q.send(object{"type": "control_response", "response": object{"subtype": "success", "request_id": l.RequestID, "response": answer}})
}

// pieces cuts a text at the ends of lines. Each piece but the last has at least half of the most.
func pieces(text string, most int) (list []string) {
	most -= 40 // for the number
	for len(text) > most {
		n := strings.LastIndexByte(text[:most], '\n') + 1
		if n < most/2+40 {
			for n = most; !utf8.RuneStart(text[n]); n-- {
			}
		}
		list, text = append(list, text[:n]), text[n:]
	}
	if list = append(list, text); len(list) > 1 {
		for i := range list {
			list[i] = fmt.Sprintf("(piece %d of %d)\n%s", i+1, len(list), list[i])
		}
	}
	return list
}

// unnamed makes a file that has no name any more, so only this program and the
// one it is handed to can read it, and nothing is left behind. The system prompt
// is too long for a command line, which other users could read as well.
func unnamed(dir, text string) (*os.File, error) {
	f, err := os.CreateTemp(dir, "")
	if err != nil {
		return nil, err
	}
	os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	return f, err
}

func (q *process) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	q.inMu.Lock()
	defer q.inMu.Unlock()
	_, err = q.in.Write(append(b, '\n'))
	return err
}

func text(t string) object { return object{"type": "text", "text": t} }

// shown is a text with the pictures and PDFs that belong to it.
func shown(t string, pictures []provider.Picture) []object {
	said := []object{text(t)}
	for _, p := range pictures {
		block, kind := "image", "image/png"
		if p.PDF {
			block, kind = "document", "application/pdf"
		}
		said = append(said, object{"type": block, "source": object{"type": "base64", "media_type": kind, "data": p.Base64()}})
	}
	return said
}

// say sends a message from the person.
func (q *process) say(content []object) error {
	return q.send(object{"type": "user", "uuid": newUUID(), "client_composed": true, // so /words and @names stay text
		"message": object{"role": "user", "content": content}})
}

// answer gives the result of a call, now or when Claude Code gets to it: it
// runs calls one after another.
func (q *process) answer(r provider.Result) error {
	q.mu.Lock()
	m, now := q.asked[r.ID]
	if delete(q.asked, r.ID); !now {
		q.answers[r.ID] = r
	}
	q.mu.Unlock()
	if !now {
		return nil
	}
	return q.reply(m, result(r))
}

func result(r provider.Result) object {
	content := []object{text(r.Text)}
	for _, p := range r.Pictures {
		content = append(content, object{"type": "image", "data": p.Base64(), "mimeType": "image/png"})
	}
	return object{"content": content, "isError": r.Failed}
}

func (q *process) reply(m rpc, result object) error {
	answer := object{"jsonrpc": "2.0", "result": result}
	if m.ID != nil {
		answer["id"] = m.ID
	}
	return q.send(object{"type": "control_response", "response": object{"subtype": "success", "request_id": m.request,
		"response": object{"mcp_response": answer}}})
}

// serve answers a message to Swarm's tool server.
func (q *process) serve(m rpc) error {
	switch m.Method {
	case "initialize":
		return q.reply(m, object{"protocolVersion": m.Params.ProtocolVersion, "capabilities": object{"tools": object{}},
			"serverInfo": object{"name": "swarm", "version": "1"}})
	case "tools/list":
		list := []object{}
		for _, t := range q.tools {
			list = append(list, object{"name": t.Name, "description": t.Description, "inputSchema": t.Schema,
				"_meta": object{"anthropic/maxResultSizeChars": maxResult}})
		}
		return q.reply(m, object{"tools": list})
	case "tools/call":
		call := m.Params.Meta.Call
		q.mu.Lock()
		r, now := q.answers[call]
		if delete(q.answers, call); !now {
			q.asked[call] = m
		}
		q.mu.Unlock()
		if !now {
			return nil
		}
		return q.reply(m, result(r))
	default: // a ping, or a note that needs no answer
		return q.reply(m, object{})
	}
}

func (q *process) read(out io.Reader) {
	r := bufio.NewReaderSize(out, 64<<10)
	for {
		b, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		var l line
		err = json.Unmarshal(b, &l)
		var odd *json.UnmarshalTypeError // a field of a kind Swarm does not know; the rest is there
		if err != nil && !errors.As(err, &odd) || l.Parent != nil {
			continue // not for Swarm
		}
		switch l.Type {
		case "control_request":
			l.Request.Message.request = l.RequestID
			if l.Request.Subtype == "mcp_message" {
				q.serve(l.Request.Message) // it fails only when the program is gone
				if m := l.Request.Message; m.Method == "tools/call" {
					q.pass(line{Call: m.Params.Meta.Call})
				}
			} else if l.Request.Subtype == "hook_callback" {
				q.hook(l)
			} else {
				q.send(object{"type": "control_response", "response": object{"subtype": "error", "request_id": l.RequestID, "error": "Swarm does not do this"}})
			}
		case "control_response":
			if l.Response.ID != helloID {
				r := &room{asked: l.Response.ID}
				if l.Response.Subtype == "success" {
					json.Unmarshal(l.Response.Response, r)
				}
				q.pass(line{Room: r})
				continue
			}
			var h hello
			if h.err = json.Unmarshal(l.Response.Response, &h); l.Response.Subtype != "success" {
				h.err = errors.New("Claude Code refused to start: " + l.Response.Error)
			}
			select {
			case q.hello <- h:
			default:
			}
		case "stream_event", "assistant", "result", "rate_limit_event":
			q.pass(l)
		case "system":
			if l.Subtype == "init" || l.Subtype == "compact_boundary" || l.Subtype == "status" && (l.Status == "compacting" || l.CompactResult != "") {
				q.pass(l)
			}
		}
	}
	q.cmd.Wait()
	close(q.lines)
	close(q.ended)
}

func (q *process) pass(l line) {
	select {
	case q.lines <- l:
	case <-q.closed:
	}
}

func (q *process) kill() { syscall.Kill(-q.cmd.Process.Pid, syscall.SIGKILL) }

// close lets the program save its conversation and end, or ends it.
func (q *process) close() {
	q.closing.Do(func() {
		close(q.closed)
		q.in.Close()
		select {
		case <-q.ended:
		case <-time.After(3 * time.Second):
			q.kill()
			<-q.ended
		}
	})
}

// why explains a program that ended by itself.
func (q *process) why() error {
	if s := q.errOut.String(); s != "" {
		return errors.New("Claude Code ended: " + s)
	}
	return fmt.Errorf("Claude Code ended: %v", q.cmd.ProcessState)
}

// tail keeps the end of what is written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-2000):]
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.ToValidUTF8(bytes.TrimSpace(t.b), nil))
}

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
