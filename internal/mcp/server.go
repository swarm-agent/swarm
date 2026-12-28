package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/tools"
	"swarm/wire"
)

const (
	startTime  = time.Minute     // the most that a server takes until it has said its tools; some are downloaded first
	calmTime   = 5 * time.Second // after a start that failed, whoever wants it gets the same error for so long
	speaks     = "2025-11-25"    // the newest version of the protocol that Swarm speaks
	mostPages  = 50              // of a list of tools
	unknown    = -32601          // the server does not know what it is asked for
	relistTime = time.Second     // the least between two looks at the tools of a server that says that they changed
)

// trouble is what is wrong, in words for the person.
type trouble struct {
	text   string
	said   string // by the server
	key    bool   // it wants a sign-in or another key
	signIn bool   // the person can sign in there in the browser
	dead   bool   // the link is of no use any more
	unsent bool   // the server surely did not do what it was asked for
	code   int    // of an error that the server answered with
}

func (t *trouble) Error() string { return t.text }

// link is a connection to a server, which many calls use at once.
type link interface {
	// ask sends a request and waits for the result.
	ask(ctx context.Context, method string, params any) (json.RawMessage, error)
	tell(ctx context.Context, method string) error
	// ended is closed when it is of no use any more, and why says so then.
	ended() <-chan struct{}
	why() *trouble
	// news gets something when the server says that its tools changed.
	news() <-chan struct{}
	// close ends it and returns when nothing of it is left.
	close()
}

// server is one server with the values that it has now. A change makes a new one.
type server struct {
	saved
	values  map[string]string // of its variables or headers: secret
	hides   *strings.Replacer
	account *account // nil for a program
	s       *Servers
	life    context.Context
	end     context.CancelFunc
	all     sync.WaitGroup

	mu       sync.Mutex
	link     link          // nil while there is none
	starting chan struct{} // closed when the start that goes on is over
	before   <-chan struct{}
	err      *trouble // why there is no link
	failed   time.Time
	tools    []Tool    // since it last worked
	since    time.Time // when these were other ones
	worked   bool
	leftOut  int
}

func (s *Servers) make(c saved, values map[string]string) *server {
	sv := &server{saved: c, values: values, hides: hider(values), account: s.account(c), s: s}
	sv.life, sv.end = context.WithCancel(context.Background())
	if s.closed {
		sv.end()
	}
	return sv
}

func (s *Servers) begin(c saved, values map[string]string, before <-chan struct{}) *server {
	sv := s.make(c, values)
	sv.run(before)
	return sv
}

// run starts it if it is on. before is closed when the one that it replaces is gone.
func (sv *server) run(before <-chan struct{}) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.before = before; sv.On {
		sv.start()
	}
}

// stop ends it, and gone is closed when nothing of it is left.
func (sv *server) stop() <-chan struct{} {
	sv.mu.Lock()
	sv.end()
	l := sv.link
	sv.link = nil
	sv.mu.Unlock()
	gone := make(chan struct{})
	go func() {
		if l != nil {
			l.close()
		}
		sv.all.Wait()
		close(gone)
	}()
	return gone
}

func (sv *server) view() wire.MCPServer {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	v := wire.MCPServer{ID: sv.ID, Name: sv.Name, Command: sv.Command, Address: sv.Address, On: sv.On, LeftOut: sv.leftOut, SignedIn: sv.account.signedIn(sv.Address)}
	var names []string
	for k := range sv.values {
		names = append(names, k)
	}
	slices.Sort(names)
	if sv.Command != "" {
		v.Variables = names
	} else {
		v.Headers = names
	}
	for _, t := range sv.tools {
		v.Tools = append(v.Tools, wire.MCPTool{Name: t.Name, Description: t.About})
	}
	switch {
	case !sv.On:
		v.State = wire.MCPOff
	case sv.starting != nil:
		v.State = wire.MCPStarting
	case sv.link != nil:
		v.State = wire.MCPWorks
	default:
		v.State = wire.MCPWrong
		if sv.err != nil {
			v.Why, v.WantsKey, v.SignIn = sv.err.text, sv.err.key, sv.err.signIn
		}
	}
	return v
}

// start begins to connect, once for all who want it. mu is held.
func (sv *server) start() {
	if sv.starting != nil || sv.life.Err() != nil {
		return
	}
	over := make(chan struct{})
	sv.starting = over
	sv.all.Go(func() {
		if sv.before != nil {
			<-sv.before
		}
		ctx, cancel := context.WithTimeout(sv.life, startTime)
		defer cancel()
		l, err := sv.connect(ctx)
		var list []Tool
		var out int
		if err == nil {
			list, out, err = sv.look(ctx, l)
		}
		var t *trouble
		if err != nil {
			t = sv.wrong(err, ctx)
			if l != nil {
				l.close()
			}
		}
		sv.mu.Lock()
		stopped := sv.life.Err() != nil
		sv.err, sv.starting = t, nil
		if t == nil && !stopped {
			sv.link, sv.worked = l, true
			sv.has(list, out)
			sv.all.Go(func() { sv.watch(l) })
		} else {
			sv.failed = time.Now()
		}
		sv.mu.Unlock()
		if t == nil && stopped {
			l.close()
		}
		close(over)
		sv.s.changed()
	})
	sv.s.changed()
}

// connect makes a link and says hello.
func (sv *server) connect(ctx context.Context) (link, error) {
	var l link
	var err error
	if sv.Command != "" {
		l, err = sv.program()
	} else {
		l, err = sv.address()
	}
	if err != nil {
		return nil, err
	}
	result, err := l.ask(ctx, "initialize", map[string]any{"protocolVersion": speaks, "capabilities": struct{}{},
		"clientInfo": map[string]string{"name": "swarm", "version": "1"}})
	if err != nil {
		return l, err
	}
	var hello struct{ ProtocolVersion string }
	if json.Unmarshal(result, &hello) != nil || hello.ProtocolVersion == "" {
		return l, &trouble{text: "It answers, but not as an MCP server does."}
	}
	if w, ok := l.(*web); ok {
		w.speaks(hello.ProtocolVersion)
	}
	return l, l.tell(ctx, "notifications/initialized")
}

// look gets the tools.
func (sv *server) look(ctx context.Context, l link) (list []Tool, out int, err error) {
	var all []listed
	params := map[string]any{}
	for range mostPages {
		result, err := l.ask(ctx, "tools/list", params)
		var t *trouble
		if errors.As(err, &t) && t.code == unknown {
			break // it has none
		}
		if err != nil {
			return nil, 0, err
		}
		if result, err = sv.hideIn(result); err != nil {
			return nil, 0, err
		}
		var page struct {
			Tools      []listed
			NextCursor string
		}
		if json.Unmarshal(result, &page) != nil {
			return nil, 0, &trouble{text: "It answers, but its list of tools cannot be read."}
		}
		all = append(all, page.Tools...)
		if page.NextCursor == "" || len(all) > 10*mostTools {
			break
		}
		params["cursor"] = page.NextCursor
	}
	list, out = sv.take(all)
	return list, out, nil
}

// watch hears when a link ends, and when the server has other tools.
func (sv *server) watch(l link) {
	for {
		select {
		case <-l.ended():
			sv.drop(l, l.why())
			return
		case <-l.news():
		}
		ctx, cancel := context.WithTimeout(sv.life, startTime)
		list, out, err := sv.look(ctx, l)
		cancel()
		if err == nil {
			sv.mu.Lock()
			if sv.link == l {
				sv.has(list, out)
			}
			sv.mu.Unlock()
			sv.s.changed()
		}
		select {
		case <-time.After(relistTime):
		case <-l.ended():
		}
	}
}

// has takes the tools that it has now. mu is held.
func (sv *server) has(list []Tool, out int) {
	same := func(a, b Tool) bool { return a.Name == b.Name && a.About == b.About && bytes.Equal(a.Schema, b.Schema) }
	if sv.since.IsZero() || !slices.EqualFunc(list, sv.tools, same) {
		sv.since = time.Now()
	}
	sv.tools, sv.leftOut = list, out
}

func (sv *server) sameSince() time.Time {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.since
}

// drop notes that a link is of no use any more. The next use makes a new one.
func (sv *server) drop(l link, why *trouble) {
	t := sv.wrong(why, context.Background())
	sv.mu.Lock()
	was := sv.link == l
	if was {
		sv.link, sv.err = nil, t
		sv.all.Go(l.close)
	}
	sv.mu.Unlock()
	if was {
		sv.s.changed()
	}
}

// wrong makes a trouble of an error that can be shown.
func (sv *server) wrong(err error, ctx context.Context) *trouble {
	var t *trouble
	if !errors.As(err, &t) {
		t = &trouble{text: err.Error()}
		if ctx.Err() != nil {
			t.text = fmt.Sprintf("It did not answer within %d seconds. Perhaps it is still being downloaded: then try again. Or it is no MCP server.", int(startTime.Seconds()))
		}
	}
	shown := *t
	shown.text, shown.said = sv.clean(t.text, mostWhy), ""
	if said := sv.clean(t.said, mostWhy); said != "" {
		shown.text += " It said: " + said
	}
	return &shown
}

// wake starts it again if it never worked, for whoever wants its tools.
func (sv *server) wake() {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.link == nil && !sv.worked && time.Since(sv.failed) > againAfter && (sv.err == nil || !sv.err.key) {
		sv.start()
	}
}

// offers gives its tools, and waits for them if there were none yet.
func (sv *server) offers(ctx context.Context) []Tool {
	sv.mu.Lock()
	over := sv.starting
	if sv.worked {
		over = nil
	}
	sv.mu.Unlock()
	if over != nil {
		select {
		case <-over:
		case <-ctx.Done():
		}
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.tools
}

// ready gives a link, and starts the server for it if there is none.
func (sv *server) ready(ctx context.Context) (link, error) {
	sv.mu.Lock()
	if sv.link != nil {
		defer sv.mu.Unlock()
		return sv.link, nil
	}
	if sv.starting == nil && (sv.err == nil || time.Since(sv.failed) > calmTime) {
		sv.start()
	}
	over := sv.starting
	sv.mu.Unlock()
	if over != nil {
		select {
		case <-over:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.link != nil {
		return sv.link, nil
	}
	if sv.life.Err() != nil {
		return nil, &trouble{text: "it was just changed or turned off", dead: true, unsent: true}
	}
	return nil, errors.New(cmp.Or(sv.err, &trouble{text: "It has just ended."}).text)
}

func (sv *server) call(ctx context.Context, tool string, input json.RawMessage) (a tools.Answer, err error) {
	failed := func(err error) error { return fmt.Errorf("the MCP server %s: %w", sv.Name, err) }
	l, err := sv.ready(ctx)
	if err != nil {
		return a, failed(err)
	}
	sv.mu.Lock()
	there := slices.ContainsFunc(sv.tools, func(t Tool) bool { return t.Name == tool })
	sv.mu.Unlock()
	if !there {
		return a, failed(fmt.Errorf("it has no tool called %q now", tool))
	}
	result, err := l.ask(ctx, "tools/call", map[string]any{"name": tool, "arguments": input})
	if err != nil {
		if ctx.Err() != nil {
			return a, failed(context.Cause(ctx))
		}
		t := sv.wrong(err, ctx)
		if t.dead {
			sv.drop(l, t)
		}
		return a, failed(t)
	}
	if result, err = sv.hideIn(result); err != nil {
		return a, failed(errors.New("its answer cannot be read"))
	}
	return sv.answer(result)
}
