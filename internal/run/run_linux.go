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
	"runtime"
	"slices"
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
// person's own programs go first: a part of the processors is left to them alone.
type groups struct {
	name    string // how all of them begin
	dir     string // where the system shows them; empty if it cannot
	memory  int64
	behind  []string // put before a command, so that it comes after what the person does
	further []string // and this too, if it also comes after other commands, see last
}

func newGroups(name string) (g groups, memory int64) {
	g = groups{name: name, memory: max(total()/4, 2<<30), behind: behind(), further: further()}
	args := append(g.args("first", first), "cat", "/proc/self/cgroup")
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

func (g *groups) allow(bytes int64) { g.memory = bytes }

func (g groups) work() bool { return g.dir != "" }

func (g groups) args(id string, weight int) []string {
	return []string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--slice=swarm-commands", "--unit=" + g.name + id,
		"-p", "MemoryMax=" + strconv.FormatInt(g.memory, 10), "-p", "MemorySwapMax=0", "-p", "TasksMax=4000", "-p", "CPUWeight=" + strconv.Itoa(weight), "--"}
}

// When the processors are full, each command gets a part by its weight; what the person does has 100. One that comes
// after all others still gets a little, or it would never end while agents build.
const (
	first = 20
	last  = 5
)

// limited gives what to put before a command. One that is behind others comes after them.
func (g groups) limited(id string, behind bool) []string {
	weight := first
	args := slices.Clone(g.behind)
	if behind {
		weight, args = last, append(args, g.further...)
	}
	if !g.work() {
		return args
	}
	return append(g.args(id, weight), args...)
}

// behind gives a command a low priority, and all processors but a quarter. Programs that
// ask how many there are, such as compilers, then start fewer of their own.
func behind() (args []string) {
	if p, err := exec.LookPath("nice"); err == nil {
		args = append(args, p, "-n", "10")
	}
	if n := runtime.NumCPU(); n > 1 {
		some := []string{"taskset", "-c", fmt.Sprintf("0-%d", n-max(1, n/4)-1)}
		if exec.Command(some[0], append(some[1:], "true")...).Run() == nil { // not if Swarm itself has only others
			args = append(args, some...)
		}
	}
	return args
}

// further gives a command the lowest priority there is, and the disk only when no other program wants it.
func further() (args []string) {
	for _, some := range [][]string{{"ionice", "-c", "3"}, {"nice", "-n", "19"}} {
		if exec.Command(some[0], append(some[1:], "true")...).Run() == nil {
			args = append(args, some...)
		}
	}
	return args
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
