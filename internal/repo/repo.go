// Package repo gives each agent its own copy of a repository.
//
// A copy is a Git worktree that holds only the top files at first, so hundreds of
// them fit on a disk. Reading and searching still cover everything: what is not on
// the disk comes from Git. Before a command runs, the copy is opened fully,
// because a build or a test in half a copy would be silently wrong.
//
// No agent reaches the person's own folder, branches and Git settings. An agent's work
// is on a branch of its own, and Land brings it from there into one of the person.
//
// An agent can change every file in its copy, and Git runs programs that files
// name. So Git runs outside the fence only when it does not look at the copy.
package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repo is a repository of the person.
type Repo struct {
	Root   string // its top folder
	common string // its .git folder
}

// Find looks for the repository that holds a folder.
func Find(ctx context.Context, path string) (Repo, error) {
	if !filepath.IsAbs(path) {
		return Repo{}, fmt.Errorf("%q has to be a full path", path)
	}
	if _, err := os.Stat(path); err != nil {
		return Repo{}, err
	}
	out, err := git(ctx, path, nil, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return Repo{}, fmt.Errorf("%s is not in a Git repository that agents can work in: %w", path, err)
	}
	top, common, _ := strings.Cut(strings.TrimSpace(out), "\n")
	r := Repo{top, common}
	if home, _ := os.UserHomeDir(); r.Root == home || r.Root == "/" {
		return Repo{}, fmt.Errorf("agents cannot work in %s: it is too much of the computer", r.Root)
	}
	return r, nil
}

// Head is the commit that new work starts from.
func (r Repo) Head(ctx context.Context) (string, error) {
	out, err := git(ctx, r.Root, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s has no commit yet: agents start from one", r.Root)
	}
	return strings.TrimSpace(out), nil
}

// File reads a file as it was in a commit. A missing one is empty.
func (r Repo) File(ctx context.Context, commit, path string) string {
	out, err := git(ctx, r.Root, nil, "cat-file", "blob", commit+":"+path)
	if err != nil {
		return ""
	}
	return out
}

// safe turns off what would run other programs.
var safe = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false",
	"-c", "core.quotePath=false", "-c", "advice.addEmbeddedRepo=false"}

// git runs Git as the person. It must not look at the files of a copy.
func git(ctx context.Context, dir string, in []byte, args ...string) (string, error) {
	return run(ctx, dir, in, nil, args...)
}

// run also gives Git a file to hold on to.
func run(ctx context.Context, dir string, in []byte, hold *os.File, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append(append([]string{"-C", dir}, safe...), args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	if hold != nil {
		cmd.ExtraFiles = []*os.File{hold}
	}
	var out, said limited
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &out, &said
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err == nil && out.over {
		return "", errors.New("this is too big")
	}
	return out.String(), explain(err, said.String())
}

func explain(err error, said string) error {
	var x *exec.ExitError
	if errors.As(err, &x) {
		return &exitError{x.ExitCode(), strings.TrimSpace(said)}
	}
	return err
}
