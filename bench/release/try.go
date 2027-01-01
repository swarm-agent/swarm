package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/internal/dev"
)

// try is one test while it runs, beside the others: the release, which nobody changes, and what is only its own.
type try struct {
	*release
	test
	nth int    // run of this test, from 1
	own string // its folder, and the temporary one of all that it starts
	out said
	in  string // what bench/app reads, for what no list of processes may have
}

// said is what a test prints. It is shown in one piece.
type said struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *said) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(b)
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// try runs one test once, for the nth time, in a folder of its own, and leaves nothing of it behind.
func (r *release) try(ctx context.Context, one test, nth int) (out string, err error) {
	own, err := os.MkdirTemp(r.tmp, "r") // short, because the sockets of Swarm are deep in it, and have at most 107 letters
	if err != nil {
		return "", unknown("%w", err)
	}
	t := &try{release: r, test: one, nth: nth, own: own}
	defer func() {
		if e := recover(); e != nil {
			err = unknown("the test itself broke: %v", e)
		}
		clean(t.own)
		out = t.out.String()
	}()
	return "", one.run(t, ctx)
}

// env is that of this program, with another temporary folder and without what is meant for a Swarm. No test is counted as
// somebody new: a release sends that to the real address.
func (t *try) env() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "SWARM_") && !strings.HasPrefix(kv, "SWARM_INSTALL=") || strings.HasPrefix(kv, "TMPDIR=")
	})
	return append(env, "TMPDIR="+t.own, dev.NotCounted+"=1")
}

// clean waits until all that runs from a folder has ended, helps after a while, and removes the folder.
func clean(dir string) {
	for kind := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		left := from(dir)
		if len(left) == 0 && os.RemoveAll(dir) == nil {
			return
		}
		if time.Now().After(kind.Add(20 * time.Second)) {
			fmt.Fprintf(os.Stderr, "%s cannot be removed, and these processes are left: %v\n", dir, left)
			return
		}
		if time.Now().After(kind) {
			for _, pid := range left {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}
}

// from finds the processes whose program or temporary folder is in this folder, or whose command names something there:
// sshd writes over its environment.
func from(dir string) (pids []int) {
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range all {
		pid, _ := strconv.Atoi(filepath.Base(p))
		exe, _ := os.Readlink(p + "/exe") // empty for one that has ended, or that is somebody else's
		env, _ := os.ReadFile(p + "/environ")
		line, _ := os.ReadFile(p + "/cmdline")
		if pid != os.Getpid() && (strings.HasPrefix(exe, dir+"/") || strings.Contains(string(line), dir+"/") || slices.ContainsFunc(strings.Split(string(env), "\x00"), func(kv string) bool {
			return kv == "TMPDIR="+dir || strings.HasPrefix(kv, "TMPDIR="+dir+"/")
		})) {
			pids = append(pids, pid)
		}
	}
	return
}
