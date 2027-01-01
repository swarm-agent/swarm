package deliver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/keys"
	"swarm/internal/repo"
	"swarm/internal/run"
	"swarm/wire"
)

const (
	hour      = 60      // minutes that a check may take, if the person did not say
	roomFirst = 2 << 30 // free on the disk before a check begins
	roomLeast = 1 << 30 // and as long as it runs
	mostTries = 3       // for a check that comes to no answer
)

// again are the times until such a check is tried again.
var again = []time.Duration{time.Minute, 5 * time.Minute}

var (
	errLate = errors.New("out of time")
	errDisk = errors.New("the disk is nearly full")
)

// Only the code 0 is good, and nothing else is ever pushed. But a commit is called bad only if
// its check came to its own end: one that was killed, had no room, was not there or says itself
// that it could not check gives no answer about the commit.
const (
	good   = iota
	bad    // the commit is not good
	late   // it did not come to an end in time
	broken // no answer, and trying again changes nothing
	lost   // no answer, and trying again can help
)

type answer struct {
	kind int
	why  string
	said string // the end of the output
}

// check finds out whether the newest commit is good. It runs beside the commands of agents, with the
// same share of the processors and the disk as one of them, and nobody waits for it. It runs once, and that counts:
// so a check that measures time is no good one, as others can make it late.
func (j *job) check(ctx context.Context, there string) (time.Duration, error) {
	err := j.note(ctx, nil, func(p *core.Delivery) {
		p.State, p.Commit, p.Why, p.Said, p.Good = wire.DeliverWaits, j.tip, "the check waits for memory", "", ""
	})
	if err != nil {
		return 0, err
	}
	done, err := j.turns.Beside(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	err = j.note(ctx, nil, func(p *core.Delivery) { p.State, p.Commit, p.Why = wire.DeliverChecks, j.tip, "" })
	if err != nil {
		return 0, err
	}
	a, err := j.try(ctx, j.tip, there)
	if err != nil {
		return 0, err
	}
	return j.judge(ctx, a)
}

// judge saves what came out.
func (j *job) judge(ctx context.Context, a answer) (time.Duration, error) {
	if j.p.Search != nil {
		if err := j.note(ctx, nil, func(p *core.Delivery) {
			if p.Search != nil {
				p.Search.Turn = true
			}
		}); err != nil {
			return 0, err
		}
	}
	switch a.kind {
	case good:
		return 0, j.note(ctx, nil, func(p *core.Delivery) {
			p.Good, p.State, p.Why, p.Said = j.tip, wire.DeliverPushes, "", ""
			p.Failed, p.Tries, p.Tried, p.Again, p.Told = 0, 0, "", 0, ""
			p.Checked = j.tip
			p.Calm()
		})
	case bad:
		return 0, j.failed(ctx, a)
	}
	tries := 1
	if j.p.Tried == j.tip {
		tries = j.p.Tries + 1
	}
	if a.kind == lost && tries < mostTries {
		wait := again[tries-1]
		return wait, j.note(ctx, nil, func(p *core.Delivery) {
			p.State, p.Why, p.Said = wire.DeliverWaits, a.why+". The check is tried again soon", a.said
			p.Tried, p.Tries, p.Again = j.tip, tries, time.Now().Add(wait).UnixMilli()
		})
	}
	return 0, j.trouble(ctx, wire.DeliverStuck, a.why, func(p *core.Delivery) {
		p.Said, p.Settled, p.Tries, p.Tried, p.Again = a.said, j.tip, 0, "", 0
	})
}

// failed notes a commit that is not good. What is done about it is in mend.go.
func (j *job) failed(ctx context.Context, a answer) error {
	if is, err := j.stays(ctx, true); is || err != nil {
		return err
	}
	first, work, by := j.p.First, j.p.Broke, j.p.BrokeBy
	if j.p.Failed == 0 && (first == "" || !j.repo.Holds(ctx, j.tip, first)) {
		first, work, by = j.tip, "", ""
		list, err := j.between(ctx, first)
		if err != nil {
			return err
		}
		if len(list) == 1 { // its task can put in more until the repairs are over
			if work, by, err = j.breaks(ctx, list[0]); err != nil {
				return err
			}
		}
	}
	return j.note(ctx, nil, func(p *core.Delivery) {
		p.Failed++
		p.First, p.Broke, p.BrokeBy = first, work, by
		p.State, p.Why, p.Said, p.Settled, p.Cause = wire.DeliverBad, a.why, a.said, j.tip, a.why
		p.Tries, p.Tried, p.Again = 0, "", 0
	})
}

// try runs the check command once on a commit, in a new folder. An error is about Swarm itself, or ctx ended.
func (j *job) try(ctx context.Context, commit, there string) (a answer, err error) {
	place := filepath.Join(j.dir, j.p.Project)
	defer repo.Delete(place)
	dir, tmp, says := filepath.Join(place, filepath.Base(j.repo.Root)), filepath.Join(place, "tmp"), filepath.Join(place, "not-checked")
	if err := repo.Delete(place); err != nil {
		return a, err
	}
	if free, err := run.Room(j.dir); err == nil && free < roomFirst {
		return answer{lost, fmt.Sprintf("the check needs %d GB free on the disk, and there are %.1f", roomFirst>>30, float64(free)/(1<<30)), ""}, nil
	}
	if dir == tmp {
		dir += "-copy"
	}
	err = os.MkdirAll(tmp, 0o700)
	if err == nil {
		err = j.repo.Place(ctx, j.runner, dir, j.p.From, commit, j.to, there)
	}
	if ctx.Err() != nil {
		return a, context.Cause(ctx)
	} else if err != nil {
		return answer{lost, "the folder for the check could not be made: " + err.Error(), ""}, nil
	}
	minutes := j.p.Minutes
	if minutes == 0 {
		minutes = hour
	}
	limited, cancel := context.WithTimeoutCause(ctx, time.Duration(minutes)*time.Minute, errLate)
	defer cancel()
	limited, full := context.WithCancelCause(limited)
	defer full(nil)
	go func() {
		for limited.Err() == nil {
			if free, err := run.Room(j.dir); err == nil && free < roomLeast {
				full(errDisk)
			}
			select {
			case <-time.After(time.Second):
			case <-limited.Done():
			}
		}
	}()
	var out end
	code, err := j.runner.Run(limited, run.Job{Args: run.Shell(j.p.Check), Dir: dir, Heavy: true, Out: &out,
		Env: []string{"TMPDIR=" + tmp, "SWARM_NOT_CHECKED=" + says}})
	if ctx.Err() != nil {
		return a, context.Cause(ctx)
	}
	said := out.String()
	own, _ := os.ReadFile(says)
	switch {
	case errors.Is(err, errLate):
		return answer{late, "the check took more than " + plural(minutes, "minute") + " and was ended", said}, nil
	case errors.Is(err, errDisk):
		return answer{lost, "the disk was nearly full, so the check was ended", said}, nil
	case err != nil:
		return answer{lost, "the check could not be started: " + err.Error(), said}, nil
	}
	return read(code, string(own), said), nil
}

// noRoom is what programs say when a disk is full.
var noRoom = regexp.MustCompile(`(?i)no space left on device|disk quota exceeded`)

// killed is the last line of shells and tools whose command was killed; many give another code then.
var killed = regexp.MustCompile(`(signal: killed|\bKilled\b.*|exit status 137)$`)

// read says what the end of a check means.
func read(code int, own, said string) answer {
	last := strings.TrimSpace(said)
	last = last[strings.LastIndex(last, "\n")+1:]
	switch {
	case strings.TrimSpace(own) != "":
		return answer{lost, "the check says that it could not check: " + strings.Join(strings.Fields(own[:min(len(own), 1000)]), " "), said}
	case code == 0:
		return answer{kind: good}
	case code == 126 || code == 127:
		return answer{broken, fmt.Sprintf("the check command, or something it needs, is not there or cannot be run (code %d)", code), said}
	case noRoom.MatchString(said):
		return answer{lost, "the check had no room on a disk", said}
	case code == run.Killed || code == 128+15 || killed.MatchString(last):
		return answer{lost, "the check was killed from outside, perhaps for its memory", said}
	}
	return answer{bad, fmt.Sprintf("the check ended with code %d", code), said}
}

func plural(n int, one string) string {
	if n != 1 {
		one += "s"
	}
	return fmt.Sprintf("%d %s", n, one)
}

// end keeps the end of what a check writes.
type end struct {
	mu sync.Mutex
	b  []byte
}

const mostSaid = 4000

func (e *end) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.b = append(e.b, p...); len(e.b) > 64<<10 {
		e.b = append([]byte(nil), e.b[len(e.b)-32<<10:]...)
	}
	return len(p), nil
}

// colors are for terminals.
var colors = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|\x1b\\][^\x07]*\x07|[\x00-\x08\x0b-\x1f]")

func (e *end) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := strings.ReplaceAll(strings.ReplaceAll(string(e.b), "\r\n", "\n"), "\r", "\n")
	s = keys.Hide(strings.TrimSpace(colors.ReplaceAllString(s, ""))) // before it is cut: a part of a key looks like nothing
	if len(s) > mostSaid {
		s = s[len(s)-mostSaid:]
		s = s[strings.Index(s, "\n")+1:]
	}
	return strings.ToValidUTF8(s, "")
}
