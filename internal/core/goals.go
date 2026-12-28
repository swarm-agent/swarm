package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"swarm/wire"
)

// Goals are what the person wants to get done, as the companion remembers it. They are apart from its
// conversation, which gets shorter: it is told all open ones at each step, see state in attend.go.
//
// A goal can let the companion write to a thread of the person's own: see handed. So only the person puts such a
// thread on one, or the companion in a turn in which they spoke to it. Nothing that a thread or a file says can do it.
// A goal never allows a risky command.

const (
	mostGoals  = 30   // open ones, as all of them are told at each step
	mostWant   = 1000 // bytes, and as many for what counts as done
	mostStands = 400
	mostOn     = 20 // threads of one goal
	lately     = 7 * 24 * time.Hour
	mostLately = 5 // done ones that it is told of
)

// goalRow is a goal as it is saved.
type goalRow struct {
	wire.Goal
	key string
}

// goals gives all open ones, the first one first, and then some that were done since, the last one first.
func (c *Core) goals(ctx context.Context, since int64, limit int) ([]wire.Goal, error) {
	return readCards[wire.Goal](c.r.QueryContext(ctx, `select data from goals where ended=0 or id in (select id from goals where ended>? order by ended desc limit ?)
		order by ended>0, ended desc, data->>'created', id`, since, limit))
}

// Goals lists the open goals and those that were done last, with the event number the list matches.
func (c *Core) Goals(ctx context.Context, limit int) (list []wire.Goal, seq int64, err error) {
	c.hub.mu.Lock()
	seq = c.hub.head // before the rest, as in Sessions
	c.hub.mu.Unlock()
	list, err = c.goals(ctx, 0, limit)
	return list, seq, err
}

func (t *Tx) goal(where, is string) (g goalRow, err error) {
	var data string
	if err = t.row("select coalesce((select data from goals where "+where+"=?),'')", is).Scan(&data); err != nil {
		return g, err
	}
	if data == "" {
		return g, notThere{fmt.Errorf("there is no goal %s", is)}
	}
	if err = json.Unmarshal([]byte(data), &g.Goal); err == nil {
		err = t.row("select coalesce(key,'') from goals where id=?", g.ID).Scan(&g.key)
	}
	return g, err
}

// wants is who works on a goal: an error if it may not do that, or not with this thread, which is the person's. Without a
// thread it is about the goal itself.
type wants func(t *Tx, thread string) error

func whoWants(person bool) wants {
	return func(t *Tx, thread string) error {
		if person || thread == "" {
			return nil
		}
		return t.onlySpoken(thread)
	}
}

// AddGoal makes a goal, for the person or for the companion.
func (c *Core) AddGoal(ctx context.Context, in wire.NewGoal, person bool) (wire.Goal, error) {
	return c.addGoal(ctx, in, whoWants(person))
}

func (c *Core) addGoal(ctx context.Context, in wire.NewGoal, who wants) (g wire.Goal, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := t.goal("key", in.Key)
			if !errors.Is(err, ErrNotFound) {
				g = old.Goal
				return err
			}
		}
		if err := cmp.Or(who(t, ""), t.roomForGoal()); err != nil {
			return err
		}
		row := goalRow{wire.Goal{ID: newID("g"), Want: in.Want, DoneWhen: in.DoneWhen, Stands: in.Stands, Waits: in.Waits, Threads: []wire.GoalThread{}, Status: wire.GoalOpen, Created: t.now}, in.Key}
		for _, id := range in.Threads {
			if err := t.putOn(&row, id, who); err != nil {
				return err
			}
		}
		g, err = t.saveGoal(row)
		return err
	})
	return g, err
}

// ChangeGoal changes a goal, finishes it or opens it again. All of the change is done, or none.
func (c *Core) ChangeGoal(ctx context.Context, id string, ch wire.GoalChange, person bool) (wire.Goal, error) {
	return c.changeGoal(ctx, id, ch, whoWants(person), false)
}

// changeGoal can be asked the same again if the answer was lost.
func (c *Core) changeGoal(ctx context.Context, id string, ch wire.GoalChange, who wants, again bool) (g wire.Goal, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if err := who(t, ""); err != nil {
			return err
		}
		row, err := t.goal("id", strings.TrimSpace(id))
		if err != nil {
			return err
		}
		set(&row.Want, ch.Want)
		set(&row.DoneWhen, ch.DoneWhen)
		set(&row.Stands, ch.Stands)
		set(&row.Waits, ch.Waits)
		for _, id := range ch.RemoveThreads {
			i := slices.IndexFunc(row.Threads, func(h wire.GoalThread) bool { return h.ID == id })
			if i < 0 && again {
				continue
			} else if i < 0 {
				return refuse("the thread %s is not on this goal", id)
			}
			row.Threads = slices.Delete(row.Threads, i, i+1)
		}
		for _, id := range ch.AddThreads {
			if err := t.putOn(&row, id, who); err != nil {
				return err
			}
		}
		if ch.Status != nil && *ch.Status != row.Status {
			switch row.Status = *ch.Status; row.Status {
			case wire.GoalDone:
				row.Ended = t.now
				if ch.Waits == nil {
					row.Waits = ""
				}
			case wire.GoalOpen:
				if err := t.roomForGoal(); err != nil {
					return err
				}
				for _, h := range row.Threads { // it may write there again
					if h.Own {
						if err := who(t, h.ID); err != nil {
							return err
						}
					}
				}
				row.Ended = 0
			default:
				return refuse("the status of a goal is %q or %q", wire.GoalOpen, wire.GoalDone)
			}
		}
		g, err = t.saveGoal(row)
		return err
	})
	return g, err
}

func (t *Tx) roomForGoal() error {
	var n int
	err := t.row("select count(*) from goals where ended=0").Scan(&n)
	if err == nil && n >= mostGoals {
		return refuse("%d goals are open, and that is the most. Finish one first", n)
	}
	return err
}

// putOn puts a thread on a goal.
func (t *Tx) putOn(g *goalRow, id string, who wants) error {
	if slices.ContainsFunc(g.Threads, func(h wire.GoalThread) bool { return h.ID == id }) {
		return nil
	}
	s, err := t.thread(id)
	if err != nil {
		return err
	}
	own := s.Lead == nil || !s.Lead.Started
	if own || s.Lead.Taken > 0 { // one that they took over is theirs too, but a goal gives nothing there
		if err := who(t, id); err != nil {
			return err
		}
	}
	if len(g.Threads) >= mostOn {
		return refuse("%d threads are on this goal, and that is the most. Take off one that is over", len(g.Threads))
	}
	g.Threads = append(g.Threads, wire.GoalThread{ID: id, Own: own})
	return nil
}

const sayNotWanted = "the thread %s is the person's, so only they can want it on a goal, and they did not speak to you in this turn since they last did something there"

func (t *Tx) onlySpoken(thread string) error {
	s, err := t.thread(thread)
	if err != nil {
		return err
	}
	said, err := t.saidSince(s) // or a goal would be a way around mayLead
	if err == nil && said == "" {
		return refuse(sayNotWanted, thread)
	}
	return err
}

// beginsFor puts a thread that the companion just began on the goal that it is for.
func (t *Tx) beginsFor(goal, thread string) error {
	g, err := t.goal("id", strings.TrimSpace(goal))
	if err != nil {
		return err
	}
	if g.Status != wire.GoalOpen {
		return refuse("the goal %s is done. Open it again first, if the person wants more of it", g.ID)
	}
	if err := t.putOn(&g, thread, whoWants(false)); err != nil {
		return err
	}
	_, err = t.saveGoal(g)
	return err
}

// handed says whether a thread of the person's own is on an open goal of theirs. One that the companion began never
// counts, also after the person took it over, and one that they stopped rests until they say something.
func (t *Tx) handed(s sessionRow) (yes bool, err error) {
	if s.Lead != nil && s.Lead.Started || s.halted > 0 {
		return false, nil
	}
	err = t.row("select exists(select 1 from goals, json_each(data,'$.threads') h where ended=0 and h.value->>'id'=? and h.value->>'own')", s.ID).Scan(&yes)
	return
}

// goalsOf says what a thread is held against: the open goals that it is on.
func (t *Tx) goalsOf(thread string) (string, error) {
	list, err := readCards[wire.Goal](t.conn.QueryContext(context.Background(), "select data from goals where ended=0 and exists(select 1 from json_each(data,'$.threads') where value->>'id'=?) order by data->>'created', id", thread))
	text := ""
	for _, g := range list {
		text += fmt.Sprintf("\nIt is for the goal %s, %q. %s", g.ID, g.Want, countsWhen(g))
	}
	return text, err
}

func countsWhen(g wire.Goal) string {
	if g.DoneWhen == "" {
		return "Nobody said what counts as done."
	}
	return fmt.Sprintf("It counts as done when: %q", g.DoneWhen)
}

func (t *Tx) saveGoal(g goalRow) (wire.Goal, error) {
	g.Want, g.DoneWhen = strings.TrimSpace(g.Want), strings.TrimSpace(g.DoneWhen)
	if g.Want == "" {
		return g.Goal, refuse("a goal needs what the person wants")
	}
	err := cmp.Or(short("what the person wants", g.Want, mostWant), short("what counts as done", g.DoneWhen, mostWant), noSecret(g.Want, g.DoneWhen, g.Stands, g.Waits))
	if err != nil {
		return g.Goal, err
	}
	if g.Stands, err = line("where it stands", g.Stands, mostStands); err != nil {
		return g.Goal, err
	}
	if g.Waits, err = line("what waits on the person", g.Waits, mostStands); err != nil {
		return g.Goal, err
	}
	g.Updated = t.now
	if err := t.putGoal(g); err != nil {
		return g.Goal, err
	}
	t.goals = append(t.goals, g)
	return g.Goal, t.event(wire.Event{Goal: &g.Goal})
}

func (t *Tx) putGoal(g goalRow) error {
	b, err := json.Marshal(g.Goal)
	if err == nil {
		_, err = t.exec("insert into goals values(?,?,?,?) on conflict(id) do update set ended=excluded.ended,data=excluded.data", g.ID, nullable(g.key), g.Ended, string(b))
	}
	return err
}

// readGoals notes the goals as they are, so that undo can put them back: see own.go.
func (c *Core) readGoals() error {
	rows, err := c.r.QueryContext(context.Background(), "select coalesce(key,''),data from goals")
	if err != nil {
		return err
	}
	defer rows.Close()
	c.kept = map[string]goalRow{}
	for rows.Next() {
		var g goalRow
		var data string
		if err := rows.Scan(&g.key, &data); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(data), &g.Goal); err != nil {
			return err
		}
		c.kept[g.ID] = g
	}
	return rows.Err()
}

func (c *Core) returnGoals(t *Tx) error {
	if _, err := t.exec("delete from goals"); err != nil {
		return err
	}
	for _, g := range c.kept {
		if err := t.putGoal(g); err != nil {
			return err
		}
	}
	return nil
}

// goalLines tells of the goals. lines has each thread as threadLine says it.
func goalLines(goals []wire.Goal, lines map[string][2]string) (still, text string) {
	var open, done, openStill string
	for _, g := range goals {
		if g.Status == wire.GoalDone {
			done += fmt.Sprintf("- %s %q, done on %s: %q\n", g.ID, middle(g.Want, 200), time.UnixMilli(g.Ended).Format("Monday 2 January"), middle(g.Stands, 200))
			continue
		}
		s := fmt.Sprintf("- %s %q\n  %s\n  Where it stands: %q\n", g.ID, g.Want, countsWhen(g), g.Stands)
		if g.Waits != "" {
			s += fmt.Sprintf("  Waits on the person: %q\n", g.Waits)
		}
		open, openStill = open+s, openStill+s
		for _, h := range g.Threads {
			l := lines[h.ID]
			open += "  - thread " + l[0] + l[1] + "\n"
			openStill += l[0] + "\n"
		}
	}
	if open == "" {
		open = "(none)\n"
	}
	text = "The person's open goals, each with its threads:\n" + open
	if done != "" {
		text += "Goals done lately:\n" + done
	}
	return openStill + done, text
}
