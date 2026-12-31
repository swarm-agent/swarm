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

	"swarm/internal/provider"
	"swarm/wire"
)

// Desk gives a chat with the Orchestrator its tools and tells it what it has to
// know. The core knows nothing about either.
type Desk interface {
	Open(ctx context.Context, c *Core, chat wire.Session) (Bench, error)
	// Elsewhere tells the companion how things are on other computers, or on only one of them. It is empty if there are none,
	// and never waits.
	Elsewhere(only string) string
	// Servers says how each MCP server on this computer is. It changes when the companion has to know, and never waits.
	Servers() string
	// Seen says for each of them how far it is known, as the person speaks now: see Word. It is empty if there are none.
	Seen() string
	// Others gives the ID and the name of those that answer now, and Said asks one what the person wrote there: see learn.go.
	Others() [][2]string
	// Marks are the settings of threads there: see wire.Archived.
	Marks() map[string]bool
	Said(ctx context.Context, computer string, in wire.SaidAsked) (wire.Said, error)
}

// StartTask makes a task and starts its agent. Both are saved in one go, so a
// crash leaves no task without its brief.
func (c *Core) StartTask(ctx context.Context, in wire.NewTask) (wire.Session, error) {
	return c.startTask(ctx, in, "", "", nil)
}

// startTask is like create. With goal, the work goes into that branch and not into the one of the project.
func (c *Core) startTask(ctx context.Context, in wire.NewTask, goal, automation string, also func(*Tx, string) error) (s wire.Session, err error) {
	if strings.TrimSpace(in.Brief) == "" {
		return s, refuse("the task has no brief")
	}
	if in.Minutes < 0 || in.Minutes > mostMinutes {
		return s, refuse("minutes is from 1 to %d, or 0 for the usual %d", mostMinutes, usualMinutes)
	}
	if err := noSecret(in.Title, in.Brief); err != nil {
		return s, err
	}
	all, err := c.Projects(ctx)
	if err != nil {
		return s, err
	}
	p, err := FindProject(all, in.Project)
	if err != nil {
		return s, err
	}
	folder := in.Folder
	if folder == "" {
		if len(p.Folders) != 1 {
			return s, refuse("%s has several folders, and a task works in one of them. Name it: %s", p.Name, strings.Join(p.Folders, ", "))
		}
		folder = p.Folders[0]
	}
	top, base, into, err := c.workshop.Check(ctx, folder, cmp.Or(goal, p.Into))
	if err != nil {
		return s, Refused{err}
	}
	if !slices.Contains(p.Folders, top) {
		return s, refuse("%s is not a folder of %s. It has: %s", top, p.Name, strings.Join(p.Folders, ", "))
	}
	env := ""
	if in.Environment != "" {
		envs, err := c.Environments(ctx)
		if err != nil {
			return s, err
		}
		e, err := FindEnvironment(envs, in.Environment)
		if err != nil {
			return s, err
		}
		if e.Server != "" {
			return s, refuse("the environment %s is on %s, and tasks cannot run on other computers yet", e.Name, e.Server)
		}
		if !holds(e.Projects, p.ID) {
			return s, refuse("the environment %s does not belong to the project %s", e.Name, p.Name)
		}
		env = e.ID
	}
	model := wire.Agent{Model: in.Model, Effort: in.Effort}
	if model.Model == "" {
		if model, err = c.taskModel(ctx, in.Chat); err != nil {
			return s, err
		}
		if in.Effort != "" {
			model.Effort = in.Effort
		}
	}
	if err := c.providers.Check(model.Model); err != nil {
		return s, Refused{err}
	}
	var files []wire.Sent
	if in.Asked {
		if files, err = c.sentWith(ctx, in.Chat); err != nil {
			return s, err
		}
	}
	title := titled(in.Title)
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := scanSession(t.row(sessionCols+" where key=?", in.Key))
			if err != ErrNotFound {
				s = old.Session
				return err
			}
		}
		if in.Chat != "" {
			chat, err := scanSession(t.row(sessionCols+" where id=?", in.Chat))
			if err != nil {
				return err
			}
			if !talks(chat.Kind) {
				return refuse("%s is not a chat", in.Chat)
			}
			if automation == "" {
				automation = chat.Automation // its run works with this task
			}
			if automation == "" {
				if automation, err = t.runOf(chat.Session); err != nil {
					return err
				}
			}
		}
		id := newID("t")
		if err := t.newSession(wire.Session{ID: id, Kind: wire.Task, Title: title, Model: model.Model, Effort: model.Effort, Repo: top, Into: into,
			Chat: in.Chat, Project: p.ID, Environment: env, Automation: automation, Minutes: cmp.Or(in.Minutes, usualMinutes)}, in.Key, base); err != nil {
			return err
		}
		if _, err := t.hearAs(wire.Message{Session: id, Role: string(provider.User), Text: in.Brief, Files: files}, "", true); err != nil {
			return err
		}
		if err := t.leadOn(in.Chat, id); err != nil {
			return err
		}
		if also != nil {
			if err := also(t, id); err != nil {
				return err
			}
		}
		now, err := scanSession(t.row(sessionCols+" where id=?", id))
		s = now.Session
		return err
	})
	return s, err
}

func (c *Core) taskModel(ctx context.Context, chat string) (a wire.Agent, err error) {
	if a, err = c.agent(ctx, "tasks"); err != nil || a.Model != "" {
		return a, err
	}
	if chat == "" {
		return c.recommended(ctx, "tasks")
	}
	s, err := c.Session(ctx, chat)
	if err != nil {
		return a, err
	}
	if a = (wire.Agent{Model: s.Model, Effort: s.Effort}); a.Model == "" { // the companion before its first step
		return c.recommended(ctx, "tasks")
	}
	// Who chose another model than the recommended one for the chat wants it for its
	// tasks too.
	names := c.providers.Names(ctx, a.Model)
	for _, p := range c.providers.Status(ctx) {
		lead := p.Recommended["orchestrator"]
		if best, ok := p.Recommended["tasks"]; ok && a.Effort == lead.Effort && slices.Contains(names, lead.Model) {
			return best, nil
		}
	}
	return a, nil
}

// agent reads one of the two settings that choose a model.
func (c *Core) agent(ctx context.Context, key string) (a wire.Agent, err error) {
	list, err := c.Settings(ctx)
	if err != nil {
		return a, err
	}
	for _, s := range list {
		if s.Key == key {
			if err := json.Unmarshal(s.Value, &a); err != nil {
				return a, refuse("the setting %q cannot be read: %v", key, err)
			}
		}
	}
	return a, nil
}

// Tasks lists the tasks of one chat, or of all with an empty chat, newest first.
func (c *Core) Tasks(ctx context.Context, chat string, limit int) ([]wire.Session, error) {
	q, args := sessionCols+" where kind='task'", []any{}
	if chat != "" {
		q, args = q+" and chat=?", append(args, chat)
	}
	rows, err := c.r.QueryContext(ctx, q+" order by updated desc,id limit ?", append(args, limit)...)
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

// TakeTasks gives tasks to another chat, which hears about them from then on. The
// chats that had them get a line, but do not wake up for it.
func (c *Core) TakeTasks(ctx context.Context, chat string, ids []string) (list []wire.Session, err error) {
	if len(ids) == 0 {
		return nil, refuse("name the tasks")
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		list = nil
		to, err := scanSession(t.row(sessionCols+" where id=?", chat))
		if err != nil {
			return err
		}
		if !talks(to.Kind) {
			return refuse("%s is not a chat", chat)
		}
		for _, id := range ids {
			before := ""
			s, err := t.change(id, func(s *sessionRow) error {
				if s.Kind != wire.Task {
					return refuse("%s is not a task", id)
				}
				before, s.Chat = s.Chat, chat
				return nil
			})
			if errors.Is(err, ErrNotFound) {
				return notThere{fmt.Errorf("there is no task %s", id)}
			} else if err != nil {
				return err
			}
			list = append(list, s)
			if before != chat {
				if err := t.moves(s, to.Session); err != nil {
					return err
				}
			}
			if before != "" && before != chat {
				if _, err := t.hear(before, update, "", fmt.Sprintf("The chat %q took over the task %s, %q. You no longer hear about it.", to.Title, id, s.Title), false); err != nil && err != ErrNotFound {
					return err
				}
				if err := t.left(s, before); err != nil { // the run may have waited only for this
					return err
				}
			}
		}
		return nil
	})
	return list, err
}

// update is the role of a message that Swarm itself writes into a chat.
const update = wire.Update

const mostReport = 6000 // bytes of a task's last words that its chat gets

// tell lets the chat of a task know that the task has ended. It is part of the
// change that ends the task, so neither a crash nor a busy chat can lose it. One
// that the person stopped is only noted, for when the chat works again.
func (t *Tx) tell(s sessionRow) error {
	if s.Automation != "" {
		if yes, err := t.reports(s.Session); err != nil || yes { // see ended
			return err
		}
	}
	// What it said before it was sent back is no report about what it did since. If it
	// had to settle something, there is one from before that and one from after.
	var report string
	if err := t.row(`with last as (select n,text,calls from messages where session=?1 and role='assistant' and text<>''
		and n>(select max(n) from messages where session=?1 and role='user'))
		select coalesce((select group_concat(text,char(10,10)) from (select text from last where calls='' or n=(select max(n) from last) order by n)),'')`, s.ID).Scan(&report); err != nil {
		return err
	}
	how, wake := "ended", s.Status != wire.Stopped
	switch s.Status {
	case wire.Idle:
		if s.Unfinished {
			how = "ended without finishing"
			if asks, err := t.questionsOf(s.ID); err != nil {
				return err
			} else if len(asks) > 0 { // that question was told, and its answer lets the task go on
				how, wake = "done what it can until its question is answered, and goes on then", false
			} else if waits, err := t.awaitsBrowser(&s); err != nil {
				return err
			} else if waits { // the chat can have to tell the person to open Chrome
				how = "done what it can until the person answers, in their Chrome, whether it may be used, and goes on by itself then"
			}
		}
	case wire.Failed:
		how = "failed (" + strings.Join(strings.Fields(s.Error), " ") + ")"
	case wire.Stopped:
		if how = "been stopped by the person"; s.ledTo {
			how = "been stopped by the companion"
		}
	}
	news := fmt.Sprintf("The task %s, %q, has %s. %s", s.ID, s.Title, how, Where(s.Session))
	if s.Status != wire.Stopped { // what it said halfway is no report, and many can be stopped at once
		if report = tail(report); report == "" {
			report = "(none)"
		}
		news += "\n\nIts report:\n" + Quote(report)
	}
	_, err := t.hear(s.Chat, update, "", news, wake)
	if err == ErrNotFound {
		return nil
	} else if err != nil || !wake {
		return err
	}
	return t.leadOn(s.ID, s.Chat)
}

// Where says where the work of a task is.
func Where(s wire.Session) string {
	branch := "Its work is on the branch " + s.Branch
	switch {
	case s.Merged != "":
		return "Its work is in " + s.Into + "."
	case s.Branch == "":
		return "It has changed nothing."
	case s.Into == "":
		return branch + ", because no branch was open in the folder that it could go into."
	case s.Waits != "":
		return "Its work is finished but not in " + s.Into + " yet: " + strings.TrimSuffix(s.Waits, ".") + ". Swarm puts it in as soon as that is gone, and you hear about it."
	case s.Status == wire.Running:
		return "Its work goes into " + s.Into + " when it is finished."
	case s.Unfinished || s.Status != wire.Idle:
		return branch + " and not in " + s.Into + ". It goes there when a message lets the task finish."
	}
	return branch + " and not in " + s.Into + ": this project keeps it there until the person wants it merged."
}

// Quote marks every line of what somebody else wrote. A chat tells the person from
// Swarm by the first line of a message, and no text inside one may look like that.
func Quote(s string) string { return "> " + strings.ReplaceAll(s, "\n", "\n> ") }

// tail keeps the end, where a report says what came out.
func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > mostReport {
		s = "(the start is left out)\n" + strings.ToValidUTF8(s[len(s)-mostReport:], "")
	}
	return s
}

// Report is the last thing an agent said.
func (c *Core) Report(ctx context.Context, id string) (text string, err error) {
	err = c.r.QueryRowContext(ctx, "select coalesce((select text from messages where session=? and role='assistant' and text<>'' order by n desc limit 1),'')", id).Scan(&text)
	return tail(text), err
}

// about gathers what an agent has to know about its project and environment.
func (c *Core) about(ctx context.Context, s sessionRow) (Job, error) {
	j := Job{Session: s.ID, Title: s.Title, Repo: s.Repo, Base: s.base, Into: s.Into, Files: c.Shelf(s.ID), Browser: c.Browser(s.ID)}
	if s.Project != "" {
		all, err := c.Projects(ctx)
		if err != nil {
			return j, err
		}
		if p, err := FindProject(all, s.Project); err == nil { // it can be deleted while the task lives
			j.Project = &p
		}
	}
	if s.Environment != "" {
		all, err := c.Environments(ctx)
		if err != nil {
			return j, err
		}
		switch e, err := FindEnvironment(all, s.Environment); {
		case err != nil:
			j.Lost = "The environment that you were given was deleted since."
		case e.Server != "":
			j.Lost = "The environment that you were given, " + e.Name + ", is on another computer now."
		default:
			j.Environment, j.Unset = &e, Unset(e)
		}
	}
	delivered, err := c.Deliveries(ctx)
	if err != nil {
		return j, err
	}
	for _, d := range delivered {
		if d.On && d.Project == s.Project && d.Folder == s.Repo && d.From == s.Into {
			j.Check = d.Check
		}
	}
	return j, nil
}

// Asked is what the person said in the turn that a chat is working on, as far as
// the model has read it, and without any key in it. It is empty when something else
// began the turn, such as the end of a task: older words can be about anything.
func (c *Core) Asked(ctx context.Context, chat string) (string, error) {
	return c.askedBy(ctx, chat, string(provider.User))
}

// AskedByCompanion is the same for what the companion wrote to a thread. None of it is the person's.
func (c *Core) AskedByCompanion(ctx context.Context, chat string) (string, error) {
	return c.askedBy(ctx, chat, wire.Companion)
}

func (c *Core) askedBy(ctx context.Context, chat, role string) (text string, err error) {
	err = c.r.QueryRowContext(ctx, askedQuery, chat, role, 0).Scan(&text)
	return withoutSecrets(text), err
}

// askedQuery gives what somebody said in the turn that a chat is working on, after the message with the ID ?3 of the database.
// It goes by steps: what came while the turn before still wrote its last words has a lower number than those, and is for this one.
// A message can have only files.
const askedQuery = "with " + turnNow + ` select coalesce(group_concat(text,char(10)),'') from (select case when text='' and files<>'' then '(only files)' else text end text ` + saidInTurn + " order by n)"

const (
	turnNow    = `now as (select steps from sessions where id=?1)`
	saidInTurn = `from messages where session=?1 and role=?2 and id>?3 and step<=(select steps from now)
	and step>coalesce((select max(step) from messages where session=?1 and role='assistant' and calls='' and step<(select steps from now)),0)`
)

// Work names the commit before a session's work and the one with it. The first is
// empty if there is no work.
func (c *Core) Work(ctx context.Context, id string) (from, to string, err error) {
	s, err := c.session(ctx, id)
	switch {
	case err != nil:
		return "", "", err
	case s.Merged != "":
		return s.Merged + "^", s.Merged, nil
	case s.Branch != "":
		return s.base, "refs/heads/" + s.Branch, nil
	}
	return "", "", nil
}

// own refuses what a chat wants with a task that is not its own.
func own(chat string, s wire.Session) error {
	switch {
	case s.Kind != wire.Task:
		return refuse("%s is not a task", s.ID)
	case s.Chat != chat:
		return refuse("the task %s belongs to another chat, and only that one directs it. Take it over first, if the person wants that", s.ID)
	}
	return nil
}

// MessageTask gives a task of the chat something to read. A task that has ended
// goes on from where it was.
func (c *Core) MessageTask(ctx context.Context, chat, task, text string) (before wire.Session, err error) {
	if strings.TrimSpace(text) == "" {
		return before, refuse("the message has no text")
	}
	if err := noSecret(text); err != nil {
		return before, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		s, err := scanSession(t.row(sessionCols+" where id=?", task))
		if err == ErrNotFound {
			return notThere{fmt.Errorf("there is no task %s", task)}
		} else if err != nil {
			return err
		}
		if before = s.Session; own(chat, before) != nil {
			return own(chat, before)
		}
		if _, err = t.hear(task, string(provider.User), "", text, true); err != nil {
			return err
		}
		return t.leadOn(chat, task)
	})
	return before, err
}

// StopTask stops a task of the chat.
func (c *Core) StopTask(ctx context.Context, chat, task string) (wire.Session, error) {
	s, err := c.Session(ctx, task)
	if err == ErrNotFound {
		return s, notThere{fmt.Errorf("there is no task %s", task)}
	} else if err != nil {
		return s, err
	}
	if err := own(chat, s); err != nil {
		return s, err
	}
	if s.Waits != "" { // then it does not go in later either
		err = c.write(ctx, nil, func(t *Tx) error {
			_, err := t.change(task, func(s *sessionRow) error {
				if s.Waits != "" {
					s.Waits, s.Status = "", wire.Stopped
				}
				return nil
			})
			return err
		})
		if err != nil {
			return s, err
		}
	}
	if err := errors.Join(c.stop(ctx, task, errDropped, nil), c.takeBack(ctx, nil, "asker=?", task), c.leavesBrowser(ctx, task)); err != nil {
		return s, err
	}
	return c.Session(ctx, task)
}
