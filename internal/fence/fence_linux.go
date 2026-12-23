package fence

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// system is all that a command sees of the computer outside the home folder. The
// rest of it, such as /run with its control sockets, is not there.
var system = []string{"/usr", "/etc", "/opt", "/nix", "/home/linuxbrew"}

// Problem says why commands cannot run here, and how to fix it.
func (f *Fence) Problem() error {
	if _, err := exec.LookPath("bwrap"); err != nil {
		return errors.New("agents need bubblewrap for their sandbox. Install it, for example with: sudo apt install bubblewrap")
	}
	var said strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	code, err := f.Run(ctx, Job{Args: []string{"true"}, Dir: "/", Out: &said})
	if err != nil {
		return fmt.Errorf("the sandbox does not start: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("the sandbox does not start: %s. On Ubuntu, bubblewrap may need permission once: see docs/sandbox.md", strings.TrimSpace(said.String()))
	}
	return nil
}

func (f *Fence) run(ctx context.Context, j Job) (int, error) {
	args := f.arguments(j)
	if j.Heavy {
		args = append(slices.Clone(f.limits), args...)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = j.In, j.Out, j.Err
	// The program that holds the fence can be seen from inside, and so can what
	// is in its environment.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	for _, k := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} { // for systemd-run
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	// If Swarm is killed, everything inside ends too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() < 0 { // ended from outside, with its fence
			return Killed, nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

func (f *Fence) arguments(j Job) []string {
	a := []string{"bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/run", "--tmpfs", "/tmp", "--dir", "/var/tmp"}
	for _, p := range system {
		a = append(a, "--ro-bind-try", p, p)
	}
	for _, p := range []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"} {
		if to, err := os.Readlink(p); err == nil {
			a = append(a, "--symlink", to, p)
		} else {
			a = append(a, "--ro-bind-try", p, p)
		}
	}
	a = append(a, "--tmpfs", f.home)
	// A mount hides what is below it, so the ones further up come first.
	mounts := slices.Clone(j.Mounts)
	for _, p := range slices.Concat(f.tools, j.Read) {
		mounts = append(mounts, Mount{From: p, To: p})
	}
	for _, p := range j.Write {
		mounts = append(mounts, Mount{From: p, To: p, Write: true})
	}
	slices.SortStableFunc(mounts, func(a, b Mount) int { return strings.Count(a.To, "/") - strings.Count(b.To, "/") })
	for _, m := range mounts {
		how := "--ro-bind-try"
		if m.Write {
			how = "--bind"
		}
		a = append(a, how, m.From, m.To)
	}
	env := append([]string{"PATH=" + f.path, "HOME=" + f.home, "USER=" + os.Getenv("USER"), "LOGNAME=" + os.Getenv("USER"),
		"SHELL=/bin/bash", "TERM=dumb", "LANG=" + lang(), "TZ=" + os.Getenv("TZ")}, j.Env...)
	run := j.Args
	if j.Online {
		a = append(a, "--ro-bind", f.helper, helperInside, "--bind", f.proxy.path, socketInside)
		env = append(env, proxyEnv...)
		run = append([]string{helperInside, insideWord}, run...)
	}
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); v != "" || slices.Contains(j.Env, kv) {
			a = append(a, "--setenv", k, v)
		}
	}
	a = append(a, f.mark()...)
	return append(append(a, "--chdir", j.Dir, "--"), run...)
}

func lang() string {
	if l := os.Getenv("LANG"); l != "" {
		return l
	}
	return "C.UTF-8"
}

// limits puts a command in a group of its own, if systemd can do it for this
// user: it gets a part of the memory, and the person's own programs go first.
func limits() (memory int64, args []string) {
	memory = max(total()/4, 2<<30)
	args = []string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--slice=swarm-commands",
		"-p", "MemoryMax=" + strconv.FormatInt(memory, 10), "-p", "MemorySwapMax=0", "-p", "TasksMax=4000", "-p", "CPUWeight=20", "--"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, args[0], append(slices.Clone(args[1:]), "true")...).Run() != nil {
		return memory, nil
	}
	return memory, args
}

func total() (bytes int64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		if v, ok := strings.CutPrefix(s.Text(), "MemTotal:"); ok {
			fmt.Sscan(v, &bytes)
			return bytes << 10
		}
	}
	return 0
}

// Room is how many bytes are free on the disk that holds a path.
func Room(path string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(filepath.Clean(path), &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}
