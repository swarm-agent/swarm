package run

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ownGroup makes a command the first of a group. If Swarm is killed, it ends too.
func ownGroup() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// groups puts commands into groups that the system keeps, if systemd can do that for
// this user. A program cannot leave its group. It gets a part of the memory, and the
// person's own programs go first.
type groups struct {
	name   string // how all of them begin
	dir    string // where the system shows them; empty if it cannot
	memory int64
}

func newGroups(name string) (g groups, memory int64) {
	g = groups{name: name, memory: max(total()/4, 2<<30)}
	args := append(g.args("first"), "cat", "/proc/self/cgroup")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output()
	for _, l := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(l, "0::/"); ok && err == nil {
			g.dir = filepath.Join("/sys/fs/cgroup", filepath.Dir(p))
		}
	}
	return g, g.memory
}

func (g groups) work() bool { return g.dir != "" }

func (g groups) args(id string) []string {
	return []string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--slice=swarm-commands", "--unit=" + g.name + id,
		"-p", "MemoryMax=" + strconv.FormatInt(g.memory, 10), "-p", "MemorySwapMax=0", "-p", "TasksMax=4000", "-p", "CPUWeight=20", "--"}
}

// limited gives what to put before a command.
func (g groups) limited(id string) []string {
	if !g.work() {
		return nil
	}
	return g.args(id)
}

// end ends all that is in a group, and says whether nothing is left.
func (g groups) end(id string) bool {
	if !g.work() {
		return false
	}
	dir := filepath.Join(g.dir, g.name+id+".scope")
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if err := os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), 0); errors.Is(err, fs.ErrNotExist) {
			return true // empty groups go away
		} else if err != nil && !errors.Is(err, syscall.ENODEV) {
			return false
		}
		if b, err := os.ReadFile(filepath.Join(dir, "cgroup.events")); err != nil || strings.Contains(string(b), "populated 0") {
			return true
		}
	}
	return false
}

func (g groups) endAll() {
	if !g.work() {
		return
	}
	left, _ := filepath.Glob(filepath.Join(g.dir, g.name+"*.scope"))
	for _, p := range left {
		g.end(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), g.name), ".scope"))
	}
}

// endMarked ends the programs that have this in the environment they were started
// with, and says how many do not end.
func endMarked(mark string, most time.Duration) (left int) {
	want := []byte("\x00" + mark + "\x00")
	for end := time.Now().Add(most); ; time.Sleep(5 * time.Millisecond) {
		left = 0
		list, _ := os.ReadDir("/proc")
		for _, e := range list {
			pid, err := strconv.Atoi(e.Name())
			if err != nil || pid == os.Getpid() {
				continue
			}
			p, err := os.FindProcess(pid) // holds on to this very process
			if err != nil {
				continue
			}
			if env, err := os.ReadFile("/proc/" + e.Name() + "/environ"); err == nil && bytes.Contains(append([]byte{0}, env...), want) {
				p.Kill()
				left++
			}
			p.Release()
		}
		if left == 0 || time.Now().After(end) {
			return left
		}
	}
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
