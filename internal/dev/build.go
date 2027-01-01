package dev

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"swarm/internal/run"
)

// built is a newer Swarm that can take the place of the one that runs. Its programs are beside
// those that they replace.
type built struct {
	Commit   string
	Swarm    string // the sum of the program
	App      string // the same of the app; empty if the one in place is as new, or if there is none
	From, To int    // versions of the database: of now, and what the new Swarm makes of it
}

// blame is a failure that belongs to the commit. Any other is in the way of all commits, so
// the same one is tried again.
type blame struct{ error }

func next(program string) string { return program + ".next" }

func app(program string) string { return filepath.Join(filepath.Dir(program), "swarm-app") }

// licenses are the files of a release that lie beside its programs, for all that is built into them.
func licenses(program string) []string {
	folder := filepath.Dir(program)
	return []string{filepath.Join(folder, "LICENSE"), filepath.Join(folder, "LICENSES.txt")}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// build makes the programs of a commit, tries them, and puts them beside the old ones.
func (u *Updater) build(ctx context.Context, s source, commit string) (b built, err error) {
	b.Commit = commit
	// Without an app beside Swarm, nobody opens the new one there, and building it takes minutes.
	withApp := exists(app(u.program))
	path := os.Getenv("PATH")
	if me, err := os.UserHomeDir(); err == nil { // what starts the app often leaves these out
		path += ":" + filepath.Join(me, ".cargo", "bin") + ":" + filepath.Join(me, ".local", "bin") + ":/usr/local/go/bin"
	}
	tools := []string{"go"}
	if withApp {
		tools = append(tools, "cargo")
	}
	for _, t := range tools {
		if !inPath(path, t) {
			return b, fmt.Errorf("%s is needed to build a newer Swarm, and it is not in the PATH that Swarm was started with", t)
		}
	}
	target := filepath.Join(s.dir, "app", "target")
	need := int64(1 << 30)
	if withApp && !exists(target) {
		need += 4 << 30
	}
	if f, err := os.Stat(u.home.database()); err == nil {
		need += 3 * f.Size()
	}
	if free, err := run.Room(string(u.home)); err != nil || free < need {
		return b, errors.Join(err, fmt.Errorf("the disk has only %.1f GB free, and building a newer Swarm needs %.1f", float64(free)/(1<<30), float64(need)/(1<<30)))
	}
	if err := s.checkout(ctx, commit); err != nil {
		return b, fmt.Errorf("get the files of the commit: %w", err)
	}
	env := []string{"PATH=" + path, "GOFLAGS=", "CARGO_TARGET_DIR=" + target, "CARGO_BUILD_TARGET_DIR=" + target, "CARGO_BUILD_BUILD_DIR=" + target}
	step := func(what, dir string, args ...string) error {
		_, err := u.step(ctx, what, dir, env, args...)
		return err
	}
	swarm := filepath.Join(target, "dev", "swarm")
	if err := step("Swarm cannot be built", s.dir, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-X swarm/internal/dev.commit="+commit, "-o", swarm, "./cmd/swarm"); err != nil {
		return b, err
	}
	newApp := filepath.Join(target, "release", "swarm-app")
	if withApp {
		if err := step("the app cannot be built", filepath.Join(s.dir, "app"), "cargo", "build", "--release", "--locked", "--quiet"); err != nil {
			return b, err
		}
		if err := step("the new app does not start", s.dir, newApp, "--version"); err != nil {
			return b, err
		}
	}
	if b.From, b.To, err = u.tryDatabase(ctx, func(dir string) error {
		return step("the update of the database fails on a copy of it", s.dir, swarm, "check", "--dir", dir)
	}); err != nil {
		return b, err
	}
	if b.Swarm, err = place(swarm, next(u.program)); err != nil {
		return b, fmt.Errorf("the new program cannot be put beside the old one: %w", err)
	}
	if withApp {
		if b.App, err = u.placeApp(newApp); err != nil {
			return b, err
		}
	}
	return b, nil
}

// placeApp puts a new app beside the old one, and gives its sum. It is empty if both are the same.
func (u *Updater) placeApp(from string) (string, error) {
	got, err := place(from, next(app(u.program)))
	if err != nil {
		return "", fmt.Errorf("the new app cannot be put beside the old one: %w", err)
	}
	if now, err := sum(app(u.program)); err == nil && now == got {
		return "", os.Remove(next(app(u.program)))
	}
	return got, nil
}

// step runs one program of a newer Swarm, or one that makes it, and gives what it said. If it fails, that is
// the fault of the newer one.
func (u *Updater) step(ctx context.Context, what, dir string, env []string, args ...string) (string, error) {
	if u.runner == nil { // it also ends what was left of a build when Swarm was killed
		r, err := run.New(u.home.file())
		if err != nil {
			return "", err
		}
		r.AtLeast(4 << 30) // with 2 GB the libraries of the app cannot be built
		u.runner = r
	}
	var said last
	code, err := u.runner.Run(ctx, run.Job{Args: args, Dir: dir, Env: env, Heavy: true, Out: &said})
	if err != nil || code == 0 {
		return string(said), err
	}
	text := tail(string(said), 1500)
	if code == run.Killed {
		text += "\nThe system ended it, perhaps because it used too much memory."
	}
	return "", blame{fmt.Errorf("%s:\n%s", what, strings.TrimSpace(text))}
}

const trial = "trial"

// IsTrial says whether a folder is the one where tryDatabase lets this Swarm try a database. The Swarm that calls it can be an
// older one, so the folder is what tells it.
func IsTrial(dir string) bool {
	return filepath.Base(dir) == trial && filepath.Base(filepath.Dir(dir)) == "dev"
}

// tryDatabase lets the new Swarm update a copy of the database and look what that broke. Files are not copied, as they can be
// many gigabytes: see core.Trial.
func (u *Updater) tryDatabase(ctx context.Context, check func(dir string) error) (from, to int, err error) {
	at := u.home.file(trial)
	defer os.RemoveAll(at)
	if err := errors.Join(os.RemoveAll(at), os.Mkdir(at, 0o700)); err != nil {
		return 0, 0, err
	}
	db := filepath.Join(at, "swarm.db")
	if err := snapshot(ctx, u.home.database(), db); err != nil {
		return 0, 0, fmt.Errorf("copy the database: %w", err)
	}
	if from, _, err = version(db); err != nil {
		return 0, 0, err
	}
	if err := check(at); err != nil {
		return 0, 0, err
	}
	if to, _, err = version(db); err != nil {
		return 0, 0, blame{fmt.Errorf("the updated copy of the database cannot be read: %w", err)}
	}
	return from, to, nil
}

func inPath(path, name string) bool {
	for _, dir := range filepath.SplitList(path) {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil && filepath.IsAbs(p) {
			return true
		}
	}
	return false
}

// last keeps the end of what a program writes.
type last []byte

func (l *last) Write(b []byte) (int, error) {
	*l = append(*l, b...)
	if most := 64 << 10; len(*l) > 2*most {
		*l = append((*l)[:0], (*l)[len(*l)-most:]...)
	}
	return len(b), nil
}
