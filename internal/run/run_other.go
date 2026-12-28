//go:build !linux

package run

import (
	"net"
	"os"
	"syscall"
	"time"
)

func ownGroup() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// groups does nothing here: a command that leaves its process group outlives it.
type groups struct{}

func newGroups(string) (groups, int64)       { return groups{}, 0 }
func (groups) allow(int64)                   {}
func (groups) work() bool                    { return false }
func (groups) limited(string, bool) []string { return nil }
func (groups) end(string) bool               { return true }
func (groups) endAll()                       {}

func endMarked(string, time.Duration) int { return 0 }

// Mark does nothing here.
func Mark(*os.File) error { return nil }

// Asks does not know here who holds the other end.
func (r *Runner) Asks(net.Conn) bool { return false }
