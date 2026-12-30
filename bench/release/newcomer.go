package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// pictures is what the folder with those of the tests below is called, behind the name of the archive. Each provider has one in it.
const pictures = ".pictures"

// newcomer goes through the whole first start with a real model of the provider, as in bench/app/newcomer.go, and has an agent
// make a small change. The pictures of its steps stay, unlike all else.
func (t *try) newcomer(ctx context.Context) error {
	return t.pictured(ctx, "swarm-newcomer*", "newcomer", t.provider, "real")
}

// voices connects the real ElevenLabs, has it read an answer aloud, and lets it hear that, as in bench/app/elevenlabs.go.
func (t *try) voices(ctx context.Context) error {
	return t.pictured(ctx, "swarm-elevenlabs*", t.provider, "real")
}

// pictured runs a part of bench/app with the key of the provider, and keeps the pictures, which are in a folder with such a name.
func (t *try) pictured(ctx context.Context, folder string, args ...string) error {
	if err := t.needsKey(); err != nil {
		return err
	}
	err := t.app(ctx, args...)
	made, _ := filepath.Glob(filepath.Join(t.own, folder))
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
