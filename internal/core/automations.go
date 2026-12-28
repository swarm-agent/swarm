package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

// An automation starts work by itself when it is time, or after work went into a
// project's branch (see arrivals.go): a task of its project, a new chat that decides what
// to do, or a chat that goes on. How a run went is told where it was made, and to the
// person only if there is something to know.

const (
	mostAutomations = 100
	mostRuns        = 24 // in a day, if nobody says another number
	mostFailed      = 3  // runs in a row; then it pauses
	keepEnded       = 30 * 24 * time.Hour
	// lookAgain is the longest the bell sleeps. A timer stands still while the
	// computer sleeps, and the clock does not.
	lookAgain = 20 * time.Second
	// Beyond the plan every step costs money. After this long a plan has room again.
	planBack = 5 * time.Hour

	// Nothing is what a run says when the person does not have to know anything.
	Nothing   = "Nothing to report."
	ifNothing = "If there is nothing, answer with only these words, and nothing before or after them: " + Nothing
)

// saysNothing says whether that is all of a text, whatever stops, stars and spaces are around it. The person does not
// see such a text, so with any other word it is news.
func saysNothing(text string) bool {
	const marks = ".*_ \t\r\n"
	return strings.Trim(text, marks) == strings.Trim(Nothing, marks)
}

// Pause is the setting that stops all automations: {"paused":true}.
const Pause = "automations"

var days = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func scanAutomation(r scanner) (a wire.Automation, err error) {
	var body string
	if err = r.Scan(&body); err == nil {
		err = json.Unmarshal([]byte(body), &a)
	}
	return
}

func (t *Tx) automation(id string) (wire.Automation, error) {
	a, err := scanAutomation(t.row("select body from automations where id=?", id))
	if err != nil {
		return a, noAutomation(id)
	}
	return a, nil
}

func noAutomation(id string) error { return notThere{fmt.Errorf("there is no automation %q", id)} }

// put saves an automation. The bell only looks at the time beside it.
func (t *Tx) put(a wire.Automation) error {
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	due := a.At
	if a.Paused {
		due = 0
	}
	if _, err := t.exec("insert into automations values(?,?,?) on conflict(id) do update set at=excluded.at,body=excluded.body", a.ID, due, string(body)); err != nil {
		return err
	}
	return t.event(wire.Event{Automation: &a})
}

func (t *Tx) dropAutomation(id string) error {
	if _, err := t.exec("delete from automations where id=?", id); err != nil {
		return err
	}
	if _, err := t.exec("delete from arrivals where automation=?", id); err != nil {
		return err
	}
	return t.event(wire.Event{Gone: &wire.Gone{Kind: "automation", ID: id}})
}

// Automations lists all of them, the next one first and those without a next time last.
func (c *Core) Automations(ctx context.Context) ([]wire.Automation, error) {
	return automations(c.r.QueryContext(ctx, "select body from automations order by at=0, at, id"))
}

func automations(rows interface {
	scanner
	Next() bool
	Err() error
	Close() error
}, err error) ([]wire.Automation, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Automation{}
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

// Runs lists the newest runs of an automation: tasks, or chats that started tasks.
func (c *Core) Runs(ctx context.Context, id string, limit int) ([]wire.Session, error) {
	rows, err := c.r.QueryContext(ctx, sessionCols+` where automation=?1 and
		not exists(select 1 from sessions h where h.id=sessions.chat and h.automation=?1) order by created desc limit ?2`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		s.spend(time.Now().UnixMilli())
		list = append(list, s.Session)
	}
	return list, rows.Err()
}

// check makes sure that an automation can work, and fills in what was left out.
func (t *Tx) check(a *wire.Automation) (err error) {
	if a.Name, err = line("the name", a.Name, 100); err != nil {
		return err
	}
	a.Note = strings.TrimSpace(a.Note)
	switch day := 24 * time.Hour.Milliseconds(); {
	case a.Note == "":
		return refuse("an automation needs a note of what to do")
	case len(a.Note) > 8000:
		return refuse("the note is too long")
	case a.After != "" && (a.Every != 0 || len(a.Days) > 0 || a.Until != 0):
		return refuse("it starts either after work went in or by the clock, not both")
	case a.After == "" && a.Wait != 0:
		return refuse("only one that starts after work went in waits for more of it")
	case a.Wait < 0 || a.Wait > mostWait.Milliseconds():
		return refuse("it can wait for more work for an hour at most")
	case a.Every < 0 || a.Every > 0 && a.Every < time.Minute.Milliseconds():
		return refuse("it can repeat once a minute at most")
	case len(a.Days) > 0 && a.Every != 0 && a.Every != day:
		return refuse("on chosen days it runs once a day: leave the interval out")
	case a.Until > 0 && a.Every == 0 && len(a.Days) == 0:
		return refuse("only a repeating automation has an end")
	case a.Until > 0 && a.Until < a.At:
		return refuse("it would end before it begins")
	case a.Most < 0:
		return refuse("the number of runs in a day cannot be negative")
	case a.Same && a.Project != "":
		return refuse("it either goes on in its chat or starts a task in a project, not both")
	case a.Same && a.Chat == "":
		return refuse("it needs a chat to go on in")
	}
	for i, d := range a.Days {
		a.Days[i] = strings.ToLower(d)[:min(3, len(d))]
		if !slices.Contains(days, a.Days[i]) {
			return refuse("%q is no day. Use: %s", d, strings.Join(days, ", "))
		}
	}
	if len(a.Days) > 0 {
		a.Every = 24 * time.Hour.Milliseconds()
		for !on(a.Days, a.At) {
			a.At = time.UnixMilli(a.At).AddDate(0, 0, 1).UnixMilli()
		}
	}
	if a.Most == 0 {
		a.Most = mostRuns
	}
	if a.After != "" && a.Wait == 0 {
		a.Wait = quiet.Milliseconds()
	}
	if err := noSecret(a.Name, a.Note); err != nil {
		return err
	}
	if a.After != "" {
		all, err := t.projects()
		if err != nil {
			return err
		}
		p, err := FindProject(all, a.After)
		if err != nil {
			return err
		}
		a.After = p.ID
	}
	if a.Project != "" {
		all, err := t.projects()
		if err != nil {
			return err
		}
		p, err := FindProject(all, a.Project)
		if err != nil {
			return err
		}
		if a.Project = p.ID; a.Folder == "" && len(p.Folders) != 1 {
			return refuse("%s has several folders, and a task works in one of them. Name it: %s", p.Name, strings.Join(p.Folders, ", "))
		}
		if a.Environment != "" {
			envs, err := t.environments()
			if err != nil {
				return err
			}
			e, err := FindEnvironment(envs, a.Environment)
			if err != nil {
				return err
			}
			a.Environment = e.ID
		}
	}
	if a.Chat == "" {
		return nil
	}
	chat, err := scanSession(t.row(sessionCols+" where id=?", a.Chat))
	switch {
	case err != nil:
		return err
	case !talks(chat.Kind):
		return refuse("%s is not a chat", a.Chat)
	case chat.Automation != "":
		return refuse("a run of an automation cannot make automations")
	}
	return nil
}

// lives says whether an automation can run again by itself, once it is not paused.
func lives(a wire.Automation) bool { return a.At != 0 || a.After != "" }

func on(list []string, at int64) bool {
	return slices.Contains(list, days[time.UnixMilli(at).Weekday()])
}

// CreateAutomation saves a new one. It runs at At, also after a restart, or after work
// that goes in from now on.
func (c *Core) CreateAutomation(ctx context.Context, in wire.Automation) (a wire.Automation, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		a = wire.Automation{ID: newID("a"), Name: in.Name, Note: in.Note, Chat: in.Chat, Same: in.Same, Project: in.Project, Folder: in.Folder, Environment: in.Environment,
			After: in.After, Wait: in.Wait, At: in.At, Every: in.Every, Days: slices.Clone(in.Days), Until: in.Until, Most: in.Most, Created: t.now}
		switch {
		case a.After != "" && a.At != 0:
			return refuse("it starts either after work went in or by the clock, not both")
		case a.After == "" && a.At <= t.now:
			return refuse("that time is already over")
		}
		if err := t.check(&a); err != nil {
			return err
		}
		all, err := automations(t.conn.QueryContext(context.Background(), "select body from automations"))
		if err != nil {
			return err
		}
		live := 0
		for _, o := range all {
			switch {
			case lives(o):
				live++
			case o.LastAt < t.now-keepEnded.Milliseconds():
				if err := t.dropAutomation(o.ID); err != nil {
					return err
				}
			}
		}
		if live >= mostAutomations {
			return refuse("there are already %d automations", live)
		}
		return t.put(a)
	})
	c.rouse()
	return a, err
}

// ChangeAutomation changes what the change names and leaves the rest. After and the
// clock take the place of each other.
func (c *Core) ChangeAutomation(ctx context.Context, id string, ch wire.AutomationChange) (a wire.Automation, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if a, err = t.automation(id); err != nil {
			return err
		}
		was, wait, at := a.After, a.Wait, a.At
		clock := ch.At != nil || ch.Every != nil && *ch.Every != 0 || ch.Days != nil && len(*ch.Days) > 0 || ch.Until != nil && *ch.Until != 0
		switch after := ch.After != nil && *ch.After != ""; {
		case after && clock:
			return refuse("it starts either after work went in or by the clock, not both")
		case after && was == "":
			a.At, a.Every, a.Days, a.Until = 0, 0, nil, 0
		case !after && was != "" && (clock || ch.After != nil):
			if ch.At == nil {
				return refuse("say when it runs first")
			}
			a.After, a.Wait = "", 0
		}
		if ch.After != nil {
			a.After = *ch.After
		}
		set(&a.Wait, ch.Wait)
		set(&a.Name, ch.Name)
		set(&a.Note, ch.Note)
		set(&a.Same, ch.Same)
		set(&a.Project, ch.Project)
		set(&a.Folder, ch.Folder)
		set(&a.Environment, ch.Environment)
		set(&a.Every, ch.Every)
		set(&a.Days, ch.Days)
		set(&a.Until, ch.Until)
		set(&a.Most, ch.Most)
		set(&a.Paused, ch.Paused)
		if ch.Every != nil && ch.Days == nil {
			a.Days = nil
		} else if ch.Days != nil && ch.Every == nil {
			a.Every = 0
		}
		switch {
		case ch.At != nil:
			if a.At = *ch.At; a.At <= t.now {
				return refuse("that time is already over")
			}
		case a.After != "":
			if ch.Paused != nil && !a.Paused && a.New > 0 && a.At == 0 { // its run could not start
				a.At = t.now
			}
		case !a.Paused && a.At > 0 && a.At <= t.now: // it was paused when its time came
			a.At = next(a, t.now)
		}
		if !lives(a) && !a.Paused && (ch.Paused != nil || ch.Every != nil || ch.Days != nil) {
			return refuse("it has ended: say when it runs again")
		}
		if ch.Paused != nil {
			a.Why, a.Failed = "", 0
		}
		if err := t.check(&a); err != nil {
			return err
		}
		if was != "" && a.After != was {
			if err := t.tellsOf(&a, math.MaxInt64); err != nil {
				return err
			}
		} else if a.New > 0 && at > 0 && a.Wait != wait {
			if a.At, err = t.when(a); err != nil {
				return err
			}
		}
		return t.put(a)
	})
	c.rouse()
	return a, err
}

// DeleteAutomation removes one. Its runs stay, and one that works goes on.
func (c *Core) DeleteAutomation(ctx context.Context, id string) (a wire.Automation, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if a, err = t.automation(id); err != nil {
			return err
		}
		return t.dropAutomation(id)
	})
	return a, err
}

// RunAutomation starts a run now, also of one that is paused. Its next time stays.
func (c *Core) RunAutomation(ctx context.Context, id string) (a wire.Automation, err error) {
	if _, err := c.fire(ctx, id, 0, nil); err != nil {
		return a, err
	}
	a, err = scanAutomation(c.r.QueryRowContext(ctx, "select body from automations where id=?", id))
	if errors.Is(err, sql.ErrNoRows) { // it was a reminder
		err = noAutomation(id)
	}
	return a, err
}

func (c *Core) rouse() {
	select {
	case c.bell <- struct{}{}:
	default:
	}
}

// ring starts what is due, until Swarm ends.
func (c *Core) ring() {
	woke := map[string]bool{} // the chats that others due at this moment have started
	held := []string{}        // those whose work has to wait, so it looks past them
	for {
		wait := lookAgain
		var id string
		var due int64
		but, err := json.Marshal(held)
		if err == nil {
			err = c.r.QueryRow("select id,at from automations where at>0 and id not in (select value from json_each(?)) order by at limit 1", string(but)).Scan(&id, &due)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			err = nil
		case err == nil:
			if wait = min(wait, time.Until(time.UnixMilli(due))); wait <= 0 {
				var waits bool
				if waits, err = c.fire(context.Background(), id, due, woke); waits {
					held = append(held, id)
				}
				if err == nil {
					continue
				}
				wait = time.Second
			}
		}
		if err != nil && err != ErrClosed && !c.isClosing() {
			log.Printf("automations: %v", err)
		}
		clear(woke)
		held = held[:0]
		select {
		case <-time.After(wait):
		case <-c.bell:
		case <-c.closed:
			return
		}
	}
}

// errOver says that a turn was dealt with meanwhile.
var errOver = errors.New("this turn is over")

// fire starts the run that was due then, or one that the person wants now if due is 0.
// The run and the next time are saved in one go, so each time counts once, whatever
// happens. Starting a task looks at Git, which must not hold up other writes. If work
// went in but its run has to wait, it says so, and the turn stays.
func (c *Core) fire(ctx context.Context, id string, due int64, woke map[string]bool) (waits bool, err error) {
	var a wire.Automation
	var in arrived
	ready := false
	err = c.write(ctx, nil, func(t *Tx) (err error) {
		ready, waits = false, false
		if a, err = t.automation(id); err != nil {
			return err
		}
		if due > 0 && (a.At != due || a.Paused) {
			return nil
		}
		why, err := t.hinders(a, due == 0, "", woke[a.Chat])
		switch {
		case err != nil:
			return err
		case why != "" && due == 0:
			return refuse("%s", why)
		case why != "" && a.After != "":
			waits = true
			if why = "The next run waits: " + why; a.Why == why {
				return nil
			}
			a.Why = why
			return t.put(a)
		case why != "":
			a.Why, a.At = "It left out "+time.UnixMilli(due).Format("Monday 15:04")+": "+why, next(a, t.now)
			return t.put(a)
		}
		if in, err = t.arrived(a); err != nil {
			return err
		}
		if !a.Same {
			ready = true
			return nil
		}
		text := "The automation " + a.Name + " is due. Its note:\n" + Quote(a.Note) + in.text + "\n(ID " + a.ID + ")"
		if _, err := t.hear(a.Chat, update, "", text, true); err != nil {
			return err
		}
		if err := t.leads(append(in.led, a.ID), a.Chat); err != nil {
			return err
		}
		if woke != nil {
			woke[a.Chat] = true
		}
		if a.After == "" && a.Every == 0 && due > 0 { // a reminder has done its work
			return t.dropAutomation(a.ID)
		}
		if err := t.begins(&a, due, &in); err != nil {
			return err
		}
		a.State, a.Said = "", ""
		return t.put(a)
	})
	if err != nil || !ready {
		return waits, err
	}
	began := func(t *Tx, run string) error {
		now, err := t.automation(id)
		if err != nil {
			return err
		}
		if due > 0 && (now.At != due || now.Paused) {
			return errOver
		}
		if why, err := t.hinders(now, due == 0, run, false); err != nil || why != "" && due == 0 {
			return errors.Join(err, refuse("%s", why))
		} else if why != "" {
			return errOver
		}
		if err := t.begins(&now, due, &in); err != nil {
			return err
		}
		now.Last, now.State = run, wire.Running
		if err := t.put(now); err != nil {
			return err
		}
		return t.leads(append(in.led, id), run)
	}
	if a.Project != "" {
		_, err = c.startTask(ctx, wire.NewTask{Project: a.Project, Folder: a.Folder, Environment: a.Environment, Title: a.Name, Brief: brief(a, in)}, "", a.ID, began)
	} else {
		_, err = c.create(ctx, wire.NewSession{Kind: wire.Chat, Title: a.Name}, a.ID, func(t *Tx, run string) error {
			if err := began(t, run); err != nil {
				return err
			}
			_, err := t.hear(run, update, "", brief(a, in), true)
			return err
		})
	}
	var no Refused
	if errors.Is(err, errOver) {
		return false, nil
	} else if due == 0 || !errors.As(err, &no) && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	why := err.Error()
	return false, c.write(ctx, nil, func(t *Tx) error { // it cannot start, for example without its folder
		now, err := t.automation(id)
		if err != nil || now.At != due {
			return nil
		}
		if err := t.begins(&now, due, nil); err != nil {
			return err
		}
		now.Last = ""
		return t.ended(now, wire.Failed, why)
	})
}

// brief is what a run is told.
func brief(a wire.Automation, in arrived) string {
	s := "This is a run of the automation \"" + a.Name + "\". It started by itself, and the person is not here. What to do:\n" + Quote(a.Note) + in.text
	if a.Said != "" {
		s += "\n\nThe last run, " + time.UnixMilli(a.LastAt).Format("Monday 2 January 15:04") + ", ended with this. Do not repeat what is already done or known:\n" + Quote(a.Said)
	}
	return s + "\n\nEnd with what the person has to know, in three short sentences at most. " + ifNothing
}

// begins notes that a run begins, and when the next one does. The run was told what had
// arrived, unless it could not start.
func (t *Tx) begins(a *wire.Automation, due int64, in *arrived) error {
	if day := time.UnixMilli(t.now).Format(time.DateOnly); a.Day != day {
		a.Day, a.Today = day, 0
	}
	a.Runs, a.Today, a.LastAt, a.Why = a.Runs+1, a.Today+1, t.now, ""
	if due > 0 {
		a.At = next(*a, t.now)
	}
	if a.After == "" || in == nil {
		return nil
	}
	return t.tellsOf(a, in.last)
}

// hinders says why a run cannot begin now. The run itself may be there
// already, and another automation may have just woken its chat.
func (t *Tx) hinders(a wire.Automation, wanted bool, run string, woke bool) (string, error) {
	model, setting := "", "orchestrator" // what would answer: the model, or the setting that a new one gets it from
	if a.Project != "" {
		setting = "tasks"
	}
	if a.Same {
		chat, err := scanSession(t.row(sessionCols+" where id=?", a.Chat))
		if err != nil {
			return "", err
		}
		model = chat.Model
		if chat.Status == wire.Running && (a.Every > 0 || a.After != "") && !woke {
			return "its chat was busy", nil
		}
		if a.After != "" {
			if busy, err := t.still(a); err != nil || busy {
				return "the run before was not finished", err
			}
		}
	} else if busy, err := t.works(a.ID, true, run); err != nil || busy {
		return "the run before was not finished", err
	}
	if wanted {
		return "", nil
	}
	if why, err := t.paused(); err != nil || why != "" {
		return why, err
	}
	if a.Most > 0 && a.Today >= a.Most && a.Day == time.UnixMilli(t.now).Format(time.DateOnly) {
		return "it reached its limit of runs for the day", nil
	}
	return t.beyond(model, setting)
}

func (t *Tx) paused() (string, error) {
	var all struct{ Paused bool }
	var value string
	if err := t.row("select coalesce((select value from settings where key=?),'{}')", Pause).Scan(&value); err != nil {
		return "", err
	}
	if json.Unmarshal([]byte(value), &all); all.Paused {
		return "all automations are paused", nil
	}
	return "", nil
}

// beyond says so if something that begins by itself would cost money although there is a plan. Only the provider
// that would answer counts, and only what agents used there: hearing and speaking have no plan.
func (t *Tx) beyond(model, setting string) (string, error) {
	name, err := t.answersNow(model, setting)
	if err != nil {
		return "", err
	}
	// A sign-in that always pays has no plan that could be used up. If nobody knows who would answer, all count.
	var beyond bool
	err = t.row(`with its as (select paid, at from usage where at>=?1 and result not in (?2,?3) and ?4 in ('',substr(model,1,instr(model,'/')-1)))
		select exists(select 1 from its where paid=?5 and at>=?6) and exists(select 1 from its where paid=?7)`,
		t.now-7*24*time.Hour.Milliseconds(), wire.Hear, wire.Speak, name, wire.Money, t.now-planBack.Milliseconds(), wire.Plan).Scan(&beyond)
	if err != nil || !beyond {
		return "", err
	}
	return "the plan was used up and it would have cost money", nil
}

// answersNow is the provider of a model. Without one it is that of the setting, or else the one in use.
func (t *Tx) answersNow(model, setting string) (name string, err error) {
	if model == "" {
		err = t.row("select coalesce((select value->>'model' from settings where key=?),'')", setting).Scan(&model)
	}
	if err == nil && model == "" {
		err = t.row("select coalesce((select value->>'$' from settings where key=?),'')", wire.InUse).Scan(&name)
		return name, err
	}
	name, _, _ = strings.Cut(model, "/")
	return name, err
}

// works says whether a run still has something to do, also if it only waits to go in.
// A task that its chat took over is part of it, whoever started that.
func (t *Tx) works(id string, waits bool, but string) (busy bool, err error) {
	const its = "(automation=?1 or chat in (select id from sessions where automation=?1 and kind='chat')) and id<>?2"
	err = t.row("select exists(select 1 from sessions where status='running' and "+its+") or ?3 and exists(select 1 from sessions where waits<>'' and "+its+")", id, but, waits).Scan(&busy)
	return
}

// next is the first turn after now, or 0. Times that were missed are not made up for.
func next(a wire.Automation, now int64) int64 {
	if a.Every == 0 || a.At == 0 {
		return 0
	}
	at := after(a.At, a.Every, now)
	for len(a.Days) > 0 && !on(a.Days, at) {
		at = after(at, a.Every, at)
	}
	if a.Until > 0 && at > a.Until {
		return 0
	}
	return at
}

// after gives the first turn that is later than now. Whole days are days on the
// calendar: nine in the morning stays nine when the clocks change.
func after(at, every, now int64) int64 {
	turns := (now-at)/every + 1
	const day = 24 * int64(time.Hour/time.Millisecond)
	if every%day != 0 {
		return at + every*turns
	}
	next := func(n int64) int64 { return time.UnixMilli(at).AddDate(0, 0, int(n*every/day)).UnixMilli() }
	if turns > 1 && next(turns-1) > now {
		return next(turns - 1)
	}
	if next(turns) <= now {
		return next(turns + 1)
	}
	return next(turns)
}

// left looks at the runs that a session was part of, by itself or through a chat, when
// it has stopped or another chat has it now.
func (t *Tx) left(s wire.Session, chat string) error {
	var list string // a task of one run can be with the chat of another
	if err := t.row("select coalesce(group_concat(distinct automation),'') from sessions where id in (?,?) and automation<>''", s.ID, chat).Scan(&list); err != nil {
		return err
	}
	for _, id := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' }) {
		if err := t.ran(id, s); err != nil {
			return err
		}
	}
	return nil
}

// ran looks at the last run of an automation when an agent of one has stopped.
func (t *Tx) ran(id string, s wire.Session) error {
	a, err := scanAutomation(t.row("select body from automations where id=?", id))
	if errors.Is(err, sql.ErrNoRows) || err == nil && s.ID != a.Last && s.Chat != a.Last && a.State != wire.Running {
		return nil
	} else if err != nil {
		return err
	}
	if busy, err := t.works(a.ID, false, ""); err != nil || busy {
		return err
	}
	run, err := scanSession(t.row(sessionCols+" where id=?", a.Last))
	if err != nil {
		return err
	}
	switch {
	case run.Status == wire.Failed:
		return t.ended(a, wire.Failed, run.Error)
	case run.Status == wire.Stopped:
		return t.ended(a, wire.Stopped, "")
	case run.Waits != "":
		return t.ended(a, wire.Question, run.Waits)
	}
	var said string
	if err := t.row("select coalesce((select text from messages where session=? and role=? and text<>'' order by n desc limit 1),'')", run.ID, string(provider.Assistant)).Scan(&said); err != nil {
		return err
	}
	state := wire.News
	if said = strings.TrimSpace(said); said == "" || saysNothing(said) {
		state = wire.Quiet
	}
	if run.Unfinished {
		state = wire.Question
	}
	return t.ended(a, state, said)
}

// ended saves how a run went and tells whoever has to know.
func (t *Tx) ended(a wire.Automation, state, said string) error {
	if len(said) > 1500 {
		said = strings.ToValidUTF8(said[:1500], "") + "…"
	}
	a.State, a.Said = state, said
	if a.After != "" {
		a.Why = "" // why the next run waited for this one
	}
	switch state {
	case wire.Failed:
		if a.Failed++; a.Failed >= mostFailed && lives(a) {
			a.Paused, a.Why = true, fmt.Sprintf("It failed %d times in a row.", a.Failed)
		}
	case wire.Stopped:
	default:
		a.Failed = 0
	}
	if err := t.put(a); err != nil || state == wire.Quiet || state == wire.Stopped {
		return err
	}
	how := map[string]string{wire.Failed: "failed", wire.Question: "needs the person", wire.News: "has news"}[state]
	t.tellings = append(t.tellings, telling{a.Name + " " + how, strings.TrimSpace(said + " " + a.Why)})
	if a.Chat == "" {
		return nil
	}
	text := strings.TrimSpace("The automation "+a.Name+" "+how+". "+a.Why) + "\n" + Quote(said) + "\n(ID " + a.ID
	if a.Last != "" {
		text += ", run " + a.Last
	}
	_, err := t.hear(a.Chat, update, "", text+")", false)
	if err == ErrNotFound {
		return nil
	}
	return err
}
