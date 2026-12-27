package work

import (
	"context"
	"net"
	"time"
)

// A check of a commit can measure time, and commands of agents beside it make it late. So it
// can have the computer for itself: then those that run come to their end, and new ones wait
// for their turn until it is over. Nothing is cut off, and the time that a command may take
// begins only with its turn. What only looks or edits needs no turn, so it also runs beside
// such a check.

// Turn waits for a turn, like a command of an agent does. beside says whether any of those ran
// at the same time since then.
func (w *Workshop) Turn(ctx context.Context) (done func(), beside func() bool, err error) {
	t := w.turns
	if done, err = t.take(ctx); err != nil {
		return nil, nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	others, begun := t.runs > 1 || t.light > 0, t.begun
	return done, func() bool {
		t.mu.Lock()
		defer t.mu.Unlock()
		return others || t.begun != begun
	}, nil
}

// Alone waits until no command of an agent has a turn, and gives nobody one until done is
// called. It is for one at a time.
func (w *Workshop) Alone(ctx context.Context) (done func(), err error) {
	t := w.turns
	t.mu.Lock()
	still := make(chan struct{})
	t.still = still
	if t.runs == 0 {
		close(still)
	}
	t.mu.Unlock()
	done = func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.still = nil
		t.next()
	}
	select {
	case <-still:
	case <-ctx.Done():
		done()
		return nil, context.Cause(ctx)
	}
	// Copies that are made small or deleted keep the disk busy too.
	for late := time.After(goTime); ; {
		w.mu.Lock()
		going, gone := w.going, w.gone
		w.mu.Unlock()
		if going == 0 {
			return done, nil
		}
		select {
		case <-gone:
		case <-late: // it is not worth more
			return done, nil
		case <-ctx.Done():
			done()
			return nil, context.Cause(ctx)
		}
	}
}

// Take waits for a turn for something heavy that is no command of an agent.
func (w *Workshop) Take(ctx context.Context) (done func(), err error) { return w.turns.take(ctx) }

// Asks says whether it is a command of an agent that talks through this connection.
func (w *Workshop) Asks(c net.Conn) bool { return w.runner.Asks(c) }
