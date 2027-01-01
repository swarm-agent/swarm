package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrTangled says that work cannot be taken out without a decision.
var ErrTangled = errors.New("it cannot be undone cleanly")

// Undo makes a commit on top that takes out what other commits brought, and moves no branch. The
// newest of them comes first. What came after them stays.
func (r Repo) Undo(ctx context.Context, top string, works []string, text string) (string, error) {
	tree := func(of string) (string, error) {
		out, err := git(ctx, r.Root, nil, "rev-parse", "--verify", "--quiet", of+"^{tree}")
		return strings.TrimSpace(out), err
	}
	was, err := tree(top)
	if err != nil {
		return "", err
	}
	now := was
	for _, w := range works {
		if !r.holds(ctx, top, w) {
			return "", fmt.Errorf("%w: %.9s is not in it", ErrTangled, w)
		}
		out, err := git(ctx, r.Root, nil, "rev-parse", w+"^@")
		if err != nil {
			return "", err
		}
		before := strings.Fields(out)
		if len(before) != 1 { // it brought in what a remote has, which nobody may undo there
			return "", fmt.Errorf("%w: %.9s is a merge, or the first commit", ErrTangled, w)
		}
		// Git merges the way back into what is there: from with the work to without it. The three commits only
		// tell it so, and nothing keeps them.
		var with, without string
		if with, err = tree(w); err != nil {
			return "", err
		}
		if without, err = tree(before[0]); err != nil {
			return "", err
		}
		if with, err = r.record(ctx, with, "with"); err != nil {
			return "", err
		}
		if without, err = r.record(ctx, without, "without", with); err != nil {
			return "", err
		}
		here, err := r.record(ctx, now, "here", with)
		if err != nil {
			return "", err
		}
		out, err = git(ctx, r.Root, nil, "merge-tree", "--write-tree", "-z", "--name-only", "--no-messages", here, without)
		var x *exitError
		if errors.As(err, &x) && x.code == 1 && x.said == "" {
			_, files, _ := strings.Cut(out, "\x00")
			return "", fmt.Errorf("%w: newer work changed the same in %s", ErrTangled, strings.Join(strings.Split(strings.Trim(files, "\x00"), "\x00"), ", "))
		} else if err != nil {
			return "", fmt.Errorf("Git cannot undo %.9s: %w", w, err)
		}
		now, _, _ = strings.Cut(out, "\x00")
	}
	if now == was {
		return "", fmt.Errorf("%w: nothing of it is there any more", ErrTangled)
	}
	return r.record(ctx, now, text, top)
}

// Move brings a branch of the person from one commit to a newer one, like Land does. wait says
// why that cannot be now.
func (r Repo) Move(ctx context.Context, branch, from, to string) (wait string, err error) {
	lock, err := r.alone(ctx)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	now, err := r.Tip(ctx, branch)
	if err != nil {
		return "", err
	}
	if now != from {
		return "something new went in", nil
	}
	failed := r.forward(ctx, lock, branch, from, to)
	if now, err = r.Tip(ctx, branch); err == nil && !r.holds(ctx, now, to) {
		wait = "the branch did not move"
		if failed != nil {
			wait = failed.Error()
		}
	}
	return wait, err
}
