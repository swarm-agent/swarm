// Package work gives each agent a place to work: its own copy of a repository, and
// tools. It shares out what all agents use: turns for commands, and room on the disk.
package work

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/deliver"
	"swarm/internal/mcp"
	"swarm/internal/repo"
	"swarm/internal/run"
	"swarm/internal/tools"
)

const (
	spareRoom = 2 << 30          // free space that agents leave on the disk
	keepOpen  = 4                // full copies kept for each command that always can run
	saveTime  = 5 * time.Minute  // the most that putting work on a branch takes
	goTime    = 30 * time.Second // the most that a command waits for files of others to go
	lookTime  = time.Second      // the most that a light command that runs holds up others
)

// Workshop is where all agents on this computer work.
type Workshop struct {
	dir    string
	runner *run.Runner
	turns  *turns

	Servers *mcp.Servers // whose tools agents can use; set before the first Open

	mu    sync.Mutex
	full  []*bench      // copies with every file on the disk, or soon, the last used at the end
	waits int           // of these, those that are not filled yet because others have to go first
	going int           // copies that are not in full any more, but whose files are still being deleted
	gone  chan struct{} // closed when one of them is done, and then made new

	pause chan struct{} // closed when Swarm is about to end, so no command begins any more

	looks chan struct{} // light commands whose copy was small; see look

	passed map[string]deliver.Answer // to work that wants to go in; mu, see quick
	slow   map[string]deliver.Slow   // the quick parts that took too long; mu
}

// New makes the workshop. dir is a folder that only Swarm uses.
func New(dir string) (*Workshop, error) {
	if err := os.MkdirAll(filepath.Join(dir, "copies"), 0o700); err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	r, err := run.New(dir)
	if err != nil {
		return nil, err
	}
	// Older versions kept these for a sandbox.
	for _, d := range []string{"fence", "homes"} {
		if err := repo.Delete(filepath.Join(dir, d)); err != nil {
			return nil, err
		}
	}
	if err := repo.Delete(filepath.Join(dir, quickDir)); err != nil { // of a Swarm that was killed
		return nil, err
	}
	return &Workshop{passed: map[string]deliver.Answer{}, slow: map[string]deliver.Slow{}, dir: dir, runner: r, turns: newTurns(), gone: make(chan struct{}), pause: make(chan struct{}), looks: make(chan struct{}, max(4, runtime.NumCPU()/2))}, nil
}

// Check finds the repository of a folder, the branch that work goes into and the
// commit it starts from. Without a name the branch is the one the folder is on.
func (w *Workshop) Check(ctx context.Context, folder, into string) (root, base, branch string, err error) {
	r, err := repo.Find(ctx, folder)
	if err != nil {
		return "", "", "", err
	}
	if into == "" {
		base, err = r.Head(ctx)
		return r.Root, base, r.Branch(ctx), err
	}
	base, err = r.Tip(ctx, into)
	return r.Root, base, into, err
}

// Open gives an agent its place, with everything it did so far.
func (w *Workshop) Open(ctx context.Context, job core.Job) (core.Bench, error) {
	r, err := repo.Find(ctx, job.Repo)
	if err != nil {
		return nil, err
	}
	if err := w.room(); err != nil {
		return nil, err
	}
	b := &bench{w: w, title: job.Title, env: job.Environment, waits: job.Waits, job: job, tools: tools.Task}
	if job.Into != "" {
		b.tools = tools.Lands
	}
	b.use = mcp.NewUse(w.Servers, job.Files)
	b.tools = append(b.tools[:len(b.tools):len(b.tools)], mcp.Offer[tools.Place](b.use, w.Servers.AtFirst())...)
	if b.copy, err = r.Open(ctx, w.runner, filepath.Join(w.dir, "copies", job.Session), branch(job), job.Base); err != nil {
		return nil, fmt.Errorf("make a copy of %s: %w", r.Root, err)
	}
	b.recall()
	b.system = system(ctx, b.copy, job)
	return b, nil
}

// branch names the work after its title, and ends in a part of the session's ID.
func branch(job core.Job) string {
	var words []string
	n := 0
	for _, f := range strings.FieldsFunc(strings.ToLower(job.Title), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) {
		if n += len(f) + 1; n > 40 {
			break
		}
		words = append(words, f)
	}
	return "swarm/" + strings.Join(append(words, job.Session[len(job.Session)-6:]), "-")
}

// Left names the sessions whose copy is still on the disk.
func (w *Workshop) Left() (sessions []string) {
	list, _ := os.ReadDir(filepath.Join(w.dir, "copies"))
	for _, e := range list {
		sessions = append(sessions, e.Name())
	}
	return
}

func (w *Workshop) Pause() { close(w.pause) }

func (w *Workshop) pauses() bool {
	select {
	case <-w.pause:
		return true
	default:
		return false
	}
}

func (w *Workshop) Quiet() bool {
	w.turns.mu.Lock()
	defer w.turns.mu.Unlock()
	return len(w.turns.runs) == 0
}

// turn gives a command its turn, unless Swarm is about to end. asked is since when it waits.
func (w *Workshop) turn(ctx context.Context, asked time.Time) (done func(), err error) {
	done, err = w.turns.since(ctx, asked)
	if err == nil && w.pauses() {
		done()
		<-ctx.Done()
		return nil, context.Cause(ctx)
	}
	return done, err
}

// room refuses more work when the disk is nearly full.
func (w *Workshop) room() error {
	free, err := run.Room(w.dir)
	if err != nil {
		return err
	}
	if free < spareRoom {
		return fmt.Errorf("the disk has only %.1f GB free, and agents leave %d GB", float64(free)/(1<<30), spareRoom>>30)
	}
	return nil
}

// place counts a copy that is about to be full, and shrinks those that were not used for
// the longest time if there are too many. Until their files are gone they take room too, so
// if many are on their way it waits for one of them. It stays full until b.uses is
// lowered again. Nobody waits for each other here: what shrinks a copy needs neither a turn nor
// a lock that a command holds.
func (w *Workshop) place(ctx context.Context, b *bench) (err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b.uses++
	defer func() {
		if err != nil {
			b.uses--
		}
	}()
	had := w.forget(b)
	w.full = append(w.full, b)
	if had {
		w.shrink(w.turns.open())
		return nil
	}
	w.waits++
	defer func() { w.waits-- }()
	late := time.After(goTime)
	for {
		most := w.turns.open()
		w.shrink(most)
		if w.going == 0 || len(w.full)-w.waits+w.going < most+w.turns.always {
			return nil
		}
		gone := w.gone
		w.mu.Unlock()
		select {
		case <-gone:
			w.mu.Lock()
		case <-late: // room on the disk is not worth more
			w.mu.Lock()
			return nil
		case <-ctx.Done():
			w.mu.Lock()
			return context.Cause(ctx)
		}
	}
}

// look is for a command without a turn, and for a copy that has to be full before one is judged. If its copy is small, only a few of those begin at the
// same time, or many agents that look for a moment would fill the disk. One that takes longer
// than lookTime once its files are there should call done by then, so it holds up no others.
func (w *Workshop) look(ctx context.Context, b *bench) (done func(), err error) {
	w.mu.Lock()
	full := slices.Contains(w.full, b)
	w.mu.Unlock()
	if full {
		return func() {}, nil
	}
	select {
	case w.looks <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	return sync.OnceFunc(func() { <-w.looks }), nil
}

// shrink makes copies small until only so many are full. One that is in use stays: its
// command can run for long.
func (w *Workshop) shrink(most int) { // mu is held
	for i := 0; i < len(w.full) && len(w.full) > most; {
		old := w.full[i]
		if old.uses > 0 || !old.mu.TryLock() {
			i++
			continue
		}
		w.full = append(w.full[:i:i], w.full[i+1:]...)
		w.going++
		go func() {
			old.shrink()
			old.mu.Unlock()
			w.went()
		}()
	}
}

// went notes that the files of a copy are gone, or that they could not be deleted.
func (w *Workshop) went() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.going--
	close(w.gone)
	w.gone = make(chan struct{})
}

// forget says whether the copy was full.
func (w *Workshop) forget(b *bench) bool { // mu is held
	for i, f := range w.full {
		if f == b {
			w.full = append(w.full[:i:i], w.full[i+1:]...)
			return true
		}
	}
	return false
}

var errTime = errors.New("out of time")
