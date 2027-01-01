package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"swarm/wire"
)

// Finished work goes into a branch of the person by itself. That is the last part
// of a task: it ends once its work is in. Work that does not fit goes back to the
// agent that made it, while the others go on.

// Finished is work that should go into another branch.
type Finished struct {
	Repo, Branch, Into, Title string

	Given string     // the Clash.Tip that its agent already got
	Held  []string   // files that others settle now: work that changes one waits for them
	Rules []Delivery // whose check has a quick part that looks at it first
}

// Landed is what became of it. One of the fields is set.
type Landed struct {
	Commit string // it is in, as this commit
	Clash  *Clash // it does not fit
	Wait   string // it cannot go in now, and why
	Held   bool   // it changes a file that is held
	No     string // the quick part of a check refused it, and why. Its agent gets it back

	Unsure map[string]string // for each project whose quick part gave no answer, why. It holds up nothing
}

// Clash is what an agent has to settle. Its branch holds both sides now.
type Clash struct {
	Base  string // the commit that its work starts from now
	Tip   string
	Files []string
	Said  string // empty if it left marks of the last clash in the files
}

const (
	mostClashes = 3 // times in a row that an agent gets its work back
	againAfter  = 3 * time.Second
	landTime    = 15 * time.Minute
)

// byHand says whether finished work of a session stays on its branch until the
// person asks for it.
func (c *Core) byHand(ctx context.Context, s sessionRow) (bool, error) {
	if s.Project == "" {
		return false, nil
	}
	all, err := c.Projects(ctx)
	if err != nil {
		return false, err
	}
	p, err := FindProject(all, s.Project)
	return err == nil && p.ByHand, nil // the project can be deleted while the task lives
}

// lane waits until nobody else lands work in a repository.
func (c *Core) lane(ctx context.Context, repo string) (leave func(), err error) {
	c.mu.Lock()
	l := c.lanes[repo]
	if l == nil {
		l = make(chan struct{}, 1)
		c.lanes[repo] = l
	}
	c.mu.Unlock()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// settling gives the files that other agents settle in the branch now.
func (c *Core) settling(ctx context.Context, s sessionRow) (files []string, err error) {
	rows, err := c.r.QueryContext(ctx, "select settles from sessions where status='running' and settles<>'' and repo=? and target=? and id<>?", s.Repo, s.Into, s.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		var some []string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(text), &some); err != nil {
			return nil, err
		}
		files = append(files, some...)
	}
	return files, rows.Err()
}

// land brings the finished work of a session in, or finds out why it cannot. The
// agent has left its place. If a message comes in meanwhile, the session goes on
// with that, and what happened to the work is noted all the same.
func (c *Core) land(ctx context.Context, id string) error {
	for {
		free := c.freed() // before looking who is in the way
		s, err := c.session(ctx, id)
		if err != nil && ctx.Err() == nil {
			return err
		}
		waiting := s.Status == wire.Idle && s.Waits != ""
		if err == nil && !s.landing && !waiting {
			if s.Merged != "" && s.Branch != "" && s.base == "" { // Swarm ended before it could
				return c.forget(ctx, s)
			}
			return nil
		}
		held := false
		if err == nil {
			held, err = c.tryLand(ctx, s)
		}
		if err == nil && held && !waiting {
			select {
			case <-free:
				continue
			case <-ctx.Done():
			}
		}
		if cause := context.Cause(ctx); cause != nil {
			if errors.Is(cause, errClosing) || waiting {
				return cause
			}
			return c.insist(nil, id, func(t *Tx) error {
				_, err := t.change(id, func(s *sessionRow) error {
					if s.landing {
						s.landing, s.settles, s.Status = false, nil, wire.Stopped
						s.knows, s.ledTo = errors.Is(cause, errDropped), errors.Is(cause, errLed)
					}
					return nil
				})
				return err
			})
		}
		return err
	}
}

// tryLand has the lane from the look at who settles what until the result is
// saved, so of many that change the same lines only one gets them to settle.
func (c *Core) tryLand(ctx context.Context, s sessionRow) (held bool, err error) {
	leave, err := c.lane(ctx, s.Repo)
	if err != nil {
		return false, err
	}
	defer leave()
	f := Finished{Repo: s.Repo, Branch: s.Branch, Into: s.Into, Title: s.Title, Given: s.given}
	if len(s.settles) == 0 {
		if f.Held, err = c.settling(ctx, s); err != nil {
			return false, err
		}
	}
	if f.Rules, err = c.rules(ctx, s); err != nil {
		return false, err
	}
	// It is quick, and cut off halfway it would only have to be done again.
	in, cancel := context.WithTimeoutCause(context.WithoutCancel(ctx), landTime, errors.New("it took too long"))
	defer cancel()
	l, failed := c.workshop.Land(in, f)
	for _, d := range f.Rules {
		if why := l.Unsure[d.Project]; why != "" {
			if err := c.Unsure(in, d, why); err != nil && err != ErrChanged {
				log.Printf("session %s: %v", s.ID, err)
			}
		}
	}
	if l.Held || l.Wait != "" && l.Wait == s.Waits {
		return l.Held, nil
	}
	err = c.insist(nil, s.ID, func(t *Tx) error {
		late := false // it was finished before, and the chat heard then that it waits
		back := false // the agent gets it again
		now, err := t.change(s.ID, func(s *sessionRow) error {
			late = s.Status == wire.Idle
			ends := s.landing || late // or else a message came in, and the agent goes on
			end := func(status, problem string) {
				s.settles, s.Waits = nil, ""
				if ends {
					s.landing, s.Status, s.Error = false, status, problem
				}
			}
			switch {
			case failed != nil:
				end(wire.Failed, "its work cannot go into "+s.Into+": "+failed.Error())
			case l.Commit != "":
				s.Merged, s.base, s.given, s.clashes = l.Commit, "", "", 0
				end(wire.Idle, "")
			case l.Wait != "":
				end(wire.Idle, "")
				if ends {
					s.Waits = l.Wait
				}
			case l.No != "" && s.clashes >= mostClashes:
				end(wire.Failed, fmt.Sprintf("nothing of its work is in %s, and it got it back %d times. The quick part of the check still says no to it: %s", s.Into, mostClashes, l.No))
			case l.No != "":
				s.settles, s.Waits = nil, ""
				s.clashes++
				back = true
			case s.clashes >= mostClashes:
				s.base, s.given = l.Clash.Base, l.Clash.Tip
				end(wire.Failed, fmt.Sprintf("its work does not fit with what is new in %s, and it got it back %d times. Still open: %s", s.Into, mostClashes, strings.Join(some(l.Clash.Files), ", ")))
			default:
				s.base, s.given, s.settles, s.Waits = l.Clash.Base, l.Clash.Tip, l.Clash.Files, ""
				s.clashes++
				back = true
			}
			return nil
		})
		if err != nil {
			return err
		}
		if back {
			text := ""
			if l.No != "" {
				text = sayNo(now, l.No)
			} else {
				text = settle(now, *l.Clash)
			}
			_, err = t.hear(s.ID, update, "", text, true)
		} else if late && l.Wait == "" && now.Chat != "" {
			err = t.tell(sessionRow{Session: now})
		}
		return err
	})
	if err == nil && l.Commit != "" {
		err = c.forget(ctx, s)
	}
	return false, err
}

// forget removes the branch of work that is in. If it cannot, the next start of
// the session or of Swarm tries again.
func (c *Core) forget(ctx context.Context, s sessionRow) error {
	if err := c.workshop.Forget(context.WithoutCancel(ctx), s.Repo, s.Branch); err != nil {
		log.Printf("session %s: %v", s.ID, err)
		return nil
	}
	return c.insist(nil, s.ID, func(t *Tx) error {
		_, err := t.change(s.ID, func(s *sessionRow) error { s.Branch = ""; return nil })
		return err
	})
}

// renew lets a session whose work is in begin again from the newest state.
func (c *Core) renew(ctx context.Context, s *sessionRow) error {
	if s.Branch != "" {
		if err := c.forget(ctx, *s); err != nil {
			return err
		}
	}
	_, base, _, err := c.workshop.Check(ctx, s.Repo, s.Into)
	if err != nil {
		return err
	}
	return c.insist(nil, s.ID, func(t *Tx) error {
		_, err := t.change(s.ID, func(now *sessionRow) error {
			now.base = base
			s.base, s.Branch = base, now.Branch
			return nil
		})
		return err
	})
}

// some keeps a list of files readable.
func some(files []string) []string {
	if n := len(files) - 20; n > 0 {
		return append(slices.Clone(files[:20]), fmt.Sprintf("and %d more", n))
	}
	return files
}

// settle tells an agent what to do about its work that does not fit.
func settle(s wire.Session, c Clash) string {
	files := "\n- " + strings.Join(some(c.Files), "\n- ")
	if c.Said == "" {
		return "Your work is not in " + s.Into + " yet, because these files still have lines that begin with <<<<<<< or >>>>>>>:" + files + "\n\nSettle them, build it, and end again."
	}
	return "Others finished something in the meantime that does not fit with your work, so it is not in " + s.Into + " yet. Your copy now starts from the newest " + s.Into + ", with your work in it. Look at these files again:" + files +
		"\n\nGit says:\n" + Quote(c.Said) +
		"\n\nWhere both sides changed the same lines, the file has both: first what is in " + s.Into + " now, from <<<<<<< to =======, then yours, up to >>>>>>>. Make both changes do what they were made for, and undo nothing of the others. Leave none of these lines. Build it, try once what you settled if that is quick, and end with a short report. Your earlier report is kept."
}

// sayNo tells an agent what the quick part of a check has against its work.
func sayNo(s wire.Session, why string) string {
	return "Nothing of your work is in " + s.Into + " yet. The quick part of the check says no to the commit that it would become:\n" + Quote(why) +
		"\n\nIt looks for what no later commit could repair, so it has to be right before it goes in. Take that out of your files and end again with a short report. Your work goes in as one new commit, so what is no longer in your files is in no commit there. " +
		"The rule is the one in " + s.Into + ", not that in your copy: never get around it or make it easier. If it is wrong about your work, call not_done and say why. Your earlier report is kept."
}

// freed is closed when an agent has settled its files, or has given up.
func (c *Core) freed() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.free
}

func (c *Core) nowFree() {
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.free)
	c.free = make(chan struct{})
}

// again tries work that waits, until it can go in.
func (c *Core) again() {
	for {
		select {
		case <-time.After(againAfter):
		case <-c.closed:
			return
		}
		ids, err := c.ids("select id from sessions where waits<>'' and status='idle' order by updated")
		if err != nil {
			log.Printf("look for work that waits: %v", err)
		}
		for _, id := range ids {
			c.mu.Lock()
			r := c.runs[id]
			c.mu.Unlock()
			if r == nil {
				c.start(id, nil)
			}
		}
	}
}

func (c *Core) ids(q string) ([]string, error) { return c.texts(q) }

// texts reads one text from each row.
func (c *Core) texts(q string, args ...any) (list []string, err error) {
	rows, err := c.r.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		list = append(list, id)
	}
	return list, rows.Err()
}

// MergeTask brings in what a task of the chat has on its branch, whether the project
// does that by itself or not. Without a chat it is the person who asks.
func (c *Core) MergeTask(ctx context.Context, chat, task string) (s wire.Session, err error) {
	now, err := c.session(ctx, task)
	if err == ErrNotFound {
		return s, notThere{fmt.Errorf("there is no task %s", task)}
	} else if err != nil {
		return s, err
	}
	into := now.Into
	if into == "" {
		if _, _, into, err = c.workshop.Check(ctx, now.Repo, ""); err != nil {
			return s, Refused{err}
		}
		if into == "" {
			return s, refuse("no branch is open in %s, so it is not clear where the work should go", now.Repo)
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		s, err = t.change(task, func(s *sessionRow) error {
			switch {
			case chat != "" && own(chat, s.Session) != nil:
				return own(chat, s.Session)
			case s.Status == wire.Running:
				return refuse("the task %s is still working", s.ID)
			case s.Merged != "":
				return refuse("its work is already in %s", s.Into)
			case s.Branch == "":
				return refuse("the task %s has changed nothing", s.ID)
			}
			s.Into, s.Status, s.landing, s.Error, s.Unfinished, s.Waits, s.clashes = into, wire.Running, true, "", false, "", 0
			t.wake = append(t.wake, task)
			return nil
		})
		if err != nil {
			return err
		}
		return t.leadOn(chat, task)
	})
	return s, err
}
