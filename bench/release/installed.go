package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// What people do with the archive: install it, go over to it, and from it to the next one. bench/install/try.sh does
// it on a fresh Ubuntu, and bench/app with a window. Both get the archive as it is, with its checksum.
// Two of them need the release before, and wait for it.

func (t *try) installs(ctx context.Context) error { return t.fresh(ctx, "installs") }
func (t *try) removes(ctx context.Context) error  { return t.fresh(ctx, "removes") }
func (t *try) declines(ctx context.Context) error {
	if err := t.before(ctx); err != nil {
		return err
	}
	return t.fresh(ctx, "declines")
}

func (t *try) over(ctx context.Context) error {
	if err := t.before(ctx); err != nil {
		return err
	}
	return t.updates(ctx, "over", t.at("before"), t.at("release"))
}
func (t *try) back(ctx context.Context) error {
	return t.updates(ctx, "back", t.at("release"))
}
func (t *try) broken(ctx context.Context) error {
	return t.updates(ctx, "broken", t.at("release"))
}

// updates runs one of the updates in bench/app. If it fails, the last pictures and the logs stay beside the archive.
func (t *try) updates(ctx context.Context, what string, folders ...string) error {
	err := t.app(ctx, append([]string{"packed", what}, folders...)...)
	return t.keeps("swarm-app-failed*", "update-"+what, err)
}

// before brings the release that people have now, once for all that need it: the first one gets it, and the others wait.
func (t *try) before(ctx context.Context) error {
	t.had.Do(func() {
		t.hadNot = unknown("the release before was not brought")
		t.hadNot = t.brings(ctx)
	})
	return t.hadNot
}

func (t *try) brings(ctx context.Context) error {
	b, err := os.ReadFile("internal/api/version.txt")
	if err != nil {
		return unknown("%w", err)
	}
	if err := os.MkdirAll(t.at("before"), 0o700); err != nil {
		return unknown("%w", err)
	}
	return t.script(ctx, "bench/release/before.sh", strings.TrimSpace(string(b)), t.at("before"))
}

func (t *try) fresh(ctx context.Context, part string) error {
	for _, p := range []string{"proot", "curl", "python3"} {
		if _, err := exec.LookPath(p); err != nil {
			return unknown("a fresh Ubuntu cannot be made on this computer, because %s is missing", p)
		}
	}
	return t.script(ctx, "bench/install/try.sh", t.at("before"), t.at("release"), part)
}

// script runs one that ends with 1 if something is wrong with the release, and with 2 if it could not find out.
func (t *try) script(ctx context.Context, args ...string) error {
	ctx, stop := context.WithTimeout(ctx, time.Hour) // the first time a system is made, or a release is built
	defer stop()
	var said tail
	c := exec.CommandContext(ctx, "bash", args...)
	c.Env = t.env()
	c.Stdout, c.Stderr = &t.out, io.MultiWriter(&t.out, &said)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) } // it then cleans up
	c.WaitDelay = time.Minute
	err := c.Run()
	switch why := strings.TrimSpace(string(said)); {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return unknown("%s did not end in an hour", args[0])
	case c.ProcessState != nil && c.ProcessState.ExitCode() == 1:
		return errors.New(why + " (" + args[0] + " ended with 1)")
	default:
		return unknown("%s: %w: %s", args[0], err, why)
	}
}

// tail keeps the end of what a script complains about.
type tail []byte

func (t *tail) Write(b []byte) (int, error) {
	*t = append(*t, b...)
	*t = (*t)[max(0, len(*t)-2000):]
	return len(b), nil
}
