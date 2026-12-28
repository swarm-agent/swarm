package core

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/wire"
)

// Workshop gives agents a place to work and the tools for it. The core knows
// nothing about Git or what a tool does.
type Workshop interface {
	// Check looks at a folder that an agent should work in. It gives the
	// repository's top folder, the branch that work goes into, and the commit that
	// work starts from. The branch is the one that is asked for, or else the one that
	// the folder is on; then it can be empty.
	Check(ctx context.Context, folder, into string) (repo, base, branch string, err error)
	// Open gives an agent its place, with everything it did so far.
	Open(ctx context.Context, job Job) (Bench, error)
	// Land brings finished work into the branch it is for. It is called for one work
	// after the other in a repository, and can be done again after a crash.
	Land(ctx context.Context, f Finished) (Landed, error)
	// Forget removes the branch of work that has landed.
	Forget(ctx context.Context, repo, branch string) error
	// Left names the sessions whose place was not given back.
	Left() []string
}

// Job is what a place is for. Only the project and the environment can change in a
// session's life.
type Job struct {
	Session, Title, Repo, Base, Into string

	Project     *wire.Project     // if the agent works for one
	Environment *wire.Environment // if it has one
	Lost        string            // what became of the environment it had, if it is not there any more
	Check       string            // what Swarm runs on the finished work before it pushes it, if it does

	Waits func(bool) // is told when the agent waits for a command that has not begun, and when that is over
}

// Bench is the place of one agent. One goroutine uses it at a time.
type Bench interface {
	Branch() string // where the work goes
	System() string // what the agent has to know about the place
	Tools() []provider.Tool
	// Judged gives the command that a call would run, if it is one that can do harm
	// outside of the place.
	Judged(call provider.Call) (permit.Command, bool)
	// Setup gives what makes the place ready, if that can begin now beside the agent. It
	// does so once. Whoever finds that it may run calls Begin, from any goroutine.
	Setup() (permit.Command, bool)
	Begin(ctx context.Context)
	// Hold is called before the person is asked about a command. From then on nothing changes
	// what the command could use, until it has ended or Unhold is called. If something still
	// runs that could, it says so, for the agent, and the person is not asked.
	Hold() (why string)
	Unhold()
	// Run does what the model asks. A failure is an answer too. A command can go on after
	// its answer, until ctx ends or the place is saved, given back or closed.
	Run(ctx context.Context, call provider.Call) provider.Result
	// Unfinished says whether the agent said so since the last time it was asked.
	Unfinished() bool
	// Open tells an agent that wants to end what it does not know yet of its commands, and
	// which go on. It is empty if there is nothing, or if the agent has heard it before.
	Open() string
	// Close ends what still runs. The place stays.
	Close()
	// Save makes the work safe on its branch, and says whether there is any.
	Save(ctx context.Context) (bool, error)
	// Leave gives the place back. What was not saved is lost.
	Leave() error
}

// saved is what became of an agent's work when it stops.
type saved struct {
	branch string // empty if it changed nothing
	err    error
}

// put saves the work on a bench. Without a bench there is nothing to save.
func put(b Bench) (w saved) {
	if b == nil {
		return
	}
	some, err := b.Save(context.Background()) // also when the person stopped the agent
	if some {
		w.branch = b.Branch()
	}
	w.err = err
	return
}

// note writes it into the session.
func (w saved) note(s *sessionRow) {
	if w.branch != "" {
		s.Branch, s.Merged = w.branch, ""
	}
	if w.err != nil {
		if s.Error != "" {
			s.Error += "; "
		}
		s.Error += w.err.Error()
		if s.Status != wire.Running {
			s.Status = wire.Failed
		}
	}
}

// leave gives a bench back, unless there is work on it that could not be saved.
func (w saved) leave(b Bench) {
	if b == nil || w.err != nil {
		return
	}
	if err := b.Leave(); err != nil {
		log.Printf("clean up after an agent: %v", err)
	}
}

// answer runs the calls of a step that was saved, one after another, and saves
// each answer at once. It says whether the agent goes on. idle is called when one of
// them has to wait for long.
func (c *Core) answer(ctx context.Context, id string, step int, calls []provider.Call, bench Bench, idle func()) (more bool, err error) {
	for i, call := range calls {
		r := provider.Result{ID: call.ID, Name: call.Name, Failed: true}
		var owes bill
		switch {
		case ctx.Err() != nil: // stopped before it began
		case bench == nil:
			r.Text = "there are no tools here"
		default:
			var yes bool
			if yes, r.Text, owes, err = c.permitted(ctx, id, call, bench, idle); err != nil {
				return false, err
			}
			if yes {
				c.prepare(ctx, id, bench)
				r = bench.Run(ctx, call)
				c.take(&r)
			}
		}
		cause := context.Cause(ctx)
		if errors.Is(cause, errClosing) {
			return false, cause // the next start says that it was cut off
		}
		if cause != nil {
			r.Failed = true
			if r.Text != "" && r.Text != cause.Error() {
				r.Text += "\n"
			} else {
				r.Text = ""
			}
			r.Text += "(stopped by the " + map[bool]string{true: "companion", false: "person"}[errors.Is(cause, errLed)] + ")"
		}
		left := len(calls) - i - 1
		unfinished := left == 0 && bench != nil && bench.Unfinished()
		var work saved
		if left == 0 && cause != nil {
			work = put(bench)
		}
		if err := c.insist(nil, id, func(t *Tx) error {
			_, err := t.change(id, func(s *sessionRow) error {
				s.pending, s.asking = left, nil
				if err := owes.save(t); err != nil {
					return err
				}
				if left == 0 && bench != nil {
					s.Unfinished = unfinished
				}
				if left == 0 && cause != nil {
					s.Status = wire.Stopped
					s.knows, s.ledTo = errors.Is(cause, errDropped), errors.Is(cause, errLed)
					work.note(s)
				}
				return t.addAnswer(s, step+1, r)
			})
			return err
		}); err != nil {
			return false, err
		}
		if left == 0 && cause != nil {
			work.leave(bench)
			return false, nil
		}
	}
	return true, nil
}

// addAnswer saves what a tool answered as a message of the step that will read it.
func (t *Tx) addAnswer(s *sessionRow, step int, r provider.Result) error {
	s.Messages++
	k := wire.Call{ID: r.ID, Name: r.Name, Failed: r.Failed}
	for _, p := range r.Pictures {
		k.Pictures = append(k.Pictures, p.Picture)
	}
	return t.addMessage(&wire.Message{Session: s.ID, N: s.Messages, Step: step, Role: string(provider.Tools), Text: r.Text, Calls: []wire.Call{k}}, "", nil)
}

// interrupted answers the calls that were running when Swarm ended. They are not
// run again: nobody knows how far they got.
func (t *Tx) interrupted(id string) error {
	_, err := t.change(id, func(s *sessionRow) error {
		open, err := t.open(s)
		if err != nil {
			return err
		}
		for _, a := range open {
			if err := t.addAnswer(s, s.Steps+1, provider.Result{ID: a.ID, Name: a.Name, Failed: true,
				Text: "Swarm was restarted while this ran, so it is not known how far it got. Look before you do it again."}); err != nil {
				return err
			}
		}
		s.pending, s.asking = 0, nil
		return nil
	})
	return err
}

// open gives the calls of the last step that have no answer yet.
func (t *Tx) open(s *sessionRow) ([]wire.Call, error) {
	asked, err := t.calls("select calls from messages where session=? and step=? and role='assistant'", s.ID, s.Steps)
	if err != nil {
		return nil, err
	}
	done, err := t.calls("select calls from messages where session=? and step=? and role='tools'", s.ID, s.Steps+1)
	if err != nil {
		return nil, err
	}
	return asked[min(len(done), len(asked)):], nil // they are answered in order
}

// goOn does the calls that were left when Swarm ended while one waited for the person.
func (c *Core) goOn(ctx context.Context, s *sessionRow, bench Bench, idle func()) (more bool, err error) {
	var calls []provider.Call
	if err := c.write(context.WithoutCancel(ctx), nil, func(t *Tx) error {
		if bench == nil { // the place is gone; the next step says why
			return t.interrupted(s.ID)
		}
		open, err := t.open(s)
		calls = nil
		for _, k := range open {
			calls = append(calls, provider.Call{ID: k.ID, Name: k.Name, Input: k.Input})
		}
		return err
	}); err != nil {
		return false, err
	}
	return c.answer(ctx, s.ID, s.Steps, calls, bench, idle)
}

// sweep saves the work of agents that had ended when Swarm was killed before it
// could clean up, and deletes their copies.
func (c *Core) sweep() {
	var wg sync.WaitGroup
	few := make(chan struct{}, 8)
	for _, id := range c.workshop.Left() {
		s, err := c.session(context.Background(), id)
		if err != nil {
			log.Printf("nobody knows the agent whose files are in the copy of %s, so they stay: %v", id, err)
			continue
		}
		if s.Status == wire.Running && !s.landing {
			continue
		}
		wg.Go(func() {
			few <- struct{}{}
			defer func() { <-few }()
			job, err := c.about(context.Background(), s)
			var b Bench
			if err == nil {
				b, err = c.workshop.Open(context.Background(), job)
			}
			if err != nil {
				log.Printf("session %s: its copy stays: %v", id, err)
				return
			}
			work := put(b)
			if work.err != nil {
				log.Printf("session %s: %v", id, work.err)
				return
			}
			if work.branch != s.Branch {
				if err := c.insist(nil, id, func(t *Tx) error {
					_, err := t.change(id, func(s *sessionRow) error { work.note(s); return nil })
					return err
				}); err != nil {
					return
				}
			}
			work.leave(b)
		})
	}
	wg.Wait()
}

// insist makes a change that must not be lost. If the disk refuses, it keeps the
// change in memory and tries again until Swarm ends.
func (c *Core) insist(l *Live, id string, do func(*Tx) error) error {
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 10*time.Second) {
		err := c.write(context.Background(), l, do)
		if err == nil || err == ErrClosed || err == ErrNotFound {
			return err
		}
		log.Printf("session %s: saving failed, trying again: %v", id, err)
		select {
		case <-time.After(wait):
		case <-c.closed: // it is still saved as running, so the next start goes on from there
			return ErrClosed
		}
	}
}
