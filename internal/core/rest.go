package core

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

// A plan that is used up is no failure: hundreds of agents would end halfway through
// their work. They wait, without a program or a place in any queue, and make the same
// step again. The same goes for a service that is too busy, but not for ever.

const (
	mostBusy  = 6                // times in a row, over about an hour
	longLimit = 15 * time.Minute // between two looks at a limit whose end is not known
	spread    = 5 * time.Second  // or all of them ask in the same moment
)

// patience says until when to wait after a failure, or nothing if waiting does not help. With
// tries nobody said that there is room again then.
func patience(failed error, rests int) (until time.Time, tries bool) {
	var e *provider.Error
	if !errors.As(failed, &e) {
		return time.Time{}, false
	}
	now := time.Now()
	soon := 5 * time.Second << min(2*rests, 10) // 5 s, 20 s, 80 s, ...
	switch {
	case e.Kind == provider.Limit && e.Until.After(now):
		return e.Until.Add(rand.N(spread)), false
	case e.Kind == provider.Limit:
		return now.Add(min(soon, longLimit) + rand.N(spread)), true
	case e.Kind == provider.Busy && rests < mostBusy:
		return now.Add(min(soon, 2*longLimit) + rand.N(spread)), true
	}
	return time.Time{}, false
}

// restUntil saves that an agent waits, so clients can say so and a restart does not ask
// the service again.
func (c *Core) restUntil(l *Live, s *sessionRow, until time.Time, tries bool, why error) error {
	s.Rests, s.Tries = until.UnixMilli(), tries
	return c.insist(l, s.ID, func(t *Tx) error {
		_, err := t.change(s.ID, func(now *sessionRow) error {
			if now.Model != s.Model { // the person chose another one in the meantime, which need not wait
				s.Rests = 0
				return nil
			}
			now.Rests, now.Tries, now.Error = s.Rests, s.Tries, why.Error()
			return nil
		})
		return err
	})
}

// rest waits until the time that is saved, if there is one. It ends early with the reason
// for which the agent has to end, and without one if the person chose another model.
func (c *Core) rest(ctx context.Context, s *sessionRow) error {
	if s.Rests == 0 {
		return nil
	}
	news, done := c.listen(s.ID)
	defer done()
	now, err := c.session(context.WithoutCancel(ctx), s.ID) // it can have been before we listened
	if err != nil {
		return err
	}
	s.Rests = now.Rests
	c.hush(s.ID)
	select {
	case <-news:
	case <-time.After(time.Until(time.UnixMilli(s.Rests))):
	case <-ctx.Done():
	}
	if err := c.stir(ctx, s.ID); err != nil {
		return err
	}
	s.Rests = 0
	return c.write(ctx, nil, func(t *Tx) error {
		_, err := t.change(s.ID, func(now *sessionRow) error {
			if now.Status == wire.Running {
				now.Rests, now.Error = 0, ""
			}
			return nil
		})
		return err
	})
}
