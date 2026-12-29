package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"swarm/wire"
)

// Where the time of an agent goes. What it does follows from what is saved of it, so every
// change of a session also counts the time since the one before, and nothing has to run for it.
// A task that works for longer than it should tells its chat once. Nothing is cut off: the
// chat decides.

const (
	usualMinutes = 30
	mostMinutes  = 7 * 24 * 60
	lookForLate  = 5 * time.Second

	running = "select id from sessions where status='running'"
)

// spends is the part that the time of a session goes to now, or nil if it does not work.
func (s *sessionRow) spends() *int64 {
	switch {
	case s.Status != wire.Running:
		return nil
	case s.landing || s.queued || s.Rests > 0 || s.asking != nil && s.asking.Answer != allowed && s.asking.Answer != refused:
		return &s.Spent.Waiting
	case s.pending > 0:
		return &s.Spent.Commands
	}
	return &s.Spent.Thinking
}

// spend counts the time up to now.
func (s *sessionRow) spend(now int64) {
	if part := s.spends(); part != nil && now > s.counted {
		*part += now - s.counted
	}
	s.counted = max(s.counted, now)
}

// queue notes that a session waits for a command that has not begun, or that this is over.
func (c *Core) queue(id string, waits bool) {
	err := c.write(context.Background(), nil, func(t *Tx) error {
		_, err := t.change(id, func(s *sessionRow) error {
			s.queued = waits && s.Status == wire.Running
			return nil
		})
		return err
	})
	if err != nil && err != ErrClosed {
		log.Printf("session %s: note that it waits: %v", id, err)
	}
}

// countAll saves the time of everybody who works, before Swarm ends.
func (c *Core) countAll() error {
	ids, err := c.ids(running)
	if err != nil || len(ids) == 0 {
		return err
	}
	return c.write(context.Background(), nil, func(t *Tx) error {
		for _, id := range ids {
			if _, err := t.change(id, func(*sessionRow) error { return nil }); err != nil {
				return err
			}
		}
		return nil
	})
}

// wasOff counts the time without Swarm as waiting. After a crash the last change that was
// saved says when it ended.
func (t *Tx) wasOff(running []string) error {
	var ended int64
	if err := t.row("select coalesce((select at from events order by seq desc limit 1),0)").Scan(&ended); err != nil {
		return err
	}
	for _, id := range running {
		s, err := scanSession(t.row(sessionCols+" where id=?", id))
		if err != nil {
			return err
		}
		s.spend(min(ended, t.now))
		s.queued = true
		s.spend(t.now)
		if _, err := t.exec("update sessions set thinking=?,commands=?,waiting=?,counted=?,queued=0 where id=?", s.Spent.Thinking, s.Spent.Commands, s.Spent.Waiting, s.counted, id); err != nil {
			return err
		}
	}
	return nil
}

// late tells the chats of tasks that work for longer than they should.
func (c *Core) late() {
	for {
		select {
		case <-time.After(lookForLate):
		case <-c.closed:
			return
		}
		ids, err := c.ids("select id from sessions where status='running' and kind='task' and chat<>'' and late=0 and landing=0 and thinking+commands+waiting+unixepoch('subsec')*1000-counted>=minutes*60000")
		for _, id := range ids {
			if err == nil {
				err = c.write(context.Background(), nil, func(t *Tx) error { return t.tellLate(id) })
			}
		}
		if err == nil {
			err = errors.Join(c.lateThreads(), c.passHeld(), c.loseRuns())
		}
		if err != nil && err != ErrClosed && !c.isClosing() {
			log.Printf("tasks that take long: %v", err)
		}
	}
}

// tellLate saves the news together with the note that the chat has it.
func (t *Tx) tellLate(id string) error {
	tell := false
	s, err := t.change(id, func(s *sessionRow) error {
		tell = s.Status == wire.Running && !s.landing && !s.Late && s.Chat != ""
		s.Late = s.Late || tell
		return nil
	})
	if err != nil || !tell {
		return err
	}
	news := fmt.Sprintf("The task %s, %q, works for longer than was meant for it (%d min): %s.\n\nIt goes on undisturbed, and you hear this only once. Decide whether to let it go on, to narrow it with message_task, or to stop it; read_task shows more.",
		s.ID, s.Title, s.Minutes, s.Spent)
	if _, err := t.hear(s.Chat, update, "", news, true); err == ErrNotFound {
		return nil
	} else if err != nil {
		return err
	}
	return t.leadOn(s.ID, s.Chat)
}
