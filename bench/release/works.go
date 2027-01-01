package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"swarm/bench/kit"
)

// works does what "go run ./bench/app works" does.
func (t *try) works(ctx context.Context) error { return t.app(ctx, "works") }

// app runs a part of bench/app with the two packed programs. Only what uses them is built. A step that fails is
// not tried again.
func (t *try) app(ctx context.Context, args ...string) error {
	for _, p := range []string{"Xvfb", "i3", "i3-msg", "xdotool", "git"} {
		if _, err := exec.LookPath(p); err != nil {
			return unknown("the app cannot be used on this computer, because %s is missing", p)
		}
	}
	for _, p := range []string{"swarm", "swarm-app"} {
		if is, err := os.Stat(t.at(p)); err != nil {
			return unknown("%w", err)
		} else if is.Mode()&0o100 == 0 {
			return fmt.Errorf("%s is packed so that nobody can start it", p)
		}
	}
	person, result := t.at("person"), filepath.Join(t.own, "result")
	t.built.Do(func() { // the same for all tests
		if out, err := exec.CommandContext(ctx, "go", "build", "-o", person, "./bench/app").CombinedOutput(); err != nil {
			t.notBuilt = unknown("bench/app does not build: %w\n%s", err, out)
		}
	})
	if t.notBuilt != nil {
		return t.notBuilt
	}

	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	use := exec.CommandContext(ctx, person, args...)
	use.Stdin = strings.NewReader(t.in)
	use.Stdout, use.Stderr = &t.out, &t.out
	use.Env = append(t.env(), kit.Tests+"="+t.at("swarm"), kit.Window+"="+t.at("swarm-app"), kit.Results+"="+result)
	use.Cancel = func() error { return use.Process.Signal(syscall.SIGTERM) } // it then cleans up
	use.WaitDelay = time.Minute
	ended := use.Run()
	logs, _ := filepath.Glob(filepath.Join(t.own, "swarm-app-failed*", "*.log")) // of a step that failed
	for _, log := range logs {
		b, _ := os.ReadFile(log)
		fmt.Fprintf(&t.out, "  %s ends with:\n%s\n", filepath.Base(log), b[max(0, len(b)-3000):])
	}

	var is struct {
		Pass  bool
		Wrong []string
		Slips int
	}
	b, err := os.ReadFile(result)
	if err == nil {
		err = json.Unmarshal(b, &is)
	}
	switch {
	case ctx.Err() != nil:
		return unknown("it did not end in 10 minutes")
	case err != nil: // it gave up before it could judge
		return unknown("bench/app came to no result (%v): %s", ended, strings.TrimSpace(t.out.String()))
	case is.Slips > 0 && is.Slips == len(is.Wrong) && use.ProcessState.ExitCode() == 1: // nothing else is wrong
		return slip{errors.New(strings.Join(is.Wrong, "\n")), is.Slips}
	case len(is.Wrong) > 0:
		return fmt.Errorf("%s", strings.Join(is.Wrong, "\n"))
	case !is.Pass || ended != nil:
		return fmt.Errorf("bench/app ended with: %v", ended)
	}
	return nil
}
