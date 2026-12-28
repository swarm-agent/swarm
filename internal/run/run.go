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
	Args   []string
	Dir    string   // where it starts
	Env    []string // besides what the person's own programs get
	Heavy  bool     // it runs something unknown, so its memory and processes are limited
	Behind bool     // all others go first, for the processors and the disk
	In     *os.File // what it reads, if anything; Run closes it
	Out    io.Writer
	Err    io.Writer // nil sends it to Out
	Left   *[]string // if set, gets what else still ran when its shell ended or ctx ended it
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

// AtLeast lets Heavy commands use this much memory, also if a quarter of the computer's is less.
func (r *Runner) AtLeast(bytes int64) {
	r.Memory = max(r.Memory, bytes)
	r.groups.allow(r.Memory)
}

// umask is the person's. Swarm's own files are for nobody else, but what a command
// makes is like what the person makes.
var umask = func() int {
	m := syscall.Umask(0o077)
	syscall.Umask(m)
	return m
}()

// Umask is what a program gets that takes the place of this one.
func Umask() int { return umask }

// Shell gives the arguments that run a line of shell.
func Shell(line string) []string {
	return []string{"bash", "-c", fmt.Sprintf("umask %04o; ", umask) + line}
}

// Run runs a command to its end and gives its exit code. An error means that it
// did not run, or that ctx ended it.
func (r *Runner) Run(ctx context.Context, j Job) (int, error) {
	if j.In != nil {
		defer j.In.Close()
	}
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	id := strings.ToLower(rand.Text()[:12])
	args := j.Args
	if j.Heavy {
		args = append(r.groups.limited(id, j.Behind), args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir, cmd.SysProcAttr = j.Dir, ownGroup()
	cmd.Env = append(append(Environ(), j.Env...), marked+"="+r.dir, markOne+"="+id)
	var word *os.File // what a command in a group waits for
	if j.Heavy && r.groups.work() {
		var err error
		if word, err = mayBegin(cmd); err != nil {
			return 0, err
		}
		defer word.Close()
	}
	// What a command leaves in the background holds on to its output. So the end of
	// the command counts, not the end of its output.
	outs := []io.Writer{j.Out}
	if j.Err != nil {
		outs = append(outs, j.Err)
	}
	var ends, outputs []*os.File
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
		ends, outputs, theirs = append(ends, ours, its), append(outputs, ours), append(theirs, its)
		go func() {
			if _, err := io.Copy(to, ours); errors.Is(err, os.ErrDeadlineExceeded) {
				rest(to, ours)
			}
			copied <- struct{}{}
		}()
	}
	cmd.Stdout, cmd.Stderr = theirs[0], theirs[len(theirs)-1]
	if j.In != nil {
		cmd.Stdin = j.In
		theirs = append(theirs, j.In) // or whoever writes there never hears that the command has ended
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	for _, f := range theirs {
		f.Close()
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	var err error
	most := 2 * time.Second
	left := func() {
		if j.Left != nil {
			*j.Left = r.groups.others(cmd.Process.Pid, id)
		}
	}
	select {
	case err = <-ended:
		if left(); j.Left != nil && len(*j.Left) > 0 {
			time.Sleep(50 * time.Millisecond) // what is just ending was not left behind
			left()
		}
		r.end(cmd.Process.Pid, id, j.Heavy)
	case <-ctx.Done():
		if word != nil && takeBack(word) {
			most = 0 // it never begins, and what is there of it ends by itself
			break
		}
		left()
		r.end(cmd.Process.Pid, id, j.Heavy)
		<-ended
	}
	late := time.After(most)
	for range outs {
		select {
		case <-copied:
		case <-late: // something got away and still holds the output, or j.Out is slow
			if j.Left != nil {
				for _, name := range holders(outputs) {
					*j.Left = append(*j.Left, name+" (got away and still runs)")
				}
			}
			for _, f := range outputs {
				f.SetReadDeadline(time.Now())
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

// rest takes what is in a pipe, without waiting for more. All that a command wrote before
// it ended is there, so it is not lost if writing it down takes long on a busy disk.
func rest(to io.Writer, from *os.File) {
	from.SetReadDeadline(time.Time{})
	pipe, err := from.SyscallConn()
	if err != nil {
		return
	}
	// A pipe holds no more than this. What got away can go on writing for ever.
	for buf := make([]byte, 1<<20); len(buf) > 0; {
		var n int
		if err := pipe.Read(func(fd uintptr) bool {
			for n, err = syscall.Read(int(fd), buf); err == syscall.EINTR; {
				n, err = syscall.Read(int(fd), buf)
			}
			return true
		}); err != nil || n <= 0 {
			return
		}
		to.Write(buf[:n])
		buf = buf[n:]
	}
}

// end ends a command with everything it started.
func (r *Runner) end(pid int, id string, heavy bool) {
	syscall.Kill(-pid, syscall.SIGKILL)
	if heavy && !r.groups.end(id) {
		r.groups.endMarked(markOne+"="+id, 2*time.Second)
	}
}

func (r *Runner) endOrphans() error {
	r.groups.endAll()
	if left := r.groups.endMarked(marked+"="+r.dir, 5*time.Second); left > 0 {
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
