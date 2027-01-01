// Package computer says how busy the computer is that Swarm runs on.
package computer

import (
	"os"
	"runtime"
	"sync"
	"time"

	"swarm/wire"
)

// Meter measures the processors from one look to the next.
type Meter struct {
	mu        sync.Mutex
	at        time.Time
	busy, all uint64
	last      *float64
}

func NewMeter() *Meter {
	m := &Meter{at: time.Now()}
	m.busy, m.all, _ = ticks()
	return m
}

// Look says what is known. What this system does not tell is left out.
func (m *Meter) Look() wire.Computer {
	name, _ := os.Hostname()
	c := wire.Computer{Name: name, System: runtime.GOOS, Cores: runtime.NumCPU()}
	if all, used, ok := memory(); ok {
		c.Memory, c.MemoryUsed = &all, &used
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Several clients can ask at once; over a very short time the number means little.
	if m.last == nil || time.Since(m.at) > 500*time.Millisecond {
		if busy, all, ok := ticks(); ok && all > m.all {
			part := float64(busy-min(busy, m.busy)) / float64(all-m.all)
			m.last, m.at, m.busy, m.all = &part, time.Now(), busy, all
		}
	}
	c.CPU = m.last
	return c
}
