package dev

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"

	"swarm/client"
)

const (
	watchFile  = "watch"          // the lock of who watches
	answerTime = 30 * time.Second // for the new Swarm, until it answers
	steadyTime = 3 * time.Second  // it has to go on for so long after that
	stopTime   = 10 * time.Minute // for the old one to end, with a copy of a big database
)

// Watch is the process that looks at an update from outside. See plan.go.
func Watch(args []string) error {
	if len(args) == 2 && args[0] == "apart" {
		self, err := programFile()
		if err != nil {
			return err
		}
		cmd := exec.Command(self, "dev-watch", args[1])
		cmd.Stderr = os.Stderr
		return cmd.Start()
	}
	if len(args) != 1 {
		return errors.New("dev-watch is only for Swarm itself")
	}
	h := home(args[0])
	lock, err := flock(h.file(watchFile), 3*time.Second)
	if err != nil {
		return nil // another one does it
	}
	defer lock.Close()
	c := client.New(string(h))
	var since time.Time // it answers without a break
	var last error
	for ; ; time.Sleep(100 * time.Millisecond) {
		p, there, err := h.plan()
		if err != nil {
			return err
		}
		if !there {
			return nil
		}
		if started(p.Pid) != p.Started {
			if h.has(endFile) || p.Service { // systemd starts it again
				return nil
			}
			return p.revive()
		}
		if h.has(endFile) {
			continue // it ends, and then there is nothing left to do
		}
		switch p.Phase {
		case stopping:
			if time.Since(p.At) > stopTime {
				syscall.Kill(p.Pid, syscall.SIGKILL)
			}
		case trying:
			if last = h.answers(c, p.Pid); last != nil {
				since = time.Time{}
			} else if since.IsZero() {
				since = time.Now()
			}
			switch {
			case last == nil && time.Since(since) >= steadyTime:
				if err := h.settle(p); err != nil {
					log.Printf("dev mode: commit %.9s works, but it could not get its place, so that is done again: %v", p.Commit, err)
				}
			case last != nil && time.Since(p.At) > answerTime:
				why := fmt.Sprintf("the new Swarm did not answer within %v (%v)", answerTime, last)
				if err := os.WriteFile(h.file(whyFile), []byte(why), 0o600); err != nil {
					log.Print(err)
				}
				syscall.Kill(p.Pid, syscall.SIGKILL)
			}
		case works:
			if err := h.settle(p); err != nil {
				time.Sleep(time.Second)
			}
		}
		if started(p.Pid) != p.Started && !h.has(planFile) && !p.Service {
			return p.revive() // it ended right after it got its place
		}
	}
}

// revive starts Swarm in place of the one that ended.
func (p plan) revive() error {
	os.Args = p.Args
	return become(p.Program, p.Umask)
}

// answers asks the Swarm of that process, and no other that may listen there.
func (h home) answers(c *client.Client, pid int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	who, err := listens(client.Socket(string(h)))
	if err != nil {
		return err
	}
	if who != pid {
		return fmt.Errorf("process %d answers and not %d", who, pid)
	}
	if _, err := c.Status(ctx); err != nil {
		return err
	}
	_, _, err = c.Sessions(ctx, 1)
	return err
}
