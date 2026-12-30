package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// claudeFolder has the sign-in for realClaude, below the home folder. Only a person puts it there: see docs/releasing.md.
const claudeFolder = ".config/swarm-release-claude"

// realClaude goes the way of newcomer with the Claude Code of this computer, unchanged, and the sign-in in claudeFolder. That one is used where it
// is, because it can be renewed at any time, and a copy would then end the original. No other sign-in is touched.
func (t *try) realClaude(ctx context.Context) (err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return unknown("%w", err)
	}
	dir := filepath.Join(home, claudeFolder)
	if err := onlyForTests(home, dir); err != nil {
		return err
	}
	folder, err := os.Open(dir)
	if err != nil {
		return unknown("%w", err)
	}
	defer folder.Close()
	if syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return unknown("another run uses %s now", dir)
	}
	if pids := claudesWith(dir); len(pids) > 0 {
		return unknown("a program uses %s now: %v", dir, pids)
	}
	program, err := exec.LookPath("claude")
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		return unknown("there is no Claude Code on this computer: %w", err)
	}
	defer func() {
		if e := tidy(dir); e != nil {
			err = errors.Join(err, e)
		}
	}()
	fmt.Fprintf(&t.out, "  the real Claude Code is %s, with the sign-in in %s\n", program, dir)
	if t.in, err = t.signedIn(ctx, program, dir); err != nil {
		return err
	}
	if err := t.shown(ctx, "swarm-newcomer*", "newcomer", "claude", "real", program, dir); err != nil {
		return err
	}
	if _, err := t.signedIn(ctx, program, dir); err != nil {
		return errors.New("after the test: " + err.Error()) // that is no reason for NOT RUN any more
	}
	return nil
}

// onlyForTests stops if the folder leads to a sign-in that somebody works with.
func onlyForTests(home, dir string) error {
	is, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return unknown("nobody has signed in for it: there is no %s. See docs/releasing.md", dir)
	} else if err != nil {
		return unknown("%w", err)
	}
	top, err := filepath.EvalSymlinks(home)
	if err != nil {
		return unknown("%w", err)
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || !is.IsDir() || real != filepath.Join(top, claudeFolder) {
		return unknown("%s has to be a folder of its own, and leads elsewhere", dir)
	}
	theirs := []string{filepath.Join(home, ".claude"), os.Getenv("CLAUDE_CONFIG_DIR")}
	if u, err := user.Current(); err == nil {
		theirs = append(theirs, filepath.Join(u.HomeDir, ".claude")) // also if HOME says something else
	}
	for _, other := range theirs {
		if o, err := os.Stat(other); err == nil && os.SameFile(is, o) {
			return unknown("%s is the folder of a sign-in that somebody works with", dir)
		}
	}
	all, err := os.ReadDir(dir)
	if err != nil {
		return unknown("%w", err)
	}
	for _, f := range all {
		about, err := f.Info()
		if err != nil {
			return unknown("%w", err)
		}
		if s, ok := about.Sys().(*syscall.Stat_t); !ok || !f.IsDir() && (!about.Mode().IsRegular() || s.Nlink != 1) {
			return unknown("%s in %s leads elsewhere, so it is not only for this test", f.Name(), dir)
		}
	}
	return nil
}

// signedIn asks Claude Code itself, which asks no model for it. It gives the address of the account, which is hidden from here on.
func (t *try) signedIn(ctx context.Context, program, dir string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	c := exec.CommandContext(ctx, program, "auth", "status")
	c.Dir = t.own
	c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.own, "TMPDIR=" + t.own, "CLAUDE_CONFIG_DIR=" + dir, "DISABLE_AUTOUPDATER=1"}
	b, err := c.Output()
	var is struct {
		LoggedIn              *bool
		Email, OrgName, OrgID string
	}
	if json.Unmarshal(b, &is) != nil || is.LoggedIn == nil {
		return "", unknown("Claude Code does not say whether somebody is signed in: %v", err)
	}
	for _, name := range []string{is.Email, is.OrgName, is.OrgID} {
		hide(name)
	}
	if !*is.LoggedIn {
		return "", unknown("nobody is signed in to Claude in %s: see docs/releasing.md", dir)
	}
	return is.Email, nil
}

// claudesWith finds the programs that were started with this folder for Claude Code.
func claudesWith(dir string) (pids []int) {
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range all {
		env, _ := os.ReadFile(p + "/environ")
		if bytes.Contains(append([]byte{0}, env...), []byte("\x00CLAUDE_CONFIG_DIR="+dir+"\x00")) {
			pid, _ := strconv.Atoi(filepath.Base(p))
			pids = append(pids, pid)
		}
	}
	return
}

// tidy leaves only what belongs to the sign-in: the files at the top whose names begin with a dot. Conversations and all else are in folders.
func tidy(dir string) error {
	for end := time.Now().Add(20 * time.Second); len(claudesWith(dir)) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			return fmt.Errorf("a Claude Code of the test still runs, so its conversations stay in %s", dir)
		}
	}
	all, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range all {
		if f.IsDir() || !strings.HasPrefix(f.Name(), ".") {
			err = errors.Join(err, os.RemoveAll(filepath.Join(dir, f.Name())))
		}
	}
	return err
}
