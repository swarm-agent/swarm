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

// The companion is one session that runs chats, here called threads, for the person. Here is
// what it is and what it may do to a thread; its rules and tools are in internal/orchestrator. All that it
// does to a thread goes through this file, so that no prompt is needed to keep it in its limits:
//
//   - It writes to threads that it began and stops them. In a thread of the person's own it does that
//     only in a turn in which they spoke to it.
//   - At most mostSaid messages go to one thread, and it begins at most mostAlone threads by itself, until the
//     person says something again.
//   - Its messages have a role of their own. Nothing that looks for the words of the person finds them.
//   - After a stop only the person lets it go on: see hearAs.
//
// What wakes it, and what it knows at each step, is in attend.go.

const (
	mostSaid     = 5
	mostAlone    = 5
	mostTogether = 60 // minutes for a thread with its tasks, if nobody says another number
)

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
	if in.Minutes < 0 || in.Minutes > mostMinutes {
		return wire.Session{}, refuse("minutes is from 1 to %d, or 0 for the usual %d", mostMinutes, mostTogether)
	}
	title, err := line("the title", in.Title, 200)
	if err == nil {
		err = noSecret(title, in.Text)
	}
	if err != nil {
		return wire.Session{}, err
	}
	s, err := c.create(ctx, wire.NewSession{Key: in.Key, Kind: wire.Chat, Title: title, Model: in.Model, Effort: in.Effort}, "", func(t *Tx, id string) error {
		if err := t.mayBegin(c.companion); err != nil {
			return err
		}
		if _, err := t.exec("update sessions set minutes=? where id=?", cmp.Or(in.Minutes, mostTogether), id); err != nil {
			return err
		}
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
		if err := t.mayLead(s); err != nil {
			return err
		}
		if n, err := t.saidTo(c.companion, id); err != nil {
			return err
		} else if n >= mostSaid {
			return refuse("you wrote to the thread %s %d times since the person last said something, and that is the most. Now it is for them: tell them how it stands and what they have to decide", id, n)
		}
		if s.Lead == nil {
			if _, err := t.change(id, func(s *sessionRow) error { s.Lead = &wire.Lead{Asked: true}; return nil }); err != nil {
				return err
			}
		}
		m, err = t.says(c.companion, id, in.Key, in.Text)
		return err
	})
	return m, err
}

// StopThread stops a thread with its tasks for the companion. It looks before each round whether it
// may, as a message of the person lets the thread work again.
func (c *Core) StopThread(ctx context.Context, id string) (wire.Session, error) {
	_, err := c.stopEach(ctx, " and (id=? or chat=?)", []any{wire.Running, id, id}, errLed, func() error {
		return c.write(ctx, nil, func(t *Tx) error {
			s, err := t.thread(id)
			if err != nil {
				return err
			}
			return t.mayLead(s)
		})
	})
	if err != nil {
		return wire.Session{}, err
	}
	return c.Session(ctx, id)
}

// mayLead refuses what the companion wants with a thread that is not for it to direct.
func (t *Tx) mayLead(s sessionRow) error {
	if s.Lead != nil && s.Lead.Started && !s.Lead.Stopped {
		return nil
	}
	if yes, err := t.spokeNow(); err != nil || yes {
		return err
	}
	if s.Lead != nil && s.Lead.Started {
		return refuse("the person stopped the thread %s, so it goes on only if they say so", s.ID)
	}
	return refuse("the thread %s is the person's own, and they did not ask you now to do something there. You can only read it", s.ID)
}

// spokeNow says whether the person said something in the turn that the companion works on.
func (t *Tx) spokeNow() (bool, error) {
	id, err := t.companion()
	if err != nil {
		return false, err
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || s.Status != wire.Running {
		return false, err
	}
	var text string
	err = t.row(askedQuery, id, string(provider.User)).Scan(&text)
	return text != "", err
}

// saidTo counts the messages of the companion to a thread since the person said something in either.
func (t *Tx) saidTo(companion, thread string) (n int, err error) {
	const last = "coalesce((select at from messages where session=%s and role='user' order by n desc limit 1),0)"
	err = t.row("select count(*) from messages where session=?2 and role='companion' and at>=max("+fmt.Sprintf(last, "?1")+","+fmt.Sprintf(last, "?2")+")", companion, thread).Scan(&n)
	return
}

// mayBegin keeps the companion from beginning one thread after the other without the person.
func (t *Tx) mayBegin(companion string) error {
	var n int
	err := t.row(`select count(*) from sessions where lead like '%"started":true%' and created>=(select min(at) from messages where session=?1 and role='update'
		and n>coalesce((select n from messages where session=?1 and role='user' order by n desc limit 1),0)) and lead<>''`, companion).Scan(&n)
	if err == nil && n >= mostAlone {
		return refuse("you began %d threads since the person last said something to you, and that is the most. Tell them how it stands and what you would do next", n)
	}
	return err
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
		if o.Counts, err = t.counts(); err == nil {
			o.Held, err = t.held(s)
		}
		return err
	})
	return o, err
}
