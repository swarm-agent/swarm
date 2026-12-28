package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// again is what a check leaves for a second one of the same commit. Swarm names the folder in
// $SWARM_AGAIN. It checks a commit once beside the commands of agents, which can make it late, and if
// that is not good once more without them. So the second does only the steps that were not good in the first,
// with what that has built, and all others can go on sooner. Everything that is not written down
// as good runs again, however the first one ended.
type again struct {
	dir string // empty without such a folder
	mu  sync.Mutex
	was map[string]bool // the steps that were good in the first
}

// recall finds the folder and what the first check wrote there.
func (c *check) recall(ctx context.Context) error {
	dir := os.Getenv("SWARM_AGAIN")
	if dir == "" || c.part != "" {
		return nil
	}
	c.again.dir, c.out, c.src = dir, dir, filepath.Join(dir, "src")
	f, err := os.Open(c.again.list())
	if err == nil {
		defer f.Close()
		was := map[string]bool{}
		s := bufio.NewScanner(f)
		same := s.Scan() && s.Text() == c.commit
		for s.Scan() {
			was[s.Text()] = true
		}
		if head, err := git(ctx, c.src, "rev-parse", "HEAD"); same && err == nil && head == c.commit {
			c.again.was = was
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range []string{"good", "src", "bin", "swarm"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func (a *again) list() string { return filepath.Join(a.dir, "good") }

// good writes down that a step was good. The commit is written first, once it is there.
func (c *check) good(step string) {
	a := &c.again
	if a.dir == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.OpenFile(a.list(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = fmt.Fprintln(f, step)
		err = errors.Join(err, f.Close())
	}
	if err != nil { // then it only runs again
		say("not written down as good: %s: %v", step, err)
	}
}

// left gives the jobs that were not good in the first check.
func (c *check) left(all []job) (list []job) {
	var names []string
	for _, j := range all {
		if !c.again.was[j.String()] {
			list, names = append(list, j), append(names, j.String())
		}
	}
	if len(list) == 0 { // then something else was wrong, and nothing says what
		return all
	}
	if len(list) < len(all) {
		c.note("%d of %d parts were good in the first check of this commit. Only these ran again: %s", len(all)-len(list), len(all), strings.Join(names, ", "))
	}
	return list
}
