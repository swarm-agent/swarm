package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

const keepEvents = 7 * 24 * time.Hour // a client away for longer loads everything again

const shortInput = 1000 // bytes; longer inputs of a call are left out of events

// Refused is an error the caller can fix.
type Refused struct{ error }

var (
	ErrNotFound = errors.New("not found")
	errStopped  = errors.New("stopped")
	errClosing  = errors.New("closing")
)

type Core struct {
	w         *sql.Conn
	wdb, r    *sql.DB
	providers provider.Set
	workshop  Workshop
	place     string
	hub       hub
	ops       chan *op
	quit      chan struct{} // the writer finishes what is queued and ends
	written   chan struct{} // the writer has ended
	closed    chan struct{} // Close has begun: stop trying again

	mu      sync.Mutex
	runs    map[string]*run
	closing bool
}

type run struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// Open starts the core and carries on with every step that was cut off.
func Open(dir string, providers provider.Set, workshop Workshop) (*Core, error) {
	w, wdb, r, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	place, _ := os.Hostname()
	c := &Core{w: w, wdb: wdb, r: r, providers: providers, workshop: workshop, place: place, ops: make(chan *op, 1024),
		quit: make(chan struct{}), written: make(chan struct{}), closed: make(chan struct{}), runs: map[string]*run{}}
	c.hub = hub{c: c, subs: map[*Sub]struct{}{}, lives: map[string]*Live{}}
	if c.hub.head, err = head(r); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	go c.writer()
	c.sweep()
	if err := c.resume(); err != nil {
		c.Close()
		return nil, err
	}
	go c.prune()
	return c, nil
}

// Close stops cleanly. Running steps stay marked as running, so the next start
// carries on with them.
func (c *Core) Close() {
	c.mu.Lock()
	c.closing = true
	close(c.closed)
	var wait []*run
	for _, r := range c.runs {
		r.cancel(errClosing)
		wait = append(wait, r)
	}
	c.mu.Unlock()
	for _, r := range wait {
		<-r.done
	}
	if err := c.hub.savePartials(); err != nil {
		log.Printf("save half-written text: %v", err)
	}
	c.hub.closeAll()
	close(c.quit)
	<-c.written
	c.r.Close()
	c.w.Close()
	c.wdb.Close()
}

func (c *Core) isClosing() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()[:16]) }

// change reads a session, lets f change it, saves it and tells every client.
func (t *Tx) change(id string, f func(*sessionRow) error) (wire.Session, error) {
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil {
		return wire.Session{}, err
	}
	if err := f(&s); err != nil {
		return wire.Session{}, err
	}
	s.Updated = t.now
	if _, err := t.exec("update sessions set title=?,model=?,effort=?,branch=?,status=?,error=?,messages=?,steps=?,try=?,pending=?,updated=? where id=?",
		s.Title, s.Model, s.Effort, s.Branch, s.Status, s.Error, s.Messages, s.Steps, s.try, s.pending, s.Updated, id); err != nil {
		return wire.Session{}, err
	}
	return s.Session, t.event(wire.Event{Session: &s.Session})
}

// addMessage saves a message once and tells clients about it without its text.
func (t *Tx) addMessage(m *wire.Message, key string, state []byte) error {
	m.At, m.TextBytes, m.ThinkBytes = t.now, len(m.Text), len(m.Think)
	calls := ""
	if len(m.Calls) > 0 {
		b, err := json.Marshal(m.Calls)
		if err != nil {
			return err
		}
		calls = string(b)
	}
	if _, err := t.exec("insert into messages(session,n,step,try,role,model,text,think,calls,cut,at,key,state) values(?,?,?,?,?,?,?,?,?,?,?,?,?)",
		m.Session, m.N, m.Step, m.Try, m.Role, m.Model, m.Text, m.Think, calls, m.Cut, m.At, nullable(key), state); err != nil {
		return err
	}
	e := *m
	e.Text, e.Think, e.Calls = "", "", slices.Clone(m.Calls)
	for i := range e.Calls {
		if len(e.Calls[i].Input) > shortInput {
			e.Calls[i].Input = nil
		}
	}
	return t.event(wire.Event{Message: &e})
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Create makes a session. The same key gives back the same session.
func (c *Core) Create(ctx context.Context, in wire.NewSession) (s wire.Session, err error) {
	if err := c.providers.Check(in.Model); err != nil {
		return s, Refused{err}
	}
	var base string
	if in.Repo != "" {
		if in.Repo, base, err = c.workshop.Check(ctx, in.Repo); err != nil {
			return s, Refused{err}
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := scanSession(t.row(sessionCols+" where key=?", in.Key))
			if err != ErrNotFound {
				s = old.Session
				return err
			}
		}
		s = wire.Session{ID: newID("s"), Title: in.Title, Model: in.Model, Effort: in.Effort, Repo: in.Repo, Status: wire.Idle, Created: t.now, Updated: t.now}
		if _, err := t.exec("insert into sessions(id,key,title,model,effort,repo,base,status,created,updated) values(?,?,?,?,?,?,?,?,?,?)",
			s.ID, nullable(in.Key), s.Title, s.Model, s.Effort, s.Repo, base, s.Status, s.Created, s.Updated); err != nil {
			return err
		}
		return t.event(wire.Event{Session: &s})
	})
	return s, err
}

// Send adds a message from the person and starts the agent if it is not
// working. The same key gives back the same message.
func (c *Core) Send(ctx context.Context, session, key, text string) (m wire.Message, err error) {
	start := false
	err = c.write(ctx, nil, func(t *Tx) error {
		start = false
		if key != "" {
			old, err := scanMessage(t.row(messageCols+" where session=? and key=?", session, key))
			if err != ErrNotFound {
				m = old
				return err
			}
		}
		_, err := t.change(session, func(s *sessionRow) error {
			s.Messages++
			step := s.Steps + 1
			if s.Status == wire.Running && s.pending == 0 {
				step++ // the model is writing: it sees this at its next step
			}
			m = wire.Message{Session: session, N: s.Messages, Step: step, Role: "user", Text: text}
			if s.Status != wire.Running {
				s.Status, s.Error, start = wire.Running, "", true
			}
			return t.addMessage(&m, key, nil)
		})
		return err
	})
	if err == nil && start {
		c.start(session, nil)
	}
	return m, err
}

// Stop ends the step that is running and keeps what it wrote so far.
func (c *Core) Stop(ctx context.Context, session string) error {
	var r *run
	for r == nil {
		s, err := c.Session(ctx, session)
		if err != nil || s.Status != wire.Running {
			return err
		}
		c.mu.Lock()
		r = c.runs[session]
		c.mu.Unlock()
		if r == nil { // it is just starting
			time.Sleep(5 * time.Millisecond)
		}
	}
	r.cancel(errStopped)
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Core) SetSetting(ctx context.Context, s wire.Setting) error {
	return c.write(ctx, nil, func(t *Tx) error {
		if _, err := t.exec("insert into settings values(?,?) on conflict(key) do update set value=excluded.value", s.Key, string(s.Value)); err != nil {
			return err
		}
		return t.event(wire.Event{Setting: &s})
	})
}

// prune forgets old events, a little at a time.
func (c *Core) prune() {
	for {
		var n int64
		err := c.write(context.Background(), nil, func(t *Tx) error {
			r, err := t.exec("delete from events where seq in (select seq from events order by seq limit 2000) and at < ?", t.now-keepEvents.Milliseconds())
			if err == nil {
				n, err = r.RowsAffected()
			}
			return err
		})
		if err != nil && err != ErrClosed {
			log.Printf("forget old events: %v", err)
		}
		wait := time.Hour
		if err == nil && n == 2000 {
			wait = 50 * time.Millisecond
		}
		select {
		case <-time.After(wait):
		case <-c.quit:
			return
		}
	}
}

// Providers says which providers and models can be used now.
func (c *Core) Providers(ctx context.Context) map[string]provider.Status {
	return c.providers.Status(ctx)
}

func (c *Core) Status(version string) wire.Status {
	c.mu.Lock()
	running := len(c.runs)
	c.mu.Unlock()
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	return wire.Status{Version: version, PID: os.Getpid(), Seq: c.hub.head, Running: running, Clients: len(c.hub.subs), Dropped: c.hub.dropped}
}
