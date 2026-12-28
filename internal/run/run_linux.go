package run

import (
	"bufio"
	"bytes"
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
	cmd := exec.Command(args[0], args[1:]...)
	word, err := mayBegin(cmd)
	if err != nil {
		return g, g.memory
	}
	said := make(chan string, 1)
	go func() {
		defer word.Close()
		if out, err := cmd.Output(); err == nil {
			said <- string(out)
		}
		close(said)
	}()
	select {
	case out := <-said:
		for l := range strings.Lines(out) {
			if p, ok := strings.CutPrefix(strings.TrimSpace(l), "0::/"); ok {
				g.dir = filepath.Join("/sys/fs/cgroup", filepath.Dir(p))
			}
		}
	case <-time.After(5 * time.Second): // it is left to end by itself, see begin
	}
	return g, g.memory
}

func (g *groups) allow(bytes int64) { g.memory = bytes }

func (g groups) work() bool { return g.dir != "" }

// begin runs in the group, before the command. systemd-run asks systemd to put it into a new group, and
// becomes the command after that. If it is killed in between, systemd puts a program that has ended into the
// group: Linux says that this worked, but the group stays empty. systemd only hears when a group becomes
// empty, so it would keep this one for ever. So nobody kills systemd-run. Instead, the command does not
// begin if Swarm has ended meanwhile, or has taken back its word, see mayBegin. From here on it ends with
// Swarm; setpriv comes first, so that there is no moment in between. With --posix, bash reads no file of the person.
const begin = `[ "$PPID" = "$0" ] && read -r swarm_word <&3 && exec "$@" 3<&-`

// mayBegin gives a command in a group the word to begin.
func mayBegin(cmd *exec.Cmd) (word *os.File, err error) {
	word, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer w.Close() // so nobody ever waits for the word: it is there, or it was taken
	if _, err := w.WriteString("\n"); err != nil {
		word.Close()
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{word} // 3
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return word, nil
}

// takeBack says whether the word was still there. Then the command never begins; else it is in its group.
func takeBack(word *os.File) bool {
	n, _ := word.Read(make([]byte, 1))
	return n == 1
}

// asking says whether a process is a systemd-run of these groups that has not become its command yet.
func (g groups) asking(pid string) bool {
	line, _ := os.ReadFile("/proc/" + pid + "/cmdline")
	return g.work() && bytes.HasPrefix(line, []byte("systemd-run\x00")) && bytes.Contains(line, []byte("\x00--unit="+g.name))
}

func (g groups) args(id string, weight int) []string {
	return []string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--slice=swarm-commands", "--unit=" + g.name + id,
		"-p", "MemoryMax=" + strconv.FormatInt(g.memory, 10), "-p", "MemorySwapMax=0", "-p", "TasksMax=4000", "-p", "CPUWeight=" + strconv.Itoa(weight), "--",
		"setpriv", "--pdeathsig", "KILL", "bash", "--posix", "-c", begin, strconv.Itoa(os.Getpid())}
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
// with, and says how many do not end. It waits for one that still asks for its group, see begin.
func (g groups) endMarked(mark string, most time.Duration) (left int) {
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
				if !g.asking(e.Name()) {
					p.Kill()
				}
				left++
			}
			p.Release()
		}
		if left == 0 || time.Now().After(end) {
			return left
		}
	}
}

// others names the programs of a command besides its shell.
func (g groups) others(shell int, id string) (names []string) {
	var pids []string
	if g.work() {
		b, _ := os.ReadFile(filepath.Join(g.dir, g.name+id+".scope", "cgroup.procs"))
		pids = strings.Fields(string(b))
	} else {
		envs, _ := filepath.Glob("/proc/[0-9]*/environ")
		for _, p := range envs {
			if env, err := os.ReadFile(p); err == nil && bytes.Contains(append([]byte{0}, env...), []byte("\x00"+markOne+"="+id+"\x00")) {
				pids = append(pids, filepath.Base(filepath.Dir(p)))
			}
		}
	}
	for _, pid := range pids {
		if name := called(pid); name != "" && pid != strconv.Itoa(shell) {
			names = append(names, name)
		}
	}
	return names
}

// holders names the programs that have the other end of one of these pipes open.
func holders(pipes []*os.File) (names []string) {
	ends := map[string]bool{}
	for _, f := range pipes {
		if i, err := f.Stat(); err == nil {
			ends[fmt.Sprintf("pipe:[%d]", i.Sys().(*syscall.Stat_t).Ino)] = true
		}
	}
	list, _ := os.ReadDir("/proc")
	for _, e := range list {
		if pid, err := strconv.Atoi(e.Name()); err != nil || pid == os.Getpid() {
			continue
		}
		dir := "/proc/" + e.Name() + "/fd"
		open, _ := os.ReadDir(dir) // not of a program of somebody else
		for _, f := range open {
			if to, err := os.Readlink(filepath.Join(dir, f.Name())); err == nil && ends[to] {
				if name := called(e.Name()); name != "" {
					names = append(names, name)
				}
				break
			}
		}
	}
	return names
}

// called gives the line that a program was started with; it is empty if the program has ended.
func called(pid string) string {
	b, _ := os.ReadFile("/proc/" + pid + "/cmdline")
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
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
