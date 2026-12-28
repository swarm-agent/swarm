package holder

import (
	"net"
	"syscall"
)

// endsWithThis makes ssh the first of a group, and end if Swarm is killed.
func endsWithThis() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}

// closed keeps other programs of the same user out of this one: they cannot open its input and output in
// /proc, which sshd makes as pipes, nor look into its memory.
func closed() error {
	const setDumpable = 4 // PR_SET_DUMPABLE
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, setDumpable, 0, 0); e != 0 {
		return e
	}
	return nil
}

// peer is the number of the process at the other end, or 0.
func peer(c net.Conn) (pid int) {
	if u, ok := c.(*net.UnixConn); ok {
		if raw, err := u.SyscallConn(); err == nil {
			raw.Control(func(fd uintptr) {
				if who, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED); err == nil {
					pid = int(who.Pid)
				}
			})
		}
	}
	return
}
