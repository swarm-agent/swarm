package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"swarm/internal/core"
	"swarm/internal/permit"
	"swarm/internal/tools"
	"swarm/wire"
)

// What a chat leaves for later: automations, and what to remember in every chat.
var laterTools = []tools.Tool[*bench]{
	tools.New("set_automation", "Make work start by itself, at set times or with after_work_in each time finished work went into a project's branch, or change an automation by its ID. It belongs to this chat, and all its runs go on here: each is a turn of this chat that begins by itself and can start tasks, or with a project a task of this chat there. A run waits while the chat is busy. Also for a reminder or to keep an eye on something. Not for hearing about tasks: that happens by itself.",
		`{"type":"object","properties":{
			"automation":{"type":"string","description":"its ID, to change it; then give only what changes"},
			"name":{"type":"string","description":"a few words"},
			"note":{"type":"string","description":"what each run does, written so that it is clear without this chat"},
			"project":{"type":"string","description":"if one agent there can do all of a run"},
			"folder":{"type":"string","description":"needed if the project has several"},
			"environment":{"type":"string"},
			"after_work_in":{"type":"string","description":"a project, instead of any time: a run starts after tasks brought work into its branch, and is told which. What goes in shortly after each other is one run, and its own work never starts it again"},
			"wait_minutes":{"type":"integer","description":"with after_work_in: it starts when nothing more went in for so long; 2 if left out"},
			"at":{"type":"string","description":"the first time, as 2026-01-31 09:00; left out, it is one interval from now"},
			"every_minutes":{"type":"integer","description":"repeat; 1440 is daily at the same time"},
			"days":{"type":"array","items":{"type":"string","enum":["mon","tue","wed","thu","fri","sat","sun"]},"description":"once on each of these, at the time of at"},
			"until":{"type":"string","description":"the end of repeating, like at"},
			"most_runs_a_day":{"type":"integer","description":"24 if left out"},
			"paused":{"type":"boolean"}},
		"additionalProperties":false}`,
		setAutomation),
	tools.New("automations", "List all automations, with what starts them and how the last run went, and what threads wait for with wait_for.", `{"type":"object","properties":{},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, _ struct{}) (string, error) {
			all, err := b.core.Automations(ctx)
			if err != nil {
				return "", err
			}
			var lines []string
			for _, a := range all {
				s, err := b.automation(ctx, a)
				if err != nil {
					return "", err
				}
				lines = append(lines, s)
			}
			if len(lines) == 0 {
				return "there are no automations", nil
			}
			return strings.Join(lines, "\n"), nil
		}),
	tools.New("run_automation", "Start a run of an automation now. Its schedule stays.", oneAutomation,
		func(ctx context.Context, b *bench, in struct{ Automation string }) (string, error) {
			by, err := b.core.MayAutomate(ctx, b.chat.ID)
			if err != nil {
				return "", err
			}
			a, err := b.core.RunAutomation(ctx, in.Automation)
			if err != nil {
				return "", err
			}
			if err := b.core.Through(ctx, b.chat.ID, "started", a.Name, by); err != nil {
				return "", err
			}
			if a.Soon {
				return a.Name + " begins as soon as its chat is idle.", nil
			}
			return "Started " + a.Name + " in its chat.", nil
		}),
	tools.New("remove_automation", "Remove an automation, or end a wait of wait_for. To stop an automation for a while, pause it with set_automation.", oneAutomation,
		func(ctx context.Context, b *bench, in struct{ Automation string }) (string, error) {
			a, err := b.core.DeleteAutomation(ctx, in.Automation, b.chat.ID)
			if err != nil {
				return "", err
			}
			return "Removed: " + a.Name, nil
		}),
	tools.New("wait_for", "Wait for something outside Swarm, such as an approval on a site, the result of a run or a page that changes. Swarm looks at the address by itself, with a plain GET and without any sign-in, and writes to you here once: when it says something else than now, or when the time is over. This answers with what is there now. Then end your turn: you go on when Swarm writes. Not for tasks, and not for what you can read right now.",
		`{"type":"object","properties":{
			"for":{"type":"string","description":"what you wait for, in a few words, as the person sees it"},
			"url":{"type":"string","description":"http or https, with no key or password in it. It has to answer now, and by itself: no other address that it leads to is opened"},
			"part":{"type":"string","description":"a regular expression in the syntax of Go: only its first match is compared, such as \"status\": *\"[a-z]+\". Give it if anything else there changes too, such as a time. It can also match nothing yet"},
			"every_seconds":{"type":"integer","description":"between two looks; 60 if left out, 10 at least"},
			"minutes":{"type":"integer","description":"how long at most; 1440, a day, if left out, and 10080 at most"}},
		"required":["for","url"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, _ waitInput) (string, error) {
			w, err := b.wait, b.waitErr // as it was judged, which comes before each call
			b.wait, b.waitErr = nil, nil
			if err != nil {
				return "", err
			}
			if w == nil {
				return "", errors.New("nothing was looked at: this call was not checked")
			}
			a, err := b.core.WaitFor(ctx, b.chat.ID, *w)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Swarm looks there every %d seconds until %s, and writes to you here when it changes or that time is over. (ID %s, for remove_automation.)\n%s", a.Every/1000, time.UnixMilli(a.Until).Format("Monday "+clockForm), a.ID, core.Saw("It says now", a.Look.Saw)), nil
		}),
	tools.New("remember", "Keep something about the person for every chat, or forget it. Not for facts about one project: those are its notes.",
		`{"type":"object","properties":{"add":`+list+`,"forget":{"type":"array","items":{"type":"string"},"description":"word for word"}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Add, Forget []string }) (string, error) {
			now, err := b.core.Remember(ctx, in.Add, in.Forget)
			if err != nil {
				return "", err
			}
			return "Saved." + bullets("Remembered now", now), nil
		}),
}

const oneAutomation = `{"type":"object","properties":{"automation":{"type":"string","description":"its ID"}},"required":["automation"],"additionalProperties":false}`

type waitInput struct {
	For, URL, Part string
	Every          *int64 `json:"every_seconds"`
	Minutes        *int64
}

// aim reads what a call of wait_for wants, so that what was judged is what is looked at.
func (b *bench) aim(input json.RawMessage) (cmd permit.Command, ok bool) {
	var in waitInput
	if b.waitErr = json.Unmarshal(input, &in); b.waitErr != nil {
		return cmd, false
	}
	w := core.Wait{Name: in.For, URL: in.URL, Part: in.Part, Every: 60, Minutes: 24 * 60}
	if in.Every != nil {
		w.Every = *in.Every
	}
	if in.Minutes != nil {
		w.Minutes = *in.Minutes
	}
	if b.waitErr = w.Check(); b.waitErr != nil {
		return cmd, false
	}
	b.wait = &w
	return w.Judged(), true
}

func setAutomation(ctx context.Context, b *bench, in struct {
	Automation, Name, Note, Project, Folder, Environment, At, Until string

	After  string `json:"after_work_in"`
	Wait   *int64 `json:"wait_minutes"`
	Every  *int64 `json:"every_minutes"`
	Days   *[]string
	Most   *int `json:"most_runs_a_day"`
	Paused *bool
}) (string, error) {
	by, err := b.core.MayAutomate(ctx, b.chat.ID)
	if err != nil && (in.Paused == nil || !*in.Paused) { // it can always pause one
		return "", err
	}
	at, err := clock(in.At)
	if err != nil {
		return "", err
	}
	until, err := clock(in.Until)
	if err != nil {
		return "", err
	}
	every := int64(0)
	if in.Every != nil {
		every = *in.Every * time.Minute.Milliseconds()
	}
	wait := int64(0)
	if in.Wait != nil {
		wait = *in.Wait * time.Minute.Milliseconds()
	}
	var a wire.Automation
	did := "made"
	if in.Automation != "" {
		ch := wire.AutomationChange{Name: given(in.Name), Note: given(in.Note), Project: given(in.Project), Folder: given(in.Folder), Environment: given(in.Environment),
			After: given(in.After), Wait: given(wait), At: given(at), Days: in.Days, Until: given(until), Most: in.Most, Paused: in.Paused}
		if in.Every != nil {
			ch.Every = &every
		}
		did = "changed"
		a, err = b.core.ChangeAutomation(ctx, in.Automation, ch, by)
	} else {
		if at == 0 && in.After == "" {
			if every <= 0 {
				return "", errors.New("say when: at, every_minutes or both, or after_work_in; days need at")
			}
			at = time.Now().UnixMilli() + every
		}
		a = wire.Automation{Name: in.Name, Note: in.Note, Chat: b.chat.ID, Project: in.Project, Folder: in.Folder, Environment: in.Environment,
			After: in.After, Wait: wait, At: at, Every: every, Until: until}
		if a.Name == "" {
			a.Name, _, _ = strings.Cut(strings.TrimSpace(in.Note), "\n")
			a.Name = strings.ToValidUTF8(a.Name[:min(60, len(a.Name))], "")
		}
		if in.Days != nil {
			a.Days = *in.Days
		}
		if in.Most != nil {
			a.Most = *in.Most
		}
		a, err = b.core.CreateAutomation(ctx, a, by)
	}
	if err != nil {
		return "", err
	}
	if err := b.core.Through(ctx, b.chat.ID, did, a.Name, by); err != nil {
		return "", err
	}
	s, err := b.automation(ctx, a)
	return "Saved: " + s, err
}

// given is nothing for an empty value: the model left it out.
func given[T comparable](v T) *T {
	if v == *new(T) {
		return nil
	}
	return &v
}

const clockForm = "2006-01-02 15:04"

func clock(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	t, err := time.ParseInLocation(clockForm, strings.Replace(s, "T", " ", 1), time.Local)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time like 2026-01-31 09:00", s)
	}
	return t.UnixMilli(), nil
}

// automation is one line for the model.
func (b *bench) automation(ctx context.Context, a wire.Automation) (string, error) {
	if l := a.Look; l != nil {
		s := fmt.Sprintf("%s: the chat %s waits for %q, until %s, at %s", a.ID, a.Chat, a.Name, time.UnixMilli(a.Until).Format(clockForm), l.URL)
		if l.Part != "" {
			s += fmt.Sprintf(" (only %q)", l.Part)
		}
		if s += ", last look " + ago(l.Seen); l.Error != "" {
			s += ", which failed: " + l.Error
		}
		if a.Why != "" {
			s += ". " + a.Why
		}
		return s, nil
	}
	all, err := b.core.Projects(ctx)
	if err != nil {
		return "", err
	}
	name := func(id string) string {
		for _, p := range all {
			if p.ID == id {
				return p.Name
			}
		}
		return "a project that was removed"
	}
	kind := "runs in the chat " + a.Chat
	if a.Chat == b.chat.ID {
		kind = "runs in this chat"
	} else if a.Chat == "" {
		kind = "gets a chat with its next run"
	}
	if a.Project != "" {
		kind += ", each time a task in " + name(a.Project)
	}
	s := fmt.Sprintf("%s %q, %s, ", a.ID, a.Name, kind)
	if a.After != "" {
		s += "starts when work went into " + name(a.After) + fmt.Sprintf(" and no more for %s, ", time.Duration(a.Wait)*time.Millisecond)
		if a.New > 0 {
			s += fmt.Sprintf("new work in it: %d, ", a.New)
		}
	}
	switch {
	case a.Soon:
		s += "next as soon as its chat is idle"
	case a.After != "" && a.At == 0 && !a.Paused:
		s += "nothing to start for now"
	case a.At == 0 && a.After == "":
		s += "has ended"
	case a.Paused:
		s += "paused"
	case a.At <= time.Now().UnixMilli():
		s += "next as soon as it can"
	default:
		s += "next " + time.UnixMilli(a.At).Format("Monday "+clockForm)
	}
	switch {
	case len(a.Days) > 0:
		s += ", on " + strings.Join(a.Days, " ")
	case a.Every > 0:
		s += fmt.Sprintf(", every %d minutes", a.Every/time.Minute.Milliseconds())
	}
	if a.Until > 0 {
		s += " until " + time.UnixMilli(a.Until).Format(clockForm)
	}
	s += fmt.Sprintf(", at most %d runs a day", a.Most)
	if a.State != "" {
		s += ", last run " + ago(a.LastAt) + ": " + a.State
	}
	if a.Last != "" {
		s += " (" + a.Last + ")"
	}
	if a.Why != "" {
		s += ". " + a.Why
	}
	return s + ". Note: " + a.Note, nil
}
