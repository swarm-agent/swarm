package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/wire"
)

// Commands of agents run as the person. With the setting "permissions" on Auto, one that
// is clearly harmless runs at once, a model looks at the others for a moment, and what it
// finds risky waits until the person says yes or no. With Bypass nothing is looked at.
// The same goes for calls of tools of MCP servers, in threads too.

const hangUpAfter = 5 * time.Minute // an agent that waits longer gives up its connection to the model

// asking is a command that waits for the person, or has just been answered.
type asking struct {
	wire.Ask
	Answer string `json:"answer,omitempty"` // one of these; empty while it waits
	Of     string `json:"of,omitempty"`     // the call it is for: each question about it has an ID of its own
	Led    string `json:"led,omitempty"`    // where its words led when it was judged: see permit.Command
	// The person allowed it, and it has not begun. An older Swarm let it begin without a note, so
	// without this it may have.
	Unbegun bool `json:"unbegun,omitempty"`
}

// unbegun says whether it is known that the command has not begun.
func (a *asking) unbegun() bool { return a != nil && (a.Answer != allowed || a.Unbegun) }

// about says whether this is the question about a call, and still holds for the command that it is now. One without a mark is from
// an older Swarm: only a no holds then.
func (a *asking) about(call string, cmd permit.Command) bool {
	return a != nil && cmp.Or(a.Of, a.Call) == call && a.Answer != checked && a.Command == cmd.Line && (a.Led != "" || cmd.Call != nil || a.Answer == refused)
}

// copied is for the memory: what changes later is not in it.
func (a *asking) copied() *asking {
	if a == nil {
		return nil
	}
	b := *a
	return &b
}

// askRow is what a session has as its command now, or nil.
type askRow struct {
	id     string
	asking *asking
}

const (
	allowed = "allowed"
	refused = "refused"
	checked = "checked" // it is being checked, so it has not begun
)

const notAllowed = "The person did not allow this. Do not do the same in another way. Go on without it if you can. Otherwise end, and say what you need and why."

// bill is what questions about commands have used and is not saved yet.
type bill []func(*Tx) error

func (b bill) save(t *Tx) error {
	for _, one := range b {
		if err := one(t); err != nil {
			return err
		}
	}
	return nil
}

// light is for what is asked beside the work: the model for tasks, on its lowest effort. The
// setting "checks" names another one.
func (c *Core) light(ctx context.Context) (wire.Agent, error) {
	a, err := c.agent(ctx, "checks")
	if err == nil && a.Model == "" {
		a, err = c.agent(ctx, "tasks")
	}
	if err == nil && a.Model == "" {
		a, err = c.recommended(ctx, "tasks")
	}
	a.Effort = ""
	if m, ok := c.providers.Model(ctx, a.Model); err == nil && ok && slices.Contains(m.Efforts, "low") {
		a.Effort = "low"
	}
	return a, err
}

// newJudge makes the judge of commands, of steps in the person's Chrome, or of tools of MCP servers.
func (c *Core) newJudge(of func(func(string) (provider.Chat, string, error)) *permit.Judge) *permit.Judge {
	return of(func(system string) (provider.Chat, string, error) {
		ctx := context.Background()
		a, err := c.light(ctx)
		if err != nil {
			return nil, "", err
		}
		chat, err := c.providers.Open(ctx, provider.Setup{Model: a.Model, Effort: a.Effort, System: system})
		return chat, a.Model, err
	})
}

func bypasses(value []byte) bool {
	var v string
	return json.Unmarshal(value, &v) == nil && v == wire.Bypass
}

func (c *Core) bypass(ctx context.Context) (bool, error) {
	list, err := c.Settings(context.WithoutCancel(ctx))
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(list, func(s wire.Setting) bool { return s.Key == wire.Permissions })
	return i >= 0 && bypasses(list[i].Value), nil
}

// harmless says whether the rules let a command run. They look at where its paths lead, so every file has to be there: if that
// cannot be, they let nothing run.
func harmless(ctx context.Context, bench Bench, cmd permit.Command) (yes bool) {
	if cmd.Call != nil {
		return false
	}
	err := bench.Fill(ctx, func() {
		yes = permit.Harmless(cmd)
		for _, line := range cmd.Apart { // as each is looked at again before it begins
			one := cmd
			one.Line = line
			yes = yes && permit.Harmless(one)
		}
	})
	return err == nil && yes
}

// permitted says whether a call can run. If it cannot, no says why, for the agent. If it can, led is the mark that has to
// hold when it begins, or empty if nobody looked: see permit.Command.Holds. idle is called when the answer takes long. When ctx ends it
// says no with no reason.
func (c *Core) permitted(ctx context.Context, id string, call provider.Call, bench Bench, idle func()) (yes bool, led, no string, owes bill, err error) {
	cmd, ok := bench.Judged(ctx, call)
	if ctx.Err() != nil {
		return false, "", "", nil, nil
	}
	s, err := c.session(ctx, id)
	if err != nil {
		return false, "", "", nil, err
	}
	if !ok {
		if s.asking != nil { // it had not begun when Swarm ended
			_, err = c.begins(id, checked)
		}
		return err == nil, "", "", nil, err
	}
	holds := s.asking.about(call.ID, cmd)
	if holds {
		led = s.asking.Led
	}
	if !holds { // else it waited already when Swarm ended, and the person sees just this one
		free, err := c.bypass(ctx)
		if err == nil && !free && harmless(ctx, bench, cmd) {
			led = permit.Ruled
		}
		if err != nil || free || led != "" {
			if err == nil && s.asking != nil { // it had not begun when Swarm ended
				_, err = c.begins(id, s.asking.Answer)
			}
			return err == nil && ctx.Err() == nil, led, "", nil, err
		}
		// If Swarm ends now, it is known that the command did not begin.
		if err := c.insist(nil, id, func(t *Tx) error {
			_, err := t.change(id, func(s *sessionRow) error {
				s.asking = &asking{Of: call.ID, Answer: checked}
				return nil
			})
			return err
		}); err != nil {
			return false, "", "", nil, err
		}
		risk, saw, owes, err := c.look(ctx, &s, cmd, idle)
		if err != nil || ctx.Err() != nil {
			return false, "", "", owes, err
		}
		if !risk.High {
			err = c.insist(nil, id, func(t *Tx) error {
				if err := owes.save(t); err != nil {
					return err
				}
				_, err := t.change(id, func(s *sessionRow) error { s.asking = nil; return nil })
				return err
			})
			return err == nil, saw, "", nil, err
		}
		if why := bench.Hold(); why != "" {
			return false, "", why, owes, nil
		}
		if waits, err := c.ask(id, asking{Ask: wire.Ask{Call: newID("k"), Command: cmd.Line, Why: risk.Why}, Of: call.ID, Led: saw}, owes); err != nil || !waits {
			bench.Unhold()
			return err == nil, "", "", nil, err
		}
		led = saw
	} else if why := bench.Hold(); why != "" { // nothing runs yet after a start
		return false, "", why, nil, nil
	}
	answer, err := c.answered(ctx, id, idle)
	for begins := false; err == nil && answer == allowed && !begins; {
		if c.gate(ctx, id) != nil { // the answer holds, also after a restart
			answer = ""
			break
		}
		if begins, err = c.begins(id, allowed); err == nil && !begins {
			answer, err = c.answered(ctx, id, idle)
		}
	}
	if err != nil {
		answer = ""
	}
	if answer != allowed {
		bench.Unhold()
	}
	if answer == refused {
		no = notAllowed
	}
	return answer == allowed, led, no, nil, err
}

// begins notes that a command is about to begin, before it does: if Swarm ends after that, nobody
// knows whether it ran, so it never runs again by itself. It says no if the command is no longer
// what it was, because an answer was undone; see own.go.
func (c *Core) begins(id, was string) (yes bool, err error) {
	err = c.insist(nil, id, func(t *Tx) error {
		_, err := t.change(id, func(s *sessionRow) error {
			if yes = s.asking != nil && s.asking.Answer == was; yes {
				s.asking = nil
			}
			return nil
		})
		return err
	})
	return yes, err
}

// prepare lets the setup of an agent's place begin beside the agent, if it may run without
// asking the person. Otherwise it begins with the first command that needs it, which is
// judged together with it.
func (c *Core) prepare(ctx context.Context, id string, bench Bench) {
	cmd, ok := bench.Setup()
	if !ok {
		return
	}
	go func() {
		led := ""
		if free, err := c.bypass(ctx); err != nil {
			return
		} else if !free && harmless(ctx, bench, cmd) {
			led = permit.Ruled
		} else if !free {
			risk, asked, failed := c.judge.Look(ctx, cmd)
			if asked.Reply.Usage != (provider.Usage{}) {
				if err := c.insist(nil, id, func(t *Tx) error { return t.countBeside(id, c.place, "check", asked) }); err != nil {
					return
				}
			}
			if failed != nil || risk.High {
				return
			}
			led = asked.Led
		}
		bench.Begin(ctx, led)
	}()
}

// look judges a command. If the model has no room now, it waits like the agent itself.
// led is where its words led then, or empty if nobody looked.
func (c *Core) look(ctx context.Context, s *sessionRow, cmd permit.Command, idle func()) (risk permit.Risk, led string, owes bill, err error) {
	judge := c.judge
	if cmd.Call != nil {
		judge = c.calls
	}
	for rests := 0; ; rests++ {
		if free, err := c.bypass(ctx); err != nil || free {
			return permit.Risk{}, "", owes, err
		}
		risk, asked, failed := judge.Look(ctx, cmd)
		if asked.Reply.Usage != (provider.Usage{}) {
			owes = append(owes, func(t *Tx) error { return t.countBeside(s.ID, c.place, "check", asked) })
		}
		if failed == nil || ctx.Err() != nil {
			return risk, asked.Led, owes, nil
		}
		var e *provider.Error
		if until, tries := patience(failed, rests); !until.IsZero() && errors.As(failed, &e) && (e.Kind == provider.Limit || rests < 2) {
			idle()
			if err := c.restUntil(nil, s, until, tries, failed); err != nil {
				return risk, asked.Led, owes, err
			}
			if err := c.rest(ctx, s); err != nil && ctx.Err() == nil {
				return risk, asked.Led, owes, err
			}
			if ctx.Err() != nil {
				return risk, asked.Led, owes, nil
			}
			continue
		}
		return permit.Risk{High: true, Why: "it could not be checked (" + failed.Error() + ")"}, asked.Led, owes, nil
	}
}

// ask saves that a command waits, and tells the person. It does not wait if nothing is
// checked any more.
func (c *Core) ask(id string, a asking, owes bill) (waits bool, err error) {
	err = c.insist(nil, id, func(t *Tx) error {
		if err := owes.save(t); err != nil {
			return err
		}
		var free, others bool
		var value string
		if err := t.row("select coalesce((select value from settings where key=?),''), exists(select 1 from sessions where asks<>'' and asks->>'answer' is null and id<>?)", wire.Permissions, id).Scan(&value, &others); err != nil {
			return err
		}
		free = bypasses([]byte(value))
		waits, a.At = !free, t.now
		s, err := t.change(id, func(s *sessionRow) error {
			if s.asking = nil; waits {
				s.asking = &a
			}
			return nil
		})
		if waits && !others { // one notice until all are answered
			t.tellings = append(t.tellings, telling{"Swarm: allow this command?", s.Title + ": " + a.Why})
		}
		return err
	})
	return waits, err
}

// answered waits for the person's answer. It is empty if ctx ended first.
func (c *Core) answered(ctx context.Context, id string, idle func()) (string, error) {
	news, done := c.listen(id)
	defer done()
	long := time.After(hangUpAfter)
	for {
		s, err := c.session(ctx, id)
		if err != nil {
			return "", err
		}
		if s.asking != nil && s.asking.Answer != "" {
			return s.asking.Answer, nil
		}
		c.hush(id)
		select {
		case <-news:
		case <-long:
			idle()
		case <-ctx.Done():
		}
		if c.stir(ctx, id) != nil {
			return "", nil
		}
	}
}

// listen gives an agent that waits for the person what nudge sends.
func (c *Core) listen(id string) (news chan struct{}, done func()) {
	news = make(chan struct{}, 1)
	c.mu.Lock()
	c.asked[id] = news
	c.mu.Unlock()
	return news, func() {
		c.mu.Lock()
		delete(c.asked, id)
		c.mu.Unlock()
	}
}

// nudge makes agents look for their answer, or for another model while they rest.
func (c *Core) nudge(ids ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		select {
		case c.asked[id] <- struct{}{}:
		default:
		}
	}
}

// shown is a command that the person saw in a terminal. It is only in memory, where no command of an agent can read or write it.
type shown struct {
	wire.Shown
	code string
}

// Show gives the code by which the person can allow the command that they are about to see, if the session still waits with it.
// The same question has the same code each time.
func (c *Core) Show(ctx context.Context, id string, a wire.Shown) (string, error) {
	s, err := c.session(ctx, id)
	if err != nil {
		return "", err
	}
	if s.Asks == nil || s.Asks.Call != a.Call || s.Asks.Command != a.Command {
		return "", refuse(sayWaitsNot)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.coded[id].Shown != a || c.coded[id].code == "" {
		c.coded[id] = shown{a, strings.ToLower(rand.Text()[:6])}
	}
	return c.coded[id].code, nil
}

const sayWaitsNot = "this command does not wait for an answer any more"

// Decide is the person's answer to the command that a session waits with. With a code it counts only for the one that was shown with it.
func (c *Core) Decide(ctx context.Context, id string, in wire.Answer) (s wire.Session, err error) {
	c.mu.Lock()
	saw := c.coded[id]
	c.mu.Unlock()
	err = c.write(ctx, nil, func(t *Tx) error {
		if t.undone { // the person can have seen something else until now
			return refuse("another program changed Swarm's database, and that was undone just now: look at the command again, then answer")
		}
		s, err = t.change(id, func(s *sessionRow) error {
			if s.asking == nil || s.asking.Answer != "" || in.Code == "" && s.asking.Call != in.Call {
				return refuse(sayWaitsNot)
			}
			if in.Code != "" && (in.Code != saw.code || s.asking.Call != saw.Call || s.asking.Command != saw.Command) {
				return refuse("the command that waits now was not shown with the code %s", in.Code)
			}
			if s.asking.Answer = refused; in.Allow {
				s.asking.Answer, s.asking.Unbegun = allowed, true
			}
			return nil
		})
		return err
	})
	if err != nil {
		return s, err
	}
	c.nudge(id)
	return s, nil
}

// readAsks notes the commands of all sessions, so that undo can put them back: see own.go.
func (c *Core) readAsks() error {
	rows, err := c.r.QueryContext(context.Background(), "select id,asks from sessions where asks<>''")
	if err != nil {
		return err
	}
	defer rows.Close()
	c.asks = map[string]asking{}
	for rows.Next() {
		var id, text string
		var a asking
		if err := rows.Scan(&id, &text); err != nil {
			return err
		}
		if json.Unmarshal([]byte(text), &a) == nil {
			c.asks[id] = a
		}
	}
	return rows.Err()
}

// returnAsks gives every session the command that it had, with wait without the person's answer, takes away those that Swarm did
// not write, and tells clients of both.
func (c *Core) returnAsks(t *Tx, wait bool) error {
	ids, err := t.asking()
	if err != nil {
		return err
	}
	for id, a := range c.asks {
		if wait && a.Answer != checked {
			a.Answer, a.Unbegun = "", false
			c.asks[id] = a
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if t.now == 0 {
		t.now = time.Now().UnixMilli()
	}
	for _, id := range ids {
		text := ""
		if a, ok := c.asks[id]; ok {
			text = asJSON(a)
		}
		if _, err := t.exec("update sessions set asks=? where id=?", text, id); err != nil {
			return err
		}
		s, err := scanSession(t.row(sessionCols+" where id=?", id))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := t.event(wire.Event{Session: &s.Session}); err != nil {
			return err
		}
	}
	return nil
}

// asking gives the sessions that have a command.
func (t *Tx) asking() (ids []string, err error) {
	rows, err := t.conn.QueryContext(context.Background(), "select id from sessions where asks<>''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// allowAll answers everything that waits: nothing is checked any more.
func (t *Tx) allowAll() (ids []string, err error) {
	if ids, err = t.asking(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := t.change(id, func(s *sessionRow) error {
			if s.asking != nil && s.asking.Answer == "" {
				s.asking.Answer, s.asking.Unbegun = allowed, true
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// countBeside saves what a question about a command used, or something else that is asked for an
// agent. It is no step of the agent, so its number is below zero.
func (t *Tx) countBeside(id, place, result string, a permit.Asked) error {
	var n int
	if err := t.row("select coalesce(min(n),0)-1 from steps where session=? and n<0", id).Scan(&n); err != nil {
		return err
	}
	return t.count(wire.Step{Session: id, N: n, Try: 1, Model: a.Model, Served: a.Reply.Model, Place: place, Result: result, Started: a.Started.UnixMilli()}, a.Reply)
}
