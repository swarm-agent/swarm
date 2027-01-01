package afar

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// waits is how long something is sent again after a connection broke in the middle of it. It has a key, so it happens once.
const waits = 30 * time.Second

// Seen says how far each computer is known, by its ID, to be kept with what the person says now. A computer that has not
// answered yet has nothing there.
func (f *Far) Seen() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.all) == 0 {
		return ""
	}
	last := map[string]int64{}
	for _, p := range f.all {
		if p.seen != nil {
			last[p.look.ID] = p.seen.last
		}
	}
	b, _ := json.Marshal(last)
	return string(b)
}

func (f *Far) place(id string) (p *place, there *client.Client) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.all, func(p *place) bool { return p.look.ID == id && !p.look.Gone })
	if i < 0 {
		return nil, nil
	}
	if p = f.all[i]; p.look.To != nil {
		there = client.Over(p.look.To)
	}
	return p, there
}

// does sends something until there is an answer. If there is none in time, it is not known whether it was done.
func (f *Far) does(ctx context.Context, c Computer, send func(context.Context, *client.Client) error) error {
	if c.Old {
		return fmt.Errorf("%s needs a newer Swarm for this: the person has to update it", c.Name)
	}
	sent, end := false, time.Now().Add(waits)
	for {
		if p, there := f.place(c.ID); p == nil {
			end = time.Now() // the person took it off the list
		} else if there != nil {
			in, over := context.WithTimeout(ctx, answers)
			err := send(in, there)
			over()
			if err == nil {
				return nil
			}
			if no := (*client.Refused)(nil); errors.As(err, &no) {
				if no.Code == 404 && strings.HasPrefix(no.Reason, "POST ") { // it knows no such request
					return fmt.Errorf("%s needs a newer Swarm for this: the person has to update it. Nothing was done", c.Name)
				}
				return fmt.Errorf("Swarm on %s refused it: %s", c.Name, no.Reason)
			}
			sent = true
		}
		if !sent {
			return fmt.Errorf("%s does not answer now, so nothing was done there", c.Name)
		}
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			end = time.Now()
		}
		if !time.Now().Before(end) {
			return fmt.Errorf("the connection to %s broke in the middle of this, so it is not known whether it was done. Look there before you do it again", c.Name)
		}
	}
}

// knows notes a thread as it is now, before the news of it arrives.
func (f *Far) knows(c Computer, s wire.Session) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.all {
		if p.look.ID == c.ID && p.seen != nil && p.seen.sessions[s.ID].Updated <= s.Updated {
			p.seen.sessions[s.ID] = s
		}
	}
}

func (f *Far) Start(ctx context.Context, c Computer, in wire.AfarThread) (s wire.Session, err error) {
	in.Key = rand.Text()
	if err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		s, err = client.Afar{C: there}.Start(ctx, in)
		return err
	}); err == nil {
		f.knows(c, s)
	}
	return
}

func (f *Far) Arrange(ctx context.Context, c Computer, in wire.AfarArrange) (list []wire.Arranged, err error) {
	err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		list, err = client.Afar{C: there}.Arrange(ctx, in)
		return err
	})
	return
}

func (f *Far) AddGoal(ctx context.Context, c Computer, in wire.AfarGoal) (g wire.Goal, err error) {
	in.Goal.Key = rand.Text()
	if err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		g, err = client.Afar{C: there}.AddGoal(ctx, in)
		return err
	}); err == nil {
		f.wanted(c, g)
	}
	return
}

// ChangeGoal needs no key: the same change twice is that change.
func (f *Far) ChangeGoal(ctx context.Context, c Computer, id string, in wire.AfarGoalChange) (g wire.Goal, err error) {
	if err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		g, err = client.Afar{C: there}.ChangeGoal(ctx, id, in)
		return err
	}); err == nil {
		f.wanted(c, g)
	}
	return
}

// wanted is knows for a goal.
func (f *Far) wanted(c Computer, g wire.Goal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.all {
		if p.look.ID == c.ID && p.seen != nil && !slices.ContainsFunc(p.seen.goals, func(o wire.Goal) bool { return o.ID == g.ID && o.Updated > g.Updated }) {
			p.seen.take(wire.Event{Goal: &g})
		}
	}
}

func (f *Far) Write(ctx context.Context, c Computer, thread string, in wire.AfarMessage) error {
	in.Key = rand.Text()
	return f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		_, err := client.Afar{C: there}.Write(ctx, thread, in)
		return err
	})
}

func (f *Far) Stop(ctx context.Context, c Computer, thread string, a wire.Afar) (s wire.Session, err error) {
	err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		s, err = client.Afar{C: there}.Stop(ctx, thread, a)
		return err
	})
	return
}

func (f *Far) Lead(ctx context.Context, c Computer, thread string, a wire.Afar) (s wire.Session, err error) {
	err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		s, err = client.Afar{C: there}.Lead(ctx, thread, a)
		return err
	})
	return
}

// Answer has a key in its answer, and to pass a question on twice is to do it once.
func (f *Far) Answer(ctx context.Context, c Computer, question string, in wire.AfarAnswer) (q wire.Question, err error) {
	err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		q, err = client.Afar{C: there}.Answer(ctx, question, in)
		return err
	})
	return
}

func (f *Far) Pass(ctx context.Context, c Computer, question string, a wire.Afar) (q wire.Question, err error) {
	err = f.does(ctx, c, func(ctx context.Context, there *client.Client) error {
		q, err = client.Afar{C: there}.Pass(ctx, question, a)
		return err
	})
	return
}
