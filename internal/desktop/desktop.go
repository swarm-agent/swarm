// Package desktop is what Swarm does with the computer of a person besides its window:
// it shows notifications and starts together with the computer.
package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Tell shows a notification. Title and text can be Markdown, of which it shows the words: see plain.go.
// A computer that cannot show any only gets a line in the log.
func Tell(title, text string) {
	title, text = plain(title), short(plain(text))
	var c *exec.Cmd
	if runtime.GOOS == "darwin" {
		c = exec.Command("osascript", "-e", "on run a", "-e", "display notification (item 2 of a) with title (item 1 of a)", "-e", "end run", "--", title, text)
	} else { // the text may hold marks like <b>
		c = exec.Command("notify-send", "--app-name=Swarm", "--", title, html.EscapeString(text))
	}
	if out, err := c.CombinedOutput(); err != nil {
		log.Printf("notification %q: %v %s", title, err, bytes.TrimSpace(out))
	}
}

const (
	service = "swarm-agents.service" // an earlier Swarm has a swarm.service
	agent   = "dev.swarmagent.agents"
	ours    = "Made by swarm autostart" // in the file, so no other is ever changed
)

func file() (string, error) {
	home, err := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", agent+".plist"), err
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "systemd", "user", service), nil
	}
	return filepath.Join(home, ".config", "systemd", "user", service), err
}

// mine says whether the file is there. One that Swarm did not make is an error.
func mine(path string) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err == nil && !bytes.Contains(b, []byte(ours)) {
		err = fmt.Errorf("%s was not made by this Swarm, so it stays as it is", path)
	}
	return err == nil, err
}

// Starts says whether Swarm starts when the person signs in to the computer.
func Starts() bool {
	path, err := file()
	if err != nil {
		return false
	}
	if there, err := mine(path); !there || err != nil || runtime.GOOS == "darwin" {
		return there && err == nil
	}
	return exec.Command("systemctl", "--user", "--quiet", "is-enabled", service).Run() == nil
}

// SetStarts makes Swarm start when the person signs in, or no longer. What runs now is
// left alone. The program is the one of dev.Program, or it could be gone at the next sign-in.
func SetStarts(on bool, program string, args ...string) error {
	path, err := file()
	if err != nil {
		return err
	}
	there, err := mine(path)
	if err != nil {
		return err
	}
	if !on {
		if !there {
			return nil
		}
		if runtime.GOOS != "darwin" {
			if err := systemctl("disable", service); err != nil {
				return err
			}
		}
		return os.Remove(path)
	}
	args = append([]string{program}, args...)
	search := os.Getenv("PATH") // claude and git are found there, and not always in what the system sets
	for _, a := range append(args, search) {
		if strings.ContainsAny(a, "\"\\%$\n") {
			return fmt.Errorf("Swarm cannot start by itself with %q: it has special characters", a)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		s := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- ` + ours + ` -->
<plist version="1.0"><dict><key>Label</key><string>` + agent + `</string><key>RunAtLoad</key><true/><key>ProgramArguments</key><array>`
		for _, a := range args {
			s += "<string>" + html.EscapeString(a) + "</string>"
		}
		return os.WriteFile(path, []byte(s+"</array></dict></plist>\n"), 0o644)
	}
	// KillMode: agents and their commands get the time that Swarm gives them.
	unit := "# " + ours + "\n[Unit]\nDescription=Swarm\n\n[Service]\nEnvironment=\"PATH=" + search + "\"\nExecStart=\"" + strings.Join(args, `" "`) + "\"\nRestart=on-failure\nRestartSec=5\nKillMode=mixed\n\n[Install]\nWantedBy=default.target\n"
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	return systemctl("enable", service)
}

// startTime is for a Swarm that updates a large database first.
const startTime = time.Minute

// Start starts the service of SetStarts, and waits until Swarm is up. It is false if there is none, if the person turned it
// off, or if it is for another folder. On a Mac nothing keeps Swarm running, so there it is always false.
func Start(dir string, up func() bool) (bool, error) {
	if runtime.GOOS == "darwin" || !Starts() {
		return false, nil
	}
	path, err := file()
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if !isFor(string(b), dir) {
		return false, nil
	}
	from := time.Now()
	if err := systemctl("start", service); err != nil {
		return true, err
	}
	for time.Since(from) < startTime {
		if up() {
			return true, nil
		}
		// It runs from the first moment on, so any other state is the end of it. systemd may try again later.
		out, err := exec.Command("systemctl", "--user", "show", service, "-p", "SubState").Output()
		if state := strings.TrimSpace(strings.TrimPrefix(string(out), "SubState=")); err == nil && (state == "failed" || state == "dead" || state == "auto-restart") {
			return true, fmt.Errorf("the service %s ended at once%s", service, said(from))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true, fmt.Errorf("the service %s runs, but Swarm does not answer%s", service, said(from))
}

// isFor says whether SetStarts wrote this for a Swarm in that folder.
func isFor(unit, dir string) bool {
	real := func(path string) string {
		if full, err := filepath.Abs(path); err == nil {
			path = full
		}
		if full, err := filepath.EvalSymlinks(path); err == nil {
			path = full
		}
		return path
	}
	for line := range strings.Lines(unit) {
		if !strings.HasPrefix(line, "ExecStart=") {
			continue
		}
		_, after, is := strings.Cut(line, `"--dir" "`)
		of, _, end := strings.Cut(after, `"`)
		return is && end && filepath.IsAbs(of) && real(of) == real(dir)
	}
	return false
}

// said is why Swarm did not start, in its own words after a colon, or nothing.
func said(from time.Time) string {
	out, err := exec.Command("journalctl", "--user", "--unit", service, "--since", fmt.Sprint("@", from.Unix()), "--output", "cat", "--no-pager").Output()
	if err != nil {
		return ""
	}
	why := ""
	for line := range strings.Lines(string(out)) {
		if after, is := strings.CutPrefix(line, "swarm: "); is {
			why = ": " + strings.TrimSpace(after)
		}
	}
	return why
}

func systemctl(args ...string) error {
	if out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}
