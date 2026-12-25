package core

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"swarm/wire"
)

// Work that went into a project's branch can start an automation. It is noted in the
// same change that says that the work is in, and taken off in the one that begins the
// run that is told of it. So it counts once, whatever happens.
//
// Its own work never starts an automation again. For that, each session knows which
// automations led to what it does: a run is led by its own and by those that led to the
// work it began for, a task by those of the chat that starts, messages or merges it, and
// a turn of a chat by those of whatever began it. When the person begins the turn, that
// is none. So it is with a task whose work is in, or that has none, unless a run started it.

const (
	quiet    = 2 * time.Minute // without more work before a run begins, if nobody says another time
	longest  = 5               // times that, and a run begins although more goes in
	mostWait = time.Hour
	mostTold = 100 // pieces of work that a run is told one by one
)

// arrives notes work that is in for the automations that start after it. Paused ones
// too: they have it when they go on.
func (t *Tx) arrives(s wire.Session) error {
	if s.Project == "" {
		return nil
	}
	autos, err := automations(t.conn.QueryContext(context.Background(), "select body from automations where json_extract(body,'$.after')=?", s.Project))
	if err != nil || len(autos) == 0 {
		return err
	}
	all, err := t.projects()
	if err != nil {
		return err
	}
	if p, err := FindProject(all, s.Project); err != nil || p.Into != "" && p.Into != s.Into {
		return nil // the project is gone, or another branch is the one that counts now
	}
	led, err := t.led(s.ID)
	if err != nil {
		return err
	}
	what := fmt.Sprintf("%s (task %s, commit %s in %s of %s)", cmp.Or(s.Title, "without a title"), s.ID, s.Merged, s.Into, s.Repo)
	for _, a := range autos {
		if slices.Contains(led, a.ID) {
			continue
		}
		if _, err := t.exec("insert into arrivals(automation,at,what,led) values(?,?,?,?)", a.ID, t.now, what, strings.Join(led, " ")); err != nil {
			return err
		}
		a.New++
		if a.At, err = t.when(a); err != nil {
			return err
		}
		if err := t.put(a); err != nil {
			return err
		}
		t.rouse = true
	}
	return nil
}

// when says when the run for the work that is there begins.
func (t *Tx) when(a wire.Automation) (int64, error) {
	var first, last int64 // the first of those since the last run began
	err := t.row("select coalesce(min(case when at>? then at end),max(at)),max(at) from arrivals where automation=?", a.LastAt, a.ID).Scan(&first, &last)
	return min(last+a.Wait, first+longest*a.Wait), err
}

// arrived is the work that a run is told of.
type arrived struct {
	text string
	last int64 // the number of the newest
	led  []string
}

func (t *Tx) arrived(a wire.Automation) (in arrived, err error) {
	if a.After == "" {
		return in, nil
	}
	rows, err := t.conn.QueryContext(context.Background(), "select n,what,led from arrivals where automation=? order by n", a.ID)
	if err != nil {
		return in, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var what, led string
		if err := rows.Scan(&in.last, &what, &led); err != nil {
			return in, err
		}
		list = append(list, what)
		in.led = join(in.led, strings.Fields(led))
	}
	if len(list) == 0 {
		in.text = "\n\nNo work went in that an earlier run was not told of: the person started this one."
		return in, rows.Err()
	}
	in.text = "\n\nIt starts after work went into the branch of a project. This is in, and no run was told of it before, the newest last:\n"
	if n := len(list) - mostTold; n > 0 {
		list = append([]string{fmt.Sprintf("(%d older ones are left out)", n)}, list[n:]...)
	}
	in.text += Quote("- " + strings.Join(list, "\n- "))
	return in, rows.Err()
}

// tellsOf takes off the work up to a number. What came in while the run was starting is
// for the next one.
func (t *Tx) tellsOf(a *wire.Automation, last int64) error {
	if _, err := t.exec("delete from arrivals where automation=? and n<=?", a.ID, last); err != nil {
		return err
	}
	if a.After == "" { // it goes by the clock now
		a.New = 0
		return nil
	}
	a.At = 0
	err := t.row("select count(*) from arrivals where automation=?", a.ID).Scan(&a.New)
	if a.New > 0 {
		a.At = t.now + a.Wait
	}
	return err
}

// still says whether tasks work that an automation led its chat to.
func (t *Tx) still(a wire.Automation) (busy bool, err error) {
	err = t.row("select exists(select 1 from sessions where (status='running' or waits<>'') and kind='task' and chat=? and instr(led,?)>0)", a.Chat, a.ID).Scan(&busy)
	return
}

// led names the automations that led to what a session does.
func (t *Tx) led(session string) ([]string, error) {
	var list string
	err := t.row("select coalesce((select led from sessions where id=?),'')", session).Scan(&list)
	return strings.Fields(list), err
}

func (t *Tx) leads(by []string, session string) error {
	now, err := t.led(session)
	if err != nil {
		return err
	}
	if all := join(now, by); len(all) > len(now) {
		_, err = t.exec("update sessions set led=? where id=?", strings.Join(all, " "), session)
	}
	return err
}

// leadOn is for when one session makes another one work: what led to the first led to
// the second too. A chat that has ended its turn does nothing itself.
func (t *Tx) leadOn(from, to string) error {
	if from == "" {
		return nil
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", from))
	if err != nil || s.Kind == wire.Chat && s.Status != wire.Running && s.Automation == "" {
		return err
	}
	led, err := t.led(from)
	if err != nil {
		return err
	}
	return t.leads(led, to)
}

func join(list, more []string) []string {
	for _, s := range more {
		if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}
