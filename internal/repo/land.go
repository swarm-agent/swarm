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
	"syscall"
	"time"
)

// Work is finished work on a branch, which should go into another one.
type Work struct {
	Branch, Into string
	Title        string   // for the commit
	Given        string   // the Clash.Tip that the agent already had to settle
	Held         []string // files that somebody else is settling now

	// Quick looks at the commit that would go in, on top of another one, if there is something that no later commit
	// can repair. what is the same for commits that differ only in their time. no is why it must not go in, and sure
	// says whether there was an answer at all.
	Quick func(ctx context.Context, top, commit, what string) (no string, sure bool)
}

// Landed is what became of a try. One of its fields is set.
type Landed struct {
	Commit string // the work is in the branch, as this one commit
	Clash  *Clash // it does not fit; the work's own branch now holds both sides
	Wait   string // it fits, but cannot go in now, and why
	Held   bool   // it changes a file that is held, so it was not tried
	No     string // Work.Quick said no, and why. Nothing changed
}

// Clash is for the agent that made the work. Its branch now starts from the newest
// state of the other one, with both sides of what does not fit together.
type Clash struct {
	Base  string   // the commit that the branch starts from now
	Tip   string   // the commit on it that has both sides
	Files []string // where to look
	Said  string   // what Git says about them; empty if marks were left
}

const (
	marks     = "^(<{7}|>{7}) [0-9a-f]{40}" // how Git names the two sides that Land gives it
	unsettled = "\n\nThis is not settled yet:\n"
)

// Land puts work into a branch of the person, as one commit on top of it. If the
// person has that branch open in a folder, its files change too, but never one with
// changes that are not committed. For one repository it is called for one work after
// the other. After a crash it can be done again.
func (r Repo) Land(ctx context.Context, w Work) (Landed, error) {
	lock, err := r.alone(ctx)
	if err != nil {
		return Landed{}, err
	}
	defer lock.Close()
	work, err := r.commit(ctx, "refs/heads/"+w.Branch)
	if err != nil {
		return Landed{}, fmt.Errorf("the branch %s is gone", w.Branch)
	}
	for range 20 {
		top, err := r.commit(ctx, "refs/heads/"+w.Into)
		if err != nil {
			return Landed{}, fmt.Errorf("the branch %s is not there any more", w.Into)
		}
		if done, err := r.commit(ctx, landed(work)); err == nil {
			if r.holds(ctx, top, done) {
				return Landed{Commit: done}, nil // Swarm was killed right after it did this
			}
			r.unnote(ctx, work) // that try did not get so far
		}
		brought, err := r.brought(ctx, work, top)
		if err != nil {
			return Landed{}, err
		}
		base, err := git(ctx, r.Root, nil, "merge-base", work, top)
		if err != nil {
			return Landed{}, fmt.Errorf("the branches %s and %s have nothing in common", w.Branch, w.Into)
		}
		base = strings.TrimSpace(base)
		if left, err := r.left(ctx, base, work, w.Given); left != nil || err != nil {
			return Landed{Clash: left}, err
		}
		if len(w.Held) > 0 {
			changed, err := r.changed(ctx, base, work)
			if err != nil {
				return Landed{}, err
			}
			if slices.ContainsFunc(changed, func(f string) bool { return slices.Contains(w.Held, f) }) {
				return Landed{Held: true}, nil
			}
		}
		out, err := git(ctx, r.Root, nil, "merge-tree", "--write-tree", "-z", "--name-only", "--messages", top, work)
		var x *exitError
		clashes := errors.As(err, &x) && x.code == 1 && x.said == ""
		if err != nil && !clashes {
			return Landed{}, fmt.Errorf("Git cannot merge %s: %w", w.Branch, err)
		}
		tree, rest, _ := strings.Cut(out, "\x00")
		if clashes {
			if dir, err := r.openIn(ctx, w.Branch); err != nil {
				return Landed{}, err
			} else if dir != "" {
				return Landed{Wait: "it has to be fitted to what is new there, but its own branch " + w.Branch + " is open in " + dir}, nil
			}
			files, said, _ := strings.Cut(rest, "\x00\x00")
			c := &Clash{Base: top, Files: strings.Split(files, "\x00"), Said: messages(said)}
			if c.Tip, err = r.record(ctx, tree, w.Title+unsettled+c.Said, append([]string{top}, brought...)...); err != nil {
				return Landed{}, err
			}
			_, err = git(ctx, r.Root, nil, "update-ref", "-m", "swarm: newest state", "refs/heads/"+w.Branch, c.Tip, work)
			return Landed{Clash: c}, err
		}
		if old, err := git(ctx, r.Root, nil, "rev-parse", top+"^{tree}"); err != nil {
			return Landed{}, err
		} else if strings.TrimSpace(old) == tree && len(brought) == 0 {
			_, err := git(ctx, r.Root, nil, "update-ref", landed(work), top)
			return Landed{Commit: top}, err // somebody else did the same
		}
		parents := append([]string{top}, brought...)
		commit, no, err := r.judged(ctx, w, tree, parents)
		if err != nil || no != "" {
			return Landed{No: no}, err
		}
		if _, err := git(ctx, r.Root, nil, "update-ref", landed(work), commit); err != nil {
			return Landed{}, err
		}
		failed := r.forward(ctx, lock, w.Into, top, commit)
		now, err := r.commit(ctx, "refs/heads/"+w.Into)
		switch {
		case err != nil:
			return Landed{}, err
		case now == commit || r.holds(ctx, now, commit):
			return Landed{Commit: commit}, nil
		case now == top && failed != nil:
			r.unnote(ctx, work)
			return Landed{Wait: failed.Error()}, nil
		} // or the person committed something meanwhile
	}
	r.unnote(ctx, work)
	return Landed{Wait: "the branch " + w.Into + " keeps changing"}, nil
}

// Plain is the message of work whose title must not be in a commit. Its agent cannot change the title.
const Plain = "Finished work"

// judged makes the commit that goes in, or says why it must not.
func (r Repo) judged(ctx context.Context, w Work, tree string, parents []string) (commit, no string, err error) {
	try := func(text string) (sure bool, err error) {
		if commit, err = r.record(ctx, tree, text, parents...); err != nil || w.Quick == nil {
			return true, err
		}
		said, sure := w.Quick(ctx, parents[0], commit, strings.Join(append(parents[:len(parents):len(parents)], tree, text), "\n"))
		no = said
		return sure, nil
	}
	if _, err = try(w.Title); err != nil || no == "" {
		return commit, "", err
	}
	first := no
	if sure, err := try(Plain); err != nil {
		return "", "", err
	} else if no == "" && !sure {
		no = first
	}
	return commit, no, nil
}

// Forget removes the branch of work that has landed, and Swarm's note about it.
func (r Repo) Forget(ctx context.Context, branch string) error {
	work, err := r.commit(ctx, "refs/heads/"+branch)
	if err != nil {
		return nil // it is gone
	}
	if _, err := r.commit(ctx, landed(work)); err != nil {
		return nil // the person has added to it since, so it is theirs
	}
	if dir, err := r.openIn(ctx, branch); err != nil {
		return err
	} else if dir != "" {
		return fmt.Errorf("the branch %s is open in %s", branch, dir)
	}
	// Both in one call, which goes on when Swarm is killed.
	_, err = git(ctx, r.Root, []byte("delete refs/heads/"+branch+" "+work+"\ndelete "+landed(work)+"\n"), "update-ref", "--stdin")
	return err
}

// landed is where Swarm notes, before a branch moves, which commit stands for a work.
func landed(work string) string { return "refs/swarm/landed/" + work }

// unnote removes the note about a try that did not move the branch. The agent can still
// change its work, and nobody would look for a note about the old one. If it stays, the
// next try removes it.
func (r Repo) unnote(ctx context.Context, work string) {
	git(ctx, r.Root, nil, "update-ref", "-d", landed(work))
}

// Tip is the newest commit of a branch.
func (r Repo) Tip(ctx context.Context, branch string) (string, error) {
	c, err := r.commit(ctx, "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("%s has no branch %s with a commit", r.Root, branch)
	}
	return c, nil
}

func (r Repo) commit(ctx context.Context, name string) (string, error) {
	out, err := git(ctx, r.Root, nil, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	return strings.TrimSpace(out), err
}

// holds says whether a commit is part of what another one stands on.
func (r Repo) holds(ctx context.Context, all, one string) bool {
	_, err := git(ctx, r.Root, nil, "merge-base", "--is-ancestor", one, all)
	return err == nil
}

// left finds what an agent still has to settle: a clash that it was never told of,
// because Swarm was killed right then, or marks that it left in a file.
func (r Repo) left(ctx context.Context, base, work, given string) (*Clash, error) {
	about, err := git(ctx, r.Root, nil, "log", "-1", "--no-show-signature", "--format=%B", work, "--")
	if err != nil {
		return nil, err
	}
	if _, said, ok := strings.Cut(about, unsettled); ok && work != given {
		files, err := r.changed(ctx, base, work)
		return &Clash{Base: base, Tip: work, Files: files, Said: strings.TrimSpace(said)}, err
	}
	files, err := r.changed(ctx, base, work, "--diff-filter=AMRT", "-G"+marks)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	return &Clash{Base: base, Tip: work, Files: files}, nil
}

// changed names the files that are different in two commits.
func (r Repo) changed(ctx context.Context, from, to string, how ...string) ([]string, error) {
	args := append([]string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-only", "-z"}, how...)
	out, err := git(ctx, r.Root, nil, append(args, from, to, "--")...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}

// messages takes what Git says about a clash out of its list, in which each entry
// is a number, that many paths, a kind and a text.
func messages(s string) string {
	var said []string
	for _, f := range strings.Split(s, "\x00") {
		if strings.HasPrefix(f, "CONFLICT") && strings.Contains(f, "): ") {
			said = append(said, strings.TrimSpace(f))
		}
	}
	return strings.Join(said, "\n")
}

// record makes a commit in the name of the person.
func (r Repo) record(ctx context.Context, tree, text string, parents ...string) (string, error) {
	args := []string{"commit-tree", tree, "-F", "-"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	if _, err := git(ctx, r.Root, nil, "config", "user.email"); err != nil {
		args = append([]string{"-c", "user.name=Swarm", "-c", "user.email=swarm@localhost"}, args...)
	}
	out, err := git(ctx, r.Root, []byte(text+"\n"), args...)
	return strings.TrimSpace(out), err
}

// forward moves a branch of the person ahead to a commit that comes after it.
func (r Repo) forward(ctx context.Context, lock *os.File, into, from, to string) error {
	dir, err := r.openIn(ctx, into)
	if err != nil {
		return err
	}
	if dir == "" {
		if where := r.rebasing(into); where != "" {
			return fmt.Errorf("a rebase of %s is going on in %s", into, where)
		}
		_, err := git(ctx, r.Root, nil, "update-ref", "-m", "swarm: merge", "refs/heads/"+into, to, from)
		return err
	}
	// Cut off halfway it would leave a mess in the person's folder.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	_, err = runGit(ctx, dir, nil, lock, "-c", "submodule.recurse=false", "merge", "--ff-only", "--no-overwrite-ignore", "--no-autostash", "--no-verify-signatures", "--no-stat", "--quiet", to)
	if err != nil {
		err = fmt.Errorf("%s in %s", plain(err.Error()), dir)
	}
	return err
}

// plain says what is in the way, without the advice that Git gives to somebody at a
// keyboard.
func plain(s string) string {
	for said, means := range map[string]string{
		"Your local changes to the following files would be overwritten by merge:":  "changes that are not committed: ",
		"The following untracked working tree files would be overwritten by merge:": "files that Git does not know yet: ",
		"The following untracked working tree files would be removed by merge:":     "files that Git does not know yet: ",
		"You have not concluded your merge":                                         "a merge that is not finished",
	} {
		if _, rest, ok := strings.Cut(s, said); ok {
			var files []string
			for _, l := range strings.Split(rest, "\n")[1:] {
				if !strings.HasPrefix(l, "\t") {
					break
				}
				files = append(files, strings.TrimSpace(l))
			}
			if n := len(files) - 10; n > 0 {
				files = append(files[:10], fmt.Sprintf("%d more", n))
			}
			return means + strings.Join(files, ", ")
		}
	}
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && l != "Aborting" && !strings.HasPrefix(l, "hint:") && !strings.HasPrefix(l, "Please ") {
			keep = append(keep, strings.TrimPrefix(l, "error: "))
		}
	}
	return strings.Join(keep, " ")
}

// openIn gives the folder in which the person has a branch open, or nothing. It
// reads Git's own files: "git worktree list" leaves out what it cannot read just
// then, and a branch that moves under an open folder would undo work there. One
// that was deleted without telling Git does not count.
func (r Repo) openIn(ctx context.Context, branch string) (string, error) {
	list, err := os.ReadDir(filepath.Join(r.common, "worktrees"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	on := func(admin string) (bool, error) {
		head, err := os.ReadFile(filepath.Join(admin, "HEAD"))
		if errors.Is(err, fs.ErrNotExist) { // a copy of an agent that is just gone
			return false, nil
		}
		return strings.TrimSpace(string(head)) == "ref: refs/heads/"+branch, err
	}
	for _, e := range list {
		admin := filepath.Join(r.common, "worktrees", e.Name())
		if is, err := on(admin); err != nil {
			return "", err
		} else if !is {
			continue
		}
		link, err := os.ReadFile(filepath.Join(admin, "gitdir"))
		if err != nil {
			return "", err
		}
		dir := strings.TrimSpace(string(link))
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(admin, dir)
		}
		if _, err := os.Stat(dir); err == nil {
			return filepath.Dir(dir), nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if is, err := on(r.common); err != nil || !is {
		return "", err
	}
	setting := func(name string) (string, error) {
		out, err := git(ctx, r.Root, nil, "config", "--file", filepath.Join(r.common, "config"), "--get", name)
		var x *exitError
		if errors.As(err, &x) && x.code == 1 {
			err = nil // it is not set
		}
		return strings.TrimSpace(out), err
	}
	if bare, err := setting("core.bare"); err != nil || bare == "true" {
		return "", err
	}
	dir, err := setting("core.worktree")
	if err != nil {
		return "", err
	}
	switch {
	case dir == "":
		dir = filepath.Dir(r.common)
	case !filepath.IsAbs(dir):
		dir = filepath.Join(r.common, dir)
	}
	return dir, nil
}

// alone waits until nobody else lands work in the repository. The lock is also held
// by every Git that got the file, so one that outlives a Swarm that was killed is
// waited for too.
func (r Repo) alone(ctx context.Context) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(r.common, "swarm.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			f.Close()
			return nil, err
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			f.Close()
			return nil, context.Cause(ctx)
		}
	}
}

// rebasing gives Git's folder of a rebase that will put the branch back when it is
// done. Until then the branch looks as if nobody had it open.
func (r Repo) rebasing(branch string) string {
	dirs, _ := filepath.Glob(filepath.Join(r.common, "worktrees", "*"))
	for _, d := range append(dirs, r.common) {
		for _, kind := range []string{"rebase-merge", "rebase-apply"} {
			name, err := os.ReadFile(filepath.Join(d, kind, "head-name"))
			if err == nil && strings.TrimSpace(string(name)) == "refs/heads/"+branch {
				return d
			}
		}
	}
	return ""
}
