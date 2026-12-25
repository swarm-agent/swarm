package work

import (
	"context"
	"runtime"
	"sync"
	"time"

	"swarm/internal/computer"
)

// turns decides when a command can run. A few always can. More begin as long as the
// computer has room, one after another, so that each shows how much it takes before the
// next one begins. Commands that only wait, such as for a server, hold up nobody.
type turns struct {
	always int
	most   int
	look   func() (room bool)

	mu   sync.Mutex
	runs int
	line []chan struct{} // who waits, the longest wait first
	asks bool            // somebody looks for room for them
}

const (
	between   = 200 * time.Millisecond // two commands that begin beyond those that always can
	busyMost  = 0.8                    // of the processors
	freeLeast = 0.25                   // of the memory: what one command can take at most
)

func newTurns() *turns {
	m := computer.NewMeter()
	n := runtime.NumCPU()
	return &turns{always: max(2, n/4), most: max(8, 4*n), look: func() bool {
		c := m.Look()
		return c.CPU != nil && *c.CPU < busyMost && c.Memory != nil && float64(*c.Memory-*c.MemoryUsed) > freeLeast*float64(*c.Memory)
	}}
}

// take waits for a turn. done gives it back.
func (t *turns) take(ctx context.Context) (done func(), err error) {
	t.mu.Lock()
	if t.runs < t.always {
		t.runs++
		t.mu.Unlock()
		return t.done, nil
	}
	mine := make(chan struct{})
	t.line = append(t.line, mine)
	if !t.asks {
		t.asks = true
		go t.serve()
	}
	t.mu.Unlock()
	select {
	case <-mine:
		return t.done, nil
	case <-ctx.Done():
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, w := range t.line {
		if w == mine {
			t.line = append(t.line[:i], t.line[i+1:]...)
			return nil, context.Cause(ctx)
		}
	}
	t.runs-- // it got its turn just now
	t.next()
	return nil, context.Cause(ctx)
}

func (t *turns) done() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.runs--
	t.next()
}

// next lets those run who always can.
func (t *turns) next() {
	for len(t.line) > 0 && t.runs < t.always {
		t.begin()
	}
}

func (t *turns) begin() {
	close(t.line[0])
	t.line = t.line[1:]
	t.runs++
}

// serve lets one more run whenever there is room, until nobody waits.
func (t *turns) serve() {
	for {
		time.Sleep(between)
		room := t.look()
		t.mu.Lock()
		if room && len(t.line) > 0 && t.runs < t.most {
			t.begin()
		}
		if len(t.line) == 0 {
			t.asks = false
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
	}
}

// some is how many run now, or could at any time.
func (t *turns) some() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return max(t.runs, t.always)
}
