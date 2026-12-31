package core

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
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
	// Pause lets no command begin any more, as Swarm is about to end: those that wait stay so. Quiet
	// says whether none runs.
	Pause()
	Quiet() bool
	// Left names the sessions whose place was not given back.
	Left() []string
}

// Job is what a place is for. Only the project and the environment can change in a
// session's life.
type Job struct {
	Session, Title, Repo, Base, Into string

	Project     *wire.Project     // if the agent works for one
	Environment *wire.Environment // if it has one
	Unset       []string          // the variables of it that commands do not get, and why
	Files       *Shelf            // the folder for files that agents and chats make
	Lost        string            // what became of the environment it had, if it is not there any more
	Check       string            // what Swarm runs on the finished work before it pushes it, if it does

	Waits func(bool) // is told when the agent waits for a command that has not begun, and when that is over
	// Message gives what is closed as soon as there is a message that the agent reads in its next step, also if it
	// came before. Call done when nobody looks at it any more.
	Message func() (came <-chan struct{}, done func())
	// Ask asks a question for this agent, and TakeBack takes one of its own back, or without an ID the only one.
	Ask      func(ctx context.Context, q wire.NewQuestion) (wire.Question, error)
	TakeBack func(ctx context.Context, question, why string) error
	Browser  *Browser // the person's Chrome, as far as they allow it
}

// Bench is the place of one agent. One goroutine uses it at a time.
type Bench interface {
	Branch() string // where the work goes
	System() string // what the agent has to know about the place
	Tools() []provider.Tool
	// Judged gives the command that a call would run, or its use of a tool of an MCP server, if it is one that can do
	// harm outside of the place. It comes before each Run.
	Judged(ctx context.Context, call provider.Call) (permit.Command, bool)
	// Setup gives what makes the place ready, if that can begin now beside the agent. It
	// does so once. Whoever finds that it may run calls Begin, from any goroutine, with led as for Run.
	Setup() (permit.Command, bool)
	Begin(ctx context.Context, led string)
	// Fill puts every file in its place, and keeps it there while do runs: so what is judged is what the command finds.
	// If it fails, do did not run.
	Fill(ctx context.Context, do func()) error
	// Hold is called before the person is asked about a command. From then on nothing changes
	// what the command could use, until it has ended or Unhold is called. If something still
	// runs that could, it says so, for the agent, and the person is not asked.
	Hold() (why string)
	Unhold()
	// Run does what the model asks. A failure is an answer too. A command can go on after
	// its answer, until ctx ends or the place is saved, given back or closed. led is the mark that the
	// command got when it was judged, or empty: if it does not hold any more right before the command begins, it does not.
	Run(ctx context.Context, call provider.Call, led string) provider.Result
	// Astray says whether the last Run did nothing because of that. Then the call has to be judged again.
	Astray() bool
	// Repeats says that a call only looks or waits, so one that was cut off can be made again.
	Repeats(call provider.Call) bool
	// Resume lets commands begin that went on by themselves and had not begun when Swarm ended. said
	// gives the calls whose answer has a text and did not fail: only those had been permitted.
	Resume(ctx context.Context, said func(text string) ([]provider.Call, error)) error
	// Unfinished says whether the agent said so since the last time it was asked.
	Unfinished() bool
	// Open tells an agent that wants to end what it does not know yet of its commands, and
	// which go on. It is empty if there is nothing, or if the agent has heard it before.
	Open() string
	// WithNews puts before an answer what the agent does not know yet of its commands, like Run does.
	WithNews(text string) string
	// Untold is what the agent never heard of its commands, for one whose turn has ended.
	Untold() string
	// Close ends what still runs. The place stays, and Resume is for what had not begun.
	Close()
	// Save makes the work safe on its branch, and says whether there is any.
	Save(ctx context.Context) (bool, error)
	// Leave gives the place back. What was not saved is lost.
	Leave() error
}

// saved is what became of an agent's work when it stops.
type saved struct {
	branch string // empty if it changed nothing
	untold string // what the agent has not heard of its commands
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
	w.err, w.untold = err, b.Untold()
	return
}

// tell saves what an agent did not hear before its turn ended, for its next one: what noted it goes
// with its place.
func (w saved) tell(t *Tx, s *sessionRow, step int) error {
	if w.untold == "" {
		return nil
	}
	s.Messages++
	return t.addMessage(&wire.Message{Session: s.ID, N: s.Messages, Step: step, Role: update, Text: "Your turn ended before you heard this of your commands.\n\n" + w.untold}, "", nil)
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
		began := false // it may have changed something
		switch {
		case c.gate(ctx, id) != nil: // stopped before it began
		case bench == nil:
			r.Text = "there are no tools here"
		default:
			for again := true; again; {
				var yes bool
				var led string
				if yes, led, r.Text, owes, err = c.permitted(ctx, id, call, bench, idle); err != nil {
					return false, err
				}
				if again = false; yes {
					c.prepare(ctx, id, bench)
					began = !bench.Repeats(call)
					r = bench.Run(whileIdle(ctx, idle), call, led)
					if bench.Astray() {
						began, again = false, ctx.Err() == nil
						continue
					}
					c.take(&r)
				}
			}
		}
		cause := context.Cause(ctx)
		if errors.Is(cause, errClosing) {
			if !began || r.Failed {
				return false, c.cutShort(cause, id, step, calls[i:], began, r, owes)
			}
			cause = nil // it was done just in time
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
				if err := t.addAnswer(s, step+1, r); err != nil {
					return err
				}
				return work.tell(t, s, step+1)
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

// cutShort saves how it is with the calls that are left when Swarm ends. If the first has not begun,
// all of them go on in the next Swarm. Otherwise the agent has to look first, and hears so.
func (c *Core) cutShort(cause error, id string, step int, calls []provider.Call, began bool, r provider.Result, owes bill) error {
	if err := c.insist(nil, id, func(t *Tx) error {
		_, err := t.change(id, func(s *sessionRow) error {
			if err := owes.save(t); err != nil {
				return err
			}
			if !began {
				if s.asking == nil {
					s.asking = &asking{Of: calls[0].ID, Answer: checked}
				}
				return nil
			}
			wrote := strings.TrimSpace(strings.TrimSuffix(r.Text, cause.Error()))
			if r.Text = cutOff; errors.Is(cause, ErrUpdate) {
				r.Text = cutByUpdate
			}
			if wrote != "" {
				r.Text += " What it wrote until then:\n" + wrote
			}
			if err := t.addAnswer(s, step+1, r); err != nil {
				return err
			}
			for _, k := range calls[1:] {
				if err := t.addAnswer(s, step+1, provider.Result{ID: k.ID, Name: k.Name, Failed: true, Text: neverBegan}); err != nil {
					return err
				}
			}
			s.pending, s.asking = 0, nil
			return nil
		})
		return err
	}); err != nil {
		return err
	}
	return cause
}

// answeredWith gives the calls of a session whose answer has this text and did not fail.
func (c *Core) answeredWith(id, text string) (list []provider.Call, err error) {
	rows, err := c.r.Query(`select a.calls,m.calls from messages a join messages m on m.session=a.session and m.step=a.step-1 and m.role='assistant'
		where a.session=? and a.role='tools' and instr(a.text,?)>0 order by a.n desc`, id, text)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var answer, asked string
		var one, all []wire.Call
		if err := rows.Scan(&answer, &asked); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(answer), &one), json.Unmarshal([]byte(asked), &all)); err != nil {
			return nil, err
		}
		for _, k := range all {
			if len(one) == 1 && k.ID == one[0].ID && !one[0].Failed {
				list = append(list, provider.Call{ID: k.ID, Name: k.Name, Input: k.Input})
			}
		}
	}
	return list, rows.Err()
}

// addAnswer saves what a tool answered as a message of the step that will read it.
func (t *Tx) addAnswer(s *sessionRow, step int, r provider.Result) error {
	s.Messages++
	k := wire.Call{ID: r.ID, Name: r.Name, Failed: r.Failed}
	for _, p := range r.Pictures {
		k.Pictures = append(k.Pictures, p.Picture)
	}
	err := t.addMessage(&wire.Message{Session: s.ID, N: s.Messages, Step: step, Role: string(provider.Tools), Text: r.Text, Calls: []wire.Call{k}}, "", nil)
	if err == nil && r.Afar {
		_, err = t.exec("update messages set afar='read' where session=? and n=?", s.ID, s.Messages)
	}
	return err
}

const (
	cutOff      = "Swarm was restarted before this had an answer, so it is not known whether it ran, or how far it got. It is not run again by itself. Look before you do it again."
	cutByUpdate = "An update of Swarm cut this off, so it is not known how far it got. It is not run again by itself. Look before you do it again."
	neverBegan  = "Swarm was restarted before this had begun, and it does not begin by itself any more. Do it again if you still need it."
)

// interrupted answers the calls that had no answer when Swarm ended. None is run again: nobody
// knows how far the first one got, unless it had not begun, and the others come after it. The
// first answer also has what news puts before it.
func (t *Tx) interrupted(id string, news func(string) string) error {
	_, err := t.change(id, func(s *sessionRow) error {
		open, err := t.open(s)
		if err != nil {
			return err
		}
		for i, a := range open {
			text := neverBegan
			if i == 0 {
				if !s.asking.unbegun() {
					text = cutOff
				}
				text = news(text)
			}
			if err := t.addAnswer(s, s.Steps+1, provider.Result{ID: a.ID, Name: a.Name, Failed: true, Text: text}); err != nil {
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

// goOn deals with the calls that were left when Swarm ended. If the first was being checked, waited for
// the person, was just answered by them or was kept from beginning by an update, it had not begun, so
// all go on. Otherwise it may have run, and the agent has to look first.
func (c *Core) goOn(ctx context.Context, s *sessionRow, bench Bench, idle func()) (more bool, err error) {
	var calls []provider.Call
	if err := c.write(context.WithoutCancel(ctx), nil, func(t *Tx) error {
		if bench == nil { // the place is gone; the next step says why
			return t.interrupted(s.ID, func(text string) string { return text })
		}
		if !s.asking.unbegun() {
			return t.interrupted(s.ID, bench.WithNews)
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
