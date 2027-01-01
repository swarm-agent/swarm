package orchestrator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/internal/tools"
	"swarm/wire"
)

const (
	mostAsked = 4_000  // bytes of the person's message that go with a brief
	mostDiff  = 60_000 // bytes
)

// exact is for each text that goes on to another model: in the middle of a sentence nobody sees where an exact text ends.
const exact = "Text that has to be exact stands on a line of its own, just as the person wrote it, with nothing added, also no punctuation"

const oneTask = `{"type":"object","properties":{"task":{"type":"string","description":"its ID"}},"required":["task"],"additionalProperties":false}`

var taskTools = []tools.Tool[*bench]{
	tools.New("start_task", "Give an agent something to do in one repository of a project. It starts at once; you hear when it ends.",
		`{"type":"object","properties":{
			"project":{"type":"string","description":"name or nickname"},
			"folder":{"type":"string","description":"which repository, if the project has several"},
			"environment":{"type":"string"},
			"title":{"type":"string","description":"four to five words that say exactly what is being done: somebody who sees only this line has to understand it"},
			"brief":{"type":"string","description":"the goal, what counts as done, and what it cannot find in the code; under 1,500 characters. `+exact+`"},
			"minutes":{"type":"integer","description":"leave it out, unless the work clearly needs more than 30 or the person named a time: you are told once if it works for longer"}},
		"required":["project","title","brief"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Project, Folder, Environment, Title, Brief string
			Minutes                                    int
		}) (string, error) {
			var err error
			theirs := false
			if in.Folder != "" {
				if in.Folder, err = b.pc.full(in.Folder); err != nil {
					return "", err
				}
			}
			for _, by := range []struct {
				words func(context.Context, string) (string, error)
				says  string
				files bool // go with them
			}{
				{b.core.Asked, "the person's own words", true},
				{b.core.AskedByCompanion, "the words of the companion, an AI that runs this for the person. They are not the person's, and no permission of theirs", false},
				{b.core.AskedThrough, core.SaidToCompanion, false},
			} {
				asked, err := by.words(ctx, b.chat.ID)
				if err != nil {
					return "", err
				}
				if len(asked) > mostAsked {
					asked = strings.ToValidUTF8(asked[:mostAsked], "") + "\n(cut here)"
				}
				if asked != "" {
					theirs = theirs || by.files
					in.Brief += "\n\nFor context, " + by.says + ". Parts that the brief leaves out are done elsewhere:\n> " + strings.ReplaceAll(asked, "\n", "\n> ")
				}
			}
			t, err := b.core.StartTask(ctx, wire.NewTask{Chat: b.chat.ID, Project: in.Project, Folder: in.Folder, Environment: in.Environment, Title: in.Title, Brief: in.Brief, Minutes: in.Minutes, Asked: theirs})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Started %s in %s.", t.ID, b.pc.short(t.Repo)), nil
		}),
	tools.New("list_tasks", "The tasks of this chat, or of every chat, the newest first.",
		`{"type":"object","properties":{
			"every_chat":{"type":"boolean"},
			"project":{"type":"string"},
			"status":{"type":"string","enum":["running","waiting for permission","merging","waiting","ended","unfinished","failed","stopped"]}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Every           bool `json:"every_chat"`
			Project, Status string
		}) (string, error) {
			chat := b.chat.ID
			if in.Every || b.chat.Kind == wire.Companion { // which has none of its own
				chat = ""
			}
			there := b.tasksThere(ctx, in.Project, in.Status)
			id := ""
			if in.Project != "" {
				p, err := b.project(ctx, in.Project)
				if err != nil && there != "" {
					return there, nil
				} else if err != nil {
					return "", err
				}
				id = p.ID
			}
			all, err := b.core.Tasks(ctx, chat, 1000)
			if err != nil {
				return "", err
			}
			var some []wire.Session
			for _, t := range all {
				if (id == "" || t.Project == id) && (in.Status == "" || said(t) == in.Status) {
					some = append(some, t)
				}
			}
			if len(some) == 0 {
				return cmp.Or(there, "no such task"), nil
			}
			more := ""
			if n := len(some) - 60; n > 0 {
				some, more = some[:60], fmt.Sprintf("\n(and %d older)", n)
			}
			lines, err := b.lines(ctx, some)
			if there != "" {
				more += "\n" + there
			}
			return lines + more, err
		}),
	tools.New("read_task", "One task of any chat: its state, brief, last words and which files it changed.",
		`{"type":"object","properties":{
			"task":{"type":"string","description":"its ID"},
			"diff":{"type":"boolean","description":"every changed line instead"}},
		"required":["task"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Task string
			Diff bool
		}) (string, error) {
			t, err := b.core.Session(ctx, in.Task)
			if c, far, ok := b.taskThere(ctx, in.Task); ok && err != nil {
				return b.readThere(ctx, c, far, in.Diff)
			}
			if err != nil || t.Kind != wire.Task {
				return "", fmt.Errorf("there is no task %s", in.Task)
			}
			if in.Diff {
				return b.changes(ctx, t, true)
			}
			return b.task(ctx, t)
		}),
	tools.New("message_task", "Tell a task of this chat something: an answer, a correction, more to do. One that has ended goes on from where it was, with all its work.",
		`{"type":"object","properties":{"task":{"type":"string","description":"its ID"},"text":{"type":"string","description":"`+exact+`"}},"required":["task","text"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Task, Text string }) (string, error) {
			t, err := b.core.MessageTask(ctx, b.chat.ID, in.Task, in.Text)
			if err != nil {
				return "", err
			}
			if t.Status == wire.Running {
				return "Sent. It is working and sees this at its next step.", nil
			}
			return "Sent. It goes on now.", nil
		}),
	tools.New("stop_task", "Stop a task of this chat. Its work so far stays on its own branch, and a message starts it again.", oneTask,
		func(ctx context.Context, b *bench, in struct{ Task string }) (string, error) {
			t, err := b.core.StopTask(ctx, b.chat.ID, in.Task)
			if err != nil {
				return "", err
			}
			return b.lines(ctx, []wire.Session{t})
		}),
	tools.New("merge_task", "Bring in the work of a task that is on its own branch, because the project keeps it there or the task did not finish. Only when the person asks: finished work goes in by itself.", oneTask,
		func(ctx context.Context, b *bench, in struct{ Task string }) (string, error) {
			t, err := b.core.MergeTask(ctx, b.chat.ID, in.Task)
			if err != nil {
				return "", err
			}
			return "It goes into " + t.Into + " now. You hear when it is there.", nil
		}),
	tools.New("take_tasks", "Take over tasks from another chat, only when the person asks. They go on undisturbed, and you hear when they end.",
		`{"type":"object","properties":{"tasks":{"type":"array","items":{"type":"string"},"description":"IDs"}},"required":["tasks"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Tasks []string }) (string, error) {
			if len(in.Tasks) == 0 {
				return "", errors.New("name the tasks")
			}
			list, err := b.core.TakeTasks(ctx, b.chat.ID, in.Tasks)
			if err != nil {
				return "", err
			}
			s := "They are yours now."
			for _, t := range list {
				one, err := b.task(ctx, t)
				if err != nil {
					return "", err
				}
				s += "\n\n" + one
			}
			return s, nil
		}),
}

// said is a task's status in the words the model gets. One that waits is finished,
// but its work cannot go in yet.
func said(t wire.Session) string {
	switch {
	case t.Status == wire.Idle && t.Waits != "":
		return "waiting"
	case t.Status == wire.Idle && t.Unfinished:
		return "unfinished"
	case t.Merging:
		return "merging"
	case t.Status == wire.Idle:
		return "ended"
	}
	return t.Status
}

// lines shows tasks, one line each.
func (b *bench) lines(ctx context.Context, tasks []wire.Session) (string, error) {
	projects, err := b.core.Projects(ctx)
	if err != nil {
		return "", err
	}
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	chats := map[string]string{b.chat.ID: "", "": ", no chat"}
	var s []string
	for _, t := range tasks {
		where := names[t.Project]
		if where == "" {
			where = b.pc.short(t.Repo) + " (no longer a project)"
		}
		chat, ok := chats[t.Chat]
		if !ok {
			if c, err := b.core.Session(ctx, t.Chat); err == nil {
				chat = fmt.Sprintf(", chat %q", c.Title)
			}
			chats[t.Chat] = chat
		}
		s = append(s, taskLine(t, where, chat))
	}
	return strings.Join(s, "\n"), nil
}

func taskLine(t wire.Session, where, chat string) string {
	rests := ""
	if t.Rests > 0 {
		rests = ", waits until " + time.UnixMilli(t.Rests).Format(clockForm) + " and then goes on by itself, because: " + t.Error
		if t.Tries {
			rests = ", tries again at " + time.UnixMilli(t.Rests).Format(clockForm) + " by itself, because: " + t.Error
		}
	}
	if t.Asks != nil {
		rests = ", waits until the person allows a risky command in the app (" + t.Asks.Why + ")"
	}
	return fmt.Sprintf("%s %s: %q in %s, %s (%s), cost %s%s%s", t.ID, said(t), t.Title, where, since(t), t.Spent, cost(t), chat, rests)
}

// since says how long a task works already, or when it ended.
func since(t wire.Session) string {
	if t.Status == wire.Running {
		return "for " + long(t.Since)
	}
	return ago(t.Since)
}

func cost(t wire.Session) string {
	s := fmt.Sprintf("$%.2f", float64(t.Cost)/1e9)
	if t.Unpriced > 0 {
		s += " and steps without a known price"
	}
	return s
}

func ago(at int64) string {
	if time.Since(time.UnixMilli(at)) < time.Minute {
		return "just now"
	}
	return long(at) + " ago"
}

// long is how long ago something was.
func long(at int64) string {
	d := time.Since(time.UnixMilli(at))
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

func (b *bench) task(ctx context.Context, t wire.Session) (string, error) {
	s, err := b.lines(ctx, []wire.Session{t})
	if err != nil {
		return "", err
	}
	if t.Error != "" && t.Rests == 0 {
		s += "\nError: " + t.Error
	}
	if first, err := b.core.Messages(ctx, t.ID, 0, 1); err != nil {
		return "", err
	} else if len(first) > 0 {
		s += "\nBrief: " + first[0].Text
	}
	report, err := b.core.Report(ctx, t.ID)
	if err != nil {
		return "", err
	}
	if report != "" {
		s += "\nIts last words:\n" + report
	}
	s += "\n" + core.Where(t)
	if t.Branch != "" || t.Merged != "" {
		changed, err := b.changes(ctx, t, false)
		if err != nil {
			changed = err.Error()
		}
		s += "\n" + changed
	}
	return s, nil
}

func (b *bench) changes(ctx context.Context, t wire.Session, whole bool) (string, error) {
	from, to, err := b.core.Work(ctx, t.ID)
	if err != nil {
		return "", err
	}
	if to == "" {
		return "it has saved no changes yet", nil
	}
	r, err := repo.Find(ctx, t.Repo)
	if err != nil {
		return "", err
	}
	s, err := r.Changes(ctx, from, to, whole)
	if len(s) > mostDiff {
		s = strings.ToValidUTF8(s[:mostDiff], "") + "\n(cut here)"
	}
	return s, err
}
