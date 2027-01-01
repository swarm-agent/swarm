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
// project's branch (see arrivals.go). All of its runs go on in one thread, the one in which it was
// made: each is a turn there, or with a project a task of that thread. So the thread has
// all runs and what came of them. The person hears only if there is something to know.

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
	if _, err := t.exec("insert into automations values(?,?,?) on conflict(id) do update set at=excluded.at,body=excluded.body", a.ID, dueAt(a), string(body)); err != nil {
		return err
	}
	return t.event(wire.Event{Automation: &a})
}

// dueAt is when the bell looks at an automation, or 0. One that the person wants comes before all others.
func dueAt(a wire.Automation) int64 {
	switch {
	case a.Soon:
		return 1
	case a.Paused:
		return 0
	}
	return a.At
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

// Runs lists the newest agents that runs of an automation started, and of older runs also the chats that they were.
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
// that goes in from now on. by is there if the person had it made through the companion.
func (c *Core) CreateAutomation(ctx context.Context, in wire.Automation, by *wire.Through) (a wire.Automation, err error) {
	if in.Look != nil {
		return a, refuse("only a thread can wait for something, with its tool wait_for")
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		a = wire.Automation{ID: newID("a"), Name: in.Name, Note: in.Note, Chat: in.Chat, Project: in.Project, Folder: in.Folder, Environment: in.Environment,
			After: in.After, Wait: in.Wait, At: in.At, Every: in.Every, Days: slices.Clone(in.Days), Until: in.Until, Most: in.Most, Created: t.now, Made: by}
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
			case o.Look != nil: // these have limits of their own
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
// clock take the place of each other. by is as in CreateAutomation.
func (c *Core) ChangeAutomation(ctx context.Context, id string, ch wire.AutomationChange, by *wire.Through) (a wire.Automation, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if a, err = t.automation(id); err != nil {
			return err
		}
		if a.Look != nil {
			return refuse(onlyEnds)
		}
		if by != nil {
			a.Changed = by
		}
		was, wait, at, paused := a.After, a.Wait, a.At, a.Paused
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
		case paused && !a.Paused && a.At > 0 && a.At <= t.now: // it was paused when its time came
			a.At = next(a, t.now)
		}
		if !lives(a) && !a.Paused && (ch.Paused != nil || ch.Every != nil || ch.Days != nil) {
			return refuse("it has ended: say when it runs again")
		}
		if ch.Paused != nil {
			a.Why, a.Failed, a.Soon = "", 0, false
		}
		if _, err := scanSession(t.row(sessionCols+" where id=?", a.Chat)); err == ErrNotFound {
			a.Chat = "" // its next run gets a new one
		} else if err != nil {
			return err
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

// DeleteAutomation removes one. Its runs stay, and one that works goes on. by is the thread that does it, or empty for the person.
func (c *Core) DeleteAutomation(ctx context.Context, id, by string) (a wire.Automation, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if a, err = t.automation(id); err != nil {
			return err
		}
		if err := t.dropAutomation(id); err != nil || a.Look == nil || a.Chat == by {
			return err
		}
		return t.unwaited(a, by == "")
	})
	return a, err
}

// RunAutomation starts a run now, also of one that is paused, or once its thread is idle. Its next time stays.
func (c *Core) RunAutomation(ctx context.Context, id string) (a wire.Automation, err error) {
	if _, err := c.fire(ctx, id, 0); err != nil {
		return a, err
	}
	c.rouse() // if it waits, its thread can be idle by now
	a, err = scanAutomation(c.r.QueryRowContext(ctx, "select body from automations where id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = noAutomation(id)
	}
	return a, err
}

// forgetWanted takes back the runs that the person wanted and that still wait for their threads.
func (c *Core) forgetWanted(ctx context.Context) error {
	return c.write(ctx, nil, func(t *Tx) error {
		autos, err := automations(t.conn.QueryContext(context.Background(), "select body from automations where body->>'soon'"))
		if err != nil {
			return err
		}
		for _, a := range autos {
			a.Soon, a.Why = false, ""
			if err := t.put(a); err != nil {
				return err
			}
		}
		return nil
	})
}

func (c *Core) rouse() {
	select {
	case c.bell <- struct{}{}:
	default:
	}
}

// ring starts what is due, until Swarm ends.
func (c *Core) ring() {
	held := []string{} // those that have to wait, so it looks past them
	for {
		wait := lookAgain
		var id string
		var due int64
		var looks bool
		but, err := json.Marshal(held)
		if err == nil {
			err = c.r.QueryRow("select id,at,body->>'look' is not null from automations where at>0 and id not in (select value from json_each(?)) order by at limit 1", string(but)).Scan(&id, &due, &looks)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			err = nil
		case err == nil:
			if wait = min(wait, time.Until(time.UnixMilli(due))); wait <= 0 {
				var waits bool
				start := c.fire
				if looks {
					start = c.lookOut
				}
				if waits, err = start(context.Background(), id, due); waits {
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
// happens. Starting a task looks at Git, which must not hold up other writes. If the
// run has to wait, it says so, and the turn stays.
func (c *Core) fire(ctx context.Context, id string, due int64) (waits bool, err error) {
	var a wire.Automation
	var in arrived
	ready, homeless := false, false
	err = c.write(ctx, nil, func(t *Tx) (err error) {
		ready, homeless, waits = false, false, false
		if a, err = t.automation(id); err != nil {
			return err
		}
		if a.Look != nil {
			return refuse(onlyEnds)
		}
		if due > 0 && dueAt(a) != due {
			return nil
		}
		why, busy, err := t.hinders(a, due == 0 || a.Soon, "")
		switch {
		case err != nil:
			return err
		case why != "" && due == 0 && !busy:
			return refuse("%s", why)
		case why != "" && (busy || a.Soon || a.After != ""):
			waits = true
			why, soon := "The next run waits: "+why, a.Soon || due == 0
			if a.Why == why && a.Soon == soon {
				return nil
			}
			a.Why, a.Soon = why, soon
			return t.put(a)
		case why != "":
			a.Why, a.At = "It left out "+time.UnixMilli(due).Format("Monday 15:04")+": "+why, next(a, t.now)
			return t.put(a)
		}
		if _, err := scanSession(t.row(sessionCols+" where id=?", a.Chat)); err == ErrNotFound {
			homeless = true
			return nil
		} else if err != nil {
			return err
		}
		if in, err = t.arrived(a); err != nil {
			return err
		}
		if a.Project != "" {
			ready = true
			return nil
		}
		if _, err := t.hear(a.Chat, update, "", "The automation "+a.Name+" began. "+brief(a, in)+"\n(ID "+a.ID+")", true); err != nil {
			return err
		}
		if err := t.leads(append(in.led, a.ID), a.Chat); err != nil {
			return err
		}
		if err := t.begins(&a, &in); err != nil {
			return err
		}
		a.Last, a.State, a.Said = "", wire.Running, ""
		return t.put(a)
	})
	if err != nil || !ready && !homeless {
		return waits, err
	}
	if homeless {
		if err = c.house(ctx, a); err == nil {
			return c.fire(ctx, id, due)
		}
	} else {
		_, err = c.startTask(ctx, wire.NewTask{Chat: a.Chat, Project: a.Project, Folder: a.Folder, Environment: a.Environment, Title: a.Name, Brief: "This is a run of the automation \"" + a.Name + "\". " + brief(a, in)}, "", a.ID, func(t *Tx, run string) error {
			now, err := t.automation(id)
			if err != nil {
				return err
			}
			if due > 0 && dueAt(now) != due {
				return errOver
			}
			if why, busy, err := t.hinders(now, due == 0 || now.Soon, run); err != nil || why != "" && due == 0 && !busy {
				return errors.Join(err, refuse("%s", why))
			} else if why != "" {
				return errOver
			}
			if err := t.begins(&now, &in); err != nil {
				return err
			}
			now.Last, now.State = run, wire.Running
			if err := t.put(now); err != nil {
				return err
			}
			if _, err := t.hear(now.Chat, update, "", "The automation "+now.Name+" began. It started by itself, as the task "+run+", and its end stands here too. (ID "+id+")", false); err != nil {
				return err
			}
			return t.leads(append(in.led, id), run)
		})
	}
	var no Refused
	if errors.Is(err, errOver) {
		if due == 0 { // its thread began something just now
			return c.fire(ctx, id, due)
		}
		return false, nil
	} else if due == 0 || !errors.As(err, &no) && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	why := err.Error()
	return false, c.write(ctx, nil, func(t *Tx) error { // it cannot start, for example without its folder
		now, err := t.automation(id)
		if err != nil || dueAt(now) != due {
			return nil
		}
		if err := t.begins(&now, nil); err != nil {
			return err
		}
		now.Last = ""
		return t.ended(now, wire.Failed, why)
	})
}

// house makes the thread of an automation that has none, for this run and all later ones.
func (c *Core) house(ctx context.Context, a wire.Automation) error {
	_, err := c.create(ctx, wire.NewSession{Kind: wire.Chat, Title: a.Name}, func(t *Tx, chat string) error {
		now, err := t.automation(a.ID)
		if err != nil {
			return err
		}
		if now.Chat != a.Chat {
			return errOver
		}
		now.Chat = chat
		return t.put(now)
	})
	return err
}

// brief is what a run is told. The app shows only the lines that are quoted. A run in its own thread sees there what
// the last one ended with.
func brief(a wire.Automation, in arrived) string {
	s := "It started by itself, and the person is not here. What to do:\n" + Quote(a.Note) + in.text
	if a.Said != "" && a.Project != "" {
		s += "\n\nThe last run, " + time.UnixMilli(a.LastAt).Format("Monday 2 January 15:04") + ", ended with this. Do not repeat what is already done or known:\n" + Quote(a.Said)
	}
	return s + "\n\nEnd with what the person has to know, in three short sentences at most. " + ifNothing
}

// begins notes that a run begins, and when the next one does. The run was told what had
// arrived, unless it could not start.
func (t *Tx) begins(a *wire.Automation, in *arrived) error {
	if day := time.UnixMilli(t.now).Format(time.DateOnly); a.Day != day {
		a.Day, a.Today = day, 0
	}
	a.Runs, a.Today, a.LastAt, a.Why, a.Soon = a.Runs+1, a.Today+1, t.now, "", false
	if a.At <= t.now { // also if the person started it while that one waited
		a.At = next(*a, t.now)
	}
	if a.After == "" || in == nil {
		return nil
	}
	return t.tellsOf(a, in.last)
}

// hinders says why a run cannot begin now, and whether that is only because its thread is busy. The run itself may
// be there already.
func (t *Tx) hinders(a wire.Automation, wanted bool, run string) (why string, busy bool, err error) {
	chat, err := scanSession(t.row(sessionCols+" where id=?", a.Chat))
	if err != nil && err != ErrNotFound {
		return "", false, err
	}
	if chat.Status == wire.Running {
		return "its thread is busy", true, nil
	}
	if chat.Kind == wire.Companion && chat.Status == wire.Stopped { // only the person lets it go on
		return "the person stopped the companion", true, nil
	}
	if works, err := t.works(a, true, run); err != nil || works {
		return "the run before was not finished", false, err
	}
	if wanted {
		return "", false, nil
	}
	if why, err := t.paused(); err != nil || why != "" {
		return why, false, err
	}
	if a.Most > 0 && a.Today >= a.Most && a.Day == time.UnixMilli(t.now).Format(time.DateOnly) {
		return "it reached its limit of runs for the day", false, nil
	}
	model, setting := chat.ownModel(), "orchestrator"
	if a.Project != "" {
		model, setting = "", "tasks"
	}
	why, err = t.beyond(model, setting)
	return why, false, err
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

// answersNow is the provider of a model. Without one it is that of the setting, or else the one in use. Agents without a setting
// go with the threads: see agentModel.
func (t *Tx) answersNow(model, setting string) (name string, err error) {
	if model == "" {
		err = t.row("select coalesce((select value->>'model' from settings where key in (?,'orchestrator') and value->>'model'<>'' order by key desc limit 1),'')", setting).Scan(&model)
	}
	if err == nil && model == "" {
		err = t.row("select coalesce((select value->>'$' from settings where key=?),'')", wire.InUse).Scan(&name)
		return name, err
	}
	name, _, _ = strings.Cut(model, "/")
	return name, err
}

// works says whether a run still has something to do, also if it only waits to go in.
// Tasks that it started are part of it wherever they are now, and so are those of its thread
// that it led to go on. Before runs went on in one thread, each could be a chat of its own.
func (t *Tx) works(a wire.Automation, waits bool, but string) (busy bool, err error) {
	const its = "(automation=?1 or chat in (select id from sessions where automation=?1 and kind='chat') or ?4<>'' and chat=?4 and kind='task' and automation='' and instr(led,?1)>0) and id<>?2"
	err = t.row("select exists(select 1 from sessions where status='running' and "+its+") or ?3 and exists(select 1 from sessions where waits<>'' and "+its+")", a.ID, but, waits, a.Chat).Scan(&busy)
	return
}

// runOf is the automation whose run a chat works on now, if there is one.
func (t *Tx) runOf(chat wire.Session) (id string, err error) {
	if chat.Status != wire.Running {
		return "", nil
	}
	err = t.row(`select coalesce((select a.id from automations a, sessions s where s.id=?1 and a.body->>'chat'=?1 and a.body->>'state'=?2 and instr(s.led,a.id)>0
		order by a.body->>'last_at' desc limit 1),'')`, chat.ID, wire.Running).Scan(&id)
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
	if err := t.row(`select coalesce(group_concat(id),'') from (select automation id from sessions where id in (?1,?2) and automation<>''
		union select id from automations where body->>'state'=?3 and body->>'chat' in (?1,?2))`, s.ID, chat, wire.Running).Scan(&list); err != nil {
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
	if errors.Is(err, sql.ErrNoRows) || err == nil && a.State != wire.Running && (a.Last == "" || s.ID != a.Last && s.Chat != a.Last) {
		return nil
	} else if err != nil {
		return err
	}
	busy, err := t.works(a, false, "")
	if err != nil {
		return err
	}
	if a.Last == "" {
		return t.ranHere(a, s, busy)
	}
	if busy {
		return nil
	}
	run, err := scanSession(t.row(sessionCols+" where id=?", a.Last))
	if err != nil {
		return err
	}
	said, err := t.lastSaid(run.ID, 0)
	if err != nil {
		return err
	}
	return t.came(a, run.Session, said)
}

// ranHere is ran for a run that is turns of its thread: the one that began it, and those that its tasks woke. The
// person can have turns of their own between them, and what is said there is not of the run.
func (t *Tx) ranHere(a wire.Automation, s wire.Session, busy bool) error {
	chat, err := scanSession(t.row(sessionCols+" where id=?", a.Chat))
	if err == ErrNotFound {
		return t.ended(a, wire.Stopped, "")
	} else if err != nil {
		return err
	}
	led, err := t.led(a.Chat)
	if err != nil {
		return err
	}
	if !slices.Contains(led, a.ID) {
		if busy {
			return nil
		}
		return t.came(a, wire.Session{}, a.Said)
	}
	if chat.Status == wire.Running {
		return nil
	}
	said, err := t.lastSaid(a.Chat, a.LastAt)
	if err != nil {
		return err
	}
	if busy { // kept, because the thread can say something else before its tasks have ended
		if a.Said = inShort(said); s.ID != a.Chat {
			return nil
		}
		return t.put(a)
	}
	return t.came(a, chat.Session, said)
}

// lastSaid is the last thing that an agent said after a moment.
func (t *Tx) lastSaid(session string, at int64) (said string, err error) {
	err = t.row("select coalesce((select text from messages where session=? and role=? and text<>'' and at>=? order by n desc limit 1),'')", session, string(provider.Assistant), at).Scan(&said)
	return strings.TrimSpace(said), err
}

// came says what came of a run, from how its session is and what it said last.
func (t *Tx) came(a wire.Automation, run wire.Session, said string) error {
	switch {
	case run.Status == wire.Failed:
		return t.ended(a, wire.Failed, run.Error)
	case run.Status == wire.Stopped:
		return t.ended(a, wire.Stopped, "")
	}
	if asks, err := questionRows(t.conn, "ended=0 and (asker=?1 or thread=?1) and data->>'offer' is null order by data->>'created', id", run.ID); err != nil {
		return err
	} else if len(asks) > 0 {
		return t.ended(a, wire.NeedsPerson, asks[0].Text)
	}
	switch {
	case run.Waits != "":
		return t.ended(a, wire.NeedsPerson, run.Waits)
	case run.Unfinished:
		return t.ended(a, wire.NeedsPerson, said)
	case said == "" || saysNothing(said):
		return t.ended(a, wire.Quiet, said)
	}
	return t.ended(a, wire.News, said)
}

func inShort(said string) string {
	if len(said) > 1500 {
		said = strings.ToValidUTF8(said[:1500], "") + "…"
	}
	return said
}

// ended saves how a run went and tells whoever has to know. Its thread always has it.
func (t *Tx) ended(a wire.Automation, state, said string) error {
	said = inShort(said)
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
	if err := t.put(a); err != nil {
		return err
	}
	how := map[string]string{wire.Failed: "failed", wire.NeedsPerson: "needs the person", wire.News: "has news", wire.Quiet: "has nothing to report", wire.Stopped: "was stopped"}[state]
	if state != wire.Quiet && state != wire.Stopped {
		t.tellings = append(t.tellings, telling{a.Name + " " + how, strings.TrimSpace(said + " " + a.Why)})
	}
	if a.Chat == "" || a.Last == "" && state != wire.Failed { // what a turn of the thread said is there
		return nil
	}
	if a.Last != "" && a.Why == "" {
		if told, err := t.steered(a.Last, a.Chat); err != nil || told {
			return err
		}
	}
	text := strings.TrimSpace("The automation " + a.Name + " " + how + ". " + a.Why)
	if state != wire.Quiet && said != "" {
		text += "\n" + Quote(said)
	}
	text += "\n(ID " + a.ID
	if a.Last != "" {
		text += ", run " + a.Last
	}
	_, err := t.hear(a.Chat, update, "", text+")", false)
	if err == ErrNotFound {
		return nil
	}
	return err
}

// steered says whether a task of this chat was sent more than its brief. Whoever did that hears of its end like of
// any task, also if it is a run. Otherwise a line of the automation is enough, which wakes nobody.
func (t *Tx) steered(task, chat string) (yes bool, err error) {
	err = t.row("select exists(select 1 from sessions where id=?1 and chat=?2) and (select count(*) from messages where session=?1 and role=?3)>1", task, chat, string(provider.User)).Scan(&yes)
	return
}

// reports says whether the end of a task is told to its chat as that of a run.
func (t *Tx) reports(s wire.Session) (yes bool, err error) {
	if err = t.row("select exists(select 1 from automations where id=? and body->>'last'=? and body->>'chat'=?)", s.Automation, s.ID, s.Chat).Scan(&yes); err != nil || !yes {
		return false, err
	}
	told, err := t.steered(s.ID, s.Chat)
	return !told, err
}
