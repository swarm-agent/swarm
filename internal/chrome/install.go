package chrome

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	plugin "swarm/chrome"
)

const host = "dev.swarmagent.chrome" // the name by which the plugin asks Chrome for the helper

// Folder is what the person loads into Chrome.
func Folder(dir string) string { return filepath.Join(dir, "chrome") }

func starter(dir string) string { return filepath.Join(dir, "chrome-helper") }

// each gives the files of the plugin.
func each(f func(name string, b []byte) error) error {
	list, err := plugin.Files.ReadDir(".")
	for _, e := range list {
		b, err := plugin.Files.ReadFile(e.Name())
		if err == nil {
			err = f(e.Name(), b)
		}
		if err != nil {
			return err
		}
	}
	return err
}

// fresh says whether the plugin in the folder is the one of this program. One that is not there is not missed.
func fresh(dir string) bool {
	if _, err := os.Stat(Folder(dir)); err != nil {
		return true
	}
	return each(func(name string, b []byte) error {
		if now, err := os.ReadFile(filepath.Join(Folder(dir), name)); err != nil || !bytes.Equal(now, b) {
			return errors.New("another one")
		}
		return nil
	}) == nil
}

func ours(dir string) error {
	at := Folder(dir)
	if _, err := os.Lstat(at); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(at, "manifest.json"))
	var m, own struct{ Key string }
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	mine, _ := plugin.Files.ReadFile("manifest.json")
	json.Unmarshal(mine, &own)
	if err != nil || m.Key != own.Key {
		return fmt.Errorf("%s is not Swarm's plugin, so it stays as it is. Move it away first", at)
	}
	return nil
}

func write(dir string) error {
	if err := ours(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(Folder(dir), 0o700); err != nil {
		return err
	}
	return each(func(name string, b []byte) error { return os.WriteFile(filepath.Join(Folder(dir), name), b, 0o600) })
}

// places are where the Chromes of this person look for helpers. there says which of them have been used.
func places() (all []string, there []string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	base, names := os.Getenv("XDG_CONFIG_HOME"), []string{"google-chrome", "chromium", "google-chrome-beta", "google-chrome-unstable", "google-chrome-for-testing"}
	if runtime.GOOS == "darwin" {
		base, names = filepath.Join(home, "Library", "Application Support"), []string{"Google/Chrome", "Chromium", "Google/Chrome Beta", "Google/Chrome Dev", "Google/Chrome Canary", "Google/Chrome for Testing"}
	} else if base == "" {
		base = filepath.Join(home, ".config")
	}
	for _, n := range names {
		at := filepath.Join(base, filepath.FromSlash(n))
		all = append(all, at)
		if i, err := os.Stat(at); err == nil && i.IsDir() {
			there = append(there, at)
		}
	}
	return all, there, nil
}

func registered(at string) string { return filepath.Join(at, "NativeMessagingHosts", host+".json") }

// Install writes the plugin, registers the helper for this person alone, and says what they do then. The helper is
// the program, which is the one of dev.Program.
func Install(dir, program string) (steps []string, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := write(dir); err != nil {
		return nil, err
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	// Swarm leaves a link to the program that runs, in case this one moves.
	script := fmt.Sprintf("#!/bin/sh\n# Made by swarm chrome. Chrome starts this for Swarm's plugin.\np=%s\n[ -x \"$p\" ] || p=%s\nexec \"$p\" chrome-helper --dir %s \"$1\"\n", quote(program), quote(filepath.Join(dir, "program")), quote(dir))
	if err := os.WriteFile(starter(dir), []byte(script), 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(starter(dir), 0o700); err != nil {
		return nil, err
	}
	about, err := json.MarshalIndent(map[string]any{"name": host, "description": "Swarm", "path": starter(dir), "type": "stdio",
		"allowed_origins": []string{"chrome-extension://" + plugin.ID + "/"}}, "", "  ")
	if err != nil {
		return nil, err
	}
	all, there, err := places()
	if err != nil {
		return nil, err
	}
	if len(there) == 0 {
		there = all[:1] // Chrome itself, for when it comes
	}
	for _, at := range there {
		if err := os.MkdirAll(filepath.Dir(registered(at)), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(registered(at), append(about, '\n'), 0o644); err != nil {
			return nil, err
		}
	}
	find := "click Home on the left, press Ctrl+L and paste the path, as the folder is a hidden one"
	if runtime.GOOS == "darwin" {
		find = "press Cmd+Shift+G and paste the path, as the folder is a hidden one"
	}
	steps = []string{
		"Open chrome://extensions in Chrome.",
		"Turn on “Developer mode” at the top right.",
		"Click “Load unpacked” and choose the folder " + Folder(dir) + ": " + find + ".",
		"Click the puzzle piece beside the address bar and pin Swarm, to see when it is in use. Click its icon: it says what it is connected to.",
	}
	return append(steps, boxed()...), nil
}

// boxed names Chromes that are here and cannot start the helper.
func boxed() (notes []string) {
	home, err := os.UserHomeDir()
	if err != nil || runtime.GOOS != "linux" {
		return nil
	}
	for _, b := range []struct{ at, what string }{
		{"/snap/bin/chromium", "The Chromium from the snap"},
		{filepath.Join(home, ".var/app/com.google.Chrome"), "The Chrome from Flatpak"},
		{filepath.Join(home, ".var/app/org.chromium.Chromium"), "The Chromium from Flatpak"},
	} {
		if _, err := os.Stat(b.at); err == nil {
			notes = append(notes, b.what+" on this computer does not work with this: it is shut off from other programs. Use Chrome or Chromium from a normal package.")
		}
	}
	return notes
}

// Remove takes away what Install made. The plugin itself the person removes in Chrome.
func Remove(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	all, _, err := places()
	if err != nil {
		return err
	}
	for _, at := range all {
		if err := os.Remove(registered(at)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := os.Remove(starter(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := ours(dir); err != nil {
		return err
	}
	return os.RemoveAll(Folder(dir))
}
