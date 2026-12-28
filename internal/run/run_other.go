//go:build !linux

package run

import (
	"net"
	"os"
	"os/exec"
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

func (groups) others(int, string) []string         { return nil }
func holders([]*os.File) []string                  { return nil }
func (groups) endMarked(string, time.Duration) int { return 0 }

func mayBegin(*exec.Cmd) (*os.File, error) { return nil, nil }
func takeBack(*os.File) bool               { return false }

// Mark does nothing here.
func Mark(*os.File) error { return nil }

// Asks does not know here who holds the other end.
func (r *Runner) Asks(net.Conn) bool { return false }
