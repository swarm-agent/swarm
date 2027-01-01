//go:build !linux

package claudecode

import "syscall"

// ownGroup keeps Ctrl+C for Swarm, which ends Claude Code cleanly. Only Linux
// can also end it when Swarm is killed: elsewhere it finishes its answer first.
func ownGroup() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
