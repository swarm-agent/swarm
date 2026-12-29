package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// What people do with the archive: install it, go over to it, and from it to the next one. bench/install/try.sh does
// it on a fresh Ubuntu, and bench/app with a window. Both get the archive as it is, with its checksum.

func (r *release) installs(ctx context.Context) error { return r.fresh(ctx, "installs") }
func (r *release) declines(ctx context.Context) error { return r.fresh(ctx, "declines") }
func (r *release) removes(ctx context.Context) error  { return r.fresh(ctx, "removes") }

func (r *release) over(ctx context.Context) error {
	if err := r.before(ctx); err != nil {
		return err
	}
	return r.app(ctx, "packed", "over", r.at("before"), r.at("release"))
}
func (r *release) back(ctx context.Context) error {
	return r.app(ctx, "packed", "back", r.at("release"))
}
func (r *release) broken(ctx context.Context) error {
	return r.app(ctx, "packed", "broken", r.at("release"))
}

// before brings the release that people have now, once.
func (r *release) before(ctx context.Context) error {
	if r.had {
		return nil
	}
	b, err := os.ReadFile("internal/api/version.txt")
	if err != nil {
		return unknown("%w", err)
	}
	if err := os.MkdirAll(r.at("before"), 0o700); err != nil {
		return unknown("%w", err)
	}
	if err := script(ctx, "bench/release/before.sh", strings.TrimSpace(string(b)), r.at("before")); err != nil {
		return err
	}
	r.had = true
	return nil
}

func (r *release) fresh(ctx context.Context, part string) error {
	for _, p := range []string{"proot", "curl", "python3"} {
		if _, err := exec.LookPath(p); err != nil {
			return unknown("a fresh Ubuntu cannot be made on this computer, because %s is missing", p)
		}
	}
	if err := r.before(ctx); err != nil {
		return err
	}
	return script(ctx, "bench/install/try.sh", r.at("before"), r.at("release"), part)
}

// script runs one that ends with 1 if something is wrong with the release, and with 2 if it could not find out.
func script(ctx context.Context, args ...string) error {
	ctx, stop := context.WithTimeout(ctx, time.Hour) // the first time a system is made, or a release is built
	defer stop()
	var said tail
	c := exec.CommandContext(ctx, "bash", args...)
	c.Stdout, c.Stderr = os.Stdout, &said
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) } // it then cleans up
	c.WaitDelay = 10 * time.Second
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

// tail shows what a script complains about, and keeps the end of it.
type tail []byte

func (t *tail) Write(b []byte) (int, error) {
	*t = append(*t, b...)
	*t = (*t)[max(0, len(*t)-2000):]
	return os.Stderr.Write(b)
}
