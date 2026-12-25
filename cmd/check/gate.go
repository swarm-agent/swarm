package main

import (
	"io"
	"net"
	"sync"
	"syscall"
	"time"
)

// gate lets all that tests only correctness run at the same time, and all that measures run
// alone. First everything begins and goes as far as it can without measuring. When nothing
// works any more, those that wait to measure do it one after the other. What they still
// have to look at afterwards comes last, at the same time again.
type gate struct {
	mu      sync.Mutex
	change  *sync.Cond
	most    int  // how many can work at the same time
	fresh   int  // have not begun
	working int  // do something that is not measured
	asking  int  // wait to be alone
	quiet   bool // one is alone
	written bool // others have worked since the disk was last given time
}

type state int

const (
	rests state = iota // it has not begun, has ended, or waits
	works
	measures
)

// turn is what one of them has of the gate.
type turn struct {
	g     *gate
	state state
	dead  bool // its program has ended
	used  time.Duration
	alone time.Duration // how much of that it was alone
	since time.Time
}

func newGate(most, fresh int) *gate {
	g := &gate{most: most, fresh: fresh}
	g.change = sync.NewCond(&g.mu)
	return g
}

// to goes over into another state. The gate is locked.
func (t *turn) to(s state) {
	switch t.state {
	case works:
		t.g.working--
	case measures:
		t.g.quiet = false
		t.alone += time.Since(t.since)
	}
	if t.state != rests {
		t.used += time.Since(t.since)
	}
	switch s {
	case works:
		t.g.working++
		t.g.written = true
	case measures:
		t.g.quiet = true
	}
	t.state, t.since = s, time.Now()
	t.g.change.Broadcast()
}

// begin waits for a place among those that work.
func (g *gate) begin() *turn {
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.quiet || g.working >= g.most {
		g.change.Wait()
	}
	g.fresh--
	t := &turn{g: g}
	t.to(works)
	return t
}

// measure waits until nothing else works.
func (t *turn) measure() {
	g := t.g
	g.mu.Lock()
	t.to(rests)
	g.asking++
	for !t.dead && (g.quiet || g.working > 0 || g.fresh > 0) {
		g.change.Wait()
	}
	g.asking--
	g.change.Broadcast()
	if t.dead {
		g.mu.Unlock()
		return
	}
	t.to(measures)
	written := g.written
	g.written = false
	g.mu.Unlock()
	if written {
		syscall.Sync() // what the others wrote is not its fault
	}
}

// again lets the others go on, and waits until nobody wants to be alone.
func (t *turn) again() {
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	t.to(rests)
	for !t.dead && (g.quiet || g.asking > 0 || g.working >= g.most) {
		g.change.Wait()
	}
	if !t.dead {
		t.to(works)
	}
}

func (t *turn) end() {
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	t.dead = true
	t.to(rests)
}

// over says whether it has worked for longer than this. Waiting does not count.
func (t *turn) over(most time.Duration) func() bool {
	return func() bool {
		t.g.mu.Lock()
		defer t.g.mu.Unlock()
		if t.state == rests {
			return t.used > most
		}
		return t.used+time.Since(t.since) > most
	}
}

// listen answers kit.Quiet of one benchmark, through a socket of its own.
func (t *turn) listen(name string) (stop func(), err error) {
	l, err := net.Listen("unix", name)
	if err != nil {
		return nil, err
	}
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		what := make([]byte, 1)
		for {
			if _, err := io.ReadFull(conn, what); err != nil {
				return
			}
			if what[0] == 'q' {
				t.measure()
			} else {
				t.again()
			}
			if _, err := conn.Write(what); err != nil {
				return
			}
		}
	}()
	return func() { l.Close() }, nil
}
