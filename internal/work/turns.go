package work

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"

	"swarm/internal/computer"
)

// turns decides when a command can run. A few always can. More begin as long as the
// computer has room, one after another, so that each shows how much it takes before the
// next one begins. Commands that only wait, such as for a server, hold up nobody.
//
// Full processors only make everything slower, and a long build can keep them full for an
// hour. So nobody waits long for them, as most commands are short. Memory is different:
// without it programs die.
type turns struct {
	always int
	most   int
	look   func() (memory, processors bool) // whether there is room

	mu    sync.Mutex
	runs  int
	begun int           // since Swarm started, also those that need no turn
	light int           // that run now and need no turn
	line  []waiter      // the longest wait first
	asks  bool          // somebody looks for room for them
	still chan struct{} // while nobody begins; it is closed when nobody runs any more. See alone.go
}

type waiter struct {
	turn  chan struct{}
	since time.Time
}

const (
	between   = 200 * time.Millisecond // two commands that begin beyond those that always can
	patience  = 3 * time.Second        // with processors that are busy
	busyMost  = 0.6                    // of the processors: commands never get more than 0.75
	freeLeast = 0.25                   // of the memory: what one command can take at most
)

func newTurns() *turns {
	m := computer.NewMeter()
	n := runtime.NumCPU()
	return &turns{always: max(2, n/4), most: max(8, 4*n), look: func() (memory, processors bool) {
		c := m.Look()
		return c.Memory != nil && float64(*c.Memory-*c.MemoryUsed) > freeLeast*float64(*c.Memory), c.CPU != nil && *c.CPU < busyMost
	}}
}

// take waits for a turn. done gives it back.
func (t *turns) take(ctx context.Context) (done func(), err error) {
	t.mu.Lock()
	if t.runs < t.always && t.still == nil {
		t.runs++
		t.begun++
		t.mu.Unlock()
		return t.done, nil
	}
	mine := make(chan struct{})
	t.line = append(t.line, waiter{mine, time.Now()})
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
		if w.turn == mine {
			t.line = append(t.line[:i], t.line[i+1:]...)
			return nil, context.Cause(ctx)
		}
	}
	t.runs-- // it got its turn just now
	t.next()
	return nil, context.Cause(ctx)
}

// pass counts a command that only looks or edits. It waits for nobody.
func (t *turns) pass() (done func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.light++
	t.begun++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.light--
	}
}

// why says what those in the line wait for, and whether that is known to take long.
func (t *turns) why() (what string, long bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.still != nil {
		return "the check of a commit, which is done without other commands beside it", true
	}
	return fmt.Sprintf("room on this computer, where %d other commands run", t.runs), false
}

func (t *turns) done() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.runs--
	t.next()
}

// next lets those run who always can.
func (t *turns) next() {
	if t.still != nil {
		if t.runs == 0 {
			close(t.still)
		}
		return
	}
	for len(t.line) > 0 && t.runs < t.always {
		t.begin()
	}
}

func (t *turns) begin() {
	close(t.line[0].turn)
	t.line = t.line[1:]
	t.runs++
	t.begun++
}

// serve lets one more run whenever there is room, until nobody waits.
func (t *turns) serve() {
	for {
		time.Sleep(between)
		memory, processors := t.look()
		t.mu.Lock()
		if len(t.line) > 0 && t.still == nil && t.runs < t.most && memory && (processors || time.Since(t.line[0].since) > patience) {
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

// open is how many full copies are worth their room on the disk: those in use, and some
// that are likely to be used again soon.
func (t *turns) open() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return max(t.runs+t.always, keepOpen*t.always)
}
