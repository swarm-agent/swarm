// Package run runs commands on this computer, as the person. Whatever a command
// starts ends with it, and all of it ends with Swarm.
//
// It keeps nothing away from a command: whether one may run is decided before, see
// internal/permit.
package run

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Job is one command.
type Job struct {
	Args  []string
	Dir   string   // where it starts
	Env   []string // besides what the person's own programs get
	Heavy bool     // it runs something unknown, so its memory and processes are limited
	Out   io.Writer
	Err   io.Writer // nil sends it to Out
}

// Killed is the code of a command that the system ended.
const Killed = 137

// Runner runs commands for one Swarm.
type Runner struct {
	dir    string // Swarm's own folder: programs of a Swarm that was killed are known by it
	groups groups
	Memory int64 // the most a Heavy command can use, in bytes
}

const (
	marked  = "SWARM_COMMANDS" // in the environment of all commands: whose they are
	markOne = "SWARM_COMMAND"  // and which command they belong to
)

// New makes the runner, and ends what the last Swarm in this folder left behind.
func New(dir string) (*Runner, error) {
	r, sum := &Runner{dir: dir}, sha256.Sum256([]byte(dir))
	r.groups, r.Memory = newGroups(fmt.Sprintf("swarm-%x-", sum[:5]))
	if !r.groups.work() {
		log.Print("commands run without a memory limit: systemd-run does not work here")
	}
	return r, r.endOrphans()
}

// umask is the person's. Swarm's own files are for nobody else, but what a command
// makes is like what the person makes.
var umask = func() int {
	m := syscall.Umask(0o077)
	syscall.Umask(m)
	return m
}()

// Shell gives the arguments that run a line of shell.
func Shell(line string) []string {
	return []string{"bash", "-c", fmt.Sprintf("umask %04o; ", umask) + line}
}

// Run runs a command to its end and gives its exit code. An error means that it
// did not run, or that ctx ended it.
func (r *Runner) Run(ctx context.Context, j Job) (int, error) {
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	id := strings.ToLower(rand.Text()[:12])
	args := j.Args
	if j.Heavy {
		args = append(r.groups.limited(id), args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir, cmd.SysProcAttr = j.Dir, ownGroup()
	cmd.Env = append(append(Environ(), j.Env...), marked+"="+r.dir, markOne+"="+id)
	// What a command leaves in the background holds on to its output. So the end of
	// the command counts, not the end of its output.
	outs := []io.Writer{j.Out}
	if j.Err != nil {
		outs = append(outs, j.Err)
	}
	var ends []*os.File
	defer func() {
		for _, f := range ends {
			f.Close()
		}
	}()
	copied := make(chan struct{}, len(outs))
	var theirs []*os.File
	for _, to := range outs {
		ours, its, err := os.Pipe()
		if err != nil {
			return 0, err
		}
		ends, theirs = append(ends, ours, its), append(theirs, its)
		go func() { io.Copy(to, ours); copied <- struct{}{} }()
	}
	cmd.Stdout, cmd.Stderr = theirs[0], theirs[len(theirs)-1]
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	for _, f := range theirs {
		f.Close()
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	var err error
	select {
	case err = <-ended:
		r.end(cmd.Process.Pid, id, j.Heavy)
	case <-ctx.Done():
		r.end(cmd.Process.Pid, id, j.Heavy)
		<-ended
	}
	late := time.After(2 * time.Second)
	for range outs {
		select {
		case <-copied:
		case <-late: // something got away and still holds the output
			for _, f := range ends {
				f.Close()
			}
			late = nil
			<-copied
		}
	}
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() < 0 {
			return Killed, nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

// end ends a command with everything it started.
func (r *Runner) end(pid int, id string, heavy bool) {
	syscall.Kill(-pid, syscall.SIGKILL)
	if heavy && !r.groups.end(id) {
		endMarked(markOne+"="+id, 2*time.Second)
	}
}

func (r *Runner) endOrphans() error {
	r.groups.endAll()
	if left := endMarked(marked+"="+r.dir, 5*time.Second); left > 0 {
		return fmt.Errorf("%d programs of the last Swarm do not end", left)
	}
	return nil
}

// Environ is what the person's programs get, without what is meant for Swarm alone: a
// GIT_DIR would lead Git elsewhere.
func Environ() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(k, "GIT_") || slices.Contains([]string{marked, markOne, "NOTIFY_SOCKET", "INVOCATION_ID", "JOURNAL_STREAM", "SYSTEMD_EXEC_PID", "MANAGERPID", "LISTEN_FDS", "LISTEN_PID"}, k)
	})
}
