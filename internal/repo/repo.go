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
// Git can start programs that the files of a repository name, such as hooks. Swarm
// itself never lets it.
package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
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
	if at, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return Repo{}, fmt.Errorf("there is no folder %s", path)
	} else if errors.Is(err, fs.ErrPermission) {
		return Repo{}, forbidden(path)
	} else if err != nil {
		return Repo{}, err
	} else if !at.IsDir() {
		return Repo{}, fmt.Errorf("the path %s leads to a file, not to a folder", path)
	}
	out, err := git(ctx, path, nil, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if errors.Is(err, exec.ErrNotFound) {
		return Repo{}, errors.New("Git is not installed on this computer, and agents need it")
	}
	if err != nil {
		switch why := err.Error(); {
		case strings.Contains(why, "not a git repository (or any"):
			return Repo{}, fmt.Errorf("the folder %s is not in a Git repository", path)
		case strings.Contains(why, "Permission denied"):
			return Repo{}, forbidden(path)
		}
		return Repo{}, fmt.Errorf("%s is not in a Git repository that agents can work in: %w", path, err)
	}
	top, common, _ := strings.Cut(strings.TrimSpace(out), "\n")
	r := Repo{top, common}
	if home, _ := os.UserHomeDir(); r.Root == home || r.Root == "/" {
		return Repo{}, fmt.Errorf("agents cannot work in %s: it is too much of the computer", r.Root)
	}
	return r, nil
}

func forbidden(path string) error {
	return fmt.Errorf("Swarm is not allowed to read the folder %s", path)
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
	return runGit(ctx, dir, in, nil, args...)
}

// runGit also gives Git a file to hold on to.
func runGit(ctx context.Context, dir string, in []byte, hold *os.File, args ...string) (string, error) {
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
