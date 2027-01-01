package core

import (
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
// acted: if it is later, they did not speak of it. Without a word of theirs something is done here only because of news from
// here, and then with the limits for what the companion does by itself.
//
// Only the companion that has joined this Swarm does anything here, and the own one rests then: see joined.go.

const lastEvent = "(select coalesce((select seq from sqlite_sequence where name='events'),0))"

// acts notes that the person did something in these threads just now.
func (t *Tx) acts(which string, args ...any) error {
	_, err := t.exec("update sessions set acted="+lastEvent+" where "+which, args...)
	return err
}

// may says whether that companion works for this Swarm, and does this for a reason that counts here.
func (t *Tx) may(a wire.Afar) error {
	b, err := t.joined()
	switch {
	case err != nil:
		return err
	case a.By == "" || len(a.By) > 64:
		return refuse(sayNoSuch)
	case a.By != b.by || a.Number != b.number:
		return refuse(sayNotYours)
	case a.News > 0 && a.News != b.packet:
		return refuse("newer news were handed over since those that this is because of")
	case a.News <= 0 && a.Word <= 0:
		return refuse("the person did not begin this turn. Only then something is done on another computer than the one it is about")
	}
	return nil
}

// since says whether the person spoke to that companion in its turn, after they last did something in a thread.
func (t *Tx) since(thread string, a wire.Afar) (yes bool, err error) {
	if a.News > 0 {
		return false, nil
	}
	err = t.row("select acted<=?2 and ?2<="+lastEvent+" from sessions where id=?1", thread, a.Seen).Scan(&yes)
	return
}

// StartAfar is StartThread for the companion of another computer.
func (c *Core) StartAfar(ctx context.Context, in wire.AfarThread) (wire.Session, error) {
	return c.startThread(ctx, wire.NewThread{Key: in.Key, Title: in.Title, Text: in.Text, Goal: in.Goal, Minutes: in.Minutes}, &wire.Lead{Started: true, Afar: in.By}, func(t *Tx, id string) error {
		if err := t.may(in.Afar); err != nil {
			return err
		}
		if in.News > 0 {
			var n int
			if err := t.row("select count(*) from messages m join sessions s on s.id=m.session where s.lead like '%\"afar\":%' and m.n=1 and m.role='companion' and m.afar=?", wordOf(in.Afar)).Scan(&n); err != nil {
				return err
			} else if n >= mostAlone {
				return refuse(sayBegun, n)
			}
		}
		return t.saysAfar(id, "", in.Text, in.Words, in.Afar, nil)
	})
}

func (t *Tx) saysAfar(thread, key, text, words string, a wire.Afar, m *wire.Message) error {
	said, err := t.hearAs(wire.Message{Session: thread, Role: wire.Companion, Text: text}, key, true)
	if err != nil {
		return err
	}
	if m != nil {
		*m = said
	}
	if _, err = t.exec("update messages set afar=? where session=? and n=?", wordOf(a), thread, said.N); err != nil || a.News > 0 {
		return err
	}
	return t.because(said, words)
}

// wordOf is kept with a message: whose it is, after which word of the person, and whether it did that because of news.
func wordOf(a wire.Afar) string {
	w := fmt.Sprint(a.By, " ", a.Word)
	if a.News > 0 {
		w += byNews
	}
	return w
}

const byNews = " news"

// saidAfar counts the messages of that companion to a thread since the person said something in either. word is their last one
// to it, or empty: then it is the one of its last message there.
func (t *Tx) saidAfar(thread, word string) (n int, err error) {
	const of = "session=?1 and role='companion' and afar<>'' and n>coalesce((select max(n) from messages where session=?1 and role='user'),0)"
	if word == "" {
		if err := t.row("select coalesce((select afar from messages where "+of+" order by n desc limit 1),'')", thread).Scan(&word); err != nil {
			return 0, err
		}
	}
	word = strings.TrimSuffix(word, byNews)
	err = t.row("select count(*) from messages where "+of+" and afar in (?2,?2||?3)", thread, word, byNews).Scan(&n)
	return
}

// WriteAfar is WriteThread for it.
func (c *Core) WriteAfar(ctx context.Context, id string, in wire.AfarMessage) (m wire.Message, err error) {
	if strings.TrimSpace(in.Text) == "" {
		return m, refuse("the message has no text")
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
		if err := t.mayAfar(id, in.Afar); err != nil {
			return err
		}
		n, err := t.saidAfar(id, wordOf(in.Afar))
		if err != nil {
			return err
		}
		if n >= mostSaid {
			return refuse(sayEnough, id, n)
		}
		if _, err := t.change(id, func(s *sessionRow) error {
			if s.Lead == nil {
				s.Lead = &wire.Lead{Asked: true}
			}
			return nil
		}); err != nil {
			return err
		}
		return t.saysAfar(id, in.Key, in.Text, in.Words, in.Afar, &m)
	})
	return m, err
}

// mayAfar is mayLead for it.
func (t *Tx) mayAfar(id string, a wire.Afar) error {
	if err := t.may(a); err != nil {
		return err
	}
	s, err := t.thread(id)
	if err != nil {
		return err
	}
	own := s.Lead != nil && s.Lead.Started && s.Lead.Afar == a.By
	if own && s.Lead.Taken > 0 {
		return refuse(sayTaken, id)
	}
	if own && s.halted == 0 {
		return nil
	}
	if yes, err := t.since(id, a); err != nil || yes {
		return err
	}
	if yes, err := t.handed(s); err != nil || yes {
		return err
	}
	if own {
		return refuse(sayStopped, id)
	}
	return refuse(sayTheirs, id)
}

// StopAfar is StopThread for it.
func (c *Core) StopAfar(ctx context.Context, id string, a wire.Afar) (wire.Session, error) {
	return c.stopThread(ctx, id, func(t *Tx) error { return t.mayAfar(id, a) })
}

// LeadAfar is LeadThread for it. The other Swarm has looked for the words, and a is about the message that has them.
func (c *Core) LeadAfar(ctx context.Context, id string, a wire.Afar) (wire.Session, error) {
	err := c.write(ctx, nil, func(t *Tx) error {
		if err := t.may(a); err != nil {
			return err
		}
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

// AddGoalAfar and ChangeGoalAfar are AddGoal and ChangeGoal for it.
func (c *Core) AddGoalAfar(ctx context.Context, in wire.AfarGoal) (wire.Goal, error) {
	return c.addGoal(ctx, in.Goal, whoAfar(in.Afar))
}

func (c *Core) ChangeGoalAfar(ctx context.Context, id string, in wire.AfarGoalChange) (wire.Goal, error) {
	return c.changeGoal(ctx, id, in.Change, whoAfar(in.Afar), true)
}

func whoAfar(a wire.Afar) wants {
	return func(t *Tx, thread string) error {
		if thread == "" {
			return t.may(a)
		}
		if yes, err := t.since(thread, a); err != nil || yes {
			return err
		}
		return refuse(sayNotWanted, thread)
	}
}

// Word is the reason for which the companion of this computer does something on another one: what the person said last to it in the
// turn that it works on, with the last event of there that had arrived then. With words it is the last message that has them. In a
// turn that began because of news from there it is that. In any other it is refused.
func (c *Core) Word(ctx context.Context, computer, name, words string) (a wire.Afar, err error) {
	theirs, news, err := c.Begun(ctx, false)
	if err != nil {
		return a, err
	}
	if a.By = c.companion; !theirs {
		if news.From != computer {
			return a, refuse("the person did not begin this turn, and it is not about %s, so nothing is done there now. Tell them what you would do there: their answer lets you", name)
		}
		if words != "" {
			return a, refuse(sayNotWords)
		}
		a.News = news.Packet
	}
	n, _, _ := c.Tied(computer)
	if n == 0 {
		return a, refuse("you do not work for %s, so nothing is done there", name)
	}
	a.Number = n
	rows, err := c.r.QueryContext(ctx, `select id,role,text,afar from messages where session=?1 and (role='user' or role='update' and ?2 and afar<>'beside') and step<=(select steps from sessions where id=?1) order by n desc limit 100`, c.companion, theirs)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var role, text, at string
		if err := rows.Scan(&id, &role, &text, &at); err != nil {
			return a, err
		}
		if role != string(provider.User) {
			break
		}
		if words == "" || plain(words) != "" && strings.Contains(" "+plain(text)+" ", " "+plain(words)+" ") {
			seen := map[string]int64{}
			if at != "" {
				err = json.Unmarshal([]byte(at), &seen)
			}
			a.Word, a.Seen = id, seen[computer]
			return a, err
		}
	}
	if err := rows.Err(); err != nil || words == "" { // they never said anything
		return a, err
	}
	return a, refuse(sayNotWords)
}

// apart is for a turn that the person did not begin: the model gets it without what it was told and read of other computers before,
// except of the one that the turn is about. So nothing there can have it do something elsewhere. blank has the numbers of the
// messages that are left out. What a provider kept of those before forget has them too, or how things were there.
func (c *Core) apart(ctx context.Context) (blank map[int]bool, forget int, err error) {
	rows, err := c.r.QueryContext(ctx, "select n,role,afar from messages where session=? and (role<>'tools' or afar<>'') and afar<>'beside' order by n", c.companion)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	const person = "*"
	from, last := person, 0    // who began the turn, and with which message
	news := map[int]string{}   // from where each message is that tells of another computer
	holds := map[string]bool{} // whose turns had something of others in it that a provider can have kept
	for rows.Next() {
		var n int
		var role, afar string
		if err := rows.Scan(&n, &role, &afar); err != nil {
			return nil, 0, err
		}
		switch role {
		case string(provider.User):
			from = person
		case update:
			var o Origin
			if afar != "" {
				if err := json.Unmarshal([]byte(afar), &o); err != nil {
					return nil, 0, err
				}
				news[n] = o.From
			}
			from, last = o.From, n
			for x := range holds {
				if x != from {
					forget = n
				}
			}
		case string(provider.Assistant):
			if from != person { // it was asked anew
				had := holds[from]
				clear(holds)
				holds[from] = had
			}
		case string(provider.Tools):
			news[n] = person
		}
		if afar != "" {
			holds[from] = true
		}
	}
	if from == person {
		return nil, 0, rows.Err()
	}
	blank = map[int]bool{}
	for n, of := range news {
		blank[n] = n < last && of != from
	}
	return blank, forget, rows.Err()
}

const leftOut = "(What stood here was about other computers. It is left out, as the person did not begin this turn. You can look again when they write to you.)"
