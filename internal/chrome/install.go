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
	"slices"
	"strings"
	"unicode/utf8"

	plugin "swarm/chrome"
)

const host = "dev.swarmagent.chrome" // the name by which the plugin asks Chrome for the helper

// Name is the folder that the person drags into Chrome. It is in their home folder, where they see it.
const Name = "Swarm for Chrome"

// folders are where the plugin can be loaded from: the one of today, and the hidden one of before, which Chromes still use.
func folders(dir string) (now, before string, err error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, Name), filepath.Join(dir, "chrome"), err
}

// loaded gives the folders that are there, and are the plugin's.
func loaded(dir string) (there []string) {
	now, before, err := folders(dir)
	if err != nil {
		return nil
	}
	for _, at := range []string{now, before} {
		if _, err := os.Stat(at); err == nil && ours(at) == nil {
			there = append(there, at)
		}
	}
	return there
}

func starter(dir string) string { return filepath.Join(dir, "chrome-helper") }

const made = "# Made by swarm chrome." // in each starter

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

// fresh says whether the plugin in each folder is the one of this program. One that is not there is not missed.
func fresh(dir string) bool {
	for _, at := range loaded(dir) {
		if each(func(name string, b []byte) error {
			if now, err := os.ReadFile(filepath.Join(at, name)); err != nil || !bytes.Equal(now, b) {
				return errors.New("another one")
			}
			return nil
		}) != nil {
			return false
		}
	}
	return true
}

// renew brings the plugin of this program into the folders that are there, as nobody knows which one Chrome uses.
func renew(dir string) (err error) {
	for _, at := range loaded(dir) {
		err = errors.Join(err, write(at))
	}
	return err
}

func ours(at string) error {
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

func write(at string) error {
	if err := ours(at); err != nil {
		return err
	}
	if err := os.MkdirAll(at, 0o700); err != nil {
		return err
	}
	return each(func(name string, b []byte) error { return os.WriteFile(filepath.Join(at, name), b, 0o600) })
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

// Installed is what the person needs to add the plugin to Chrome.
type Installed struct {
	Folder string   `json:"folder"`
	Chrome string   `json:"chrome,omitempty"` // the program, if one was found that this works with
	Steps  []string `json:"steps"`            // for a terminal: the app has its own, with pictures
	Notes  []string `json:"notes,omitempty"`
}

// Install writes the plugin, registers the helper for this person alone, and says what they do then. The helper is
// the program, which is the one of dev.Program.
func Install(dir, program string) (*Installed, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if !utf8.ValidString(dir) { // Chrome reads it from JSON, which cannot say it
		return nil, fmt.Errorf("the name of the folder %q is not proper text, so Chrome cannot start the helper there. Give the folder another name", dir)
	}
	at, _, err := folders(dir)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(os.MkdirAll(dir, 0o700), write(at), renew(dir)); err != nil {
		return nil, err
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	// Swarm leaves a link to the program that runs, in case this one moves.
	script := fmt.Sprintf("#!/bin/sh\n"+made+" Chrome starts this for Swarm's plugin.\np=%s\n[ -x \"$p\" ] || p=%s\nexec \"$p\" chrome-helper --dir %s \"$1\"\n", quote(program), quote(filepath.Join(dir, "program")), quote(dir))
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
	return &Installed{Folder: at, Chrome: find(there), Notes: boxed(), Steps: []string{
		"Open Chrome, type chrome://extensions into its address bar and press Enter.",
		"Turn on “Developer mode” at the top right.",
		"Open your home folder and drag the folder “" + Name + "” onto that page. Or click “Load unpacked” there, then Home, and choose the folder.",
	}}, nil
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

// registeredFor gives the folder of the Swarm whose helper a Chrome knows, or nothing. It can be another one than that of now.
func registeredFor(at string) string {
	var about struct{ Path string }
	b, err := os.ReadFile(registered(at))
	if err != nil || json.Unmarshal(b, &about) != nil {
		return ""
	}
	dir := filepath.Dir(about.Path)
	if b, err := os.ReadFile(starter(dir)); err != nil || about.Path != starter(dir) || !strings.Contains(string(b), made) {
		return ""
	}
	return dir
}

// Remove takes away what Install made, also if that was for the Swarm in another folder: Chrome knows only one. The plugin itself the person removes in Chrome.
func Remove(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	all, _, err := places()
	if err != nil {
		return err
	}
	dirs := []string{dir}
	for _, at := range all {
		if other := registeredFor(at); other != "" && !slices.Contains(dirs, other) {
			dirs = append(dirs, other)
		}
	}
	for _, at := range all {
		if err := os.Remove(registered(at)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, dir := range dirs {
		if err := os.Remove(starter(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, dir := range dirs {
		_, before, err := folders(dir)
		if err == nil {
			err = ours(before)
		}
		if err == nil {
			err = os.RemoveAll(before)
		}
		if err != nil {
			return err
		}
	}
	now, _, err := folders(dir)
	return errors.Join(err, clear(now))
}

// clear takes the plugin out of the folder that the person sees. What else is in there is theirs and stays, with the folder.
// So does a whole folder of that name that is not the plugin's.
func clear(at string) error {
	if _, err := os.Lstat(at); err != nil || ours(at) != nil {
		return nil
	}
	const last = "manifest.json" // without it nobody would know whose folder it is, if this breaks off
	err := each(func(name string, _ []byte) error {
		if name == last {
			return nil
		}
		if err := os.Remove(filepath.Join(at, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(at, last)); err != nil {
		return err
	}
	if rest, err := os.ReadDir(at); err != nil || len(rest) > 0 {
		return err
	}
	return os.Remove(at)
}
