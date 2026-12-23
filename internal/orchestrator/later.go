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

// What a chat leaves for later: wake-ups, and what to remember in every chat.
var laterTools = []tools.Tool[*bench]{
	tools.New("set_wakeup", "Wake this chat at a time, once or again and again, only when the person asks for it. Not for hearing about tasks: that happens by itself.",
		`{"type":"object","properties":{
			"note":{"type":"string","description":"what to do then"},
			"at":{"type":"string","description":"the first time, as 2026-01-31 09:00; left out, it is one interval from now"},
			"every_minutes":{"type":"integer","description":"repeat"},
			"until":{"type":"string","description":"the end of repeating, like at"}},
		"required":["note"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Note, At, Until string
			Every           int64 `json:"every_minutes"`
		}) (string, error) {
			w := wire.Wakeup{Chat: b.chat.ID, Note: in.Note, Every: in.Every * time.Minute.Milliseconds()}
			var err error
			if w.At, err = clock(in.At); err != nil {
				return "", err
			}
			if w.Until, err = clock(in.Until); err != nil {
				return "", err
			}
			if w.At == 0 {
				if in.Every <= 0 {
					return "", errors.New("say when: at, every_minutes or both")
				}
				w.At = time.Now().UnixMilli() + w.Every
			}
			if w, err = b.core.SetWakeup(ctx, w); err != nil {
				return "", err
			}
			return "Set: " + wakeup(w), nil
		}),
	tools.New("cancel_wakeup", "Cancel a wake-up of this chat. Without an ID it lists them.",
		`{"type":"object","properties":{"wakeup":{"type":"string","description":"its ID"}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Wakeup string }) (string, error) {
			if in.Wakeup != "" {
				w, err := b.core.CancelWakeup(ctx, b.chat.ID, in.Wakeup)
				if err != nil {
					return "", err
				}
				return "Cancelled: " + wakeup(w), nil
			}
			all, err := b.core.Wakeups(ctx, b.chat.ID)
			if err != nil {
				return "", err
			}
			var lines []string
			for _, w := range all {
				lines = append(lines, wakeup(w))
			}
			if len(lines) == 0 {
				return "this chat has no wake-ups", nil
			}
			return strings.Join(lines, "\n"), nil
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

func wakeup(w wire.Wakeup) string {
	s := w.ID + " at " + time.UnixMilli(w.At).Format("Monday "+clockForm)
	if w.Every > 0 {
		s += fmt.Sprintf(", then every %d minutes", w.Every/time.Minute.Milliseconds())
	}
	if w.Until > 0 {
		s += " until " + time.UnixMilli(w.Until).Format(clockForm)
	}
	return s + ": " + w.Note
}
