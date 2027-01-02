package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// pictures is what the folder with those of the tests below is called, behind the name of the archive. Each provider has one in it, and one more for each further run: see again.go.
const pictures = ".pictures"

// newcomer goes through the whole first start with a real model of the provider, as in bench/app/newcomer.go, has an agent
// make a small change, and sends a picture and a PDF. The pictures of its steps stay, unlike all else.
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
	return t.shown(ctx, folder, args...)
}

// signsIn goes the way of newcomer where a person signs in, for which no key can be stored. It needs none, and only a stand-in on
// this computer plays the sign-in and the models: it says nothing about the real service.
func (t *try) signsIn(ctx context.Context) error {
	return t.shown(ctx, "swarm-newcomer*", "newcomer", t.provider)
}

// shown is pictured without a key.
func (t *try) shown(ctx context.Context, folder string, args ...string) error {
	return t.keeps(folder, t.provider, t.app(ctx, args...))
}

// keeps has the pictures in a folder with such a name stay beside the archive, under this name, and says where, also in the err of a test that failed.
func (t *try) keeps(folder, name string, err error) error {
	made, _ := filepath.Glob(filepath.Join(t.own, folder))
	for _, dir := range made {
		to := filepath.Join(t.file+pictures, name)
		if t.nth > 1 {
			to += fmt.Sprint("-", t.nth)
		}
		if e := os.CopyFS(to, os.DirFS(dir)); e != nil {
			fmt.Fprintf(&t.out, "  the pictures could not be kept: %v\n", e)
		} else if fmt.Fprintf(&t.out, "  the pictures stay in %s\n", to); err != nil {
			err = fmt.Errorf("%w\npictures up to where it stopped are in %s", err, to)
		}
	}
	return err
}
