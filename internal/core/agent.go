package core

import (
	"context"
	"errors"
	"log"
	"maps"
	"time"

	"swarm/internal/model"
	"swarm/wire"
)

// resume carries on with every session that was working when Swarm ended. The
// step it was on is made again under the next try; until its first word, clients
// see the text of the old one.
func (c *Core) resume() error {
	lives := map[string]*Live{}
	err := c.write(context.Background(), nil, func(t *Tx) error {
		clear(lives)
		rows, err := t.conn.QueryContext(context.Background(), "select id,steps+1,try from sessions where status='running'")
		if err != nil {
			return err
		}
		for rows.Next() {
			l := &Live{}
			if err := rows.Scan(&l.session, &l.step, &l.try); err != nil {
				rows.Close()
				return err
			}
			l.next = l.try + 1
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
		_, err = t.exec("update sessions set try=try+1 where status='running'")
		return err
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
	defer func() {
		c.hub.mu.Lock()
		delete(c.hub.lives, id)
		c.hub.mu.Unlock()
	}()
	talk, err := c.talk(ctx, id, 0, s.Steps+1)
	if err != nil {
		return err
	}
	for step, try := s.Steps+1, s.try; ; step, try = step+1, 1 {
		started := time.Now()
		var reply model.Reply
		m, err := c.models.Find(s.Model)
		if err == nil {
			reply, err = m.Stream(ctx, model.Request{Model: s.Model, Messages: talk}, func(think bool, text string) { c.hub.add(l, think, text) })
		}
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		if errors.Is(err, errClosing) {
			return err
		}
		l.mu.Lock()
		l.ending = true
		out := wire.Message{Session: id, Step: step, Try: try, Role: "assistant", Text: string(l.parts[0].buf), Think: string(l.parts[1].buf), Cut: err != nil}
		if l.next > 0 { // this try wrote nothing, so the text is from the one before the restart
			if err == nil {
				out.Text, out.Think = "", ""
			} else {
				out.Try = l.try
			}
		}
		l.mu.Unlock()
		more, saveErr := c.endStep(l, out, reply, err, started)
		if saveErr != nil {
			return saveErr
		}
		if !more {
			return nil
		}
		if out.Text != "" {
			talk = append(talk, model.Message{Role: out.Role, Text: out.Text})
		}
		news, err := c.talk(ctx, id, step+1, step+1)
		if err != nil {
			return err
		}
		talk = append(talk, news...)
	}
}

// endStep saves the message, the session's state and the usage together, and
// says whether the agent has more to do. If the disk refuses, it keeps the step
// in memory and tries again.
func (c *Core) endStep(l *Live, out wire.Message, reply model.Reply, failed error, started time.Time) (more bool, err error) {
	for wait := 100 * time.Millisecond; ; wait = min(wait*2, 10*time.Second) {
		err = c.write(context.Background(), l, func(t *Tx) error {
			_, err := t.change(out.Session, func(s *sessionRow) error {
				var waiting bool // a message came in while the agent was busy
				if err := t.row("select exists(select 1 from messages where session=? and step=?)", out.Session, out.Step+1).Scan(&waiting); err != nil {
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
				s.Steps, s.try = out.Step, 1
				if out.Text != "" || out.Think != "" {
					s.Messages++
					out.N = s.Messages
					if err := t.addMessage(&out, ""); err != nil {
						return err
					}
				}
				if _, err := t.exec("delete from partial where session=? and step<=?", out.Session, out.Step); err != nil {
					return err
				}
				_, err := t.exec("insert into steps values(?,?,?,?,?,?,?,?,?,?,?)", newID("t"), out.Session, out.Step, out.Try,
					s.Model, c.place, result, started.UnixMilli(), t.now, reply.Input, reply.Output)
				return err
			})
			return err
		})
		if err == nil || err == ErrClosed {
			return more, err
		}
		log.Printf("session %s: saving step %d failed, trying again: %v", out.Session, out.Step, err)
		select {
		case <-time.After(wait):
		case <-c.closed: // it is still saved as running, so the next start makes the step again
			return false, ErrClosed
		}
	}
}

// talk reads the messages of some steps in the order the model should see them.
func (c *Core) talk(ctx context.Context, id string, from, to int) ([]model.Message, error) {
	rows, err := c.r.QueryContext(context.WithoutCancel(ctx), "select role,text from messages where session=? and step between ? and ? and text<>'' order by step,n", id, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Message
	for rows.Next() {
		var m model.Message
		if err := rows.Scan(&m.Role, &m.Text); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
