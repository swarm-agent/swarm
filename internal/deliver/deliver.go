// Package deliver puts checked work of projects on a branch of a remote. See docs/delivering.md.
//
// For each project it looks at the newest commit of one branch, runs the person's check command
// on it in a folder of its own, and pushes exactly that commit if the check says that it is good.
// step.go decides what comes next, check.go finds out whether a commit is good, and say.go says
// it. What was found out is saved before anything is done with it, so a Swarm that is killed
// goes on where it was: it asks the remote what it has, and never relies on having pushed.
package deliver

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/internal/run"
)

const lookEvery = 30 * time.Second // for commits that the person made; work that goes in says so

// Turns shares out turns for commands, see package work.
type Turns interface {
	Beside(ctx context.Context) (done func(), err error)
	Alone(ctx context.Context, most time.Duration) (done func(), alone bool, err error)
}

// Deliverer does it for all projects of one Swarm, one step after the other.
type Deliverer struct {
	dir   string // only while something is on
	core  *core.Core
	turns Turns

	mu     sync.Mutex
	runner *run.Runner // only Run changes it
}

func New(dir string, c *core.Core, t Turns) *Deliverer {
	return &Deliverer{dir: filepath.Join(dir, "deliver"), core: c, turns: t}
}

// Run works until ctx ends. While it is off for every project it only waits to hear of a change.
func (d *Deliverer) Run(ctx context.Context) {
	for ctx.Err() == nil {
		wait, on := lookEvery, false
		all, err := d.core.Deliveries(ctx)
		if err == nil {
			for _, p := range all {
				if p.On && ctx.Err() == nil {
					on = true
					wait = min(wait, d.guard(ctx, p))
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("deliver: %v", err)
		}
		var later <-chan time.Time
		if on || err != nil {
			later = time.After(wait)
		} else {
			d.clear()
		}
		select {
		case <-later:
		case <-d.core.Deliver:
		case <-ctx.Done():
		}
	}
}

// guard does one step for a project, and ends it as soon as the person wants something else.
func (d *Deliverer) guard(ctx context.Context, p core.Delivery) (wait time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type end struct {
		wait time.Duration
		err  error
	}
	ended := make(chan end, 1)
	go func() {
		err := d.ready()
		if err == nil {
			wait, err = d.step(ctx, p)
		}
		ended <- end{wait, err}
	}()
	again := false
	for {
		select {
		case e := <-ended:
			if e.err != nil && ctx.Err() == nil && !errors.Is(e.err, core.ErrChanged) {
				log.Printf("deliver: %v", e.err)
				return lookEvery
			}
			if again || errors.Is(e.err, core.ErrChanged) {
				return 0
			}
			return e.wait
		case <-d.core.Deliver:
			again = true
			if now, err := d.core.Delivery(ctx, p.Project); err == nil && now.DeliverySetting != p.DeliverySetting {
				cancel()
			}
		}
	}
}

// ready makes the runner, which ends what a Swarm that was killed left running.
func (d *Deliverer) ready() (err error) {
	if d.runner != nil {
		return nil
	}
	if err = os.MkdirAll(d.dir, 0o700); err != nil {
		return err
	}
	if d.dir, err = filepath.EvalSymlinks(d.dir); err != nil {
		return err
	}
	r, err := run.New(d.dir)
	if err != nil {
		return err
	}
	r.AtLeast(4 << 30) // a check often builds everything
	d.hire(r)
	return d.empty()
}

func (d *Deliverer) hire(r *run.Runner) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.runner = r
}

// Asks says whether it is a check command, or a hook, that talks through this connection.
func (d *Deliverer) Asks(c net.Conn) bool {
	d.mu.Lock()
	r := d.runner
	d.mu.Unlock()
	return r != nil && r.Asks(c)
}

// empty removes what checks left.
func (d *Deliverer) empty() error {
	list, err := os.ReadDir(d.dir)
	for _, e := range list {
		err = errors.Join(err, repo.Delete(filepath.Join(d.dir, e.Name())))
	}
	return err
}

// clear leaves nothing behind once it is off everywhere, also after a Swarm that was killed.
func (d *Deliverer) clear() {
	if _, err := os.Stat(d.dir); err != nil {
		return
	}
	err := d.ready()
	if err == nil {
		err = repo.Delete(d.dir)
	}
	if d.hire(nil); err != nil {
		log.Printf("deliver: %v", err)
	}
}
