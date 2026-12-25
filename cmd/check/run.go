package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ran is how a step ended.
type ran struct {
	text   string // all that it wrote
	code   int
	failed string // why it came to no end of its own
}

func (r ran) bad() bool { return r.failed != "" || r.code != 0 }

// why is the reason of a failure, with the lines of the output that say most.
func (r ran) why(lines func([]string) []string) string {
	reason := r.failed
	if reason == "" {
		reason = fmt.Sprintf("exit code %d", r.code)
	}
	text := strings.TrimSpace(r.text)
	if text == "" {
		return reason
	}
	list := lines(strings.Split(text, "\n"))
	for i, l := range list {
		if len(l) > 300 {
			l = strings.ToValidUTF8(l[:300], "") + "…"
		}
		list[i] = "    " + l
	}
	return reason + "\n" + strings.Join(list, "\n")
}

const some = 12 // lines of the output in the result

func lastLines(l []string) []string { return l[max(0, len(l)-some):] }

// errorLines begin with the first error of a compiler, because the others often follow from it.
func errorLines(l []string) []string {
	for i, s := range l {
		if strings.HasPrefix(s, "error") {
			l = l[i:]
			break
		}
	}
	return l[:min(some, len(l))]
}

// run does one step to its end. What it writes goes into a file, so that nothing that it
// leaves running can hold up the check.
func (c *check) run(ctx context.Context, name string, over func() bool, env []string, dir string, args ...string) (r ran) {
	if ctx.Err() != nil {
		return ran{failed: "it was interrupted"}
	}
	began := time.Now()
	out, err := os.CreateTemp(c.dir, "output")
	if err != nil {
		return ran{failed: err.Error()}
	}
	defer out.Close()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return ran{failed: err.Error()}
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	stop := func(why string) {
		r.failed = why
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(6 * time.Second):
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-ended
		}
	}
	late := make(chan struct{})
	done := make(chan struct{})
	defer close(done)
	go func() {
		for !over() {
			select {
			case <-done:
				return
			case <-time.After(time.Second):
			}
		}
		close(late)
	}()
	select {
	case err = <-ended:
		var exit *exec.ExitError
		if errors.As(err, &exit) && !exit.Exited() {
			r.failed = fmt.Sprintf("it was ended from outside (%v), perhaps because the memory was used up", err)
		} else if err != nil && exit == nil {
			r.failed = err.Error()
		}
		r.code = cmd.ProcessState.ExitCode()
	case <-late:
		stop(fmt.Sprintf("it had not ended after %v", time.Since(began).Round(time.Second)))
	case <-ctx.Done():
		stop("it was interrupted")
	}
	b, _ := os.ReadFile(out.Name())
	r.text = string(b)
	word := "ok"
	if r.bad() {
		word = "FAILED"
	}
	say("%-26s %6.1f s  %s", name, time.Since(began).Seconds(), word)
	c.store(name, r.text)
	return r
}

// store puts what a step wrote, and the pictures of bench/app, where the person wants them.
func (c *check) store(name, text string) {
	if c.keep == "" {
		return
	}
	err := os.WriteFile(filepath.Join(c.keep, strings.NewReplacer("/", "-", " ", "-", ",", "").Replace(name)+".txt"), []byte(text), 0o644)
	pictures, _ := filepath.Glob(filepath.Join(c.dir, "b*", "swarm-app-failed*"))
	for _, p := range pictures {
		err = errors.Join(err, os.CopyFS(filepath.Join(c.keep, filepath.Base(p)), os.DirFS(p)), os.RemoveAll(p))
	}
	if err != nil {
		say("not kept: %v", err)
	}
}
