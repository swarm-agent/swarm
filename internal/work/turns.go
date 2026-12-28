package work

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"slices"
	"sync"
	"time"

	"swarm/internal/computer"

	"swarm/internal/run"
)

// turns decides when a command can run. A few always can. More begin as long as the
// computer has room, one after another, so that each shows how much it takes before the
// next one begins. Commands that only wait, such as for a server, hold up nobody.
//
// Full processors only make everything slower, and a long build can keep them full for an
// hour. So nobody waits long for them, as most commands are short. Memory is different:
// without it programs die. The check of a commit runs beside the commands, comes after them for
// the processors and the disk, and holds none of the turns: see Beside.
type turns struct {
	always int
	most   int
	look   func() (memory, processors bool) // whether there is room

	mu    sync.Mutex
	runs  map[*turn]bool // those that have a turn
	line  []*turn        // the longest wait first
	asks  bool           // somebody looks for room for them
	check bool           // a commit is checked beside them, so busy processors say nothing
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

	// The most that a check waits for memory. Commands of agents wait for it no longer either:
	// some of them always run.
	memoryTime = 2 * time.Minute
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
	if len(t.runs) < t.always {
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
	return fmt.Sprintf("room on this computer, where %d other commands run", len(t.runs)), false
}

func (t *turns) end(c *turn) { // mu is held, as in the next three
	delete(t.runs, c)
	t.next()
}

// next lets those run who always can.
func (t *turns) next() {
	for len(t.line) > 0 && len(t.runs) < t.always {
		t.first()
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
		if len(t.line) > 0 && len(t.runs) < t.most && memory && (processors || t.check || time.Since(t.line[0].asked) > patience) {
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

// Beside lets the check of a commit begin beside the commands of agents, once there is memory for it. Nobody
// ever waits for a check.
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
	t.checks(true)
	return func() { t.checks(false) }, nil
}

func (t *turns) checks(now bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.check = now
}

// Take waits for a turn for something heavy that is no command of an agent.
func (w *Workshop) Take(ctx context.Context) (done func(), err error) { return w.turns.take(ctx) }

// Asks says whether it is a command of an agent that talks through this connection.
func (w *Workshop) Asks(c net.Conn) bool { return w.runner.Asks(c) }

// Runner is for other programs that end with Swarm. Asks knows them too.
func (w *Workshop) Runner() *run.Runner { return w.runner }
