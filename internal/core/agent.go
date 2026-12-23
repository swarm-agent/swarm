package core

import (
	"context"
	"errors"
	"log"
	"maps"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

// resume carries on with every session that was working when Swarm ended. The
// step it was on is made again under the next try; until its first word, clients
// see the text of the old one.
// The number skips one: a provider may have started a try whose first words were
// shown but not saved.
func (c *Core) resume() error {
	lives := map[string]*Live{}
	err := c.write(context.Background(), nil, func(t *Tx) error {
		clear(lives)
		rows, err := t.conn.QueryContext(context.Background(), `select id,steps+1,max(try,(select coalesce(max(try),0) from partial where session=s.id and step=s.steps+1))+2
			from sessions s where status='running'`)
		if err != nil {
			return err
		}
		for rows.Next() {
			l := &Live{}
			if err := rows.Scan(&l.session, &l.step, &l.next); err != nil {
				rows.Close()
				return err
			}
			l.try = l.next - 1
			lives[l.session] = l
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// A try that never wrote a word left nothing: show the newest that did.
		rows, err = t.conn.QueryContext(context.Background(), `select p.session,p.try,p.think,p.text from partial p join sessions s on s.id=p.session
			where s.status='running' and p.step=s.steps+1 and p.try=(select max(try) from partial where session=p.session and step=p.step)
			order by p.session,p.think,p.off`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, text string
			var try, think int
			if err := rows.Scan(&id, &try, &think, &text); err != nil {
				rows.Close()
				return err
			}
			l := lives[id]
			l.try = try
			p := &l.parts[think]
			p.buf = append(p.buf, text...)
			p.shown, p.saved = len(p.buf), len(p.buf)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for id, l := range lives {
			if _, err := t.exec("update sessions set try=? where id=?", l.next, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// All of them are there before the first client can ask.
	c.hub.mu.Lock()
	maps.Copy(c.hub.lives, lives)
	c.hub.mu.Unlock()
	for id, l := range lives {
		c.start(id, l)
	}
	return nil
}

// start runs a session's agent until it has nothing left to do.
func (c *Core) start(id string, l *Live) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		return // it is saved as running, so the next start does it
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	r, before := &run{cancel, make(chan struct{})}, c.runs[id]
	c.runs[id] = r
	go func() {
		defer cancel(nil)
		if before != nil {
			<-before.done
		}
		for {
			err := c.work(ctx, id, l)
			if err == nil || err == ErrClosed || err == ErrNotFound || c.isClosing() {
				break
			}
			// The database could not be read. The session is still marked as
			// running, so keep trying from its saved state.
			log.Printf("session %s: trying again: %v", id, err)
			l = nil
			select {
			case <-time.After(time.Second):
			case <-c.closed:
			}
		}
		c.mu.Lock()
		if c.runs[id] == r {
			delete(c.runs, id)
		}
		c.mu.Unlock()
		close(r.done)
	}()
}

// work does one step after another. Each finished step is saved as one unit.
func (c *Core) work(ctx context.Context, id string, l *Live) error {
	s, err := c.session(ctx, id)
	if err != nil {
		return err
	}
	if l == nil {
		l = &Live{session: id, step: s.Steps + 1, try: s.try}
	}
	c.hub.mu.Lock()
	c.hub.lives[id] = l
	c.hub.mu.Unlock()
	var chat provider.Chat
	hangUp := func() {
		if chat != nil {
			chat.Close()
			chat = nil
		}
	}
	defer func() {
		hangUp()
		c.hub.mu.Lock()
		delete(c.hub.lives, id)
		c.hub.mu.Unlock()
	}()
	for step := s.Steps + 1; ; step++ {
		news, err := c.talk(ctx, id, s.Model, step, step)
		if err != nil {
			return err
		}
		started := time.Now()
		var reply provider.Reply
		var failed error
		if chat == nil {
			history, err := c.talk(ctx, id, s.Model, 0, step-1)
			if err != nil {
				return err
			}
			chat, failed = c.providers.Open(ctx, provider.Setup{Model: s.Model, Effort: s.Effort, History: history})
		}
		if failed == nil {
			reply, failed = chat.Step(ctx, news, out{&c.hub, l})
		}
		if cause := context.Cause(ctx); cause != nil {
			failed = cause
		}
		if errors.Is(failed, errClosing) {
			return failed
		}
		if failed != nil {
			hangUp()
		}
		l.mu.Lock()
		l.ending = true
		m := wire.Message{Session: id, Step: step, Try: l.try, Role: string(provider.Assistant), Model: s.Model,
			Text: string(l.parts[0].buf), Think: string(l.parts[1].buf), Cut: failed != nil}
		if l.next > 0 && failed == nil { // the last try wrote nothing, so this text is an older one's
			m.Try, m.Text, m.Think = l.next, "", ""
		}
		l.mu.Unlock()
		more, err := c.endStep(l, m, reply, failed, started)
		if err != nil || !more {
			return err
		}
	}
}

// out takes what a provider writes in one session.
type out struct {
	h *hub
	l *Live
}

func (o out) Text(s string)  { o.h.add(o.l, false, s) }
func (o out) Think(s string) { o.h.add(o.l, true, s) }

// Restart keeps the old text on screen until the first new word replaces it.
func (o out) Restart() {
	o.l.mu.Lock()
	defer o.l.mu.Unlock()
	if o.l.next == 0 && len(o.l.parts[0].buf)+len(o.l.parts[1].buf) > 0 {
		o.l.next = o.l.try + 1
	}
}

// endStep saves the message, the session's state and the usage together, and
// says whether the agent has more to do. If the disk refuses, it keeps the step
// in memory and tries again.
func (c *Core) endStep(l *Live, m wire.Message, reply provider.Reply, failed error, started time.Time) (more bool, err error) {
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 10*time.Second) {
		err = c.write(context.Background(), l, func(t *Tx) error {
			_, err := t.change(m.Session, func(s *sessionRow) error {
				var waiting bool // a message came in while the agent was busy
				if err := t.row("select exists(select 1 from messages where session=? and step=?)", m.Session, m.Step+1).Scan(&waiting); err != nil {
					return err
				}
				result := "ok"
				s.Error = ""
				switch {
				case errors.Is(failed, errStopped):
					s.Status, result = wire.Stopped, "stopped"
				case failed != nil:
					s.Error, result = failed.Error(), "failed"
					if !waiting {
						s.Status = wire.Failed
					}
				case !reply.More && !waiting:
					s.Status = wire.Idle
				}
				more = s.Status == wire.Running
				s.Steps, s.try = m.Step, 1
				if m.Text != "" || m.Think != "" || reply.State != nil {
					s.Messages++
					m.N = s.Messages
					if err := t.addMessage(&m, "", reply.State); err != nil {
						return err
					}
				}
				if _, err := t.exec("delete from partial where session=? and step<=?", m.Session, m.Step); err != nil {
					return err
				}
				_, err := t.exec("insert into steps values(?,?,?,?,?,?,?,?,?,?,?,?,?)", newID("t"), m.Session, m.Step, m.Try,
					s.Model, c.place, result, started.UnixMilli(), t.now, reply.Usage.Input, reply.Usage.CacheRead, reply.Usage.CacheWrite, reply.Usage.Output)
				return err
			})
			return err
		})
		if err == nil || err == ErrClosed {
			return more, err
		}
		log.Printf("session %s: saving step %d failed, trying again: %v", m.Session, m.Step, err)
		select {
		case <-time.After(wait):
		case <-c.closed: // it is still saved as running, so the next start makes the step again
			return false, ErrClosed
		}
	}
}

// talk reads the messages of some steps in the order the model should see them.
func (c *Core) talk(ctx context.Context, id, model string, from, to int) ([]provider.Message, error) {
	rows, err := c.r.QueryContext(context.WithoutCancel(ctx), "select role,text,model,state from messages where session=? and step between ? and ? order by step,n", id, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []provider.Message
	for rows.Next() {
		var m provider.Message
		var by string
		var state []byte
		if err := rows.Scan(&m.Role, &m.Text, &by, &state); err != nil {
			return nil, err
		}
		if provider.Same(by, model) {
			m.State = state
		}
		if m.Text != "" || m.State != nil {
			list = append(list, m)
		}
	}
	return list, rows.Err()
}
