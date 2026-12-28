package work

import (
	"context"
	"net"
	"time"
)

// A check of a commit runs beside the commands of agents and holds none of their turns. It can
// measure time, and they can make it late. So for what failed it can have the computer for itself:
// then new commands wait for their turn until it is over. What only looks or edits needs no turn,
// so it also runs beside such a check.
//
// Nobody waits before it can begin. One command can run for half an hour, or do nothing but
// sleep, and all others would stand behind it. So the check waits for a moment in which none runs, and
// takes that. If there is none for long, it runs beside them once more.

// memoryTime is the most that a check waits for memory. Commands of agents wait for it no longer
// either: some of them always run.
const memoryTime = 2 * time.Minute

// Beside lets a check begin beside the commands of agents, once there is memory for it.
func (w *Workshop) Beside(ctx context.Context) (done func(), err error) {
	t := w.turns
	for late := time.Now().Add(memoryTime); time.Now().Before(late); {
		if memory, _ := t.look(); memory {
			break
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.check = true
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.check = false
	}, nil
}

// Alone waits for a moment in which no command of an agent has a turn, and then gives nobody one
// until done is called. Until that moment all of them go on. If it does not come in the time most,
// the check begins beside them, and alone is false. It is for one at a time.
func (w *Workshop) Alone(ctx context.Context, most time.Duration) (done func(), alone bool, err error) {
	for late := time.After(most); ; {
		w.mu.Lock()
		going, change := w.going, w.gone // copies that are made small or deleted keep the disk busy too
		w.mu.Unlock()
		if going == 0 {
			if done, change = w.turns.hold(); done != nil {
				return done, true, nil
			}
		}
		select {
		case <-change:
		case <-late:
			done, err = w.Beside(ctx)
			return done, false, err
		case <-ctx.Done():
			return nil, false, context.Cause(ctx)
		}
	}
}

// hold gives nobody a turn until free is called, if nobody has one now. Otherwise it changes
// nothing, and idle is closed when it is worth another try.
func (t *turns) hold() (free func(), idle chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.runs) > 0 {
		if t.idle == nil {
			t.idle = make(chan struct{})
		}
		return nil, t.idle
	}
	t.held = true
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.held = false
		t.next()
	}, nil
}

// Take waits for a turn for something heavy that is no command of an agent.
func (w *Workshop) Take(ctx context.Context) (done func(), err error) { return w.turns.take(ctx) }

// Asks says whether it is a command of an agent that talks through this connection.
func (w *Workshop) Asks(c net.Conn) bool { return w.runner.Asks(c) }
