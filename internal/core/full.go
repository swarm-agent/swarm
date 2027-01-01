package core

import (
	"context"
	"log"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// How full the model of a session is and where its conversation was made shorter, for the person to see. What Swarm itself
// does about it is in shorter.go, and nothing here has a say in that.

// shortensAt is from how many tokens on Swarm makes a conversation shorter.
func shortensAt(holds int64) int64 { return holds * 8 / 10 }

// filled is what an answer of a model said of how full it is. holds is Model.Context.
func filled(r provider.Reply, model string, holds int64) wire.Context {
	now := wire.Context{Used: r.Used, Holds: r.Holds, Shortens: r.Shortens}
	if r.Holds == 0 && r.Shortens == 0 && holds > 0 {
		now.Holds, now.Shortens, now.By = holds, shortensAt(holds), wire.BySwarm
	} else if r.Shortens > 0 {
		now.By, _, _ = strings.Cut(model, "/")
	}
	return now
}

// fills takes that over. The model is still the same one, so what the answer did not say of its size is as before.
func (s *sessionRow) fills(now wire.Context) {
	if old := s.Context; old != nil {
		if now.Holds == 0 {
			now.Holds = old.Holds
		}
		if now.Shortens == 0 {
			now.Shortens, now.By = old.Shortens, old.By
		}
	}
	if s.Context = &now; now == (wire.Context{}) {
		s.Context = nil
	}
}

func (s *sessionRow) setShortening(on bool) {
	if s.Context == nil {
		if !on {
			return
		}
		s.Context = &wire.Context{}
	}
	if s.Context.Shortening = on; *s.Context == (wire.Context{}) {
		s.Context = nil
	}
}

// shortening tells clients that a conversation is made shorter now, or no longer.
func (c *Core) shortening(id string, on bool) {
	err := c.insist(nil, id, func(t *Tx) error {
		_, err := t.change(id, func(s *sessionRow) error {
			s.setShortening(on && s.Status == wire.Running)
			return nil
		})
		return err
	})
	if err != nil && err != ErrClosed {
		log.Printf("session %s: %v", id, err)
	}
}

// shortened notes that this was done before the answer of a step. How much the model still has is known after that answer.
// Without tokens, those count that the last answer had.
func (t *Tx) shortened(s *sessionRow, step int, by string, tokens int64) error {
	if s.Context != nil {
		if tokens == 0 {
			tokens = s.Context.Used
		}
		s.Context.Used = 0
	}
	s.setShortening(false)
	m := wire.Shortened{Session: s.ID, Step: step, At: t.now, By: by, Tokens: tokens}
	// A step can need it more than once, and is made again after a kill. It is one place for the person.
	if err := t.row(`insert into shortened values(?,?,?,?,?) on conflict do update set at=excluded.at, by=excluded.by,
		tokens=case when tokens>0 then tokens else excluded.tokens end returning tokens`, m.Session, m.Step, m.At, m.By, m.Tokens).Scan(&m.Tokens); err != nil {
		return err
	}
	return t.event(wire.Event{Shortened: &m})
}

// Shortened lists where a conversation was made shorter for the model, oldest first.
func (c *Core) Shortened(ctx context.Context, id string) ([]wire.Shortened, error) {
	if _, err := c.session(ctx, id); err != nil {
		return nil, err
	}
	rows, err := c.r.QueryContext(ctx, "select session,step,at,by,tokens from shortened where session=? order by step", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Shortened{}
	for rows.Next() {
		var m wire.Shortened
		if err := rows.Scan(&m.Session, &m.Step, &m.At, &m.By, &m.Tokens); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}
