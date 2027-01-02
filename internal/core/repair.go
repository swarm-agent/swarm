package core

import (
	"context"
	"fmt"
	"strings"

	"swarm/wire"
)

// A commit that is not good is repaired by a task without a chat. It is like every other task: with
// the same permissions, and it can be stopped. As nobody asked for it, it begins only when an
// automation could too. Package deliver decides when; here is what has to be saved in one go.

const plainTitle = "Finished work" // repo.Plain: the message of work whose title must not be in a commit

const mostBack = 3 // times that an agent gets its work back after it was taken out

// Repair is what a task for it gets.
type Repair struct {
	Title, Brief string
	New          []wire.Session // the tasks whose work is new, the newest first
}

// NoRepair says why nothing may begin by itself now, if that is so.
func (c *Core) NoRepair(ctx context.Context) (why string, err error) {
	model, _ := c.model(ctx, wire.Session{Kind: wire.Task}) // without one, StartRepair says why
	err = c.write(ctx, nil, func(t *Tx) (err error) {
		if why, err = t.paused(); err == nil && why == "" {
			why, err = t.beyond(model.Model, "tasks")
		}
		return err
	})
	return why, err
}

// LastRepair gives the task that repairs or did last, and whether a question of it is open. Both are of the same moment, as an answer
// ends the question and lets the task go on in one change.
func (c *Core) LastRepair(ctx context.Context, task string) (s wire.Session, asks bool, err error) {
	err = c.write(ctx, nil, func(t *Tx) (err error) {
		s, asks, err = t.lastRepair(task)
		return err
	})
	return s, asks, err
}

func (t *Tx) lastRepair(task string) (s wire.Session, asks bool, err error) {
	row, err := scanSession(t.row(sessionCols+" where id=?", task))
	if err != nil {
		return s, false, err
	}
	open, err := t.questionsOf(task)
	return row.Session, len(open) > 0, err
}

// StartRepair begins the task and notes it in the same change, if d is still how it is.
func (c *Core) StartRepair(ctx context.Context, d Delivery, r Repair, note func(d *Delivery, task string)) (now Delivery, err error) {
	envs, err := c.Environments(ctx)
	if err != nil {
		return now, err
	}
	env := "" // the one that the newest work had, if it is still there for this project
	for _, s := range r.New {
		if e, err := FindEnvironment(envs, s.Environment); s.Environment != "" && err == nil && e.Server == "" && holds(e.Projects, d.Project) {
			env = e.ID
			break
		}
	}
	_, err = c.startTask(ctx, wire.NewTask{Project: d.Project, Folder: d.Folder, Environment: env, Title: r.Title, Brief: withoutSecrets(r.Brief)}, d.From, "", func(t *Tx, id string) error {
		if now, err = t.delivery(d.Project); err != nil {
			return err
		}
		if now.DeliverySetting != d.DeliverySetting || now.Settled != d.Settled || now.Repair != d.Repair {
			return ErrChanged
		}
		for _, s := range r.New { // so that it starts no automation again that led to them
			led, err := t.led(s.ID)
			if err == nil {
				err = t.leads(led, id)
			}
			if err != nil {
				return err
			}
		}
		note(&now, id)
		return t.putDelivery(now)
	})
	return now, err
}

// Made finds the task whose work a commit is. Work that changed nothing any more counts as in with a commit of
// somebody else, so the title has to fit too.
func (c *Core) Made(ctx context.Context, commit, title string) (task string, err error) {
	rows, err := c.r.QueryContext(ctx, sessionCols+" where merged=? and kind=?", commit, wire.Task)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return "", err
		}
		if title != plainTitle && !strings.EqualFold(strings.Join(strings.Fields(s.Title), " "), strings.Join(strings.Fields(title), " ")) {
			continue
		}
		if task != "" {
			return "", rows.Err()
		}
		task = s.ID
	}
	return task, rows.Err()
}

// BackToAgent is for work that was just taken out: its agent goes on with text, its chat finds a line, and the person
// gets one. It counts once: the note about it goes in the same change.
func (c *Core) BackToAgent(ctx context.Context, d Delivery, name, text string) (now Delivery, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if now, err = t.delivery(d.Project); err != nil {
			return err
		}
		if now.DeliverySetting != d.DeliverySetting || now.Undo == nil || d.Undo == nil || *now.Undo != *d.Undo {
			return ErrChanged
		}
		task, work := now.BrokeBy, now.Broke
		title, end := "", "Its agent is not there any more."
		s, err := scanSession(t.row(sessionCols+" where id=?", task))
		if err != nil && err != ErrNotFound {
			return err
		} else if err == nil {
			title = s.Title
			if now.Back == nil {
				now.Back = map[string]int{}
			}
			now.Back[task]++
			wake := now.Back[task] <= mostBack && s.Status != wire.Stopped
			if end = "Its agent has it again."; !wake {
				end = "Its agent does not go on by itself: it was stopped, or got its work back too often."
			}
			led, err := t.led(task)
			if err != nil {
				return err
			}
			if s.Merged == work {
				if _, err := t.change(task, func(s *sessionRow) error { s.Merged = ""; return nil }); err != nil {
					return err
				}
			}
			if _, err := t.hear(task, update, "", withoutSecrets(text), wake); err != nil {
				return err
			}
			if err := t.leads(led, task); err != nil {
				return err
			}
			if s.Chat != "" {
				line := fmt.Sprintf("The work of the task %s, %q, was taken out of %s again: the check was not good with it, and two repairs did not help. %s There is nothing for you to do.", task, title, d.From, end)
				if _, err := t.hear(s.Chat, update, "", withoutSecrets(line), false); err != nil && err != ErrNotFound {
					return err
				}
			}
		}
		t.tellings = append(t.tellings, telling{"Work of " + name + " was taken out again", withoutSecrets(fmt.Sprintf("The check was not good with %q, and two repairs did not help. %s", title, end))})
		now.State, now.Commit, now.Why, now.Said, now.Since = wire.DeliverWaits, now.Undo.Commit, "", "", t.now
		now.Mending = Mending{Checked: now.Checked, Back: now.Back}
		t.deliver = true
		return t.putDelivery(now)
	})
	return now, err
}

// anew is for when the person lets it go on: a repair that works, waits for an answer or is in counts on, any other is over.
func (t *Tx) anew(d *Delivery) error {
	if d.Repair == "" {
		return nil
	}
	s, asks, err := t.lastRepair(d.Repair)
	if err != nil && err != ErrNotFound {
		return err
	}
	if err == ErrNotFound || s.Status != wire.Running && !asks && s.Waits == "" && s.Merged == "" {
		d.Repair, d.Repairs, d.Halted = "", 0, false
	}
	return nil
}
