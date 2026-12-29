package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// One companion works for the person on all of their computers. Here is what a Swarm keeps of that, at both ends.
//
// The companion of another computer joins this Swarm. From then on the own one rests: nothing wakes it but the person,
// who takes this computer off over there or has the own one work again here. What it began is the other one's, and what
// happens in it is kept for that one: packed by hands, with a number, and dropped only once it is saved over there.
//
// Never two: each joining has a number, and everything that the other one does here says it. A joining that has ended
// counts for nothing, whenever its requests arrive.

const (
	sayRests    = "your companion rests here: the one on your other computer works for this Swarm. Write to that one"
	sayNotYours = "the companion that asks does not work for this Swarm now"
	sayNoSuch   = "it is not said which companion this is"
)

// bond is one end of a joining as it is here.
type bond struct {
	number int64
	by     string
	name   string // what the person calls it
	alone  bool
	packet int64
	news   string // JSON of wire.AfarNews
}

// tie is the other end of one.
type tie struct{ number, packet int64 }

// bonds is all of that, as it was saved last. Another program that changes it in the database is undone.
type bonds struct {
	own  bond
	ties map[string]tie
}

func (t *Tx) joined() (b bond, err error) {
	err = t.row("select number,by,alone,packet,news,name from joined").Scan(&b.number, &b.by, &b.alone, &b.packet, &b.news, &b.name)
	return
}

func (t *Tx) bind(b bond) error {
	if _, err := t.exec("update joined set number=?,by=?,alone=?,packet=?,news=?,name=?", b.number, b.by, b.alone, b.packet, b.news, b.name); err != nil {
		return err
	}
	return t.bound()
}

// bound notes what is saved now.
func (t *Tx) bound() (err error) {
	b, err := readBonds(t.conn)
	t.bonds = &b
	return err
}

func readBonds(q lister) (b bonds, err error) {
	b.ties = map[string]tie{}
	rows, err := q.QueryContext(context.Background(), "select '',number,by,alone,packet,news,name from joined union all select computer,number,'',0,packet,'','' from joins")
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var o bond
		if err := rows.Scan(&id, &o.number, &o.by, &o.alone, &o.packet, &o.news, &o.name); err != nil {
			return b, err
		}
		if id == "" {
			b.own = o
		} else {
			b.ties[id] = tie{o.number, o.packet}
		}
	}
	return b, rows.Err()
}

func (c *Core) readBonds() (err error) {
	c.bonds, err = readBonds(c.r)
	return
}

func (c *Core) returnBonds(t *Tx) error {
	c.mu.Lock()
	b := c.bonds
	c.mu.Unlock()
	o := b.own
	if _, err := t.exec("insert or replace into joined values(1,?,?,?,?,?,?)", o.number, o.by, o.alone, o.packet, o.news, o.name); err != nil {
		return err
	}
	if _, err := t.exec("delete from joins"); err != nil {
		return err
	}
	for id, x := range b.ties {
		if _, err := t.exec("insert into joins values(?,?,?)", id, x.number, x.packet); err != nil {
			return err
		}
	}
	lead := ""
	if o.by != "" {
		lead = asJSON(o.lead())
	}
	_, err := t.exec("update sessions set lead=? where kind='companion'", lead)
	return err
}

// lead stands in the session of the own companion while it rests.
func (b bond) lead() *wire.Lead { return &wire.Lead{Afar: b.by, Name: b.name} }

// Resting says whether the companion of another computer works for this Swarm, so that the own one works nowhere.
func (c *Core) Resting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bonds.own.by != ""
}

// Join lets the companion of another computer work for this Swarm from now on. Asked again it changes nothing but the name of
// that one. When it has answered, the own companion does nothing any more.
func (c *Core) Join(ctx context.Context, in wire.Join) (out wire.Joined, err error) {
	if in.By == "" || len(in.By) > 64 {
		return out, refuse(sayNoSuch)
	}
	if in.Name != "" { // an older Swarm says none
		if in.Name, err = plainName(in.Name); err != nil {
			in.Name = unnamed
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		out = wire.Joined{Words: true}
		b, err := t.joined()
		if err != nil {
			return err
		}
		var works bool // the own one for others
		if err := t.row("select exists(select 1 from joins where number>0)").Scan(&works); err != nil {
			return err
		}
		switch {
		case b.by == in.By:
			out.Number, out.Packet = b.number, b.packet
			if b.news != "" {
				out.Packet--
			}
			if b.name == in.Name {
				return nil
			}
			b.name = in.Name
			if _, err := t.change(c.companion, func(s *sessionRow) error { s.Lead = b.lead(); return nil }); err != nil {
				return err
			}
			return t.bind(b)
		case in.By == c.companion:
			out.Why = wire.JoinedOwn
			return nil
		case b.by != "" && b.by != in.By, works:
			out.Why = wire.JoinedTo
			return nil
		case in.Number != 0, b.alone && !in.New:
			out.Why = wire.JoinedNot
			return nil
		}
		b.number, b.by, b.name, b.alone, b.news = b.number+1, in.By, in.Name, false, ""
		cut, err := t.unanswered()
		if err != nil {
			return err
		}
		if cut != "" { // it had heard that, and could not deal with it
			b.packet++
			b.news = asJSON(wire.AfarNews{Packet: b.packet, Text: cut, Wake: true})
		}
		if out.Number, out.Packet = b.number, b.packet; b.news != "" {
			out.Packet--
		}
		if err := t.withdrawAll("The companion of another computer works here now", "asker=?", c.companion); err != nil {
			return err
		}
		if err := t.lendTo(in.By); err != nil {
			return err
		}
		// Its own chat says whose it is now.
		if _, err := t.change(c.companion, func(s *sessionRow) error {
			if s.Lead = b.lead(); s.Status != wire.Running {
				s.Status, s.Error = wire.Stopped, ""
			}
			return nil
		}); err != nil {
			return err
		}
		return errors.Join(t.bind(b), t.handOver())
	})
	if err == nil && out.Number > 0 {
		err = errors.Join(c.stop(ctx, c.companion, errStopped, nil), c.rests(ctx))
	}
	return out, err
}

// unanswered gives the news in the turn that the companion works on, if these began it.
func (t *Tx) unanswered() (string, error) {
	id, err := t.companion()
	if err != nil {
		return "", err
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || s.Status != wire.Running {
		return "", err
	}
	rows, err := t.conn.QueryContext(context.Background(), `select role,text from messages where session=?1 and role in ('user','update')
		and n>coalesce((select max(n) from messages where session=?1 and role='assistant' and calls=''),0) order by n`, id)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var role, text string
		if err := rows.Scan(&role, &text); err != nil {
			return "", err
		}
		if role == string(provider.User) { // then the person is at it
			return "", rows.Err()
		}
		if _, news, ok := strings.Cut(text, ":\n\n"); ok && strings.HasPrefix(text, newsHead) {
			news, _, _ = strings.Cut(news, newsEnd)
			all = append(all, news)
		}
	}
	return strings.Join(all, "\n\n"), rows.Err()
}

// lendTo makes the threads that the own companion began those of another one, or with "" theirs its own again.
func (t *Tx) lendTo(by string) error {
	change, which := "json_set(lead,'$.afar',?1)", "?1<>'' and lead->>'started' and lead->>'afar' is null"
	if by == "" {
		b, err := t.joined()
		if err != nil {
			return err
		}
		change, which, by = "json_remove(lead,'$.afar')", "lead->>'afar'=?1", b.by
	}
	which = "kind='chat' and lead<>'' and " + which
	list, err := listed(t.conn, which, by)
	if err != nil {
		return err
	}
	// Not with change, as in halt.
	if _, err := t.exec("update sessions set lead="+change+" where "+which, by); err != nil {
		return err
	}
	for _, s := range list {
		if s, err = scanSession(t.row(sessionCols+" where id=?", s.ID)); err != nil {
			return err
		}
		s.spend(t.now)
		if err := t.event(wire.Event{Session: &s.Session}); err != nil {
			return err
		}
	}
	return nil
}

// News hands over what happened since the last time. That one is dropped now, as it was saved over there. Until the next is
// too, each question brings the same one, with the same number.
func (c *Core) News(ctx context.Context, in wire.NewsAsked) (out wire.AfarNews, err error) {
	c.mu.Lock()
	b := c.bonds.own
	c.mu.Unlock()
	if b.by == "" || b.by != in.By || b.number != in.Number {
		return out, refuse(sayNotYours)
	}
	if b.news == "" && b.packet == in.Saved { // it is asked often, and mostly there is nothing
		var some bool
		if err := c.r.QueryRowContext(ctx, "select exists(select 1 from tidings)").Scan(&some); err != nil || !some || !in.Next {
			return out, err
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		out = wire.AfarNews{}
		b, err := t.joined()
		if err != nil {
			return err
		}
		if b.by != in.By || b.number != in.Number {
			return refuse(sayNotYours)
		}
		if b.news != "" && in.Saved < b.packet {
			if !in.Next {
				return nil
			}
			return json.Unmarshal([]byte(b.news), &out)
		}
		b.packet, b.news = max(b.packet, in.Saved), ""
		if in.Next {
			n, err := t.gathered(in.By)
			if err != nil {
				return err
			}
			if len(n.texts) > 0 {
				b.packet++
				out = wire.AfarNews{Packet: b.packet, Text: strings.Join(n.texts, "\n\n"), Wake: n.wake}
				b.news = asJSON(out)
			}
		}
		return t.bind(b)
	})
	return out, err
}

// Leave is the other companion no longer working for this Swarm, because the person took it off over there. saved is the last
// news that it has heard.
func (c *Core) Leave(ctx context.Context, in wire.NewsAsked) error {
	return c.alone(ctx, func(b *bond) bool {
		if b.by != in.By || in.By == "" || b.number != in.Number && in.Number != 0 { // that has ended already
			return false
		}
		if in.Saved >= b.packet {
			b.news = ""
		}
		return true
	})
}

// WorkAgain is the person having the companion of this Swarm work again, whatever has become of the other one.
func (c *Core) WorkAgain(ctx context.Context) (wire.Now, error) {
	if err := c.alone(ctx, func(b *bond) bool { b.alone = true; return b.by != "" }); err != nil {
		return wire.Now{}, err
	}
	return c.Now(ctx)
}

// alone wakes the own companion with all that the other one did not hear, if that has worked for this Swarm.
func (c *Core) alone(ctx context.Context, ends func(*bond) bool) error {
	return c.write(ctx, nil, func(t *Tx) error {
		b, err := t.joined()
		if err != nil || !ends(&b) {
			return err
		}
		if err := t.lendTo(""); err != nil {
			return err
		}
		var left wire.AfarNews
		if b.news != "" {
			if err := json.Unmarshal([]byte(b.news), &left); err != nil {
				return err
			}
		}
		b.by, b.name, b.news = "", "", ""
		if err := t.bind(b); err != nil {
			return err
		}
		if _, err := t.change(c.companion, func(s *sessionRow) error {
			if s.Lead = nil; s.Status != wire.Running {
				s.Status, s.Error = wire.Idle, ""
			}
			return nil
		}); err != nil {
			return err
		}
		if err := t.handOver(); err != nil {
			return err
		}
		t.happened = true
		text := "The companion on another computer of the person looked after the threads here until now, and you rested. The person ended that. From now on you do it again: what it began here is yours."
		if left.Text != "" {
			text = newsHead + " while you rested, and the other one may not have looked at it:\n\n" + left.Text + newsEnd + newsLook + ifNothing + "\n\n" + text
		} else {
			text += " There is nothing to do because of this."
		}
		_, err = t.hear(c.companion, update, "", text, left.Text != "" && left.Wake)
		return err
	})
}

// The end where the companion works.

// Tied gives the joining with a computer in the list, and the last news that were saved from there. is is false if this Swarm never
// asked there.
func (c *Core) Tied(computer string) (number, packet int64, is bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	x, is := c.bonds.ties[computer]
	return x.number, x.packet, is
}

// Tie notes a joining, or with number 0 that there is none. Without one before, the news go on after packet.
func (c *Core) Tie(ctx context.Context, computer string, number, packet int64) error {
	if n, _, is := c.Tied(computer); is && n == number {
		return nil
	}
	return c.write(ctx, nil, func(t *Tx) error {
		if b, err := t.joined(); err != nil {
			return err
		} else if b.by != "" && number > 0 { // in the same moment the other one has joined this Swarm
			return refuse(sayRests)
		}
		if _, err := t.exec("insert into joins values(?1,?2,?3) on conflict do update set number=?2, packet=?3", computer, number, packet); err != nil {
			return err
		}
		return t.bound()
	})
}

// Untie forgets a computer that the person took off the list.
func (c *Core) Untie(ctx context.Context, computer string) error {
	return c.write(ctx, nil, func(t *Tx) error {
		if _, err := t.exec("delete from joins where computer=?", computer); err != nil {
			return err
		}
		return t.bound()
	})
}

// Hears says whether the companion can be told now what happened on another computer.
func (c *Core) Hears(ctx context.Context) (yes bool, err error) {
	err = c.write(ctx, nil, func(t *Tx) (err error) { yes, err = t.canHear(); return })
	return
}

func (t *Tx) canHear() (bool, error) {
	id, err := t.companion()
	if err != nil {
		return false, err
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || s.Status == wire.Running || s.Status == wire.Stopped {
		return false, err
	}
	if why, err := t.paused(); err != nil || why != "" {
		return false, err
	}
	why, err := t.beyond(s.Model, "orchestrator")
	return why == "", err
}

// Origin is what began a turn because of news from another computer. It is kept with the message that tells of them.
type Origin struct {
	From   string `json:"from"`   // its ID in the list
	Packet int64  `json:"packet"` // the number of these news
}

// Tell saves news from another computer and tells them to the companion, in one change. took is false if it cannot hear them
// now. Those that were saved already are not told again. A turn has the news of one computer only.
func (c *Core) Tell(ctx context.Context, computer, name string, number int64, n wire.AfarNews) (took bool, err error) {
	if n.Packet <= 0 || strings.TrimSpace(n.Text) == "" {
		return false, fmt.Errorf("these are no news")
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		took = false
		var x tie
		if err := t.row("select number,packet from joins where computer=?", computer).Scan(&x.number, &x.packet); errors.Is(err, sql.ErrNoRows) || err == nil && x.number != number {
			return refuse(sayNotYours)
		} else if err != nil {
			return err
		}
		if n.Packet <= x.packet {
			took = true
			return nil
		}
		if yes, err := t.canHear(); err != nil || !yes {
			return err
		}
		if _, err := t.exec("update joins set packet=? where computer=?", n.Packet, computer); err != nil {
			return err
		}
		text := fmt.Sprintf("This happened in your threads on %s:\n\n%s%s", name, middle(n.Text, mostPacket), newsEnd)
		if n.Wake {
			text += newsLook + ifNothing + fmt.Sprintf("\n\nIn this turn you see and do only what is on %s. For anything else the person has to write to you: tell them what you would do. A file there that they should look at you can show them now, with its computer: ![Its name](<%s%s/its path in the folder for files there>), alone in a line.", name, wire.FarFile, name)
		} else {
			text += newsOnly
		}
		m, err := t.hear(c.companion, update, "", text, n.Wake)
		if err != nil {
			return err
		}
		if _, err := t.exec("update messages set afar=? where session=? and n=?", asJSON(Origin{computer, n.Packet}), c.companion, m.N); err != nil {
			return err
		}
		took = true
		return t.bound()
	})
	return took, err
}

// mostPacket is how many bytes of news from another computer are told at once.
const mostPacket = 100_000

// Begun says whether the person began the turn that the companion works on, or has said something in it. If not, o says which
// news from another computer did; it is empty for something here. soon counts also what it reads only at its next step.
func (c *Core) Begun(ctx context.Context, soon bool) (theirs bool, o Origin, err error) {
	var role, at string
	err = c.r.QueryRowContext(ctx, `select role,afar from messages where session=?1 and role in ('user','update') and afar<>'beside' and (?2 or step<=(select steps from sessions where id=?1)) order by n desc limit 1`, c.companion, soon).Scan(&role, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, o, nil
	}
	if err == nil && role == update && at != "" {
		err = json.Unmarshal([]byte(at), &o)
	}
	return role == string(provider.User), o, err
}
