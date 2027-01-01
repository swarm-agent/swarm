package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A real model can answer wrong although nothing is wrong with Swarm, and right although something is. So each test with one has to
// be right twice. If the model slips once, the test has to be right four more times. A second slip is a failure, and so is anything else at once.
const (
	usual = 2
	more  = 4
)

// again says whether the test is one of these.
func (t test) again() bool {
	return slices.Contains([]string{"google", "openai", "openrouter", "fireworks"}, t.provider)
}

// slip is why a test failed if only the model answered wrong, n times: in the exact line, or about the picture and the PDF.
type slip struct {
	error
	n int
}

// tally is how a test went so far.
type tally struct {
	test
	runs, slips int
	wrong       []string // the slips
	took        time.Duration
	why         error // it did not pass
}

// over says whether nothing more has to be tried.
func (t *tally) over() bool {
	switch {
	case t.why != nil:
		return true
	case !t.again():
		return t.runs == 1
	case t.slips > 0:
		return t.runs == usual+more
	}
	return t.runs == usual
}

// once runs the test one time, and gives what it printed.
func (t *tally) once(ctx context.Context, r *release) string {
	began := time.Now()
	t.runs++
	out, why := r.try(ctx, t.test, t.runs)
	took := time.Since(began)
	t.took += took
	if ctx.Err() != nil {
		why = unknown("it was interrupted")
	}
	how := "right"
	var s slip
	switch {
	case why == nil:
	case t.again() && errors.As(why, &s):
		how = "the model slipped"
		t.slips += s.n
		if t.wrong = append(t.wrong, why.Error()); t.slips > 1 {
			t.why = fmt.Errorf("the model slipped %d times:\n%s", t.slips, strings.Join(t.wrong, "\n"))
		}
	default:
		how, t.why = "not right", why
	}
	if t.again() {
		out += fmt.Sprintf("  run %d: %s, %.0f s\n", t.runs, how, took.Seconds())
	}
	return hidden(out)
}

// all runs the tests at the same time, and once all of them went well, those with a real model again. It gives what is to be said of each at
// the end, and whether it passed. With an err from before, none can run.
func (r *release) all(ctx context.Context, tests []test, err error) (said []string, passed []bool) {
	said, passed = make([]string, len(tests)), make([]bool, len(tests))
	tallies := make([]*tally, len(tests))
	var stop atomic.Bool // one did not pass, so no other run begins
	var mu sync.Mutex    // what one test says stays together
	ends := func(i int, out string) {
		t := tallies[i]
		mu.Lock()
		defer mu.Unlock()
		if !t.over() {
			fmt.Printf("\n%s:\n%s", t.name, out)
			return
		}
		word := "PASSED"
		switch {
		case t.why == nil:
			passed[i] = true
		case errors.As(t.why, new(notRun)):
			word = "NOT RUN"
		default:
			word = "FAILED"
		}
		said[i] = fmt.Sprintf("%-8s %s, %.0f s", word, t.name, t.took.Seconds())
		if err == nil {
			fmt.Printf("\n%s:\n%s%s\n", t.name, out, said[i])
		}
		if t.why != nil {
			stop.Store(true)
			said[i] += "\n         " + strings.ReplaceAll(hidden(t.why.Error()), "\n", "\n         ")
		}
		if t.again() {
			said[i] += fmt.Sprintf("\nSLIPS %s %d", t.name, t.slips)
		}
	}

	var every sync.WaitGroup
	for i, t := range tests {
		tallies[i] = &tally{test: t, why: err}
		every.Go(func() {
			out := ""
			if err == nil {
				out = tallies[i].once(ctx, r)
			}
			ends(i, out)
		})
	}
	every.Wait()
	for i, t := range tallies {
		every.Go(func() {
			for !t.over() { // one after the other, so that a second slip ends it
				out := ""
				if stop.Load() {
					t.why = unknown("it was not tried again, because another test did not pass")
				} else {
					out = t.once(ctx, r)
				}
				ends(i, out)
			}
		})
	}
	every.Wait()
	return
}
