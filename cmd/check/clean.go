package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// interrupted ends when the person or a program ends the check.
func interrupted() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	ctx, cancel := context.WithCancel(ctx)
	parent := os.Getppid()
	go func() {
		for os.Getppid() == parent { // "go run" does not pass on that it was ended
			time.Sleep(200 * time.Millisecond)
		}
		// Nor does it then remove the folder with this program.
		if exe, err := os.Executable(); err == nil {
			if made, ok := strings.CutSuffix(filepath.Dir(exe), "/b001/exe"); ok && strings.HasPrefix(filepath.Base(made), "go-build") {
				os.RemoveAll(made)
			}
		}
		cancel()
	}()
	return ctx, func() { cancel(); stop() }
}

// alone waits until no other check runs on this computer. The name is not a file: it is free
// again when the last program that holds it has ended, however that was.
func alone(ctx context.Context) (*os.File, error) {
	for told := false; ; {
		l, err := net.Listen("unix", "@swarm-check")
		if err == nil {
			defer l.Close()
			return l.(*net.UnixListener).File()
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return nil, err
		}
		if !told {
			told = true
			say("another check runs on this computer: waiting for its end, so that neither disturbs the other")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// place is where the folder of the check goes. Only one runs at a time, so the name can always
// be the same, and what a killed one left is found again.
func place(ctx context.Context) (string, error) {
	const longest = "/b99/swarm-app4294967295/swarm/swarm.sock" // the name of a socket has at most 107 letters
	for _, in := range []string{os.TempDir(), "/tmp"} {
		in, err := filepath.EvalSymlinks(in)
		if err != nil {
			continue
		}
		dir := filepath.Join(in, "swarm-check")
		// The benchmarks also need a folder that is in no repository.
		if _, err := git(ctx, in, "rev-parse", "--git-dir"); err != nil && len(dir)+len(longest) <= 107 {
			return dir, nil
		}
	}
	return "", errors.New("the benchmarks need a folder with a short name outside of any repository, and neither TMPDIR nor /tmp is one")
}

const marker = "made-by-cmd-check"

// begin makes the folder and starts the keeper. From here on nothing is left behind, however
// this process ends.
func (c *check) begin(ctx context.Context) (end func() error, err error) {
	lock, err := alone(ctx)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if c.dir, err = place(ctx); err != nil {
		return nil, err
	}
	c.src = filepath.Join(c.dir, "src")
	if err := remove(c.dir); err != nil {
		return nil, err
	}
	keeper := exec.Command("/proc/self/exe", keeps, c.dir)
	keeper.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // Ctrl+C is not for it
	keeper.ExtraFiles = []*os.File{lock}                    // the next check waits for it
	alive, err := keeper.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := keeper.Start(); err != nil {
		return nil, err
	}
	end = func() error {
		alive.Close()
		keeper.Wait()
		if _, err := os.Lstat(c.dir); err == nil {
			return fmt.Errorf("%s could not be removed", c.dir)
		}
		return nil
	}
	if err = os.Mkdir(c.dir, 0o700); err == nil {
		err = os.WriteFile(filepath.Join(c.dir, marker), nil, 0o600)
	}
	if err != nil {
		return nil, errors.Join(err, end())
	}
	return end, nil
}

const keeps = "keep"

// keep is the keeper: a process of its own that waits until the check is over.
func keep(dir string) {
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	io.Copy(io.Discard, os.Stdin)
	remove(dir)
}

// remove ends what still runs from a check and deletes its folder, but no folder of others.
func remove(dir string) error {
	sweep(dir)
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(dir, marker)); err != nil && os.Remove(dir) != nil {
		return fmt.Errorf("%s is in the way, and not from a check", dir)
	}
	var err error
	for range 40 { // a killed process can still be writing its last file
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}

// marked finds the processes of a check: every one has its folder in the environment, as
// TMPDIR, HOME or the folder of its Swarm, also those that systemd started for a benchmark.
func marked(dir string) (list []int) {
	all, _ := filepath.Glob("/proc/[0-9]*")
	for _, p := range all {
		env, _ := os.ReadFile(p + "/environ") // empty for one that has ended
		env = append(env, 0)
		if bytes.Contains(env, []byte("="+dir+"/")) || bytes.Contains(env, []byte("="+dir+"\x00")) {
			pid, _ := strconv.Atoi(filepath.Base(p))
			list = append(list, pid)
		}
	}
	return
}

// sweep ends them, first kindly: a screen then removes its lock in /tmp, and Swarm ends the
// commands of its agents.
func sweep(dir string) {
	kind := time.Now().Add(6 * time.Second)
	sent := map[int]bool{}
	for end := kind.Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		left := marked(dir)
		if len(left) == 0 {
			return
		}
		for _, pid := range left {
			if time.Now().After(kind) {
				syscall.Kill(pid, syscall.SIGKILL)
			} else if !sent[pid] {
				syscall.Kill(pid, syscall.SIGTERM)
				sent[pid] = true
			}
		}
	}
}
