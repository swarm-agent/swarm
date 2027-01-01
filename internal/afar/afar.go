// Package afar is what the companion knows of the Swarms on other computers. It follows each of them like an app
// does and keeps how things are there, so that nobody who asks for that waits for another computer. When one
// is gone, what was last known stays.
//
// It can look, do what is in does.go, and join: see join.go, and Look in internal/holder. Nothing here has an address, and no error of a connection is passed on.
package afar

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/client"
	"swarm/internal/holder"
	"swarm/wire"
)

const (
	again   = 2 * time.Second  // between two tries, while there is a connection but Swarm does not answer
	loads   = time.Minute      // for all that there is at the start
	answers = 10 * time.Second // for one question
	looks   = 20 * time.Second // whether Swarm there still answers: a stream says nothing if it stands still
	most    = 1000             // threads and agents of one computer, those that changed last
)

// Far is all other computers.
type Far struct {
	h     *holder.Holder
	end   context.CancelFunc
	lines sync.WaitGroup
	own   Companion     // see join.go
	ready chan struct{} // closed once own is there

	mu  sync.Mutex
	all []*place
}

// place is one of them. What is in it is guarded by Far.
type place struct {
	id    string // in the list; it never changes
	look  holder.Look
	stop  context.CancelFunc // of who follows it
	over  <-chan struct{}    // closed when that has ended
	seen  *seen              // nil until it has answered
	news  chan struct{}      // something can have happened there, or the companion is free to hear it
	old   bool               // no companion can join it
	words bool               // it takes the words of the person: see wire.Joined
	told  map[string]bool    // questions there that the companion was told of, since Swarm started here
	not   string             // why this one does not work for it: see wire.Joined
}

// seen is how things are there, or were.
type seen struct {
	live     bool
	last     int64     // the last event that has arrived
	until    time.Time // when it is not live: it was until then
	sessions map[string]wire.Session
	goals    []wire.Goal
	asks     []wire.Question // the open ones
	projects []wire.Project
	marks    map[string]bool // what is archived and pinned there
}

// Computer is one of them at one moment.
type Computer struct {
	ID       string
	Name     string
	Old      bool      // it needs a newer Swarm before anything can be seen
	Not      string    // why the companion does not work for it, and sees nothing of it: see wire.Joined
	Words    bool      // a thread there can make automations for the person because of what the companion writes
	Answers  bool      // else all of this is as it was at Since
	Since    time.Time // zero: it has not answered since Swarm started here
	Threads  []wire.Session
	Tasks    []wire.Session // both with those first that changed last
	Goals    []wire.Goal
	Projects []wire.Project
	// Questions are the open ones there. A Swarm from before they existed has none.
	Questions []wire.Question
	Marks     map[string]bool // what is archived and pinned, as in core.Marks
	there     *client.Client
}

// Watch follows all computers of a holder.
func Watch(h *holder.Holder) *Far {
	ctx, end := context.WithCancel(context.Background())
	f := &Far{h: h, end: end, ready: make(chan struct{})}
	f.lines.Go(func() {
		for {
			list, change := h.Looks()
			f.sync(ctx, list)
			select {
			case <-change:
			case <-ctx.Done():
				return
			}
		}
	})
	return f
}

func (f *Far) Close() {
	f.end()
	f.lines.Wait()
}

func (f *Far) sync(ctx context.Context, list []holder.Look) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []*place
	for _, l := range list {
		p := &place{id: l.ID, stop: func() {}, news: make(chan struct{}, 1), told: map[string]bool{}}
		if i := slices.IndexFunc(f.all, func(p *place) bool { return p.look.ID == l.ID }); i >= 0 {
			p = f.all[i]
		}
		if p.look.To != l.To || p.over == nil || p.look.Gone != l.Gone {
			p.stop()
			on, stop := context.WithCancel(ctx)
			over, before := make(chan struct{}), p.over
			p.stop, p.over = stop, over
			var there *client.Client
			if l.To != nil {
				there = client.Over(l.To)
			}
			f.lines.Go(func() {
				defer close(over)
				if before != nil {
					<-before
				}
				if l.Gone {
					f.leave(on, l.ID, there)
				} else if there != nil {
					f.follow(on, p, there)
				}
			})
		}
		p.look = l
		all = append(all, p)
	}
	for _, p := range f.all {
		if !slices.Contains(all, p) {
			p.stop()
		}
	}
	f.all = all
}

func (f *Far) follow(ctx context.Context, p *place, there *client.Client) {
	for ctx.Err() == nil {
		f.once(ctx, p, there)
		select {
		case <-time.After(again):
		case <-ctx.Done():
		}
	}
}

// once loads all and follows what changes, until the connection ends or something was missed.
func (f *Far) once(ctx context.Context, p *place, there *client.Client) error {
	s, seq, err := load(ctx, there)
	if err != nil {
		return err
	}
	f.mu.Lock()
	if ctx.Err() == nil { // else another one follows it already
		p.seen = s
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		s.live, s.until = false, time.Now()
		f.mu.Unlock()
	}()
	var lines sync.WaitGroup
	defer lines.Wait()
	ctx, end := context.WithCancel(ctx)
	defer end()
	lines.Go(func() { f.work(ctx, p, there) })
	go func() {
		for {
			select {
			case <-time.After(looks):
			case <-ctx.Done():
				return
			}
			in, over := context.WithTimeout(ctx, answers)
			_, err := there.Status(in)
			over()
			if err != nil {
				end()
			}
		}
	}()
	return there.Follow(ctx, seq, "none", func(fr wire.Frame, at int64) error {
		if fr.Reset {
			return errors.New("something was missed")
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, e := range fr.Events {
			s.take(e)
			if x := e.Session; x != nil && (x.Status != wire.Running || x.Asks != nil || x.Late) {
				p.kick()
			}
			if e.Question != nil {
				p.kick()
			}
		}
		s.last = max(s.last, at)
		return nil
	})
}

func load(ctx context.Context, there *client.Client) (*seen, int64, error) {
	ctx, end := context.WithTimeout(ctx, loads)
	defer end()
	s := &seen{live: true, sessions: map[string]wire.Session{}, marks: map[string]bool{}}
	list, seq, err := there.Sessions(ctx, most) // first: what comes twice does no harm
	if err != nil {
		return nil, 0, err
	}
	for _, x := range list {
		s.sessions[x.ID] = x
	}
	if s.goals, _, err = there.Goals(ctx); err != nil {
		return nil, 0, err
	}
	asks, _, err := there.Questions(ctx)
	if no := (*client.Refused)(nil); err != nil && !(errors.As(err, &no) && no.Code == 404) {
		return nil, 0, err
	}
	s.asks = slices.DeleteFunc(asks, func(q wire.Question) bool { return q.Status != wire.QuestionOpen })
	s.last = seq
	var set []wire.Setting
	if err = there.Settings(ctx, &set); err != nil {
		return nil, 0, err
	}
	for _, x := range set {
		if is, on := x.Mark(); is && on {
			s.marks[x.Key] = true
		}
	}
	s.projects, err = there.Projects(ctx)
	return s, seq, err
}

func (s *seen) take(e wire.Event) {
	switch {
	case e.Session != nil && e.Session.Kind != wire.Companion:
		s.sessions[e.Session.ID] = *e.Session
	case e.Goal != nil:
		s.goals = put(s.goals, *e.Goal, func(g wire.Goal) string { return g.ID })
	case e.Question != nil:
		s.asks = put(s.asks, *e.Question, func(q wire.Question) string { return q.ID })
		s.asks = slices.DeleteFunc(s.asks, func(q wire.Question) bool { return q.Status != wire.QuestionOpen })
	case e.Setting != nil:
		if is, on := e.Setting.Mark(); is {
			s.marks = maps.Clone(s.marks) // others can still read the one from before
			s.marks[e.Setting.Key] = on
		}
	case e.Project != nil:
		s.projects = put(s.projects, *e.Project, func(p wire.Project) string { return p.ID })
	case e.Gone != nil:
		s.projects = slices.DeleteFunc(slices.Clone(s.projects), func(p wire.Project) bool { return e.Gone.Kind == "project" && p.ID == e.Gone.ID })
	}
}

// put gives a new list, as others can still read the one from before.
func put[T any](list []T, x T, id func(T) string) []T {
	list = slices.Clone(list)
	if i := slices.IndexFunc(list, func(o T) bool { return id(o) == id(x) }); i >= 0 {
		list[i] = x
		return list
	}
	return append(list, x)
}

// Computers says how things are everywhere. It asks nobody, so it never waits.
func (f *Far) Computers() (list []Computer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.all {
		if p.look.Gone {
			continue
		}
		c := Computer{ID: p.look.ID, Name: p.look.Name, Old: p.look.Old || p.old, Not: p.not, Words: p.words}
		if s := p.seen; s != nil && !c.Old && c.Not == "" {
			c.Answers, c.Since, c.Goals, c.Projects, c.Questions, c.Marks = s.live && p.look.To != nil, s.until, s.goals, s.projects, s.asks, s.marks
			if !c.Answers && s.live { // it is just being noticed
				c.Since = time.Now()
			}
			for x := range maps.Values(s.sessions) {
				switch x.Kind {
				case wire.Chat:
					c.Threads = append(c.Threads, x)
				case wire.Task:
					c.Tasks = append(c.Tasks, x)
				}
			}
			for _, l := range [][]wire.Session{c.Threads, c.Tasks} {
				slices.SortFunc(l, func(a, b wire.Session) int {
					return cmp.Or(cmp.Compare(b.Updated, a.Updated), cmp.Compare(a.ID, b.ID))
				})
			}
			if c.Answers {
				c.there = client.Over(p.look.To)
			}
		}
		list = append(list, c)
	}
	return
}

// Messages asks there for messages of a thread or an agent. If no answer comes in time, that is an error.
func (c Computer) Messages(ctx context.Context, id string, after, limit int) (list []wire.Message, err error) {
	err = c.asks(ctx, "this cannot be read", func(ctx context.Context) error {
		list, err = c.there.Messages(ctx, id, after, limit)
		return err
	})
	return
}

// Said asks there what the person wrote.
func (c Computer) Said(ctx context.Context, in wire.SaidAsked) (s wire.Said, err error) {
	err = c.asks(ctx, "nothing was read there", func(ctx context.Context) error {
		s, err = client.Afar{C: c.there}.Said(ctx, in)
		return err
	})
	return
}

func (c Computer) asks(ctx context.Context, not string, ask func(context.Context) error) error {
	silent := fmt.Errorf("%s does not answer now, so %s", c.Name, not)
	if c.there == nil {
		return silent
	}
	in, end := context.WithTimeout(ctx, answers)
	defer end()
	err := ask(in)
	if err == nil || ctx.Err() != nil {
		return cmp.Or(ctx.Err(), err)
	}
	if no := (*client.Refused)(nil); errors.As(err, &no) {
		if no.Code == 404 && strings.HasPrefix(no.Reason, "GET ") { // it knows no such request
			return fmt.Errorf("%s needs a newer Swarm for this: the person has to update it", c.Name)
		}
		return fmt.Errorf("Swarm on %s says: %s", c.Name, no.Reason)
	}
	return silent // the error itself could say more than the name
}

// Search looks through the threads there. It notes what it finds, as that can be older than all that was known: so it can be read.
func (f *Far) Search(ctx context.Context, c Computer, text string) (found wire.Found, err error) {
	err = c.asks(ctx, "nothing was searched there", func(ctx context.Context) error {
		found, err = c.there.Search(ctx, text)
		return err
	})
	for _, h := range found.Threads {
		f.knows(c, h.Thread)
	}
	return
}
