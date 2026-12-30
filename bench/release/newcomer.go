package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// keyName is the variable with a key for Google: see docs/releasing.md. Only the test below gets what is in it.
const keyName = "SWARM_RELEASE_GOOGLE_KEY"

// pictures is what the folder with those of the test below is called, behind the name of the archive.
const pictures = ".pictures"

var googleKey string

// hidden is a text without the key, whoever wrote it there.
func hidden(text string) string {
	if googleKey == "" {
		return text
	}
	return strings.ReplaceAll(text, googleKey, "[the key]")
}

// newcomer goes through the whole first start with a real Google model, as in bench/app/newcomer.go, and has an agent make
// a small change. The pictures of its steps stay, unlike all else.
func (t *try) newcomer(ctx context.Context) error {
	if googleKey == "" {
		return unknown("there is no key for Google in %s", keyName)
	}
	t.in = googleKey
	err := t.app(ctx, "newcomer", "google")
	made, _ := filepath.Glob(filepath.Join(t.own, "swarm-newcomer*"))
	for _, dir := range made {
		to := t.file + pictures
		if e := os.CopyFS(to, os.DirFS(dir)); e != nil {
			fmt.Fprintf(&t.out, "  the pictures could not be kept: %v\n", e)
		} else if fmt.Fprintf(&t.out, "  the pictures stay in %s\n", to); err != nil {
			err = fmt.Errorf("%w\npictures up to where it stopped are in %s", err, to)
		}
	}
	return err
}
