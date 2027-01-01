package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"swarm/internal/provider"
	"swarm/wire"
)

// The companion is one session that runs chats, here called threads, for the person. Here is
// what it is and what it may do to a thread; its rules and tools are in internal/orchestrator. All that it
// does to a thread goes through this file, so that no prompt is needed to keep it in its limits:
//
//   - It writes to threads that it began and stops them. In a thread of the person's own it does that
//     only in a turn in which they spoke to it, after they last wrote there. So it is with a thread of its
//     own that they stopped: only what they said after the stop lets it go on. While one of the person's own is
//     on an open goal it may write there: see goals.go.
//   - A thread that it began is the person's as soon as they write there. Then it only reads it, until they
//     give it back, or tell it to go on with it: see GiveBack and LeadThread. While it is on an open goal the companion
//     still hears when it ends, fails or asks, for the goal: see happens.
//   - At most mostSaid messages go to one thread, and it begins at most mostAlone threads by itself, until the
//     person says something again.
//   - Its messages have a role of their own. Nothing that looks for the words of the person finds them.
//   - After a stop only the person lets it go on: see hearAs.
//   - A thread that they stopped is at rest for it, whosever it is and whatever worked there, until they say otherwise:
//     see halt.
//
// What wakes it, and what it knows at each step, is in attend.go.

const (
	mostSaid     = 5
	mostAlone    = 5
	mostTogether = 60 // minutes for a thread with its tasks, if nobody says another number
	mostNamed    = 20 // letters of its name
)

// What it hears when Swarm refuses something.
const (
	sayEnough   = "you wrote to the thread %s %d times since the person last said something, and that is the most. Now it is for them: tell them how it stands and what they have to decide"
	sayTaken    = "the person took over the thread %s by writing there, so it is theirs and you can only read it. That ends when they give it back, or tell you to go on with it: then use lead_thread first"
	sayStopped  = "the person stopped the thread %s, so it goes on only if they say so to you after that"
	sayTheirs   = "the thread %s is the person's own, and they did not ask you now to do something there, or wrote there or stopped it since. You can only read it"
	sayNotBegun = "you did not begin the thread %s: it is the person's own"
	sayNotSaid  = "the person took over the thread %s, and they said nothing to you in this turn since they last did something there. It is theirs until they give it back or tell you to go on with it"
	sayBegun    = "you began %d threads since the person last said something to you, and that is the most. Tell them how it stands and what you would do next"
	sayNotWords = "these are not words that the person said to you now. Give those with which they told you to go on with the thread, word for word. If they did not, it stays theirs"
)

// unnamed is what the companion is called until the person gives it a name.
const unnamed = "Companion"

// talks says whether the person has a conversation with this kind of session.
func talks(kind string) bool { return kind == wire.Chat || kind == wire.Companion }

// makeCompanion gives the ID of the companion, and makes it if there is none. The database
// takes no second one.
func (t *Tx) makeCompanion() (id string, err error) {
	if id, err = t.companion(); err != nil || id != "" {
		return id, err
	}
	id = newID("s")
	if err := t.newSession(wire.Session{ID: id, Kind: wire.Companion, Title: unnamed}, "", ""); err != nil {
		return "", err
	}
	if _, err := t.exec("update sessions set follows=1 where id=?", id); err != nil {
		return "", err
	}
	return id, t.follow()
}

// plainName is a name for the companion as it is kept, or says what is wrong with it.
func plainName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if !strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSymbol(r) || unicode.IsPunct(r)
	}) {
		return "", refuse("the companion needs a name that can be seen")
	}
	if n := utf8.RuneCountInString(name); n > mostNamed {
		return "", refuse("the name of the companion is too long: %d letters, and %d is the most", n, mostNamed)
	}
	// These turn the words around it the other way. What is no UTF-8 arrives as utf8.RuneError.
	if strings.ContainsFunc(name, func(r rune) bool {
		return r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	}) {
		return "", refuse("the name of the companion is only letters, and this has something else in it")
	}
	return name, noSecret(name)
}

// Name calls the companion something else, for every client. The person does it with the setting, and the companion with
// its tool when they say so.
func (c *Core) Name(ctx context.Context, name string) (string, error) {
	name, err := plainName(name)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(name)
	if err != nil {
		return "", err
	}
	return name, c.write(ctx, nil, func(t *Tx) error { return t.setting(wire.Setting{Key: wire.CompanionName, Value: b}) })
}

// named gives its session the name in the setting, so that clients get it like any title.
func (t *Tx) named(value []byte) error {
	name := unnamed
	if err := json.Unmarshal(value, &name); err != nil {
		return err
	}
	id, err := t.companion()
	if err != nil || id == "" {
		return err
	}
	t.happened = true // the other computers that it works for show it too
	_, err = t.change(id, func(s *sessionRow) error { s.Title = name; return nil })
	return err
}

// Called is what the person calls the companion.
func (c *Core) Called() (name string) {
	name = unnamed
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.set[wire.CompanionName]; ok {
		json.Unmarshal([]byte(v), &name)
	}
	return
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
		if _, err = t.change(c.companion, func(s *sessionRow) error { s.Status, s.Error = wire.Stopped, ""; return nil }); err != nil {
			return err
		}
		return t.passAll("holder=?", c.companion)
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
	return c.startThread(ctx, in, &wire.Lead{Started: true}, func(t *Tx, id string) error {
		if err := t.mayBegin(c.companion); err != nil {
			return err
		}
		_, err := t.says(c.companion, id, "", in.Text)
		return err
	})
}

// startThread makes a thread for whoever leads it. says writes the first message, if that may be.
func (c *Core) startThread(ctx context.Context, in wire.NewThread, lead *wire.Lead, says func(*Tx, string) error) (wire.Session, error) {
	if strings.TrimSpace(in.Text) == "" {
		return wire.Session{}, refuse("the message has no text")
	}
	if in.Minutes < 0 || in.Minutes > mostMinutes {
		return wire.Session{}, refuse("minutes is from 1 to %d, or 0 for the usual %d", mostMinutes, mostTogether)
	}
	if err := noSecret(in.Title, in.Text); err != nil {
		return wire.Session{}, err
	}
	title := titled(in.Title)
	s, err := c.create(ctx, wire.NewSession{Key: in.Key, Kind: wire.Chat, Title: title, Model: in.Model, Effort: in.Effort}, func(t *Tx, id string) error {
		if _, err := t.exec("update sessions set minutes=? where id=?", cmp.Or(in.Minutes, mostTogether), id); err != nil {
			return err
		}
		if _, err := t.change(id, func(s *sessionRow) error { s.Lead = lead; return nil }); err != nil {
			return err
		}
		if in.Goal != "" {
			if err := t.beginsFor(in.Goal, id); err != nil {
				return err
			}
		}
		return says(t, id)
	})
	if err != nil {
		return s, err
	}
	return c.Session(ctx, s.ID)
}

func (t *Tx) says(companion, thread, key, text string) (wire.Message, error) {
	m, err := t.hearAs(wire.Message{Session: thread, Role: wire.Companion, Text: text}, key, true)
	if err != nil {
		return m, err
	}
	words, err := t.behind(thread)
	if err == nil {
		err = t.because(m, words)
	}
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
	if len(in.Files) > 0 {
		return m, refuse("only the person sends files. Write where they are")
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
		if yes, err := t.handed(s); err != nil {
			return err
		} else if !yes {
			if err := t.mayLead(s); err != nil {
				return err
			}
		}
		if n, err := t.saidTo(c.companion, id); err != nil {
			return err
		} else if n >= mostSaid {
			return refuse(sayEnough, id, n)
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
	return c.stopThread(ctx, id, func(t *Tx) error {
		s, err := t.thread(id)
		if err != nil {
			return err
		}
		return t.mayLead(s)
	})
}

func (c *Core) stopThread(ctx context.Context, id string, may func(*Tx) error) (wire.Session, error) {
	_, err := c.stopEach(ctx, " and (id=? or chat=?)", []any{wire.Running, id, id}, errLed, may)
	if err == nil {
		err = errors.Join(c.takeBack(ctx, may, "thread=?", id), c.noBrowser(ctx, may, endedStopped, "id=?", id))
	}
	if err != nil {
		return wire.Session{}, err
	}
	return c.Session(ctx, id)
}

// halt notes that the person stops threads, whatever works there. It comes before the stop itself, so that the companion
// begins nothing there in between. What it was to hear of them would only have it go on.
func (c *Core) halt(ctx context.Context, which string, args ...any) error {
	which = "kind='chat' and " + which
	return c.write(ctx, nil, func(t *Tx) error {
		if _, err := t.exec("update sessions set halted=("+newest+") where "+which, args...); err != nil {
			return err
		}
		if _, err := t.exec("delete from tidings where what not in ('taken','given') and thread in (select id from sessions where "+which+")", args...); err != nil {
			return err
		}
		if err := t.passAll(withCompanion+" and thread in (select id from sessions where "+which+")", args...); err != nil {
			return err
		}
		list, err := listed(t.conn, "lead<>'' and lead->>'stopped' is null and "+which, args...)
		if err != nil {
			return err
		}
		for _, s := range list {
			if !s.Lead.Started {
				if err := t.answered(s); err != nil {
					return err
				}
				continue
			}
			// Not with change: they can be many, and each would be the newest in the list then.
			s.Lead.Stopped = true
			if _, err := t.exec("update sessions set lead=json_set(lead,'$.stopped',json('true')) where id=?", s.ID); err != nil {
				return err
			}
			s.spend(t.now)
			if err := t.event(wire.Event{Session: &s.Session}); err != nil {
				return err
			}
		}
		// An event of its own, so that who hears of it later than this spoke before the stop: see afar.go.
		n, err := t.counts()
		if err != nil {
			return err
		}
		return errors.Join(t.event(wire.Event{Counts: &n}), t.acts(which, args...))
	})
}

// taken notes that the person took over a thread. What was to be told of it is no longer for the companion.
func (t *Tx) taken(id string) error {
	if _, err := t.exec("delete from tidings where thread=?", id); err != nil {
		return err
	}
	if err := t.passAll(withCompanion+" and thread=?", id); err != nil { // these are the person's too
		return err
	}
	return t.note(id, isTaken)
}

// leadAgain makes a thread that the person took over the companion's again, also after they stopped it.
func (t *Tx) leadAgain(id string) error {
	if _, err := t.exec("delete from tidings where thread=? and what=?", id, isTaken); err != nil {
		return err
	}
	_, err := t.change(id, func(s *sessionRow) error { s.Lead.Taken, s.Lead.Stopped, s.halted = 0, false, 0; return nil })
	return err
}

// GiveBack is the person giving a thread that they took over or stopped back to the companion. It hears that, and how
// the thread is, unless it was told that already because of a goal.
func (c *Core) GiveBack(ctx context.Context, id string) (wire.Session, error) {
	err := c.write(ctx, nil, func(t *Tx) error {
		s, err := t.thread(id)
		if err != nil {
			return err
		}
		if s.Lead == nil || !s.Lead.Started {
			return refuse("the companion did not begin the thread %s, so there is nothing to give back", id)
		}
		if s.Lead.Taken == 0 && s.halted == 0 {
			return nil // another client was first
		}
		if err := t.leadAgain(id); err != nil {
			return err
		}
		if err := t.note(id, isGiven); err != nil {
			return err
		}
		busy, err := working(t.conn, id)
		if err != nil {
			return err
		}
		if what := nowIs(s, busy); what != "" {
			return t.note(id, what)
		}
		return nil
	})
	if err != nil {
		return wire.Session{}, err
	}
	return c.Session(ctx, id)
}

// LeadThread is the companion taking back a thread because the person told it to go on with it. A turn that
// they began is not enough, as what it reads there can ask for the same: it has to give their words. They count
// only if they said them to it in this turn, and after they last wrote in the thread or stopped it.
func (c *Core) LeadThread(ctx context.Context, id, words string) (wire.Session, error) {
	err := c.write(ctx, nil, func(t *Tx) error {
		s, err := t.thread(id)
		if err != nil {
			return err
		}
		if !s.leads() {
			return refuse(sayNotBegun, id)
		}
		if s.Lead.Taken == 0 {
			return nil
		}
		said, err := t.saidSince(s)
		if err != nil {
			return err
		}
		if said == "" {
			return refuse(sayNotSaid, id)
		}
		if w := plain(words); w == "" || !strings.Contains(" "+plain(said)+" ", " "+w+" ") {
			return refuse(sayNotWords)
		}
		return t.leadAgain(id)
	})
	if err != nil {
		return wire.Session{}, err
	}
	return c.Session(ctx, id)
}

// plain leaves only the words of a text.
func plain(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }), " ")
}

// leads says whether the companion of this computer began it, and not that of another one.
func (s sessionRow) leads() bool { return s.Lead != nil && s.Lead.Started && s.Lead.Afar == "" }

// mayLead refuses what the companion wants with a thread that is not for it to direct.
func (t *Tx) mayLead(s sessionRow) error {
	if s.leads() && s.Lead.Taken > 0 {
		return refuse(sayTaken, s.ID)
	}
	if s.leads() && s.halted == 0 {
		return nil
	}
	if said, err := t.saidSince(s); err != nil || said != "" {
		return err
	}
	if s.leads() {
		return refuse(sayStopped, s.ID)
	}
	return refuse(sayTheirs, s.ID)
}

// saidSince gives what the person said to the companion in the turn that it works on, after they last wrote in
// a thread or stopped it. Only that lets it do something there that it may not do by itself.
func (t *Tx) saidSince(s sessionRow) (text string, err error) {
	id, err := t.companion()
	if err != nil {
		return "", err
	}
	c, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || c.Status != wire.Running {
		return "", err
	}
	// The IDs of messages go up over all sessions, whatever the clock does.
	var after int64
	if err := t.row("select coalesce((select id from messages where session=? and role='user' order by n desc limit 1),0)", s.ID).Scan(&after); err != nil {
		return "", err
	}
	err = t.row(askedQuery, id, string(provider.User), max(after, s.halted)).Scan(&text)
	return text, err
}

// saidTo counts the messages of the companion to a thread since the person said something in either.
func (t *Tx) saidTo(companion, thread string) (n int, err error) {
	const last = "coalesce((select at from messages where session=%s and role='user' order by n desc limit 1),0)"
	err = t.row("select count(*) from messages where session=?2 and role='companion' and afar='' and at>=max("+fmt.Sprintf(last, "?1")+","+fmt.Sprintf(last, "?2")+")", companion, thread).Scan(&n)
	return
}

// mayBegin keeps the companion from beginning one thread after the other without the person.
func (t *Tx) mayBegin(companion string) error {
	var n int
	err := t.row(`select count(*) from sessions where lead like '%"started":true%' and lead not like '%"afar":%' and created>=(select min(at) from messages where session=?1 and role='update' and afar<>'beside'
		and n>coalesce((select n from messages where session=?1 and role='user' order by n desc limit 1),0)) and lead<>''`, companion).Scan(&n)
	if err == nil && n >= mostAlone {
		return refuse(sayBegun, n)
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
		select id, case when chat in ('',?1) then id else chat end k, case when asks='' then 0 else asks->>'answer' is null end waits from sessions where status='running'
		union all select id, id, 1 from sessions where browser<>'' and browser->>'state' in ('asked','waits')
		union all select asker, case thread when ?1 then asker else thread end, 1 from questions where ended=0 and holder='person' and data->>'offer' is null)`, id).Scan(&n.Waits, &n.Working)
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
		o.Session, o.Name, o.Follows = s.Session, s.Title, s.follows
		if o.Counts, err = t.counts(); err == nil {
			o.Held, err = t.held(s)
		}
		return err
	})
	return o, err
}
