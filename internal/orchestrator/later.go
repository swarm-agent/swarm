package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"swarm/internal/tools"
	"swarm/wire"
)

// What a chat leaves for later: automations, and what to remember in every chat.
var laterTools = []tools.Tool[*bench]{
	tools.New("set_automation", "Make work start by itself at set times, or change an automation by its ID. With a project, each run is a task there. Without one, each run is a new chat like this, which can start several tasks. With here, this chat goes on: for a reminder or to keep an eye on something. Not for hearing about tasks: that happens by itself.",
		`{"type":"object","properties":{
			"automation":{"type":"string","description":"its ID, to change it; then give only what changes"},
			"name":{"type":"string","description":"a few words"},
			"note":{"type":"string","description":"what each run does, written for somebody who knows nothing of this chat"},
			"project":{"type":"string"},
			"folder":{"type":"string","description":"needed if the project has several"},
			"environment":{"type":"string"},
			"here":{"type":"boolean"},
			"at":{"type":"string","description":"the first time, as 2026-01-31 09:00; left out, it is one interval from now"},
			"every_minutes":{"type":"integer","description":"repeat; 1440 is daily at the same time"},
			"days":{"type":"array","items":{"type":"string","enum":["mon","tue","wed","thu","fri","sat","sun"]},"description":"once on each of these, at the time of at"},
			"until":{"type":"string","description":"the end of repeating, like at"},
			"most_runs_a_day":{"type":"integer","description":"24 if left out"},
			"paused":{"type":"boolean"}},
		"additionalProperties":false}`,
		setAutomation),
	tools.New("automations", "List all automations, with when they run next and how the last run went.", `{"type":"object","properties":{},"additionalProperties":false}`,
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
			if err := b.mayAutomate(ctx); err != nil {
				return "", err
			}
			a, err := b.core.RunAutomation(ctx, in.Automation)
			if err != nil {
				return "", err
			}
			return "Started " + a.Name + ". You hear here if there is something to know.", nil
		}),
	tools.New("remove_automation", "Remove an automation. To stop it for a while, pause it with set_automation.", oneAutomation,
		func(ctx context.Context, b *bench, in struct{ Automation string }) (string, error) {
			a, err := b.core.DeleteAutomation(ctx, in.Automation)
			if err != nil {
				return "", err
			}
			return "Removed: " + a.Name, nil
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

// mayAutomate keeps automations from making more of themselves: only what the person
// said in this turn can lead to one.
func (b *bench) mayAutomate(ctx context.Context) error {
	if b.chat.Automation != "" {
		return errors.New("a run of an automation cannot make, change or start automations")
	}
	asked, err := b.core.Asked(ctx, b.chat.ID)
	if err == nil && asked == "" {
		err = errors.New("only in answer to the person, and this turn began by itself. Suggest it to them instead")
	}
	return err
}

func setAutomation(ctx context.Context, b *bench, in struct {
	Automation, Name, Note, Project, Folder, Environment, At, Until string

	Here   *bool
	Every  *int64 `json:"every_minutes"`
	Days   *[]string
	Most   *int `json:"most_runs_a_day"`
	Paused *bool
}) (string, error) {
	if err := b.mayAutomate(ctx); err != nil && (in.Paused == nil || !*in.Paused) { // it can always pause one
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
	var a wire.Automation
	if in.Automation != "" {
		ch := wire.AutomationChange{Name: given(in.Name), Note: given(in.Note), Same: in.Here, Project: given(in.Project), Folder: given(in.Folder), Environment: given(in.Environment),
			At: given(at), Days: in.Days, Until: given(until), Most: in.Most, Paused: in.Paused}
		if in.Every != nil {
			ch.Every = &every
		}
		a, err = b.core.ChangeAutomation(ctx, in.Automation, ch)
	} else {
		if at == 0 {
			if every <= 0 {
				return "", errors.New("say when: at, every_minutes or both; days need at")
			}
			at = time.Now().UnixMilli() + every
		}
		a = wire.Automation{Name: in.Name, Note: in.Note, Chat: b.chat.ID, Same: in.Here != nil && *in.Here, Project: in.Project, Folder: in.Folder, Environment: in.Environment,
			At: at, Every: every, Until: until}
		if a.Name == "" && a.Same {
			a.Name, _, _ = strings.Cut(strings.TrimSpace(in.Note), "\n")
			a.Name = strings.ToValidUTF8(a.Name[:min(60, len(a.Name))], "")
		}
		if in.Days != nil {
			a.Days = *in.Days
		}
		if in.Most != nil {
			a.Most = *in.Most
		}
		a, err = b.core.CreateAutomation(ctx, a)
	}
	if err != nil {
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
	kind := "a new chat each time"
	if a.Same && a.Chat == b.chat.ID {
		kind = "goes on in this chat"
	} else if a.Same {
		kind = "goes on in another chat"
	} else if a.Project != "" {
		kind = "a task in a project that was removed"
		all, err := b.core.Projects(ctx)
		if err != nil {
			return "", err
		}
		for _, p := range all {
			if p.ID == a.Project {
				kind = "a task in " + p.Name
			}
		}
	}
	s := fmt.Sprintf("%s %q, %s, ", a.ID, a.Name, kind)
	switch {
	case a.At == 0:
		s += "has ended"
	case a.Paused:
		s += "paused"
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
