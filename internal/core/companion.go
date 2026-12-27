package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"swarm/wire"
)

// The companion is one session that runs chats, here called threads, for the person. Here is
// what it is and what it may do to a thread; its rules and tools are in internal/orchestrator. All that it
// does to a thread goes through this file, so that no prompt is needed to keep it in its limits:
//
//   - It writes only to threads that it began.
//   - Its messages have a role of their own. Nothing that looks for the words of the person finds them.
//   - After a stop only the person lets it go on: see hearAs.
//
// Its own tasks tell it how they ended, like those of a chat. Not there yet: what else wakes it. A thread can
// end in change, fail there, and ask in ask. says is where to count its messages to a thread.

// talks says whether the person has a conversation with this kind of session.
func talks(kind string) bool { return kind == wire.Chat || kind == wire.Companion }

// makeCompanion gives the ID of the companion, and makes it if there is none. The database
// takes no second one.
func (t *Tx) makeCompanion() (id string, err error) {
	if id, err = t.companion(); err != nil || id != "" {
		return id, err
	}
	id = newID("s")
	if err := t.newSession(wire.Session{ID: id, Kind: wire.Companion, Title: "Companion"}, "", ""); err != nil {
		return "", err
	}
	if _, err := t.exec("update sessions set follows=1 where id=?", id); err != nil {
		return "", err
	}
	return id, t.follow()
}

func (t *Tx) companion() (id string, err error) {
	err = t.row("select coalesce((select id from sessions where kind='companion'),'')").Scan(&id)
	return
}

// follow gives the companion the model of the setting for chats, unless the person chose one for
// it. It is empty if the setting is: then keepUp finds out what is recommended.
func (t *Tx) follow() error {
	id, err := t.companion()
	if err != nil || id == "" {
		return err
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || !s.follows {
		return err
	}
	var value string
	if err := t.row("select coalesce((select value from settings where key='orchestrator'),'{}')").Scan(&value); err != nil {
		return err
	}
	var a wire.Agent
	json.Unmarshal([]byte(value), &a) // checkSetting took it
	return t.uses(id, a)
}

func (t *Tx) uses(id string, a wire.Agent) error {
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || !s.follows || s.Model == a.Model && s.Effort == a.Effort {
		return err
	}
	_, err = t.change(id, func(s *sessionRow) error {
		if s.Model != a.Model && s.Rests > 0 { // it waited for the old one
			s.Rests, s.Error = 0, ""
		}
		s.Model, s.Effort = a.Model, a.Effort
		return nil
	})
	return err
}

// keepUp makes sure before a step that the companion has the model that a new chat would get.
func (c *Core) keepUp(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx) // a stop is dealt with by the step
	s, err := c.session(ctx, c.companion)
	if err != nil || !s.follows {
		return err
	}
	a, err := c.chatModel(ctx)
	if err != nil {
		if s.Model != "" {
			return nil // its provider says what is wrong
		}
		return err
	}
	if s.Model == a.Model && s.Effort == a.Effort {
		return nil
	}
	return c.write(ctx, nil, func(t *Tx) error { return t.uses(c.companion, a) })
}

// followAgain takes back the person's choice of a model for it.
func (c *Core) followAgain(ctx context.Context) (wire.Session, error) {
	err := c.write(ctx, nil, func(t *Tx) error {
		if _, err := t.exec("update sessions set follows=1 where id=?", c.companion); err != nil {
			return err
		}
		return t.follow()
	})
	if err != nil {
		return wire.Session{}, err
	}
	c.nudge(c.companion)
	return c.Session(ctx, c.companion)
}

// rests makes a stop of the companion last, also if it did nothing just then.
func (c *Core) rests(ctx context.Context) error {
	return c.write(ctx, nil, func(t *Tx) error {
		s, err := scanSession(t.row(sessionCols+" where id=?", c.companion))
		if err != nil || s.Status == wire.Running || s.Status == wire.Stopped {
			return err
		}
		_, err = t.change(c.companion, func(s *sessionRow) error { s.Status, s.Error = wire.Stopped, ""; return nil })
		return err
	})
}

// thread reads a chat that something is to be done with.
func (t *Tx) thread(id string) (sessionRow, error) {
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err == ErrNotFound {
		return s, notThere{fmt.Errorf("there is no thread %s", id)}
	}
	if err == nil && s.Kind != wire.Chat {
		return s, refuse("%s is not a thread", id)
	}
	return s, err
}

// StartThread makes a chat for the companion, with its first message, all in one go.
func (c *Core) StartThread(ctx context.Context, in wire.NewThread) (wire.Session, error) {
	if strings.TrimSpace(in.Text) == "" {
		return wire.Session{}, refuse("the message has no text")
	}
	title, err := line("the title", in.Title, 200)
	if err == nil {
		err = noSecret(title, in.Text)
	}
	if err != nil {
		return wire.Session{}, err
	}
	s, err := c.create(ctx, wire.NewSession{Key: in.Key, Kind: wire.Chat, Title: title, Model: in.Model, Effort: in.Effort}, "", func(t *Tx, id string) error {
		if _, err := t.change(id, func(s *sessionRow) error { s.Lead = &wire.Lead{Started: true}; return nil }); err != nil {
			return err
		}
		_, err := t.says(c.companion, id, "", in.Text)
		return err
	})
	if err != nil {
		return s, err
	}
	return c.Session(ctx, s.ID)
}

func (t *Tx) says(companion, thread, key, text string) (wire.Message, error) {
	m, err := t.hearAs(wire.Message{Session: thread, Role: wire.Companion, Text: text}, key, true)
	if err == nil {
		err = t.leadOn(companion, thread)
	}
	return m, err
}

// WriteThread is a message of the companion to a thread. The same key gives back the same message.
func (c *Core) WriteThread(ctx context.Context, id string, in wire.NewMessage) (m wire.Message, err error) {
	if strings.TrimSpace(in.Text) == "" {
		return m, refuse("the message has no text")
	}
	if in.Spoken || in.GoesOn || in.CutAt != nil {
		return m, refuse("only the person speaks")
	}
	if err := noSecret(in.Text); err != nil {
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
		s, err := t.thread(id)
		if err != nil {
			return err
		}
		if s.Lead == nil || !s.Lead.Started {
			return refuse("the thread %s is the person's own, so only they write in it", id)
		}
		m, err = t.says(c.companion, id, in.Key, in.Text)
		return err
	})
	return m, err
}

// counts says how much goes on. The companion itself counts only when it waits for the person.
func (t *Tx) counts() (n wire.Counts, err error) {
	id, err := t.companion()
	if err != nil {
		return n, err
	}
	err = t.row(`select count(distinct k) filter(where waits), count(distinct k) filter(where waits or id<>?1) from (
		select id, case when chat in ('',?1) then id else chat end k, case when asks='' then 0 else asks->>'answer' is null end waits from sessions where status='running')`, id).Scan(&n.Waits, &n.Working)
	n.Working -= n.Waits
	return n, err
}

// Now gives the companion and the counts that clients were sent, with the event number that they match.
func (c *Core) Now(ctx context.Context) (o wire.Now, err error) {
	c.hub.mu.Lock()
	o.Seq = c.hub.head // before the rest, as in Sessions
	c.hub.mu.Unlock()
	err = c.write(ctx, nil, func(t *Tx) error {
		s, err := scanSession(t.row(sessionCols+" where id=?", c.companion))
		if err != nil {
			return err
		}
		s.spend(t.now)
		o.Session, o.Follows = s.Session, s.follows
		o.Counts, err = t.counts()
		return err
	})
	return o, err
}
