package core

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"swarm/wire"
)

// How the app looks is kept here, so that the companion can change it and every client shows the same. The app makes all
// colors of a theme from three, and corrects what cannot be read: nothing here does.
//
// It is one row of the settings, with the looks before it. An older Swarm leaves a setting that it does not know as it is,
// but would not open a database with one more step in schema. Clients get it only with Look and the event look.

const (
	appearance = "appearance" // the setting
	mostOwn    = 20
	mostLooks  = 20 // before the one that is kept
	mostTheme  = 24 // letters of its name
	mostID     = 64 // bytes
)

type keptLooks struct {
	Look   wire.Look   `json:"look"`
	Before []wire.Look `json:"before"` // the last one first
}

// ReadyThemes are those of app/src/theme.rs, the usual one first.
var ReadyThemes = []wire.Theme{
	{ID: "graphite", Name: "Graphite", BG: "#18191b", Text: "#ececee", Accent: "#8fbbe0"},
	{ID: "ink", Name: "Ink", BG: "#000000", Text: "#e8e8e8", Accent: "#ffffff"},
	{ID: "dusk", Name: "Dusk", BG: "#171927", Text: "#e7e9f3", Accent: "#b9a7f7"},
	{ID: "paper", Name: "Paper", BG: "#ffffff", Text: "#141414", Accent: "#141414"},
	{ID: "sand", Name: "Sand", BG: "#fbf8f2", Text: "#2a251f", Accent: "#a8481f"},
}

// UsualLook is that of an app in which nobody changed it.
func UsualLook() wire.Look { return wire.Look{Theme: ReadyThemes[0].ID, Own: []wire.Theme{}} }

func hasTheme(list []wire.Theme, id string) bool {
	return slices.ContainsFunc(list, func(t wire.Theme) bool { return t.ID == id })
}

// Look gives what is kept, with the event number that this matches.
func (c *Core) Look(ctx context.Context) (wire.KeptLook, error) {
	c.hub.mu.Lock()
	k := wire.KeptLook{Seq: c.hub.head} // before the rest, as in Sessions
	c.hub.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if l, ok := readLooks(c.set[appearance]); ok {
		k.Look = &l.Look
	}
	return k, ctx.Err()
}

// readLooks says whether there is one. A value that is none counts as nothing: an older Swarm takes any for this setting.
func readLooks(value string) (l keptLooks, ok bool) {
	if json.Unmarshal([]byte(value), &l) != nil {
		return keptLooks{}, false
	}
	var err error
	if l.Look, err = checkLook(l.Look); err != nil {
		return keptLooks{}, false
	}
	return l, true
}

// SetLook replaces all of it. The first one is what a client had before, so there is none before that.
func (c *Core) SetLook(ctx context.Context, in wire.Look) (wire.Look, error) {
	return c.changeLook(ctx, func(l *keptLooks, kept bool) error {
		if !kept {
			l.Look = in
			return nil
		}
		return l.put(in)
	})
}

// ChangeLook is for the companion: f changes the look as it is right then.
func (c *Core) ChangeLook(ctx context.Context, f func(l *wire.Look) error) (wire.Look, error) {
	return c.changeLook(ctx, func(l *keptLooks, _ bool) error {
		now := l.Look
		now.Own = slices.Clone(now.Own)
		if err := f(&now); err != nil {
			return err
		}
		return l.put(now)
	})
}

// LookBefore goes back to the look before the last change. Themes that were made since stay in the list.
func (c *Core) LookBefore(ctx context.Context) (wire.Look, error) {
	return c.changeLook(ctx, func(l *keptLooks, _ bool) error {
		for len(l.Before) > 0 {
			was := l.Before[0]
			l.Before = l.Before[1:]
			own := slices.Clone(was.Own)
			for _, t := range l.Look.Own {
				if !hasTheme(own, t.ID) {
					own = append(own, t)
				}
			}
			// One that the person deleted since comes back, unless there is no room for it.
			for i := len(own) - 1; i >= 0 && len(own) > mostOwn; i-- {
				if id := own[i].ID; id != was.Theme && !hasTheme(l.Look.Own, id) {
					own = slices.Delete(own, i, i+1)
				}
			}
			if was.Own = own; len(own) > mostOwn {
				return refuse("the look before had a theme that was deleted since, and there is no room for it: %d themes of one's own are the most. The person can delete one in the app", mostOwn)
			}
			if !reflect.DeepEqual(was, l.Look) {
				l.Look = was
				return nil
			}
		}
		return refuse("there is no look before this one that Swarm still knows")
	})
}

// put makes it the look, and the one that was there the last one before it.
func (l *keptLooks) put(now wire.Look) error {
	now, err := checkLook(now)
	if err != nil || reflect.DeepEqual(now, l.Look) { // so a retry changes nothing
		return err
	}
	l.Before = append([]wire.Look{l.Look}, l.Before[:min(len(l.Before), mostLooks-1)]...)
	l.Look = now
	return nil
}

// changeLook saves what f makes of it. If none is kept yet, f gets the usual one.
func (c *Core) changeLook(ctx context.Context, f func(l *keptLooks, kept bool) error) (now wire.Look, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		var old string
		if err := t.row("select coalesce((select value from settings where key=?),'')", appearance).Scan(&old); err != nil {
			return err
		}
		l, kept := readLooks(old)
		if !kept {
			l.Look = UsualLook()
		}
		was := l.Look
		if err := f(&l, kept); err != nil {
			return err
		}
		if now, err = checkLook(l.Look); err != nil {
			return err
		}
		if l.Look = now; kept && reflect.DeepEqual(now, was) {
			return nil
		}
		value, err := json.Marshal(l)
		if err != nil {
			return err
		}
		if _, err := t.exec("insert into settings values(?,?) on conflict(key) do update set value=excluded.value", appearance, string(value)); err != nil {
			return err
		}
		t.set = append(t.set, wire.Setting{Key: appearance, Value: value})
		return t.event(wire.Event{Look: &now})
	})
	return now, err
}

var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// checkLook gives it as it is kept, or says what is wrong with it.
func checkLook(l wire.Look) (wire.Look, error) {
	if l.Font != "" && l.Font != wire.Lato && l.Font != wire.JetBrains {
		return l, refuse("there is no font %q: it is %q, %q, or empty for that of the theme", l.Font, wire.Lato, wire.JetBrains)
	}
	if len(l.Own) > mostOwn {
		return l, refuse("%d themes of one's own are the most. The person can delete one in the app", mostOwn)
	}
	own := []wire.Theme{}
	for _, t := range l.Own {
		if t.ID == "" || len(t.ID) > mostID || strings.ContainsFunc(t.ID, unicode.IsControl) {
			return l, refuse("a theme needs an id of at most %d bytes", mostID)
		}
		if hasTheme(ReadyThemes, t.ID) || hasTheme(own, t.ID) {
			return l, refuse("two themes have the id %q", t.ID)
		}
		t.Name = strings.Join(strings.Fields(t.Name), " ")
		if n := utf8.RuneCountInString(t.Name); n == 0 || n > mostTheme || strings.ContainsFunc(t.Name, unicode.IsControl) {
			return l, refuse("the name of a theme has to have 1 to %d letters", mostTheme)
		}
		if err := noSecret(t.ID, t.Name); err != nil {
			return l, err
		}
		for _, c := range []*string{&t.BG, &t.Text, &t.Accent} {
			if *c = strings.ToLower(*c); !color.MatchString(*c) {
				return l, refuse("%q is no color of the theme %q: write it like \"#1c2b22\"", *c, t.Name)
			}
		}
		own = append(own, t)
	}
	if l.Own = own; !hasTheme(ReadyThemes, l.Theme) && !hasTheme(own, l.Theme) {
		return l, refuse("there is no theme with the id %q", l.Theme)
	}
	return l, nil
}

// NewTheme gives a theme an ID.
func NewTheme(t wire.Theme) wire.Theme {
	t.ID = newID("t")
	return t
}
