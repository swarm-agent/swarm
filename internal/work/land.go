package work

import (
	"context"
	"path/filepath"

	"swarm/internal/core"
	"swarm/internal/deliver"
	"swarm/internal/repo"
)

const (
	quickDir   = "quick" // where the quick part of a check runs
	mostPassed = 200
)

// Land brings finished work into the branch it is for.
func (w *Workshop) Land(ctx context.Context, f core.Finished) (core.Landed, error) {
	r, err := repo.Find(ctx, f.Repo)
	if err != nil {
		return core.Landed{}, err
	}
	work := repo.Work{Branch: f.Branch, Into: f.Into, Title: heading(f.Title), Given: f.Given, Held: f.Held}
	unsure := map[string]string{}
	if len(f.Rules) > 0 {
		work.Quick = func(ctx context.Context, top, commit, what string) (no string, sure bool) {
			sure = true
			for _, d := range f.Rules {
				if unsure[d.Project] != "" { // the branch moved meanwhile: once is enough to wait
					sure = false
					continue
				}
				a := w.quick(ctx, r, d, top, commit, what)
				if a.No != "" {
					return a.No, true
				}
				if a.Unsure != "" {
					unsure[d.Project], sure = a.Unsure, false
				}
			}
			return "", sure
		}
	}
	l, err := r.Land(ctx, work)
	got := core.Landed{Commit: l.Commit, Wait: l.Wait, Held: l.Held, No: l.No, Unsure: unsure}
	if c := l.Clash; c != nil {
		got.Clash = &core.Clash{Base: c.Base, Tip: c.Tip, Files: c.Files, Said: c.Said}
	}
	return got, err
}

// quick runs the quick part of a check on a commit that would go in, with the files of the branch as it is without it.
// Work that waits is tried every few seconds, so what did not say no to it is kept.
func (w *Workshop) quick(ctx context.Context, r repo.Repo, d core.Delivery, top, commit, what string) deliver.Answer {
	rule := d.Project + "\n" + d.Quick
	key := rule + "\n" + what
	w.mu.Lock()
	a, ok := w.passed[key]
	if !ok {
		a, ok = w.slow[rule].Skip()
	}
	w.mu.Unlock()
	if ok {
		return a
	}
	a = deliver.Quick(ctx, w.runner, filepath.Join(w.dir, quickDir, d.Project), r, d.DeliverySetting, top, []string{commit})[commit]
	w.mu.Lock()
	defer w.mu.Unlock()
	slow := w.slow[rule]
	slow.Heard(a)
	w.slow[rule] = slow
	if a.No == "" {
		if len(w.passed) >= mostPassed {
			clear(w.passed)
		}
		w.passed[key] = a
	}
	return a
}

// Forget removes the branch of work that has landed.
func (w *Workshop) Forget(ctx context.Context, folder, branch string) error {
	r, err := repo.Find(ctx, folder)
	if err != nil {
		return err
	}
	return r.Forget(ctx, branch)
}
