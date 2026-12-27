package kit

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// clock is for what has a limit in time. It stands still while this program, or one that it
// started, could go on and gets no processor, because others have them: Linux counts that for
// each thread. So the answer is the same beside other work. What the product does itself still
// counts in full: its work, and all that it waits for, such as a lock, a timer or the disk.
//
// How long a thread had to wait is known when it is over, so a wait is noted as the time before
// that. When several threads wait at the same time, that time counts once.
//
// The disk is shared too, and Swarm answers only when the disk has what it wrote. So the clock
// has a file of its own beside Swarm's and writes a little to it again and again. That takes 1 or
// 2 ms. While it takes more than usual, others hold the disk, and the clock stands still.
type clock struct {
	mu    sync.Mutex
	mine  map[string]bool  // its own threads: that these wait says nothing about the product
	had   map[string]int64 // how long each thread has waited in all, in ns
	waits []span           // in order, and none touches another
	ended bool
	saw   time.Time     // when it looked last
	still chan struct{} // closed when the last write has ended
}

type span struct{ from, to int64 } // µs since 1970

const (
	look  = 5 * time.Millisecond // how often it looks
	usual = 2 * time.Millisecond // for a small write
)

func newClock() *clock {
	c := &clock{had: map[string]int64{}, mine: map[string]bool{}, still: make(chan struct{})}
	c.see()
	c.waits = nil // that was before
	go c.disk()
	go func() {
		c.apart()
		for {
			began := time.Now()
			c.mu.Lock()
			ended := c.ended
			c.see()
			c.mu.Unlock()
			if ended {
				return
			}
			time.Sleep(max(look, 10*time.Since(began))) // with many programs it takes longer, and must not be in their way
		}
	}()
	return c
}

func (c *clock) end() {
	c.mu.Lock()
	c.see()
	c.ended = true
	c.mu.Unlock()
	<-c.still
}

// see notes what was waited since the last time.
func (c *clock) see() {
	if c.ended {
		return
	}
	c.saw = time.Now()
	var seen []span
	list := []int{os.Getpid()}
	for i := 0; i < len(list); i++ {
		dir := fmt.Sprintf("/proc/%d/task/", list[i])
		threads, _ := os.ReadDir(dir)
		for _, t := range threads {
			if c.mine[t.Name()] {
				continue
			}
			name := dir + t.Name()
			b, _ := os.ReadFile(name + "/schedstat") // empty for one that has ended
			now := time.Now().UnixMicro()
			if f := strings.Fields(string(b)); len(f) > 1 {
				all, _ := strconv.ParseInt(f[1], 10, 64)
				if before := c.had[name]; all > before {
					seen = append(seen, span{now - (all-before)/1000, now})
				}
				c.had[name] = all
			}
			b, _ = os.ReadFile(name + "/children")
			for _, p := range strings.Fields(string(b)) {
				pid, _ := strconv.Atoi(p)
				list = append(list, pid)
			}
		}
	}
	c.note(seen)
}

// apart gives this goroutine a thread that is not measured, which ends with it.
func (c *clock) apart() {
	runtime.LockOSThread()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mine[strconv.Itoa(syscall.Gettid())] = true
}

// disk writes until the clock has ended.
func (c *clock) disk() {
	defer close(c.still)
	c.apart()
	f := Must(os.CreateTemp("", "swarm-disk"))
	defer os.Remove(f.Name())
	defer f.Close()
	for ended := false; !ended; {
		began := time.Now()
		Must(f.WriteAt(make([]byte, 4096), 0))
		Must(0, syscall.Fdatasync(int(f.Fd())))
		c.mu.Lock()
		if ended = c.ended; time.Since(began) > usual {
			c.note([]span{{began.Add(usual).UnixMicro(), time.Now().UnixMicro()}})
		}
		c.mu.Unlock()
		if time.Since(began) < 2*usual { // else it goes on at once, to see all of it
			time.Sleep(2 * look)
		}
	}
}

func (c *clock) note(seen []span) {
	slices.SortFunc(seen, func(a, b span) int { return int(a.from - b.from) })
	for _, s := range seen {
		i, _ := slices.BinarySearchFunc(c.waits, s.from, func(w span, at int64) int { return int(w.to - at) })
		n := i
		for ; n < len(c.waits) && c.waits[n].from <= s.to; n++ {
			s.from, s.to = min(s.from, c.waits[n].from), max(s.to, c.waits[n].to)
		}
		c.waits = slices.Replace(c.waits, i, n, s)
	}
}

func (c *clock) between(a, b int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.see()
	all := b - a
	i, _ := slices.BinarySearchFunc(c.waits, a, func(w span, a int64) int { return int(w.to - a) })
	for ; i < len(c.waits) && c.waits[i].from < b; i++ {
		all -= max(0, min(b, c.waits[i].to)-max(a, c.waits[i].from))
	}
	return all
}

var own atomic.Pointer[clock]

// Clock starts the clock for what is noted with Since until end is called. It belongs inside Quiet,
// and only in a part that was seen to fail with it when Swarm is slower, alone and beside other work.
func Clock() (end func()) {
	c := newClock()
	own.Store(c)
	return c.end
}

// Took is from when until when something took. What happens often is noted like this, and the clock
// is asked when it has ended: that others held something up is sometimes known only a moment later.
type Took struct{ From, To time.Time }

// MS is how long that was by the clock.
func (t Took) MS() float64 {
	return float64(own.Load().between(t.From.UnixMicro(), t.To.UnixMicro())) / 1000
}

// Since is what took from then until now. The clock looks at once, because it knows best when a wait
// was if it looks right after it.
func Since(from time.Time) Took {
	t, c := Took{from, time.Now()}, own.Load()
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.saw) > time.Millisecond {
		c.see()
	}
	return t
}

// P99Of is P99 of what was noted.
func P99Of(list []Took) float64 {
	d := make([]float64, len(list))
	for i, t := range list {
		d[i] = t.MS()
	}
	return P99(d)
}
