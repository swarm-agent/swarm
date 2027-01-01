package claudecode

import "syscall"

// ownGroup keeps Ctrl+C for Swarm, which ends Claude Code cleanly. If Swarm
// itself is killed, the system ends Claude Code too, or it would go on writing,
// and spending, for nobody.
func ownGroup() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
