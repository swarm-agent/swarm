package chrome

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// find gives the program of a Chrome that knows the helper, for the person's first step. None is no fault: they open it.
func find(there []string) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	programs := map[string][]string{"google-chrome": {"google-chrome-stable", "google-chrome"}, "chromium": {"chromium", "chromium-browser"}}
	for _, at := range there {
		name := filepath.Base(at)
		for _, n := range append(slices.Clone(programs[name]), name) {
			if p, err := exec.LookPath(n); err == nil && !snap(p) {
				return p
			}
		}
	}
	return ""
}

// snap says whether a program is from a snap, which cannot start the helper. Ubuntu's chromium-browser is a script for one.
func snap(program string) bool {
	real, err := filepath.EvalSymlinks(program)
	if err != nil || strings.HasPrefix(program, "/snap/") || filepath.Base(real) == "snap" {
		return true
	}
	if i, err := os.Stat(real); err != nil || i.Size() > 1<<16 {
		return err != nil
	}
	b, err := os.ReadFile(real)
	return err != nil || strings.Contains(string(b), "/snap/bin/")
}
