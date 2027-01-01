//go:build !linux

package holder

import (
	"net"
	"syscall"
)

// endsWithThis makes ssh the first of a group. If Swarm is killed it ends because its input does.
func endsWithThis() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// closed does nothing here.
func closed() error { return nil }

// peer is the number of the process at the other end, or 0.
func peer(c net.Conn) (pid int) {
	const local, peerPID = 0, 2 // SOL_LOCAL, LOCAL_PEERPID
	if u, ok := c.(*net.UnixConn); ok {
		if raw, err := u.SyscallConn(); err == nil {
			raw.Control(func(fd uintptr) { pid, _ = syscall.GetsockoptInt(int(fd), local, peerPID) })
		}
	}
	return
}
