package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"swarm/bench/kit"
)

// works does what "go run ./bench/app works" does.
func (r *release) works(ctx context.Context) error { return r.app(ctx, "works") }

// app runs a part of bench/app with the two packed programs. Only what uses them is built. A step that fails is
// not tried again.
func (r *release) app(ctx context.Context, args ...string) error {
	for _, p := range []string{"Xvfb", "i3", "i3-msg", "xdotool", "git"} {
		if _, err := exec.LookPath(p); err != nil {
			return unknown("the app cannot be used on this computer, because %s is missing", p)
		}
	}
	for _, p := range []string{"swarm", "swarm-app"} {
		if is, err := os.Stat(r.at(p)); err != nil {
			return unknown("%w", err)
		} else if is.Mode()&0o100 == 0 {
			return fmt.Errorf("%s is packed so that nobody can start it", p)
		}
	}
	person, result := r.at("person"), r.at("result")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", person, "./bench/app").CombinedOutput(); err != nil {
		return unknown("bench/app does not build: %w\n%s", err, out)
	}

	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	var said bytes.Buffer
	os.Remove(result) // of the test before
	use := exec.CommandContext(ctx, person, args...)
	use.Stdout, use.Stderr = io.MultiWriter(os.Stdout, &said), io.MultiWriter(os.Stderr, &said)
	use.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "SWARM_") })
	use.Env = append(use.Env, kit.Tests+"="+r.at("swarm"), kit.Window+"="+r.at("swarm-app"), kit.Results+"="+result)
	use.Cancel = func() error { return use.Process.Signal(syscall.SIGTERM) } // it then cleans up
	use.WaitDelay = 10 * time.Second
	ended := use.Run()

	var is struct {
		Pass  bool
		Wrong []string
	}
	b, err := os.ReadFile(result)
	if err == nil {
		err = json.Unmarshal(b, &is)
	}
	switch {
	case ctx.Err() != nil:
		return unknown("it did not end in 10 minutes")
	case err != nil: // it gave up before it could judge
		return unknown("bench/app came to no result (%v): %s", ended, strings.TrimSpace(said.String()))
	case len(is.Wrong) > 0:
		return fmt.Errorf("%s", strings.Join(is.Wrong, "\n"))
	case !is.Pass || ended != nil:
		return fmt.Errorf("bench/app ended with: %v", ended)
	}
	return nil
}
