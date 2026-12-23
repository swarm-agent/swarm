package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"swarm/internal/fence"
)

// Copy is one agent's copy of a repository. One goroutine uses it at a time.
type Copy struct {
	Repo   Repo
	Dir    string // where the files are
	Tmp    string // what the agent sees as /tmp
	Branch string // gets the work
	Base   string // the commit the work started from

	place string // holds all of the above
	admin string // Git's own folder for this copy
	tip   string // the commit that is checked out
	full  bool   // every file is on the disk
	fence *fence.Fence
	files *os.Root // never leads out of the copy, whatever links an agent makes
}

// Names of what is in a copy's place besides the files.
const (
	readyFile  = "ready" // exists while the copy is whole; holds the path of admin
	configFile = "config"
	tmpDir     = "tmp"
)

// Open gives the copy in a place. If there is none it makes one, with the work
// that is on the branch, or from base if there is no branch.
func (r Repo) Open(ctx context.Context, f *fence.Fence, place, branch, base string) (*Copy, error) {
	c := &Copy{Repo: r, Branch: branch, Base: base, place: place, fence: f,
		Dir: filepath.Join(place, filepath.Base(r.Root)), Tmp: filepath.Join(place, tmpDir)}
	if filepath.Base(r.Root) == tmpDir || filepath.Base(r.Root) == readyFile || filepath.Base(r.Root) == configFile {
		c.Dir += "-copy"
	}
	admin, err := os.ReadFile(filepath.Join(place, readyFile))
	if errors.Is(err, fs.ErrNotExist) {
		if err = c.make(ctx); err != nil {
			c.delete()
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		c.admin = string(admin)
		os.Remove(filepath.Join(c.admin, "index.lock")) // Swarm was killed: nobody holds it
		tip, err := os.ReadFile(filepath.Join(c.admin, "HEAD"))
		if err != nil {
			return nil, fmt.Errorf("the copy in %s has lost its repository: %w", c.Dir, err)
		}
		c.tip = strings.TrimSpace(string(tip))
	}
	c.files, err = os.OpenRoot(c.Dir)
	return c, err
}

func (c *Copy) make(ctx context.Context) error {
	// Without the ready file nothing in here was ever used.
	if err := Delete(c.place); err != nil {
		return err
	}
	if err := os.MkdirAll(c.Tmp, 0o700); err != nil {
		return err
	}
	c.tip = c.Base
	if out, err := git(ctx, c.Repo.Root, nil, "rev-parse", "--verify", "--quiet", c.ref()+"^{commit}"); err == nil {
		c.tip = strings.TrimSpace(out)
	}
	if _, err := git(ctx, c.Repo.Root, nil, "worktree", "add", "-f", "--no-checkout", "--detach", c.Dir, c.tip); err != nil {
		return err
	}
	link, err := os.ReadFile(filepath.Join(c.Dir, ".git"))
	if err != nil {
		return err
	}
	c.admin = strings.TrimSpace(strings.TrimPrefix(string(link), "gitdir: "))
	if err := os.MkdirAll(filepath.Join(c.admin, "info"), 0o700); err != nil {
		return err
	}
	if err := c.config(ctx); err != nil {
		return err
	}
	if err := c.want(topFiles); err != nil {
		return err
	}
	if _, err := c.behind(ctx, true, "read-tree", "-mu", "HEAD"); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.place, readyFile), []byte(c.admin), 0o600)
}

func (c *Copy) ref() string { return "refs/heads/" + c.Branch }

// config writes the settings Git has inside the fence. The person's own can hold
// passwords in addresses, and names of programs to run.
func (c *Copy) config(ctx context.Context) error {
	out, err := git(ctx, c.Repo.Root, nil, "config", "--file", filepath.Join(c.Repo.common, "config"), "--list", "-z")
	if err != nil {
		return err
	}
	file := filepath.Join(c.place, configFile)
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		return err
	}
	keep := []string{"core.repositoryformatversion", "core.filemode", "core.symlinks", "core.ignorecase", "core.precomposeunicode",
		"core.autocrlf", "core.eol", "core.safecrlf", "core.bare", "user.name", "user.email"}
	for _, kv := range strings.Split(out, "\x00") {
		k, v, _ := strings.Cut(kv, "\n")
		if slices.Contains(keep, k) || strings.HasPrefix(k, "extensions.") {
			if _, err := git(ctx, c.Repo.Root, nil, "config", "--file", file, k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Mounts is what Git needs inside the fence. An agent can only look: Swarm saves
// its work, so it has no way to change a branch, a hook or a setting.
func (c *Copy) Mounts(write bool) []fence.Mount {
	m := []fence.Mount{
		{From: filepath.Join(c.place, configFile), To: filepath.Join(c.Repo.common, "config")},
		{From: c.admin, To: c.admin, Write: write},
		{From: filepath.Join(c.Repo.common, "objects"), To: filepath.Join(c.Repo.common, "objects"), Write: write},
		{From: filepath.Join(c.Dir, ".git"), To: filepath.Join(c.Dir, ".git")},
	}
	for _, name := range []string{"HEAD", "refs", "packed-refs", "reftable", "logs", "info", "shallow"} {
		p := filepath.Join(c.Repo.common, name)
		m = append(m, fence.Mount{From: p, To: p})
	}
	others, _ := os.ReadFile(filepath.Join(c.Repo.common, "objects", "info", "alternates"))
	for _, p := range strings.Fields(string(others)) {
		if filepath.IsAbs(p) {
			m = append(m, fence.Mount{From: p, To: p})
		}
	}
	return m
}

// behind runs Git on the files of the copy, behind the fence. With write it can
// change the copy and add to the repository, but not to its branches.
func (c *Copy) behind(ctx context.Context, write bool, args ...string) (string, error) {
	var out, said limited
	job := fence.Job{
		Args:   append(append([]string{"git", "-c", "core.sparseCheckout=true", "-c", "core.sparseCheckoutCone=true"}, safe...), args...),
		Dir:    c.Dir,
		Mounts: c.Mounts(write),
		Env:    []string{"GIT_DIR=" + c.admin, "GIT_WORK_TREE=" + c.Dir, "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"},
		Out:    &out, Err: &said,
	}
	if write {
		job.Write = []string{c.Dir}
	} else {
		job.Read = []string{c.Dir}
	}
	code, err := c.fence.Run(ctx, job)
	if err == nil && out.over {
		err = errors.New("this gives too much: narrow it down")
	}
	if err == nil && code != 0 {
		err = &exitError{code, strings.TrimSpace(said.String())}
	}
	return out.String(), err
}

// limited keeps up to 64 MB.
type limited struct {
	bytes.Buffer
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.over = l.over || l.Len()+len(p) > 64<<20; l.over {
		return len(p), nil
	}
	return l.Buffer.Write(p)
}

type exitError struct {
	code int
	said string
}

func (e *exitError) Error() string {
	if e.said == "" {
		return fmt.Sprintf("git ended with code %d", e.code)
	}
	return e.said
}

// Which files are on the disk, in Git's own words.
const (
	topFiles = "/*\n!/*/\n"
	allFiles = "/*\n"
)

func (c *Copy) want(files string) error {
	return os.WriteFile(filepath.Join(c.admin, "info", "sparse-checkout"), []byte(files), 0o600)
}

// Fill puts every file on the disk.
func (c *Copy) Fill(ctx context.Context) error {
	if c.full {
		return nil
	}
	if err := c.want(allFiles); err != nil {
		return err
	}
	if _, err := c.behind(ctx, true, "sparse-checkout", "reapply"); err != nil {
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
	gone, err := c.behind(ctx, false, "ls-files", "-z", "--deleted")
	if err != nil {
		return err
	}
	if gone != "" { // or Git takes a file that the agent deleted for one that was shrunk away
		args := append([]string{"update-index", "--force-remove", "--"}, strings.Split(strings.TrimSuffix(gone, "\x00"), "\x00")...)
		for part := range slices.Chunk(args[3:], 1000) {
			if _, err := c.behind(ctx, true, append(slices.Clone(args[:3]), part...)...); err != nil {
				return err
			}
		}
	}
	if err := c.want(topFiles); err != nil {
		return err
	}
	_, err = c.behind(ctx, true, "sparse-checkout", "reapply")
	return err
}

// Save puts everything in the copy on the branch, except what Git ignores. It
// says whether the branch now holds work.
func (c *Copy) Save(ctx context.Context, title string) (bool, error) {
	if err := c.adopt(ctx); err != nil {
		return false, err
	}
	if _, err := c.behind(ctx, true, "add", "--all", "--sparse"); err != nil {
		return false, err
	}
	tree, err := c.behind(ctx, true, "write-tree")
	if err != nil {
		return false, err
	}
	tree = strings.TrimSpace(tree)
	old, err := git(ctx, c.Repo.Root, nil, "rev-parse", c.tip+"^{tree}")
	if err != nil {
		return false, err
	}
	if tree == strings.TrimSpace(old) {
		return c.tip != c.Base, nil
	}
	if where := c.openElsewhere(ctx); where != "" {
		return false, fmt.Errorf("the branch %s is open in %s: switch that folder to another branch and send a message to try again", c.Branch, where)
	}
	args := []string{"commit-tree", tree, "-p", c.tip, "-F", "-"}
	if _, err := git(ctx, c.Repo.Root, nil, "config", "user.email"); err != nil {
		args = append([]string{"-c", "user.name=Swarm", "-c", "user.email=swarm@localhost"}, args...)
	}
	commit, err := git(ctx, c.Repo.Root, []byte(title+"\n"), args...)
	if err != nil {
		return false, err
	}
	commit = strings.TrimSpace(commit)
	was := c.tip
	if _, err := git(ctx, c.Repo.Root, nil, "rev-parse", "--verify", "--quiet", c.ref()); err != nil {
		was = "" // there must be no branch yet
	}
	if _, err := git(ctx, c.Repo.Root, nil, "update-ref", "-m", "swarm: save", c.ref(), commit, was); err != nil {
		return false, fmt.Errorf("somebody else changed the branch %s: %w", c.Branch, err)
	}
	c.tip = commit
	return true, os.WriteFile(filepath.Join(c.admin, "HEAD"), []byte(commit+"\n"), 0o600)
}

// adopt makes repositories that the agent created inside its copy, as many
// starter tools do, into plain folders. Git would save only their names.
func (c *Copy) adopt(ctx context.Context) error {
	for {
		out, err := c.behind(ctx, false, "ls-files", "-z", "--others", "--exclude-standard")
		if err != nil {
			return err
		}
		found := false
		for _, p := range strings.Split(out, "\x00") {
			if strings.HasSuffix(p, "/") {
				if err := c.files.RemoveAll(filepath.Join(p, ".git")); err != nil {
					return err
				}
				found = true
			}
		}
		if !found {
			return nil
		}
	}
}

// openElsewhere gives the folder in which the person has the branch open.
func (c *Copy) openElsewhere(ctx context.Context) string {
	out, _ := git(ctx, c.Repo.Root, nil, "worktree", "list", "--porcelain")
	var dir string
	for _, l := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			dir = p
		} else if l == "branch "+c.ref() {
			return dir
		}
	}
	return ""
}

// Remove deletes the copy. Save it first.
func (c *Copy) Remove() error {
	if c.files != nil {
		c.files.Close()
	}
	return c.delete()
}

func (c *Copy) delete() error {
	// Once this file is gone, what is left counts as never used. Without that, a
	// crash halfway would look as if the agent had deleted half its files.
	if err := os.Remove(filepath.Join(c.place, readyFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := Delete(c.place); err != nil {
		return err
	}
	if c.admin != "" && filepath.Dir(c.admin) == filepath.Join(c.Repo.common, "worktrees") {
		return os.RemoveAll(c.admin)
	}
	return nil
}

var chmod sync.Mutex

// Delete removes a folder of Swarm's own, also what tools made read-only in it.
func Delete(dir string) error {
	err := os.RemoveAll(dir)
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	chmod.Lock()
	defer chmod.Unlock()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}
