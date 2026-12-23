package repo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Which files are on the disk, in Git's own words.
const (
	topFiles = "/*\n!/*/\n"
	allFiles = "/*\n"
)

// moveTime is the most that putting files on the disk or taking them off takes.
const moveTime = 10 * time.Minute

func (c *Copy) want(files string) error {
	return os.WriteFile(filepath.Join(c.admin, "info", "sparse-checkout"), []byte(files), 0o600)
}

// Fill puts every file on the disk.
func (c *Copy) Fill(ctx context.Context) error {
	if c.full {
		return nil
	}
	if err := c.settle(); err != nil {
		return err
	}
	away, err := c.away(ctx)
	if err != nil {
		return err
	}
	if err := c.move(ctx, filling, away, allFiles); err != nil {
		return fmt.Errorf("open the whole copy: %w", err)
	}
	c.full = true
	return nil
}

// Shrink takes the files off the disk that Git has too. What the agent changed or
// made stays.
func (c *Copy) Shrink(ctx context.Context) error {
	if !c.full {
		return nil
	}
	c.full = false // even if it fails halfway
	if err := c.settle(); err != nil {
		return err
	}
	gone, err := c.behind(ctx, false, "ls-files", "-z", "--deleted")
	if err != nil {
		return err
	}
	// The agent deleted these. From here on, every other file that is missing was
	// taken away by Git.
	if err := c.mark("--force-remove", split(gone)); err != nil {
		return err
	}
	return c.move(ctx, shrinking, nil, topFiles)
}

// Git writes down what is on the disk only when it is done. If it is cut off
// before that, half a file or a missing one looks like the work of the agent. So a
// note says what Git is about to do, and settle puts things right.
const (
	noteFile  = "moving"
	filling   = "fill"
	shrinking = "shrink"
)

func (c *Copy) move(ctx context.Context, what string, files []string, want string) error {
	note := filepath.Join(c.place, noteFile)
	if err := os.WriteFile(note+".new", []byte(strings.Join(append([]string{what}, files...), "\x00")), 0o600); err != nil {
		return err
	}
	if err := os.Rename(note+".new", note); err != nil {
		return err
	}
	err := c.want(want)
	if err == nil {
		ctx, cancel := context.WithTimeoutCause(ctx, moveTime, errors.New("it took too long"))
		_, err = c.behind(ctx, true, "sparse-checkout", "reapply")
		cancel()
	}
	if err != nil {
		return errors.Join(err, c.settle())
	}
	return os.Remove(note)
}

// settle repairs a copy after Git was cut off while it moved files. No agent has
// touched the copy since then.
func (c *Copy) settle() error {
	note := filepath.Join(c.place, noteFile)
	b, err := os.ReadFile(note)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	what, rest, _ := strings.Cut(string(b), "\x00")
	files := split(rest)
	if what == filling {
		// These were not on the disk before. Any that are now can be half a file.
		for _, p := range files {
			if err := c.files.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	} else {
		all, err := c.list("--cached")
		if err != nil {
			return err
		}
		for _, e := range all {
			if _, err := c.files.Lstat(e.path); e.tag != "S" && errors.Is(err, fs.ErrNotExist) {
				files = append(files, e.path)
			}
		}
	}
	if err := c.want(topFiles); err != nil {
		return err
	}
	if err := c.mark("--skip-worktree", files); err != nil {
		return err
	}
	c.full = false
	return os.Remove(note)
}

// away names the files that only Git has. What an agent wrote over one of them
// counts as being on the disk.
func (c *Copy) away(ctx context.Context) ([]string, error) {
	all, err := c.list("--cached")
	if err != nil {
		return nil, err
	}
	var away, here []string
	for _, e := range all {
		if e.tag != "S" {
			continue
		}
		if _, err := c.files.Lstat(e.path); err == nil {
			here = append(here, e.path)
		} else {
			away = append(away, e.path)
		}
	}
	return away, c.mark("--no-skip-worktree", here)
}

type listed struct{ tag, path string }

// list gives Git's list as it was saved. It looks at the list only, not at the copy.
func (c *Copy) list(which string) ([]listed, error) {
	out, err := git(context.Background(), c.Repo.Root, nil, "--git-dir="+c.admin, "--work-tree="+c.Dir, "-c", "sparse.expectFilesOutsideOfPatterns=true", "ls-files", "-t", "-z", which, ":(top)")
	if err != nil {
		return nil, err
	}
	var all []listed
	for _, l := range split(out) {
		tag, p, _ := strings.Cut(l, " ")
		all = append(all, listed{tag, p})
	}
	return all, nil
}

// mark changes what Git's list says about files.
func (c *Copy) mark(how string, files []string) error {
	for part := range slices.Chunk(files, 1000) {
		if _, err := c.behind(context.Background(), true, append([]string{"-c", "sparse.expectFilesOutsideOfPatterns=true", "update-index", how, "--"}, part...)...); err != nil {
			return err
		}
	}
	return nil
}

// split cuts what Git gives with -z.
func split(s string) []string {
	if s = strings.TrimSuffix(s, "\x00"); s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}
