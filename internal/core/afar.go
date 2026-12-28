package core

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// The companion lives on one computer and does things on others too. Here are both ends of that.
//
// The end where something is done keeps the limits, as for the companion of its own: whose a thread is, a stop of the
// person, and mostSaid messages. It knows of the person's words to the other one only what that Swarm says of them:
// which message it was, and the last event from here that had arrived there then. What the person did here since is in
// acted: if it is later, they did not speak of it. Without a word of theirs nothing is done here at all.
//
// The companion that is here hears nothing of these threads and has no more to do with them than with the person's own.

const lastEvent = "(select coalesce((select seq from sqlite_sequence where name='events'),0))"

// acts notes that the person did something in these threads just now.
func (t *Tx) acts(which string, args ...any) error {
	_, err := t.exec("update sessions set acted="+lastEvent+" where "+which, args...)
	return err
}

func spoken(a wire.Afar) error {
	if a.By == "" || len(a.By) > 64 {
		return refuse("it is not said which companion this is")
	}
	if a.Word <= 0 {
		return refuse("the person did not begin this turn. Only then something is done on another computer than the one it is about")
	}
	return nil
}

// since says whether the person spoke to that companion after they last did something in a thread.
func (t *Tx) since(thread string, a wire.Afar) (yes bool, err error) {
	err = t.row("select acted<=?2 and ?2<="+lastEvent+" from sessions where id=?1", thread, a.Seen).Scan(&yes)
	return
}

// StartAfar is StartThread for the companion of another computer.
func (c *Core) StartAfar(ctx context.Context, in wire.AfarThread) (wire.Session, error) {
	if err := spoken(in.Afar); err != nil {
		return wire.Session{}, err
	}
	return c.startThread(ctx, wire.NewThread{Key: in.Key, Title: in.Title, Text: in.Text, Minutes: in.Minutes}, &wire.Lead{Started: true, Afar: in.By}, func(t *Tx, id string) error {
		return t.saysAfar(id, "", in.Text, in.Afar, nil)
	})
}

func (t *Tx) saysAfar(thread, key, text string, a wire.Afar, m *wire.Message) error {
	said, err := t.hearAs(wire.Message{Session: thread, Role: wire.Companion, Text: text}, key, true)
	if err != nil {
		return err
	}
	if m != nil {
		*m = said
	}
	_, err = t.exec("update messages set afar=? where session=? and n=?", wordOf(a), thread, said.N)
	return err
}

func wordOf(a wire.Afar) string { return fmt.Sprint(a.By, " ", a.Word) }

// WriteAfar is WriteThread for it.
func (c *Core) WriteAfar(ctx context.Context, id string, in wire.AfarMessage) (m wire.Message, err error) {
	if strings.TrimSpace(in.Text) == "" {
		return m, refuse("the message has no text")
	}
	if err := cmp.Or(spoken(in.Afar), noSecret(in.Text)); err != nil {
		return m, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := scanMessage(t.row(messageCols+" where session=? and key=?", id, in.Key))
			if err != ErrNotFound {
				m = old
				return err
			}
		}
		if err := t.mayAfar(id, in.Afar); err != nil {
			return err
		}
		var n int
		if err := t.row("select count(*) from messages where session=?1 and role='companion' and afar=?2 and n>coalesce((select max(n) from messages where session=?1 and role='user'),0)", id, wordOf(in.Afar)).Scan(&n); err != nil {
			return err
		}
		if n >= mostSaid {
			return refuse(sayEnough, id, n)
		}
		return t.saysAfar(id, in.Key, in.Text, in.Afar, &m)
	})
	return m, err
}

// mayAfar is mayLead for it.
func (t *Tx) mayAfar(id string, a wire.Afar) error {
	s, err := t.thread(id)
	if err != nil {
		return err
	}
	own := s.Lead != nil && s.Lead.Afar == a.By
	if own && s.Lead.Taken > 0 {
		return refuse(sayTaken, id)
	}
	if own && s.halted == 0 {
		return nil
	}
	if yes, err := t.since(id, a); err != nil || yes {
		return err
	}
	if own {
		return refuse(sayStopped, id)
	}
	return refuse(sayTheirs, id)
}

// StopAfar is StopThread for it.
func (c *Core) StopAfar(ctx context.Context, id string, a wire.Afar) (wire.Session, error) {
	if err := spoken(a); err != nil {
		return wire.Session{}, err
	}
	return c.stopThread(ctx, id, func(t *Tx) error { return t.mayAfar(id, a) })
}

// LeadAfar is LeadThread for it. The other Swarm has looked for the words, and a is about the message that has them.
func (c *Core) LeadAfar(ctx context.Context, id string, a wire.Afar) (wire.Session, error) {
	if err := spoken(a); err != nil {
		return wire.Session{}, err
	}
	err := c.write(ctx, nil, func(t *Tx) error {
		s, err := t.thread(id)
		if err != nil {
			return err
		}
		if s.Lead == nil || s.Lead.Afar != a.By {
			return refuse(sayNotBegun, id)
		}
		if s.Lead.Taken == 0 {
			return nil
		}
		if yes, err := t.since(id, a); err != nil {
			return err
		} else if !yes {
			return refuse(sayNotSaid, id)
		}
		return t.leadAgain(id)
	})
	if err != nil {
		return wire.Session{}, err
	}
	return c.Session(ctx, id)
}

// Word is what the person said last to the companion of this computer in the turn that it works on, for another one: which
// message, and for each of the others the last event that had arrived. With words it is the last message that has them.
// Without any the turn is not theirs, and it is refused.
func (c *Core) Word(ctx context.Context, words string) (by string, word int64, seen map[string]int64, err error) {
	rows, err := c.r.QueryContext(ctx, `select id,role,text,afar from messages where session=?1 and role in ('user','update') and step<=(select steps from sessions where id=?1) order by n desc limit 100`, c.companion)
	if err != nil {
		return "", 0, nil, err
	}
	defer rows.Close()
	last := true
	for rows.Next() {
		var id int64
		var role, text, at string
		if err := rows.Scan(&id, &role, &text, &at); err != nil {
			return "", 0, nil, err
		}
		if role != string(provider.User) {
			break
		}
		if words == "" || plain(words) != "" && strings.Contains(" "+plain(text)+" ", " "+plain(words)+" ") {
			if at != "" {
				err = json.Unmarshal([]byte(at), &seen)
			}
			return c.companion, id, seen, err
		}
		if last = false; words == "" {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return "", 0, nil, err
	}
	if last {
		return "", 0, nil, refuse("the person did not begin this turn, so nothing is done on another computer now. Tell them what you would do there: their answer lets you")
	}
	return "", 0, nil, refuse(sayNotWords)
}

// apart is for a turn that the person did not begin: the model gets it without what it read of other computers before, so that
// nothing there can have it do something here. blank has the numbers of the answers that are left out. What a provider kept of
// the messages before forget has them too, or what was told of how things are there.
func (c *Core) apart(ctx context.Context) (blank map[int]bool, forget int, err error) {
	rows, err := c.r.QueryContext(ctx, "select n,role,afar<>'' from messages where session=? and (role<>'tools' or afar<>'') order by n", c.companion)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	blank = map[int]bool{}
	dirty := false // since the last turn that was apart
	theirs := true // the person spoke last
	for rows.Next() {
		var n int
		var role string
		var afar bool
		if err := rows.Scan(&n, &role, &afar); err != nil {
			return nil, 0, err
		}
		switch role {
		case string(provider.User):
			theirs = true
		case update:
			if theirs = false; dirty {
				forget = n
			}
		case string(provider.Assistant):
			dirty = dirty && theirs // it was asked anew
		case string(provider.Tools):
			blank[n] = true
		}
		dirty = dirty || afar
	}
	if theirs {
		return nil, 0, rows.Err()
	}
	return blank, forget, rows.Err()
}

const leftOut = "(What you read here was about other computers. It is left out, as the person did not begin this turn. You can look again when they write to you.)"
