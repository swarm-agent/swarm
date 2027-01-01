package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// What follows only looks at the person's own folder.

// Search is Copy.Search in the original.
func (r Repo) Search(ctx context.Context, pattern, dir, files string) ([]Match, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, searchTime, errors.New("the search took too long: narrow it down"))
	defer cancel()
	return grep(func(args ...string) (string, error) {
		out, err := git(ctx, r.Root, nil, args...)
		var x *exitError
		if errors.As(err, &x) && x.said != "" {
			return "", &exitError{code: 2, said: x.said}
		}
		return out, err
	}, pattern, dir, files, "--untracked")
}

// Branch is the one that the folder is on, or empty.
func (r Repo) Branch(ctx context.Context) string {
	out, err := git(ctx, r.Root, nil, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(out), "refs/heads/")
	if !ok {
		return ""
	}
	return name
}

// Now says which branch is open and what its last commit is.
func (r Repo) Now(ctx context.Context) string {
	branch, err := git(ctx, r.Root, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		branch = "no branch"
	}
	last, err := git(ctx, r.Root, nil, "log", "-1", "--no-show-signature", "--format=%cr: %s")
	if err != nil {
		last = "no commit yet"
	}
	return "on " + strings.TrimSpace(branch) + ", last commit " + strings.TrimSpace(last)
}

// Changes shows what is different in a commit since base: which files, or with
// whole every line.
func (r Repo) Changes(ctx context.Context, base, commit string, whole bool) (string, error) {
	how := "--stat=100"
	if whole {
		how = "--patch"
	}
	return git(ctx, r.Root, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-color", how, base, commit, "--")
}

// CanStart says whether Start can make a repository there: the folder has to be new
// or empty, and not inside another repository.
func CanStart(ctx context.Context, dir string) error {
	if list, err := os.ReadDir(dir); err == nil && len(list) > 0 {
		return fmt.Errorf("%s is not empty. If it has no Git repository yet, its owner has to make one there and commit what belongs in it", dir)
	}
	there := dir // or the nearest folder above it that is there
	for there != filepath.Dir(there) {
		if _, err := os.Stat(there); err == nil {
			break
		}
		there = filepath.Dir(there)
	}
	if out, err := git(ctx, there, nil, "rev-parse", "--show-toplevel"); err == nil {
		if home, _ := os.UserHomeDir(); filepath.Clean(strings.TrimSpace(out)) != home {
			return fmt.Errorf("%s is already inside the repository %s", dir, strings.TrimSpace(out))
		}
	}
	return nil
}

// Start makes a new repository with one empty commit, because agents start from a
// commit.
func Start(ctx context.Context, dir string) error {
	if err := CanStart(ctx, dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := git(ctx, dir, nil, "init", "--quiet"); err != nil {
		return err
	}
	commit := []string{"-c", "commit.gpgSign=false", "commit", "--quiet", "--allow-empty", "-m", "Start"}
	_, err := git(ctx, dir, nil, commit...)
	if err != nil { // the person has no name in Git's settings
		_, err = git(ctx, dir, nil, append([]string{"-c", "user.name=Swarm", "-c", "user.email=swarm@localhost"}, commit...)...)
	}
	return err
}
