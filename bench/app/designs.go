package main

import (
	"bufio"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "swarm/bench/kit"
)

// So many bad designs has app/examples/designs.rs, and Pip is there in its window.
const badDesigns = 22

var designed = image.Rect(0, 0, 260, 260)

// designs gives Pip bad designs, one after the other, in a window without the rest of the app.
func (r *run) designs(pictures string) {
	defer r.end()
	p := r.sit()
	p.all, p.step = pictures, "bad designs"
	began := time.Now()
	good := p.try(p.refusesDesigns)
	if p.all != "" {
		p.keep(p.all, "designs")
	}
	if !good {
		p.keepFailed()
	}
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("designs: the log has a panic: %s", last(p.log("app.log")))
	}
	Number("bad designs, s", time.Since(began).Seconds(), 0)
}

func (p *person) refusesDesigns() {
	log := need(os.Create(p.path("app.log")))
	defer log.Close()
	p.app = p.command(need(filepath.Abs("app/target/release/examples/designs")), "asked")
	p.app.Stderr = log
	in, out := need(p.app.StdinPipe()), need(p.app.StdoutPipe())
	need(0, p.app.Start())
	p.ended = make(chan struct{})
	says := make(chan string, 1)
	go func() {
		for lines := bufio.NewScanner(out); lines.Scan(); {
			says <- lines.Text()
		}
		p.appEnd = p.app.Wait()
		close(p.ended)
	}()

	now := p.look()
	moved, longest := time.Now(), time.Duration(0)
	red := func() int { return now.hots(designed) }
	// moves looks once more, and says whether something moved since the last look.
	moves := func() bool {
		was := now
		now = p.look()
		if now.changed(was, designed) == 0 {
			return false
		}
		longest, moved = max(longest, time.Since(moved)), time.Now()
		return true
	}
	isPip := func(when string) {
		if b, r := now.blues(designed), red(); b < 1000 || r > 100 {
			fail("%s the window does not show Pip: %d dots are blue and %d red", when, b, r)
		}
	}
	answer := ""
	hears := func(what string, each func()) {
		// Compiling is slow on a busy computer, and what is far too slow is given ten seconds.
		for end := time.Now().Add(6 * patience); ; time.Sleep(30 * time.Millisecond) {
			each()
			select {
			case answer = <-says:
				return
			case <-p.ended:
				fail("the window ended by itself (%v): %s", p.appEnd, last(p.log("app.log")))
			default:
			}
			if time.Now().After(end) {
				fail("nothing came back for %s, not even after %v", what, 6*patience)
			}
		}
	}
	hears("the window", func() {})
	p.until("Pip is not in the window", func() bool { return moves() && now.blues(designed) > 1000 })
	moved, longest = time.Now(), 0

	for i := range badDesigns {
		p.before = now
		need(fmt.Fprintln(in))
		hears(fmt.Sprintf("design %d", i+1), func() { moves(); isPip(fmt.Sprintf("while design %d is tried", i+1)) })
		part := strings.SplitN(answer, "\t", 3)
		if len(part) < 3 || part[0] != "refused" {
			fail("design %d was not refused with its reason: %s", i+1, answer)
		}
		for range 2 { // the first can have been drawn before the answer
			p.until("Pip does not move any more after the design \""+part[1]+"\"", moves)
			isPip("after the design \"" + part[1] + "\"")
		}
	}
	Number("bad designs: Pip stood still at most, ms", float64(longest.Milliseconds()), 0)

	need(fmt.Fprintln(in))
	hears("a good design", func() {})
	if !strings.HasPrefix(answer, "good\t") || !strings.HasSuffix(answer, "\t") {
		fail("after the bad designs a good one is not taken, or there are more than %d: %s", badDesigns, answer)
	}
	p.until("a good design is not in the window", func() bool { moves(); return red() > 1000 && now.blues(designed) < 100 })
	in.Close()
	select {
	case <-p.ended:
	case <-time.After(patience):
		fail("the window does not close")
	}
}

// hots is how many dots are far more red than blue: nothing in Pip is.
func (p *picture) hots(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if c := p.dots[i]; int(c>>16&255) > int(c&255)+90 {
			n++
		}
	})
	return
}
