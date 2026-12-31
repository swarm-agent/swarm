package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/dev"
)

// Every process of a run has this in its environment, with the folder of the run, and so
// does all that they start. That is how they are found again, whoever their parent is: the
// Swarm that the app starts goes on without it on purpose.
const mark = "SWARM_BENCH_APP"

// cut says that the run was interrupted. What fails from then on is no news.
var cut atomic.Bool

// run is one run of this benchmark: a folder, and all processes with its mark.
type run struct {
	dir    string
	tmp    string // the temporary folder of the person, where pictures of a failed step stay
	keeper *exec.Cmd
	alive  io.Closer // the keeper cleans up when this is closed, also because we were killed
	once   sync.Once
	seller *seller // that somebody new thinks with, in place of a script: see newcomer.go
	eleven *eleven // that is connected, speaks and hears: see elevenlabs.go
}

// begin makes the folder and starts the keeper. From here on nothing is left behind,
// however this process ends.
func begin() *run {
	r := newRun(os.TempDir())
	// All that the kit and the building make goes there too.
	Must(0, os.Setenv(mark, r.dir))
	Must(0, os.Setenv("TMPDIR", r.dir))
	Must(0, os.Setenv(dev.NotCounted, "1")) // for those that get this environment and not the one of sit

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	parent := os.Getppid()
	go func() {
		// "go run" does not pass on that it was ended.
		for tick := time.Tick(200 * time.Millisecond); os.Getppid() == parent; {
			select {
			case <-stop:
				parent = 0
			case <-tick:
			}
		}
		cut.Store(true)
		fmt.Fprintln(os.Stderr, "interrupted")
		r.end()
		os.Exit(130)
	}()
	return r
}

// newRun is a run beside the others, with a folder and a keeper of its own.
func newRun(tmp string) *run {
	r := &run{tmp: tmp}
	r.dir = Must(filepath.EvalSymlinks(Must(os.MkdirTemp(tmp, "swarm-app"))))
	r.keeper = exec.Command("/proc/self/exe", keeps, r.dir)
	// It outlasts the first window beside which it began, so it is none of what that left.
	r.keeper.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, mark+"=") })
	r.keeper.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // Ctrl+C is not for it
	r.alive = Must(r.keeper.StdinPipe())
	Must(0, r.keeper.Start())
	return r
}

// end ends all that is left of the run and removes its folder.
func (r *run) end() {
	r.once.Do(func() {
		r.alive.Close()
		r.keeper.Wait()
	})
}

const keeps = "keep"

// keep is the keeper: a process of its own that waits until the run is over.
func keep(dir string) {
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	io.Copy(io.Discard, os.Stdin)
	sweep(dir)
	for range 20 { // a killed process can still be writing its last file
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type process struct {
	pid  int
	name string // its command line
}

// marked finds the processes of a run.
func marked(dir string) (list []process) {
	want := []byte(mark + "=" + dir)
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range all {
		env, _ := os.ReadFile(p + "/environ") // empty for one that has ended
		for kv := range bytes.SplitSeq(env, []byte{0}) {
			if bytes.Equal(kv, want) {
				pid, _ := strconv.Atoi(filepath.Base(p))
				line, _ := os.ReadFile(p + "/cmdline")
				list = append(list, process{pid, strings.TrimSpace(strings.ReplaceAll(string(line), "\x00", " "))})
				break
			}
		}
	}
	return
}

// sweep ends them, first kindly: the screen then removes its lock in /tmp, and Swarm ends
// the commands of its agents.
func sweep(dir string) {
	kind := time.Now().Add(4 * time.Second)
	for sent := map[int]bool{}; ; time.Sleep(20 * time.Millisecond) {
		left := marked(dir)
		if len(left) == 0 {
			return
		}
		for _, p := range left {
			if time.Now().After(kind) {
				syscall.Kill(p.pid, syscall.SIGKILL)
			} else if !sent[p.pid] {
				syscall.Kill(p.pid, syscall.SIGTERM)
				sent[p.pid] = true
			}
		}
	}
}
