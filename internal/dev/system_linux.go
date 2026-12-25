package dev

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path"
	"strings"
	"syscall"
	"time"
)

// started says when a process began, in a form that only it has. It is empty if it has ended,
// also if its parent has not noticed yet.
func started(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	text := string(b)
	f := strings.Fields(text[strings.LastIndex(text, ")")+1:])
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return ""
	}
	return f[19]
}

func boot() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

// listens names the process behind a socket.
func listens(socket string) (pid int, err error) {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		return 0, err
	}
	var who *syscall.Ucred
	if e := raw.Control(func(fd uintptr) {
		who, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); e != nil {
		err = e
	}
	if err != nil {
		return 0, err
	}
	return int(who.Pid), nil
}

func redirect(from, to int) error { return syscall.Dup3(from, to, 0) }

// inherit lets the next program of this process have an open file.
func inherit(fd int) error {
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, 0); e != 0 {
		return e
	}
	return nil
}

// restarts finds out who starts Swarm again if a new one has to be ended. It is systemd if
// Swarm is its service, and otherwise who watches. An error says why nobody could.
func restarts() (service bool, err error) {
	if os.Getpid() == 1 {
		return false, fmt.Errorf("Swarm is the first program of a container, which would end with it")
	}
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return false, err
	}
	name, args := "", []string{}
	for _, l := range strings.Split(string(b), "\n") {
		group, ok := strings.CutPrefix(l, "0::")
		if !ok {
			continue
		}
		for _, part := range strings.Split(path.Clean(group), "/") {
			if strings.HasPrefix(part, "user@") {
				name, args = "", []string{"--user"}
			} else if strings.HasSuffix(part, ".service") {
				name = part
			}
		}
	}
	if name == "" {
		return false, nil
	}
	out, err := exec.Command("systemctl", append(args, "show", name, "-p", "MainPID,Restart")...).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("Swarm runs in the systemd service %s, and systemd does not say whether it would start it again: %w %s", name, err, tail(string(out), 300))
	}
	said := "\n" + string(out)
	if !strings.Contains(said, fmt.Sprintf("\nMainPID=%d\n", os.Getpid())) {
		return false, nil // something else is the service, such as the desktop that the app was started from
	}
	if strings.Contains(said, "\nRestart=always\n") || strings.Contains(said, "\nRestart=on-failure\n") {
		return true, nil
	}
	return false, fmt.Errorf("the systemd service %s does not start Swarm again when it has to go back. Put Restart=on-failure into it", name)
}
