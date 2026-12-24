// Package work gives each agent a place to work: its own copy of a repository,
// tools, and a fence around its commands. It shares out what all agents use: turns
// for commands, room on the disk, and packages that were already loaded.
package work

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/fence"
	"swarm/internal/repo"
	"swarm/internal/tools"
)

const (
	spareRoom = 2 << 30         // free space that agents leave on the disk
	homeRoom  = 10 << 30        // for packages and build results of all repositories
	keepOpen  = 4               // full copies kept for each command that can run at once
	saveTime  = 5 * time.Minute // the most that putting work on a branch takes
)

// Workshop is where all agents on this computer work.
type Workshop struct {
	dir   string
	fence *fence.Fence
	turns chan struct{} // one for each command that can run now

	mu    sync.Mutex
	full  []*bench       // copies with every file on the disk, the last used at the end
	homes map[string]int // how many agents use each home
	okay  bool           // the fence was tried and works
}

// New makes the workshop. dir is a folder that only Swarm uses.
func New(dir string) (*Workshop, error) {
	for _, d := range []string{"copies", "homes"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	f, err := fence.New(filepath.Join(dir, "fence"))
	if err != nil {
		return nil, err
	}
	w := &Workshop{dir: dir, fence: f, homes: map[string]int{}, turns: make(chan struct{}, max(2, runtime.NumCPU()/4))}
	go w.tidy()
	return w, nil
}

func (w *Workshop) Close() { w.fence.Close() }

// Check finds the repository of a folder, the branch that work goes into and the
// commit it starts from. Without a name the branch is the one the folder is on.
func (w *Workshop) Check(ctx context.Context, folder, into string) (root, base, branch string, err error) {
	if err := w.ready(); err != nil {
		return "", "", "", err
	}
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

// ready tries the fence until it works once.
func (w *Workshop) ready() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.okay {
		if err := w.fence.Problem(); err != nil {
			return err
		}
		w.okay = true
	}
	return nil
}

// Open gives an agent its place, with everything it did so far.
func (w *Workshop) Open(ctx context.Context, job core.Job) (core.Bench, error) {
	if err := w.ready(); err != nil {
		return nil, err
	}
	r, err := repo.Find(ctx, job.Repo)
	if err != nil {
		return nil, err
	}
	if err := w.room(); err != nil {
		return nil, err
	}
	b := &bench{w: w, title: job.Title, env: job.Environment, home: w.homeOf(r), tools: tools.Task}
	if job.Into != "" {
		b.tools = tools.Lands
	}
	w.useHome(b.home, 1)
	if err = furnish(b.home); err == nil {
		b.copy, err = r.Open(ctx, w.fence, filepath.Join(w.dir, "copies", job.Session), branch(job), job.Base)
	}
	if err != nil {
		w.useHome(b.home, -1)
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
	free, err := fence.Room(w.dir)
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

func (w *Workshop) useHome(home string, n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.homes[home] += n
	if w.homes[home] == 0 {
		delete(w.homes, home)
	}
}

// furnish makes the home folder that all agents on one repository share. Packages
// and build results that tools keep there are loaded and built only once.
func furnish(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(home, now, now) // tidy looks at this
	file := filepath.Join(home, ".gitconfig")
	if _, err := os.Lstat(file); err == nil {
		return nil
	}
	// For repositories that tests make.
	return os.WriteFile(file, []byte("[user]\n\tname = Swarm\n\temail = swarm@localhost\n[init]\n\tdefaultBranch = main\n"), 0o600)
}

// tidy deletes the homes that were not used for the longest time, once an hour,
// when all of them together are too big. What was in them is loaded again.
func (w *Workshop) tidy() {
	for ; ; time.Sleep(time.Hour) {
		type home struct {
			path string
			used time.Time
			size int64
		}
		var homes []home
		var sum int64
		list, _ := filepath.Glob(filepath.Join(w.dir, "homes", "*"))
		for _, p := range list {
			s, err := os.Stat(p)
			if err != nil {
				continue
			}
			h := home{path: p, used: s.ModTime()}
			filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if s, err := d.Info(); err == nil {
						h.size += s.Size()
					}
				}
				return nil
			})
			sum += h.size
			homes = append(homes, h)
		}
		for sum > homeRoom && len(homes) > 0 {
			old := 0
			for i, h := range homes {
				if h.used.Before(homes[old].used) {
					old = i
				}
			}
			h := homes[old]
			homes = append(homes[:old], homes[old+1:]...)
			w.mu.Lock()
			used := w.homes[h.path] > 0
			gone := h.path + ".gone"
			if !used { // under the lock, so no agent gets half a home
				used = os.Rename(h.path, gone) != nil
			}
			w.mu.Unlock()
			if used {
				continue
			}
			if err := repo.Delete(gone); err != nil {
				log.Printf("delete old packages: %v", err)
			}
			sum -= h.size
		}
	}
}

var errTime = errors.New("out of time")

// homeOf names the home of a repository, also when two have the same name.
func (w *Workshop) homeOf(r repo.Repo) string {
	id := sha256.Sum256([]byte(r.Root))
	return filepath.Join(w.dir, "homes", fmt.Sprintf("%s-%x", filepath.Base(r.Root), id[:4]))
}
