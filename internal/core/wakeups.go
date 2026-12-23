package core

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"swarm/wire"
)

const (
	mostWakeups = 20
	// lookAgain is the longest the bell sleeps. A timer stands still while the
	// computer sleeps, and the clock does not.
	lookAgain = 20 * time.Second
)

const wakeupCols = "select id,chat,note,at,every,until from wakeups"

func scanWakeup(r scanner) (w wire.Wakeup, err error) {
	err = r.Scan(&w.ID, &w.Chat, &w.Note, &w.At, &w.Every, &w.Until)
	return
}

// Wakeups lists what is set for one chat, or for all with an empty chat.
func (c *Core) Wakeups(ctx context.Context, chat string) ([]wire.Wakeup, error) {
	rows, err := c.r.QueryContext(ctx, wakeupCols+" where ?1='' or chat=?1 order by at", chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Wakeup{}
	for rows.Next() {
		w, err := scanWakeup(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

// SetWakeup wakes a chat later, also after a restart.
func (c *Core) SetWakeup(ctx context.Context, w wire.Wakeup) (wire.Wakeup, error) {
	w.Note = strings.TrimSpace(w.Note)
	switch {
	case w.Note == "":
		return w, refuse("a wake-up needs a note of what to do")
	case len(w.Note) > 4000:
		return w, refuse("the note is too long")
	case w.Every < 0 || w.Every > 0 && w.Every < time.Minute.Milliseconds():
		return w, refuse("it can repeat once a minute at most")
	case w.Until > 0 && w.Every == 0:
		return w, refuse("only a repeating wake-up has an end")
	case w.Until > 0 && w.Until < w.At:
		return w, refuse("it would end before it begins")
	}
	if err := noSecret(w.Note); err != nil {
		return w, err
	}
	err := c.write(ctx, nil, func(t *Tx) error {
		if w.At <= t.now {
			return refuse("that time is already over")
		}
		chat, err := scanSession(t.row(sessionCols+" where id=?", w.Chat))
		if err != nil {
			return err
		}
		if chat.Kind != wire.Chat {
			return refuse("only a chat can have a wake-up")
		}
		var n int
		if err := t.row("select count(*) from wakeups where chat=?", w.Chat).Scan(&n); err != nil {
			return err
		}
		if n >= mostWakeups {
			return refuse("this chat already has %d wake-ups", n)
		}
		w.ID = newID("w")
		if _, err := t.exec("insert into wakeups values(?,?,?,?,?,?)", w.ID, w.Chat, w.Note, w.At, w.Every, w.Until); err != nil {
			return err
		}
		return t.event(wire.Event{Wakeup: &w})
	})
	if err == nil {
		select {
		case c.bell <- struct{}{}:
		default:
		}
	}
	return w, err
}

// CancelWakeup removes a wake-up. An empty chat stands for any.
func (c *Core) CancelWakeup(ctx context.Context, chat, id string) (w wire.Wakeup, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if w, err = scanWakeup(t.row(wakeupCols+" where id=? and (?='' or chat=?)", id, chat, chat)); err != nil {
			return notThere{fmt.Errorf("there is no wake-up %q", id)}
		}
		return t.dropWakeup(id)
	})
	return w, err
}

func (t *Tx) dropWakeup(id string) error {
	if _, err := t.exec("delete from wakeups where id=?", id); err != nil {
		return err
	}
	return t.event(wire.Event{Gone: &wire.Gone{Kind: "wakeup", ID: id}})
}

// ring wakes chats when it is time, until Swarm ends.
func (c *Core) ring() {
	for {
		wait := lookAgain
		var next int64
		err := c.r.QueryRow("select coalesce(min(at),0) from wakeups").Scan(&next)
		if err == nil && next > 0 {
			if wait = min(wait, time.Until(time.UnixMilli(next))); wait <= 0 {
				if err = c.write(context.Background(), nil, (*Tx).ring); err == nil {
					continue
				}
				wait = time.Second
			}
		}
		if err != nil && err != ErrClosed && !c.isClosing() {
			log.Printf("wake-ups: %v", err)
		}
		select {
		case <-time.After(wait):
		case <-c.bell:
		case <-c.closed:
			return
		}
	}
}

// after gives the first turn of a repeating wake-up that is later than now. Whole
// days are days on the calendar: nine in the morning stays nine when the clocks change.
func after(at, every, now int64) int64 {
	turns := (now-at)/every + 1
	const day = 24 * int64(time.Hour/time.Millisecond)
	if every%day != 0 {
		return at + every*turns
	}
	next := func(n int64) int64 { return time.UnixMilli(at).AddDate(0, 0, int(n*every/day)).UnixMilli() }
	if turns > 1 && next(turns-1) > now {
		return next(turns - 1)
	}
	if next(turns) <= now {
		return next(turns + 1)
	}
	return next(turns)
}

// ring wakes every chat whose time has come. The message and the next time are
// saved in one go, so each time counts once, whatever happens.
func (t *Tx) ring() error {
	rows, err := t.conn.QueryContext(context.Background(), wakeupCols+" where at<=? order by at", t.now)
	if err != nil {
		return err
	}
	var due []wire.Wakeup
	for rows.Next() {
		w, err := scanWakeup(rows)
		if err != nil {
			rows.Close()
			return err
		}
		due = append(due, w)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	busy := map[string]bool{} // before the first of these woke it
	for _, w := range due {
		if _, known := busy[w.Chat]; !known {
			s, err := scanSession(t.row(sessionCols+" where id=?", w.Chat))
			if err != nil {
				return err
			}
			busy[w.Chat] = s.Status == wire.Running
		}
		next := int64(0)
		if w.Every > 0 { // times that were missed are not made up for
			next = after(w.At, w.Every, t.now)
			if w.Until > 0 && next > w.Until {
				next = 0
			}
		}
		// A repeating one leaves out its turn while the chat is busy.
		if !busy[w.Chat] || w.Every == 0 {
			text := "Wake-up " + w.ID + ". Your note:\n" + Quote(w.Note)
			if next > 0 {
				text += "\n(It comes again at " + time.UnixMilli(next).Format("2006-01-02 15:04") + ".)"
			} else if w.Every > 0 {
				text += "\n(This was the last time.)"
			}
			if _, err := t.hear(w.Chat, update, "", text, true); err != nil {
				return err
			}
		}
		if next == 0 {
			if err := t.dropWakeup(w.ID); err != nil {
				return err
			}
			continue
		}
		w.At = next
		if _, err := t.exec("update wakeups set at=? where id=?", next, w.ID); err != nil {
			return err
		}
		if err := t.event(wire.Event{Wakeup: &w}); err != nil {
			return err
		}
	}
	return nil
}
