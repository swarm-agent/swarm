package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"swarm/internal/run"
)

const byeTime = time.Second // a program that hears that nobody speaks to it any more has so long to end by itself

// message is one of JSON-RPC, in both directions.
type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (m message) outcome() (json.RawMessage, error) {
	if m.Error != nil {
		return nil, &trouble{text: "It refused that.", said: m.Error.Message, code: m.Error.Code}
	}
	return m.Result, nil
}

// reply is what Swarm answers when a server asks something: it is there, and can do nothing for it.
func (m message) reply() []byte {
	r := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	if m.Method == "ping" {
		r["result"] = struct{}{}
	} else {
		r["error"] = map[string]any{"code": unknown, "message": "Swarm does not do this"}
	}
	b, _ := json.Marshal(r)
	return b
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// program is a server that runs here. Each message is a line.
type program struct {
	in      *os.File
	out     chan []byte // lines on their way to it
	kill    context.CancelCauseFunc
	gone    chan struct{} // it has ended, and reason says why
	reason  *trouble
	changed chan struct{}
	said    tail

	line []byte // the beginning of one from it

	mu     sync.Mutex
	number int
	waits  map[string]chan message
}

func (sv *server) program() (link, error) {
	theirs, ours, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	ctx, kill := context.WithCancelCause(context.Background())
	p := &program{in: ours, out: make(chan []byte, 16), kill: kill, gone: make(chan struct{}), changed: make(chan struct{}, 1), waits: map[string]chan message{}}
	var env []string
	for k, v := range sv.values {
		env = append(env, k+"="+v)
	}
	job := run.Job{Args: run.Shell(sv.Command), Dir: sv.s.o.Home, Env: env, Heavy: true, In: theirs, Out: p, Err: &p.said}
	go func() {
		code, err := sv.s.o.Runner.Run(ctx, job)
		p.reason = p.end(sv, code, err)
		close(p.gone)
		ours.Close()
		kill(nil)
	}()
	go func() {
		for {
			select {
			case b := <-p.out:
				if _, err := ours.Write(append(b, '\n')); err != nil {
					return // it has ended, or will not listen again
				}
			case <-p.gone:
				return
			}
		}
	}()
	return p, nil
}

// end says why it ended.
func (p *program) end(sv *server, code int, err error) *trouble {
	t := &trouble{dead: true}
	switch {
	case errors.As(err, &t):
	case err != nil:
		t.text = "The program could not be started: " + err.Error()
	case code == 127:
		t.text = "The program was not found on this computer. Install it, or write its full path in the command."
	case code == 126:
		t.text = "The program is there, but may not be run. Look at the path in the command, and whether the file is a program."
	case code == run.Killed:
		t.text = "The program was ended by the system. Perhaps it needed too much memory."
	default:
		t.text = fmt.Sprintf("The program ended by itself (code %d).", code)
	}
	t.said = p.said.last(sv)
	return t
}

// Write takes what the program says. What is no message, such as a greeting, does not count.
func (p *program) Write(b []byte) (int, error) {
	n := len(b)
	for {
		l, rest, whole := bytes.Cut(b, []byte("\n"))
		if len(p.line)+len(l) > mostMessage {
			err := &trouble{dead: true, text: fmt.Sprintf("The program was ended, because it said more at once than Swarm takes (%d MB).", mostMessage>>20)}
			p.kill(err)
			return 0, err
		}
		p.line = append(p.line, l...)
		if !whole {
			return n, nil
		}
		var m message
		if json.Unmarshal(p.line, &m) == nil {
			p.hear(m)
		}
		if p.line = p.line[:0]; cap(p.line) > 1<<20 {
			p.line = nil
		}
		b = rest
	}
}

func (p *program) hear(m message) {
	switch {
	case m.Method != "" && m.ID != nil:
		select {
		case p.out <- m.reply():
		default: // it asks more than it listens
		}
	case m.Method == "notifications/tools/list_changed":
		signal(p.changed)
	case m.Method == "":
		p.mu.Lock()
		to := p.waits[string(m.ID)]
		delete(p.waits, string(m.ID))
		p.mu.Unlock()
		if to != nil {
			to <- m
		}
	}
}

func (p *program) send(ctx context.Context, m message) error {
	m.Version = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	select {
	case <-p.gone:
		return p.reason
	default:
	}
	select {
	case p.out <- b:
		return nil
	case <-p.gone:
		return p.reason
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (p *program) tell(ctx context.Context, method string) error {
	return p.send(ctx, message{Method: method})
}

func (p *program) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	to := make(chan message, 1)
	p.mu.Lock()
	p.number++
	id := strconv.Itoa(p.number)
	p.waits[id] = to
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waits, id)
		p.mu.Unlock()
	}()
	if err := p.send(ctx, message{ID: json.RawMessage(id), Method: method, Params: params}); err != nil {
		var t *trouble
		if errors.As(err, &t) {
			not := *t
			not.unsent = true
			return nil, &not
		}
		return nil, err
	}
	select {
	case m := <-to:
		return m.outcome()
	case <-p.gone:
		select {
		case m := <-to: // its last word
			return m.outcome()
		default:
		}
		t := *p.reason
		if method == "tools/call" {
			t.text += " It was at work on this call, so it is not known whether it did it."
		}
		return nil, &t
	case <-ctx.Done():
		m, _ := json.Marshal(message{Version: "2.0", Method: "notifications/cancelled", Params: map[string]any{"requestId": json.RawMessage(id), "reason": "nobody waits for it any more"}})
		select {
		case p.out <- m:
		default:
		}
		return nil, context.Cause(ctx)
	}
}

func (p *program) ended() <-chan struct{} { return p.gone }
func (p *program) why() *trouble          { return p.reason }
func (p *program) news() <-chan struct{}  { return p.changed }

func (p *program) close() {
	p.in.Close()
	select {
	case <-p.gone:
	case <-time.After(byeTime):
		p.kill(&trouble{dead: true, text: "The program was ended by Swarm."})
		<-p.gone
	}
}
