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
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/internal/run"
	"swarm/internal/tools"
)

const (
	spareRoom = 2 << 30         // free space that agents leave on the disk
	keepOpen  = 4               // full copies kept for each command that can run at once
	saveTime  = 5 * time.Minute // the most that putting work on a branch takes
)

// Workshop is where all agents on this computer work.
type Workshop struct {
	dir    string
	runner *run.Runner
	turns  chan struct{} // one for each command that can run now

	mu   sync.Mutex
	full []*bench // copies with every file on the disk, the last used at the end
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
	return &Workshop{dir: dir, runner: r, turns: make(chan struct{}, max(2, runtime.NumCPU()/4))}, nil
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
	b := &bench{w: w, title: job.Title, env: job.Environment, tools: tools.Task}
	if job.Into != "" {
		b.tools = tools.Lands
	}
	if b.copy, err = r.Open(ctx, w.runner, filepath.Join(w.dir, "copies", job.Session), branch(job), job.Base); err != nil {
		return nil, fmt.Errorf("make a copy of %s: %w", r.Root, err)
	}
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

// opened notes that a copy is full, and shrinks those that were not used for the
// longest time if there are too many.
func (w *Workshop) opened(b *bench) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.forget(b)
	w.full = append(w.full, b)
	for len(w.full) > keepOpen*cap(w.turns) {
		old := w.full[0]
		w.full = w.full[1:]
		go old.shrink()
	}
}

func (w *Workshop) forget(b *bench) { // mu is held
	for i, f := range w.full {
		if f == b {
			w.full = append(w.full[:i:i], w.full[i+1:]...)
			return
		}
	}
}

var errTime = errors.New("out of time")
