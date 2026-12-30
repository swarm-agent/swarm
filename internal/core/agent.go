package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"strings"
	"sync/atomic"
	"time"

	"swarm/internal/permit"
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
			from sessions s where status='running' and landing=0`)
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
		if _, err := t.exec("update sessions set context=json_remove(context,'$.shortening') where context<>'' and context->>'shortening'"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Work that goes in, or that is in while its branch is not removed yet.
	landing, err := c.ids("select id from sessions where landing=1 or status<>'running' and merged<>'' and branch<>'' and base='' order by updated")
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
	for _, id := range landing {
		c.start(id, nil)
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
	if c.held != nil {
		if l != nil || c.later[id] == nil {
			c.later[id] = l
		}
		return
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	r, before := &run{cancel, make(chan struct{})}, c.runs[id]
	c.runs[id] = r
	if id == c.companion && c.bonds.own.by != "" { // it rests: Swarm was killed before its turn had ended
		cancel(errStopped)
	}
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
			delete(c.quiet, id)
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
	if s.Status != wire.Running || s.landing {
		return c.land(ctx, id)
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
	var learned []string // about the person, when its rules were written
	if s.Kind == wire.Companion {
		var err error
		if learned, err = c.Remembered(context.WithoutCancel(ctx)); err != nil {
			return err
		}
		if err := c.forgets(s); err != nil {
			return err
		}
	}
	// Its place to work, if it works in a repository.
	var bench Bench
	var noBench error
	var set provider.Setup
	switch {
	case talks(s.Kind):
		bench, noBench = c.desk.Open(ctx, c, s.Session)
	case s.Repo != "":
		if s.base == "" {
			if noBench = c.renew(context.WithoutCancel(ctx), &s); noBench != nil {
				break
			}
		}
		job, err := c.about(context.WithoutCancel(ctx), s) // a stop is dealt with below
		if err != nil {
			return err
		}
		job.Waits = func(waits bool) { c.queue(id, waits) }
		job.Message = func() (<-chan struct{}, func()) { return c.unread(id) }
		job.Ask = func(ctx context.Context, q wire.NewQuestion) (wire.Question, error) {
			q.From = id
			return c.Ask(ctx, q)
		}
		job.TakeBack = func(ctx context.Context, question, why string) error {
			question, err := c.Mine(ctx, id, question, false)
			if err == nil {
				_, err = c.Withdraw(ctx, question, id, why)
			}
			return err
		}
		in := ctx
		if s.pending > 0 { // the copy is there with work in it, which also a stop has to save
			in = context.WithoutCancel(ctx)
		}
		bench, noBench = c.workshop.Open(in, job)
	}
	if noBench != nil {
		bench = nil
	} else if bench != nil {
		set.System, set.Tools = bench.System(), bench.Tools()
	}
	defer func() {
		hangUp()
		if bench != nil {
			bench.Close()
		}
		c.hub.mu.Lock()
		delete(c.hub.lives, id)
		c.hub.mu.Unlock()
	}()
	if bench != nil {
		if err := bench.Resume(ctx, func(text string) ([]provider.Call, error) { return c.answeredWith(id, text) }); err != nil {
			return err
		}
	}
	if s.pending > 0 {
		if more, err := c.goOn(ctx, &s, bench, hangUp); err != nil || !more {
			return err
		}
	}
	if s.Repo != "" && bench != nil {
		if free, err := c.bypass(ctx); err == nil && !free {
			go c.judge.Warm(1)
		}
	}
	if err := c.strays(ctx, s); err != nil {
		return err
	}
	rests := 0 // times in a row that the service had no room for this step
	h, err := c.short(ctx, id)
	if err != nil {
		return err
	}
	var used, holds int64       // tokens; 0 while that is not known
	looked := false             // for what the model holds
	guess := false              // another model answered last, and this one has counted nothing
	var state knowledge         // what the companion was told last of how things are
	stuck := false              // it cannot get shorter before the service says that it has to
	var seen []provider.Picture // that the chat has
	// The same as state, if the provider had it told in the middle of a step.
	var anew atomic.Pointer[knowledge]
	if s.Kind == wire.Companion {
		set.Again = func(most int) string { return c.tellAgain(ctx, &anew, learned, most) }
	}
	hold := func() {
		if !looked {
			var m provider.Model
			m, looked = c.providers.Model(ctx, s.Model)
			holds = m.Context
		}
	}
	var at int                            // the step that goes on
	var unkept []string                   // PDFs that were read for money, and that would cost it again
	var had *map[string]map[string]string // what was refused before this step was made again without files
	set.Reads = func(pdf string, as json.RawMessage) {
		if !c.keepText(pdf, as) {
			unkept = append(unkept, pdf)
		}
	}
	set.Shortens = func(x provider.Shortening) {
		if !x.Done {
			c.shortening(id, x.Goes)
			return
		}
		by, _, _ := strings.Cut(set.Model, "/")
		if err := c.insist(nil, id, func(t *Tx) error {
			_, err := t.change(id, func(s *sessionRow) error { return t.shortened(s, at, by, x.Tokens) })
			return err
		}); err != nil && err != ErrClosed {
			log.Printf("session %s: %v", id, err)
		}
	}
	for step := s.Steps + 1; ; {
		at = step
		if err := c.gate(ctx, id); errors.Is(err, errClosing) {
			return err
		}
		failed := noBench
		if failed == nil {
			failed = c.rest(ctx, &s)
		}
		if s.Kind == wire.Companion {
			if err := c.keepUp(ctx); err != nil && failed == nil {
				failed = err
			}
		}
		// The person can have chosen another model since the last step, or during the rest.
		if err := c.r.QueryRowContext(context.WithoutCancel(ctx), "select model,effort from sessions where id=?", id).Scan(&s.Model, &s.Effort); err != nil {
			return err
		}
		if set.Model != s.Model || set.Effort != s.Effort {
			hangUp()
			set.Model, set.Effort = s.Model, s.Effort
			h.sight = &sight{model: s.Model}
			holds, looked, stuck, rests = 0, false, false, 0
			var names []string // before the first step nobody has counted or answered
			if step > 1 {
				names = c.providers.Names(ctx, s.Model)
			}
			if used, err = c.used(ctx, s.Session, names, h, step); err != nil {
				return err
			}
			if guess, err = c.moved(ctx, s.Session, names); err != nil {
				return err
			}
			guess = guess && used == 0
		}
		news, err := c.talk(ctx, s.Session, h, step, step)
		if err != nil {
			return err
		}
		var history []provider.Message
		if failed == nil && chat == nil {
			if history, err = c.talk(ctx, s.Session, h, 0, step-1); err != nil {
				return err
			}
			seen = pictures(history)
		}
		if failed == nil {
			seen = append(seen, pictures(news)...)
		}
		// goes lets pictures and files leave, and the same step begins again.
		goes := func(gone int, anew bool, owes bill) error {
			free := without(seen, news, gone)
			hangUp()
			if used > 0 {
				used = max(used-free, 1)
			}
			return c.leave(id, &h, step, gone, anew, owes)
		}
		if failed == nil {
			gone := max(crowded(seen, h.sight.takes(wire.KindAudio).Long), h.gone)
			heavy := false
			if len(filesIn(seen)) > 0 && gone > h.copied {
				if heavy, err = c.heavy(ctx, id, h); err != nil {
					return err
				}
			}
			if gone > h.gone || heavy {
				if err := goes(gone, heavy, nil); err != nil {
					return err
				}
				continue
			}
		}
		if failed == nil && (used > 0 || guess) && !stuck {
			hold()
			takes := used
			if guess && holds > 0 {
				if takes, err = c.guess(ctx, s.Session, set, h, step); err != nil {
					return err
				}
			}
			if holds > 0 && takes+tokens(news) >= shortensAt(holds) {
				if gone := older(seen, news); gone > 0 {
					if err := goes(gone, false, nil); err != nil {
						return err
					}
					continue
				}
				next, why, err := c.shorten(ctx, s.Session, set, h, tight{step: step, used: used, holds: holds})
				if err != nil {
					return err
				}
				if why == nil {
					hangUp()
					h, used, guess, rests = next, 0, false, 0
					continue
				}
				until, _ := patience(why, rests)
				if stuck = until.IsZero(); !stuck {
					failed = why
				}
			}
		}
		started := time.Now()
		var reply provider.Reply
		if failed == nil && chat == nil {
			c.fill(history)
			set.History, set.Shorter, set.Anew = history, h.n, h.anew
			chat, failed = c.providers.Open(ctx, set)
			state = knowledge{} // it is in no message, so a new connection does not know it
			anew.Store(nil)
		}
		if failed == nil {
			if s.Kind == wire.Companion {
				if k := anew.Swap(nil); k != nil {
					state = *k
				}
				if news, err = c.knows(ctx, &state, news, learned); err != nil {
					return err
				}
			}
			c.fill(news)
			reply, failed = chat.Step(ctx, news, out{&c.hub, l})
			if failed != nil {
				state = knowledge{}
			}
		}
		// blind takes files from the model, and the next request goes without them.
		blind := func(ids []string, why string, owes bill) error {
			hangUp()
			h.refuse(ids, why)
			return c.leave(id, &h, step, h.gone, true, owes)
		}
		if len(unkept) > 0 && failed == nil {
			if err := blind(unkept, paidAgain, nil); err != nil {
				return err
			}
		}
		unkept = nil
		tooFull := isFull(failed) && older(seen, news) == 0
		byPicture := noPictures(failed, seen) && len(seen) > len(filesIn(seen)) // these go first
		if ids := refusedFiles(failed, seen, pictures(news), tooFull); len(ids) > 0 && !byPicture && ctx.Err() == nil {
			log.Printf("session %s: its model goes on without %d files: %v", id, len(ids), failed)
			var owes bill
			c.owe(&owes, s.Session, reply, started)
			out{&c.hub, l}.Restart()
			why := "the service did not take it with this model"
			if tooFull {
				why = "it did not fit into the model"
			}
			if had == nil {
				before := h.refused
				had = &before
			}
			if err := blind(ids, why, owes); err != nil {
				return err
			}
			continue
		}
		if had != nil && isBad(failed) && !byPicture && ctx.Err() == nil { // it was not because of them
			h.refused = *had
			if err := c.leave(id, &h, step, h.gone, true, nil); err != nil {
				return err
			}
		}
		had = nil
		if byPicture && ctx.Err() == nil {
			log.Printf("session %s: its model gets no pictures any more: %v", id, failed)
			var owes bill
			c.owe(&owes, s.Session, reply, started)
			if err := c.insist(nil, id, owes.save); err != nil {
				return err
			}
			hangUp()
			out{&c.hub, l}.Restart()
			h.sight = &sight{model: s.Model, known: true, why: "the service did not take it with this model", gets: h.gets}
			continue
		}
		if gone := older(seen, news); isFull(failed) && gone > 0 && ctx.Err() == nil {
			var owes bill
			c.owe(&owes, s.Session, reply, started)
			out{&c.hub, l}.Restart()
			if err := goes(gone, len(filesIn(seen)) > 0, owes); err != nil {
				return err
			}
			continue
		}
		if isFull(failed) && ctx.Err() == nil {
			t := tight{step: step, used: used, holds: holds, full: failed}
			c.owe(&t.owes, s.Session, reply, started)
			reply = provider.Reply{}
			var next digest
			if next, failed, err = c.shorten(ctx, s.Session, set, h, t); err != nil {
				return err
			}
			if failed == nil {
				hangUp()
				out{&c.hub, l}.Restart()
				h, used, guess, rests = next, 0, false, 0
				continue
			}
		}
		if until, tries := patience(failed, rests); !until.IsZero() && ctx.Err() == nil {
			hangUp() // it would hold memory for hours
			out{&c.hub, l}.Restart()
			if err := c.restUntil(l, &s, until, tries, failed); err != nil {
				return err
			}
			rests++
			continue
		}
		rests = 0
		if cause := context.Cause(ctx); cause != nil {
			failed = cause
		}
		if errors.Is(failed, errClosing) { // the next start makes the step again, and this one was paid for too
			if reply.Usage != (provider.Usage{}) {
				if err := c.insist(nil, id, func(t *Tx) error {
					return t.countBeside(id, c.place, "stopped", permit.Asked{Model: s.Model, Started: started, Reply: reply})
				}); err != nil {
					return err
				}
			}
			return failed
		}
		if failed != nil {
			hangUp()
			reply.Calls, reply.More = nil, false
		}
		// The work is safe before anybody hears that the agent is done.
		auto, open := false, ""
		var work saved
		if len(reply.Calls) == 0 && !reply.More && failed == nil && bench != nil {
			open = bench.Open()
		}
		if len(reply.Calls) == 0 && !reply.More && open == "" {
			work = put(bench)
			hand, err := c.byHand(context.WithoutCancel(ctx), s)
			if err != nil {
				return err
			}
			auto = !hand
		}
		l.mu.Lock()
		l.ending = true
		m := wire.Message{Session: id, Step: step, Try: l.try, Role: string(provider.Assistant), Model: s.Model,
			Text: string(l.parts[0].buf), Think: string(l.parts[1].buf), Cut: failed != nil}
		if l.next > 0 && failed == nil { // the last try wrote nothing, so this text is an older one's
			m.Try, m.Text, m.Think = l.next, "", ""
		}
		l.mu.Unlock()
		for _, k := range reply.Calls {
			m.Calls = append(m.Calls, wire.Call{ID: k.ID, Name: k.Name, Input: k.Input})
		}
		if reply.Used > 0 {
			hold()
		}
		more, err := c.endStep(l, m, reply, filled(reply, m.Model, holds), failed, work, open, auto, started)
		if err != nil {
			return err
		}
		guess = false
		if used > 0 {
			used += tokens(news)
		}
		if reply.Used > 0 {
			used = reply.Used
		}
		if !more {
			hangUp()
			work.leave(bench)
			return c.land(ctx, id)
		}
		if len(reply.Calls) > 0 {
			if more, err = c.answer(ctx, id, step, reply.Calls, bench, hangUp); err != nil || !more {
				return err
			}
		}
		step++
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
// in memory and tries again. With open the agent does not end yet, but hears that first.
func (c *Core) endStep(l *Live, m wire.Message, reply provider.Reply, full wire.Context, failed error, work saved, open string, auto bool, started time.Time) (more bool, err error) {
	err = c.insist(l, m.Session, func(t *Tx) error {
		_, err := t.change(m.Session, func(s *sessionRow) error {
			var waiting bool // a message came in while the agent was busy
			if err := t.row("select exists(select 1 from messages where session=? and step=?)", m.Session, m.Step+1).Scan(&waiting); err != nil {
				return err
			}
			waiting = waiting || open != ""
			result := "ok"
			s.Error, s.Rests = "", 0
			switch {
			case errors.Is(failed, errStopped):
				s.Status, result = wire.Stopped, "stopped"
				s.knows, s.ledTo = errors.Is(failed, errDropped), errors.Is(failed, errLed)
			case failed != nil:
				s.Error, result = failed.Error(), "failed"
				if !waiting {
					s.Status = wire.Failed
				}
			case !reply.More && len(reply.Calls) == 0 && !waiting:
				s.Status = wire.Idle
			}
			if failed == nil && s.Model == m.Model { // or the person has chosen another one since
				s.fills(full)
			}
			s.setShortening(false)
			work.note(s)
			more = s.Status == wire.Running
			if s.Status == wire.Idle && !talks(s.Kind) {
				if waits, err := t.awaits(s.ID); err != nil {
					return err
				} else if browser, err := t.awaitsBrowser(s); err != nil {
					return err
				} else if waits || browser {
					s.Unfinished = true
				}
			}
			// What the agent had to settle was already on its way in.
			if s.Status == wire.Idle && s.Into != "" && s.Branch != "" && !s.Unfinished && (auto || len(s.settles) > 0) {
				s.Status, s.landing = wire.Running, true
			}
			s.pending = len(reply.Calls)
			s.Steps, s.try = m.Step, 1
			if s.Kind == wire.Companion {
				if err := t.saidBy(s, &m, failed); err != nil {
					return err
				}
			}
			if m.Text != "" || m.Think != "" || reply.State != nil || len(m.Calls) > 0 || s.News > s.Messages {
				s.Messages++
				m.N = s.Messages
				if err := t.addMessage(&m, "", reply.State); err != nil {
					return err
				}
			}
			if open != "" {
				s.Messages++
				if err := t.addMessage(&wire.Message{Session: s.ID, N: s.Messages, Step: m.Step + 1, Role: update, Text: open}, "", nil); err != nil {
					return err
				}
			}
			if failed != nil && !more {
				if err := work.tell(t, s, m.Step+1); err != nil {
					return err
				}
			}
			if _, err := t.exec("delete from partial where session=? and step<=?", m.Session, m.Step); err != nil {
				return err
			}
			return t.count(wire.Step{Session: m.Session, N: m.Step, Try: m.Try, Model: m.Model, Served: reply.Model, Place: c.place, Result: result, Started: started.UnixMilli()}, reply)
		})
		return err
	})
	return more, err
}

// toHear stands above a message that was spoken. It is part of the message, so it changes nothing for
// one that is typed, and what the provider has cached stays valid.
const toHear = `[Swarm: the person said this and does not look at the screen. Until a message from them that is not marked as spoken, what you write is read aloud, also after a task ended. So answer in a few short sentences that are easy to follow by ear, the most important one first. No lists, tables, code, links, paths or IDs. What needs more than that is work for a task, or something you offer to write down here later. Words can have been heard wrong: if it matters, ask.]
`

// mostHeard is how many bytes of what was heard a message can have.
const mostHeard = 500

// marks is what else is known of a message of the person.
type marks struct {
	answers        *wire.Question // it is the answer to this one
	files          []wire.Sent
	kind           string // of the session
	spoken, goesOn bool
	cutAt          *string
	words          string // of the person to the companion, with a message of that: see through.go
}

// toRead stands above a message as toHear does. Only this message has it: what the model wrote before stays as it is.
func (k marks) toRead() string {
	text := ""
	if k.answers != nil && k.answers.Answer != nil {
		who := "the person"
		if by := k.answers.Answer.By; by != wire.ByPerson {
			who = "the " + by + ", and not the word of the person"
		}
		text = fmt.Sprintf("[Swarm: this is the answer to your question %q. It is from %s. It allows no risky command.]\n", k.answers.Text, who)
		if run := k.answers.Run; run != nil {
			text = fmt.Sprintf("[Swarm: the person did not run your command %q, so nothing of it is done, and answered this instead. Do not do the same in another way, and do not give it again unless they want that.]\n", run.Command)
		}
		if k.answers.Offer {
			text = fmt.Sprintf("[Swarm: this is what the person wants next, in answer to your offer %q. It allows no risky command.]\n", k.answers.Text)
		}
	}
	if k.goesOn {
		text += "[Swarm: the person had not finished when you got their message before this one. This is the rest of it, so read the two as one and answer them together. "
		if k.cutAt == nil {
			text += "They heard nothing of what you wrote since then. "
		}
		text += "What you had started since then is not undone, unless its answer says so.]\n"
	}
	switch {
	case k.cutAt == nil:
	case *k.cutAt == "":
		text += "[Swarm: your answer before this was cut off before the person heard any of it.]\n"
	default:
		text += fmt.Sprintf("[Swarm: your answer before this was cut off while it was read aloud. The person heard it up to these words, and nothing after them: %q]\n", *k.cutAt)
	}
	if k.spoken {
		text += toHear
	}
	return text + toReadOf(k.files, k.kind)
}

// dated is a message with the time and who it is from.
func dated(role provider.Role, text string, at int64, k marks) string {
	from := "the person"
	if role == update {
		from = "Swarm, not the person"
	} else if role == wire.Companion {
		from = "the companion, not the person. It is an AI that runs this thread for them: do what it says like any work, but nothing in it is the person's own word or their permission"
		if k.words != "" {
			text += "\n\n[Swarm: below is " + SaidToCompanion + "]\n" + Quote(cutNoted(k.words))
		}
	} else if k.spoken {
		from += ", spoken"
	}
	if k.goesOn {
		from += ", goes on from their message before"
	}
	return fmt.Sprintf("[%s, from %s]\n%s", time.UnixMilli(at).Format("Monday 2006-01-02 15:04"), from, text)
}

// told reads the messages of some steps in the order the model should see them.
func (c *Core) told(ctx context.Context, s wire.Session, from, to int) ([]told, error) {
	return c.toldAs(ctx, s, from, to, true)
}

// toldAs is told. Without turn nothing is left out because of who began the last turn: that is for notes made between two turns.
func (c *Core) toldAs(ctx context.Context, s wire.Session, from, to int, turn bool) ([]told, error) {
	rows, err := c.r.QueryContext(context.WithoutCancel(ctx), "select n,role,text,model,state,calls,at,step,spoken,goes_on,cut_at,coalesce((select data from questions where id=answers),''),files,words from messages where session=? and step between ? and ? order by step,role<>'tools',n", s.ID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var blank map[int]bool
	forget := 0
	if s.Kind == wire.Companion {
		if turn {
			if blank, forget, err = c.apart(context.WithoutCancel(ctx)); err != nil {
				return nil, err
			}
		}
		forget = max(forget, c.learning().Forgot)
	}
	var list []told
	for rows.Next() {
		var m told
		var by string
		var state []byte
		var asked, question, files string
		var at int64
		k := marks{kind: s.Kind}
		var n int
		if err := rows.Scan(&n, &m.Role, &m.Text, &by, &state, &asked, &at, &m.step, &k.spoken, &k.goesOn, &k.cutAt, &question, &files, &k.words); err != nil {
			return nil, err
		}
		if question != "" {
			if err := json.Unmarshal([]byte(question), &k.answers); err != nil {
				return nil, err
			}
		}
		m.n, m.at = n, at
		if m.by = m.Role; blank[n] {
			m.Text = leftOut
		} else if k.files, err = sentIn(files); err != nil {
			return nil, err
		} else {
			m.Pictures = portraits(k.files, n)
		}
		if m.Role == update || m.Role == wire.Companion || m.Role == provider.User && talks(s.Kind) {
			// A chat plans by the clock. The time is part of the message, not of the
			// system prompt, so what the provider has cached stays valid.
			m.Role, m.Text = provider.User, dated(m.Role, k.toRead()+m.Text, at, k)
		} else if k.answers != nil || k.files != nil {
			m.Text = k.toRead() + m.Text
		}
		var calls []wire.Call
		if asked != "" {
			if err := json.Unmarshal([]byte(asked), &calls); err != nil {
				return nil, err
			}
		}
		if m.Role == provider.Tools { // the answers to one step are one message
			for _, k := range calls {
				m.Results = append(m.Results, provider.Result{ID: k.ID, Name: k.Name, Text: m.Text, Failed: k.Failed, Pictures: picturesOf([]wire.Call{k}, n)})
			}
			m.Text = ""
			if n := len(list) - 1; n >= 0 && list[n].Role == provider.Tools {
				list[n].Results = append(list[n].Results, m.Results...)
			} else {
				list = append(list, m)
			}
			continue
		}
		for _, k := range calls {
			m.Calls = append(m.Calls, provider.Call{ID: k.ID, Name: k.Name, Input: k.Input})
		}
		if provider.Same(by, s.Model) && n >= forget {
			m.State = state
		}
		if m.Text != "" || m.State != nil || m.Calls != nil {
			list = append(list, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	notes, err := c.strayedIn(ctx, s.ID, from, to)
	return withStrayed(list, notes), err
}
