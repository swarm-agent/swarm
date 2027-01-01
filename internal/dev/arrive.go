package dev

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"syscall"
	"time"
)

// arrival is in the environment of a new Swarm that is being tried: the numbers of two open
// files. One is the lock of the folder, which is never free in between. The other is where the
// old one wrote its log.
const arrival = "SWARM_DEV_TRY"

// Try is a new Swarm that is not trusted yet. Until it is, it answers, but starts no agent.
type Try struct {
	Lock    *os.File
	h       home
	said    *os.File // the real place for the log
	trusted chan struct{}
}

// Arrive says whether this Swarm is being tried. Call it before anything else.
func Arrive(dir string) *Try {
	var lock, said int
	n, _ := fmt.Sscanf(os.Getenv(arrival), "%d:%d", &lock, &said)
	os.Unsetenv(arrival)
	if n != 2 {
		return nil
	}
	syscall.CloseOnExec(lock)
	syscall.CloseOnExec(said)
	t := &Try{Lock: os.NewFile(uintptr(lock), "lock"), said: os.NewFile(uintptr(said), "log"), h: home(abs(dir)), trusted: make(chan struct{})}
	go t.wait()
	return t
}

// Recover puts right what an update left that did not come to its end. Call it with the lock of
// the folder, before the database is opened.
func Recover(dir string, l *os.File) error {
	h := home(abs(dir))
	if !h.has("") {
		return nil // there was never an update
	}
	return h.recover(l)
}

// wait ends once the new Swarm has its place. It begins before anything that could hang, because
// it also makes sure that somebody watches.
func (t *Try) wait() {
	defer close(t.trusted)
	seen := time.Now()
	for t.h.has(planFile) {
		if t.h.watched() {
			seen = time.Now()
		} else if time.Since(seen) > time.Second { // somebody ended who watches
			seen = time.Now()
			if p, there, err := t.h.plan(); there && err == nil && !t.h.has(endFile) {
				if err := t.h.watch(p.Program, p.Umask, t.said); err != nil {
					log.Printf("dev mode: %v", err)
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The log goes where it always went, with what was said until now.
	var early strings.Builder
	if f, err := os.Open("/proc/self/fd/2"); err == nil {
		io.Copy(&early, f)
		f.Close()
	}
	if err := redirect(int(t.said.Fd()), 2); err != nil {
		log.Printf("dev mode: %v", err)
	}
	t.said.Close()
	io.WriteString(os.Stderr, early.String())
}

// handOver makes this process the new Swarm. It only returns if that was not possible. Then
// nothing has changed, and this program can start again.
func (h home) handOver(p plan, lock *os.File) error {
	if p.To != p.From {
		now, _, err := version(h.database())
		if err == nil && now != p.From {
			err = fmt.Errorf("it has version %d and not %d any more", now, p.From)
		}
		if err == nil {
			err = copyFile(h.database(), h.file("old", "swarm.db"))
		}
		if err != nil {
			return fmt.Errorf("keep the database as it is: %w", err)
		}
		p.Kept = true
	}
	if err := h.save(p, trying); err != nil {
		return err
	}
	out, err := os.OpenFile(h.file(saidFile), os.O_CREATE|os.O_TRUNC|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	said, err := syscall.Dup(2)
	if err != nil {
		return err
	}
	fd := int(lock.Fd())
	if err := inherit(fd); err != nil {
		return err
	}
	if err := redirect(int(out.Fd()), 2); err != nil {
		return err
	}
	err = become(next(p.Program), p.Umask, fmt.Sprintf("%s=%d:%d", arrival, fd, said))
	redirect(said, 2)
	return err
}
