package work

import (
	"context"

	"swarm/internal/core"
	"swarm/internal/repo"
)

// Land brings finished work into the branch it is for.
func (w *Workshop) Land(ctx context.Context, f core.Finished) (core.Landed, error) {
	r, err := repo.Find(ctx, f.Repo)
	if err != nil {
		return core.Landed{}, err
	}
	l, err := r.Land(ctx, repo.Work{Branch: f.Branch, Into: f.Into, Title: heading(f.Title), Given: f.Given, Held: f.Held})
	got := core.Landed{Commit: l.Commit, Wait: l.Wait, Held: l.Held}
	if c := l.Clash; c != nil {
		got.Clash = &core.Clash{Base: c.Base, Tip: c.Tip, Files: c.Files, Said: c.Said}
	}
	return got, err
}

// Forget removes the branch of work that has landed.
func (w *Workshop) Forget(ctx context.Context, folder, branch string) error {
	r, err := repo.Find(ctx, folder)
	if err != nil {
		return err
	}
	return r.Forget(ctx, branch)
}
