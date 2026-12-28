package work

import (
	"context"
	"fmt"
	"runtime"
	"slices"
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
// without it programs die. Processors that the check of a commit keeps busy hold up nobody.
type turns struct {
	always int
	most   int
	look   func() (memory, processors bool) // whether there is room

	mu    sync.Mutex
	runs  map[*turn]bool // those that have a turn
	line  []*turn        // the longest wait first
	asks  bool           // somebody looks for room for them
	check bool           // a commit is checked beside them, which holds none of the turns
	held  bool           // nobody begins, as a check has the computer for itself. See alone.go
	idle  chan struct{}  // closed when none runs any more, if somebody waits for that
}

type turn struct {
	turn  chan struct{} // closed when it is its turn
	asked time.Time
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
	return &turns{runs: map[*turn]bool{}, always: max(2, n/4), most: max(8, 4*n), look: func() (memory, processors bool) {
		c := m.Look()
		return c.Memory != nil && float64(*c.Memory-*c.MemoryUsed) > freeLeast*float64(*c.Memory), c.CPU != nil && *c.CPU < busyMost
	}}
}

// take waits for a turn. done gives it back.
func (t *turns) take(ctx context.Context) (done func(), err error) { return t.since(ctx, time.Now()) }

// since is take for somebody who waits since then, also in the Swarm before this one: they come
// before those who asked later.
func (t *turns) since(ctx context.Context, asked time.Time) (done func(), err error) {
	mine := &turn{turn: make(chan struct{}), asked: asked}
	done = func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.end(mine)
	}
	t.mu.Lock()
	if len(t.runs) < t.always && !t.held {
		t.begin(mine)
		t.mu.Unlock()
		return done, nil
	}
	at := slices.IndexFunc(t.line, func(o *turn) bool { return o.asked.After(asked) })
	if at < 0 {
		at = len(t.line)
	}
	t.line = slices.Insert(t.line, at, mine)
	if !t.asks {
		t.asks = true
		go t.serve()
	}
	t.mu.Unlock()
	select {
	case <-mine.turn:
		return done, nil
	case <-ctx.Done():
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if i := slices.Index(t.line, mine); i >= 0 {
		t.line = slices.Delete(t.line, i, i+1)
	} else {
		t.end(mine) // it got its turn just now
	}
	return nil, context.Cause(ctx)
}

// why says what those in the line wait for, and whether that is known to take long.
func (t *turns) why() (what string, long bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.held {
		return "the check of a commit, which is done without other commands beside it", true
	}
	return fmt.Sprintf("room on this computer, where %d other commands run", len(t.runs)), false
}

func (t *turns) end(c *turn) { // mu is held, as in the next three
	delete(t.runs, c)
	t.next()
}

// next lets those run who always can.
func (t *turns) next() {
	if t.held {
		return
	}
	for len(t.line) > 0 && len(t.runs) < t.always {
		t.first()
	}
	if len(t.runs) == 0 && t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
}

func (t *turns) first() {
	c := t.line[0]
	t.line = t.line[1:]
	t.begin(c)
}

func (t *turns) begin(c *turn) {
	close(c.turn)
	t.runs[c] = true
}

// serve lets one more run whenever there is room, until nobody waits.
func (t *turns) serve() {
	for {
		time.Sleep(between)
		memory, processors := t.look()
		t.mu.Lock()
		if len(t.line) > 0 && !t.held && len(t.runs) < t.most && memory && (processors || t.check || time.Since(t.line[0].asked) > patience) {
			t.first()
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
	return max(len(t.runs)+t.always, keepOpen*t.always)
}
