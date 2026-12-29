package run

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
)

// Who a command belongs to must hold whatever it does: it can change its environment, leave its
// group, and go on after its parent. What it can never do is raise a limit that was lowered. So
// Swarm lowers one for itself that Linux has not used since version 2.4, the number of file
// locks, and everything that it starts gets that, for ever. It can be read, and copying it helps nobody.
const fileLocks = 10 // RLIMIT_LOCKS

// mark is the most that a program of this Swarm can have; 0 without Mark.
var mark uint64

// Mark marks this process and all that it will start. The number comes from the time when the
// folder of this Swarm was first used, which its lock file has. So it is the same after each
// start, and a Swarm that an agent starts for a test has a lower one: there, the programs of the
// outer Swarm are the person, and to the outer Swarm all of them are commands.
func Mark(lock *os.File) error {
	i, err := lock.Stat()
	if err != nil {
		return err
	}
	var own syscall.Rlimit
	if err := syscall.Getrlimit(fileLocks, &own); err != nil {
		return err
	}
	m := uint64(1<<62 - i.ModTime().UnixMilli())
	if own.Max < m { // an older folder, in a newer Swarm
		m = own.Max - 1
	}
	if err := syscall.Setrlimit(fileLocks, &syscall.Rlimit{Cur: m, Max: m}); err != nil {
		return err
	}
	mark = m
	return nil
}

// hasMark says whether a process has the mark. Who cannot be seen counts as one that has.
func hasMark(pid int32) bool {
	if mark == 0 {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/limits", pid))
	if err != nil {
		return true
	}
	_, l, _ := strings.Cut(string(b), "\nMax file locks")
	f := strings.Fields(l)
	if len(f) < 2 {
		return true
	}
	if f[1] == "unlimited" {
		return false
	}
	most, err := strconv.ParseUint(f[1], 10, 64)
	return err != nil || most <= mark
}

// handedOver says whether systemd started a program because somebody asked it to with
// systemd-run: then nobody can tell who that was. Desktops start apps in the same way, but give
// them names that begin with "app-", or with "dbus-" if a message starts them, as some terminals.
func handedOver(group string) bool {
	unit := service(group)
	if unit == "" || strings.HasPrefix(unit, "app-") || strings.HasPrefix(unit, "dbus-") {
		return false
	}
	if own, err := os.ReadFile("/proc/self/cgroup"); err == nil && service(string(own)) == unit {
		return false // Swarm itself is in there, and so is who started it
	}
	_, err := os.Stat(fmt.Sprintf("/run/user/%d/systemd/transient/%s", os.Getuid(), unit))
	return err == nil
}

// service names the service of the person's own systemd that a process belongs to.
func service(group string) (name string) {
	for l := range strings.Lines(group) {
		p, ok := strings.CutPrefix(strings.TrimSpace(l), "0::")
		if !ok {
			continue
		}
		_, p, _ = strings.Cut(p, fmt.Sprintf("/user@%d.service/", os.Getuid()))
		for _, part := range strings.Split(path.Clean(p), "/") {
			if strings.HasSuffix(part, ".service") {
				name = part
			}
		}
	}
	return name
}

// Asks says whether what holds the other end of this connection was started by a command,
// or could have been. Who cannot be seen counts as one. What this does not notice is in docs/agents.md.
func (r *Runner) Asks(c net.Conn) bool {
	s, ok := c.(*net.UnixConn)
	if !ok {
		return true
	}
	raw, err := s.SyscallConn()
	if err != nil {
		return true
	}
	var who *syscall.Ucred
	if e := raw.Control(func(fd uintptr) { who, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) }); e != nil || err != nil {
		return true
	}
	at := fmt.Sprintf("/proc/%d/", who.Pid)
	group, err := os.ReadFile(at + "cgroup")
	if err != nil {
		return true
	}
	env, _ := os.ReadFile(at + "environ") // not of a program with more rights, such as sshd
	return hasMark(who.Pid) || handedOver(string(group)) || bytes.Contains(group, []byte("/"+r.groups.name)) ||
		bytes.Contains(append([]byte{0}, env...), []byte("\x00"+marked+"="+r.dir+"\x00"))
}
