// Command check answers one question about a commit of Swarm: does it work?
//
//	go run ./cmd/check [-quick] [COMMIT]
//
// It looks for keys and home folders in the new lines, builds the daemon and the app, opens the app on a screen that
// nobody sees, and uses it like a person: see bench/app/works.go. If that works, the commit is GOOD and the code is 0.
// It holds up nobody and measures no time. The folder of the last build is kept, so the next one takes seconds.
//
// With -quick it looks only at the new lines and the message of this one commit, which no later commit can repair, and
// builds nothing: Swarm runs that before work goes in, see docs/delivering.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type check struct {
	repo, commit string
	src          string // the commit, in a folder that is kept

	mu  sync.Mutex
	bad []string // why the commit is not good
}

func main() {
	args := os.Args[1:]
	quick := len(args) > 0 && args[0] == "-quick"
	if quick {
		args = args[1:]
	}
	if len(args) > 1 || len(args) == 1 && strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/check [-quick] [COMMIT]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	began, c := time.Now(), &check{}
	err := c.find(ctx, args)
	if err == nil && quick {
		err = c.quick(ctx)
	} else if err == nil {
		err = c.all(ctx)
	}
	if ctx.Err() != nil {
		err = errors.New("it was interrupted")
	}
	word, code := "GOOD", 0
	switch {
	case err != nil: // nothing is known about the commit
		word, code = "NOT CHECKED", 1
		c.bad = append(c.bad, err.Error())
		if to := os.Getenv("SWARM_NOT_CHECKED"); to != "" { // go run makes 1 of every code
			os.WriteFile(to, []byte(err.Error()+"\n"), 0o600)
		}
	case len(c.bad) > 0:
		word, code = "BAD", 1
	}
	fmt.Printf("\n%s: commit %.12s, after %v\n", word, c.commit, time.Since(began).Round(time.Second))
	for _, l := range c.bad {
		fmt.Println("- " + l)
	}
	os.Exit(code)
}

// find looks for the commit that is asked for, or else the newest one of this folder.
func (c *check) find(ctx context.Context, args []string) error {
	rev := "HEAD"
	if len(args) == 1 {
		rev = args[0]
	}
	var err error
	if c.repo, err = git(ctx, ".", "rev-parse", "--show-toplevel"); err != nil {
		return err
	}
	if c.commit, err = git(ctx, c.repo, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}"); err != nil {
		return fmt.Errorf("there is no commit %q here", rev)
	}
	return nil
}

func (c *check) all(ctx context.Context) error {
	for _, p := range []string{"go", "cargo", "Xvfb", "i3", "xdotool"} {
		if _, err := exec.LookPath(p); err != nil {
			return fmt.Errorf("the app cannot be opened on this computer, because %s is missing", p)
		}
	}
	if ok, err := c.lines(ctx); err != nil || !ok { // first: what a step writes could show a value
		return err
	}
	done, err := c.folder(ctx)
	if err != nil {
		return err
	}
	defer done()

	var all sync.WaitGroup
	all.Go(func() { c.step(ctx, "the daemon does not build", "", "go", "build", "./...") })
	all.Go(func() { c.step(ctx, "go vet complains", "", "go", "vet", "./...") })
	all.Go(func() {
		if _, err := os.Stat(filepath.Join(c.src, "app", "target")); err != nil { // the first time: agents share the libraries, already built
			c.step(ctx, "the libraries of the app do not build", "app", "bash", "libs.sh")
		}
		c.step(ctx, "the app does not build", "app", "cargo", "build", "--release", "--locked", "--quiet", "--bins")
	})
	if all.Wait(); len(c.bad) == 0 {
		c.uses(ctx)
	}
	return nil
}

// uses opens the app and uses it. On a full computer a window can be late, so what fails is tried once more.
func (c *check) uses(ctx context.Context) {
	const bad = "the app does not work"
	if c.step(ctx, bad, "", "go", "run", "./bench/app", "works"); len(c.bad) == 0 || ctx.Err() != nil {
		return
	}
	first := c.bad
	c.bad = nil
	if c.step(ctx, bad, "", "go", "run", "./bench/app", "works"); len(c.bad) == 0 {
		say("it worked only the second time. The first time: %s", first[0])
	}
}

// folder puts the commit into the folder that is kept. Files that are the same stay untouched, so that only what
// changed is built. One check at a time uses it.
func (c *check) folder(ctx context.Context) (done func(), err error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cache, "swarm-check")
	c.src = filepath.Join(dir, "src")
	if err := os.MkdirAll(c.src, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	for _, args := range [][]string{{"init", "--quiet", "--template="}, {"fetch", "--quiet", "--no-tags", c.repo, c.commit},
		{"checkout", "--quiet", "--force", "--detach", c.commit}, {"clean", "--quiet", "--force", "-d"}} {
		if _, err := git(ctx, c.src, args...); err != nil {
			lock.Close()
			return nil, err
		}
	}
	return func() { lock.Close() }, nil
}

// step runs a program to its end. If that is bad, so is the commit.
func (c *check) step(ctx context.Context, bad, dir, name string, args ...string) {
	began := time.Now()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = filepath.Join(c.src, dir)
	cmd.Env = append(os.Environ(), "GOFLAGS=-trimpath", "GOWORK=off")
	if name != "bash" { // libs.sh keeps those of each setting apart
		cmd.Env = append(cmd.Env, "CARGO_PROFILE_RELEASE_INCREMENTAL=true")
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // bench/app then cleans up
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	say("%6.1f s  %s %s", time.Since(began).Seconds(), name, strings.Join(args, " "))
	if err != nil && ctx.Err() == nil {
		c.wrong("%s: %v\n%s", bad, err, last(string(out)))
	}
}

// last are the lines at the end of what a program wrote, which say what is wrong.
func last(text string) string {
	l := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(l[max(0, len(l)-30):], "\n")
}

func (c *check) wrong(f string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bad = append(c.bad, fmt.Sprintf(f, a...))
}

func say(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }

// git runs Git without the settings of the person, which could change what is in a file.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "LC_ALL=C")
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(said.String()))
	}
	return strings.TrimRight(string(out), "\n"), err
}
