package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// pictures is what the folder with those of the test below is called, behind the name of the archive. Each provider has one in it.
const pictures = ".pictures"

// newcomer goes through the whole first start with a real model of the provider, as in bench/app/newcomer.go, and has an agent
// make a small change. The pictures of its steps stay, unlike all else.
func (t *try) newcomer(ctx context.Context) error {
	if err := t.needsKey(); err != nil {
		return err
	}
	err := t.app(ctx, "newcomer", t.provider, "real")
	made, _ := filepath.Glob(filepath.Join(t.own, "swarm-newcomer*"))
	for _, dir := range made {
		to := filepath.Join(t.file+pictures, t.provider)
		if e := os.CopyFS(to, os.DirFS(dir)); e != nil {
			fmt.Fprintf(&t.out, "  the pictures could not be kept: %v\n", e)
		} else if fmt.Fprintf(&t.out, "  the pictures stay in %s\n", to); err != nil {
			err = fmt.Errorf("%w\npictures up to where it stopped are in %s", err, to)
		}
	}
	return err
}
