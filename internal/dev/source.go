package dev

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"swarm/internal/run"
	"swarm/wire"
)

const (
	branch = "refs/heads/dev"
	github = "https://github.com/swarm-agent/swarm.git"
)

// source is dev mode's own copy of the repository. The person's folder is only read, and
// nothing of it is touched: no file, no branch and no setting.
type source struct {
	dir    string
	folder string // the person's repository; empty if there is none
	remote string
}

func (s source) git(ctx context.Context, args ...string) (string, error) {
	return git(ctx, s.dir, args...)
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, 5*time.Minute, errors.New("it took too long"))
	defer cancel()
	// No hooks, no questions, and no logins: reading needs none.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false", "-c", "gc.autoDetach=false",
		"-c", "credential.helper=", "-c", "http.lowSpeedLimit=100", "-c", "http.lowSpeedTime=20"}, args...)...)
	cmd.Env = append(run.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "GIT_SSH_COMMAND=ssh -oBatchMode=yes", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	cmd.WaitDelay = 2 * time.Second
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err != nil {
		err = fmt.Errorf("%w %s", err, tail(said.String(), 300))
	}
	return strings.TrimSpace(string(out)), err
}

// open finds the person's repository, and makes dev mode's own.
func open(ctx context.Context, h home, set wire.DevSetting, program string) (s source, err error) {
	s = source{dir: h.file("source"), folder: set.Folder, remote: set.Remote}
	if s.remote == "" {
		s.remote = github
	}
	at := s.folder
	if at == "" {
		at = filepath.Dir(program)
	}
	top, err := git(ctx, at, "rev-parse", "--show-toplevel")
	if err == nil && !isSwarm(top) {
		err = fmt.Errorf("%s is not the repository of Swarm", top)
	}
	if s.folder != "" && err != nil {
		return s, fmt.Errorf("the folder %s cannot be used: %w", s.folder, err)
	}
	if s.folder = top; err != nil {
		s.folder = "" // the program is somewhere else, so only the remote counts
	}
	if ctx.Err() != nil {
		return s, context.Cause(ctx)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return s, err
	}
	// Nobody else works here, so a lock is from a Git that was killed.
	filepath.WalkDir(filepath.Join(s.dir, ".git"), func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".lock") {
			os.Remove(path)
		}
		return nil
	})
	if own, err := s.git(ctx, "rev-parse", "--absolute-git-dir"); err == nil && own == filepath.Join(s.dir, ".git") {
		return s, nil
	} else if ctx.Err() != nil {
		return s, context.Cause(ctx)
	}
	if err := os.RemoveAll(filepath.Join(s.dir, ".git")); err != nil { // none yet, or half of one
		return s, err
	}
	_, err = s.git(ctx, "init", "--quiet")
	return s, err
}

func isSwarm(folder string) bool {
	b, err := os.ReadFile(filepath.Join(folder, "go.mod"))
	first, _, _ := strings.Cut(string(b), "\n")
	return err == nil && strings.TrimSpace(first) == "module swarm"
}

// Where the newest commit that was seen in each place is noted.
const (
	fromFolder = "refs/swarm/folder"
	fromRemote = "refs/swarm/remote"
)

func (s source) at(ctx context.Context, ref string) string {
	out, err := s.git(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return out
}

// fetch brings the branch dev of one place here, if it is another one than the last time.
func (s source) fetch(ctx context.Context, from, now, as string) error {
	if now == "" {
		if s.at(ctx, as) == "" {
			return nil
		}
		_, err := s.git(ctx, "update-ref", "-d", as)
		return err
	}
	if s.at(ctx, as) == now {
		return nil
	}
	_, err := s.git(ctx, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", from, "+"+branch+":"+as)
	return err
}

// look finds the commit that should run in place of the one that does. It is empty if there
// is none, and then why can say what is in the way. The note is about a place that could not be read.
func (s source) look(ctx context.Context, runs string) (newer, why, note string, err error) {
	if s.folder != "" {
		tip, err := git(ctx, s.folder, "for-each-ref", "--format=%(objectname)", branch)
		if err == nil {
			err = s.fetch(ctx, s.folder, tip, fromFolder)
		}
		if err != nil {
			return "", "", "", fmt.Errorf("the folder %s cannot be read: %w", s.folder, err)
		}
	} else if err := s.fetch(ctx, "", "", fromFolder); err != nil {
		return "", "", "", err
	}
	name := "GitHub"
	if s.remote != github {
		name = s.remote
	}
	line, err := s.git(ctx, "ls-remote", "--", s.remote, branch)
	if err == nil {
		tip, _, _ := strings.Cut(line, "\t")
		err = s.fetch(ctx, s.remote, tip, fromRemote)
	}
	if ctx.Err() != nil {
		return "", "", "", context.Cause(ctx)
	}
	if err != nil {
		note = fmt.Sprintf("%s could not be asked: %v", name, err)
	}
	folder, remote := s.at(ctx, fromFolder), s.at(ctx, fromRemote)
	tip := folder
	switch {
	case folder == "" && remote == "":
		if note == "" {
			note = "there is no branch dev, neither in " + name + " nor in a folder on this computer"
		}
		return "", note, "", nil
	case folder == "" || remote != "" && s.holds(ctx, remote, folder):
		tip = remote
	case remote != "" && !s.holds(ctx, folder, remote):
		return "", fmt.Sprintf("dev in %s (%.9s) and in %s (%.9s) have gone different ways. As soon as one of them has all of the other, it goes on.", name, remote, s.folder, folder), note, nil
	}
	switch {
	case s.holds(ctx, runs, tip):
		return "", "", note, nil
	case s.holds(ctx, tip, runs):
		return tip, "", note, nil
	}
	return "", fmt.Sprintf("the commit that runs, %.9s, is not in dev (%.9s), so going over would take something away. Bring it into dev, or build Swarm from dev once and start that.", runs, tip), note, nil
}

// holds says whether a commit is the other one or came after it.
func (s source) holds(ctx context.Context, all, one string) bool {
	_, err := s.git(ctx, "merge-base", "--is-ancestor", one, all)
	return err == nil
}

// checkout puts the files of a commit on the disk. What was built before stays, so that only
// what changed is built again.
func (s source) checkout(ctx context.Context, commit string) error {
	if _, err := s.git(ctx, "checkout", "--quiet", "--force", "--detach", commit); err != nil {
		return err
	}
	_, err := s.git(ctx, "clean", "-ffdq")
	return err
}
