package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"swarm/internal/core"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with how the app looks. That the person has to have begun the turn is in borrowed, see desk.go.
var appearanceTools = []tools.Tool[*bench]{
	tools.New("appearance", "How the Swarm app looks to the person: its theme and font. show gives the look, all themes with their colors, and the fonts. set puts on a theme, a font or both. make makes a theme of their own from three colors that you choose from their words, and puts it on. change changes the name or colors of one of their own; with other colors it is put on too. back goes to the look before the last change, and once more to the one before that; themes made since stay in the list. You cannot delete a theme: the person does that in the app.",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["show","set","make","change","back"]},
			"theme":{"type":"string","description":"with set and change: name or ID of the theme"},
			"font":{"type":"string","enum":["theme","lato","jetbrains"],"description":"with set, make and change: theme is the one that the theme has by itself, lato is plain, jetbrains has letters of one width as in code"},
			"name":{"type":"string","description":"with make, and with change for another one: 1 to 24 letters, such as Moss"},
			"bg":{"type":"string","description":"with make and change: the background, as #rrggbb"},
			"text":{"type":"string","description":"with make and change: the text, as #rrggbb. It has to be easy to read on bg; the app corrects what is not"},
			"accent":{"type":"string","description":"with make and change: buttons and what stands out, as #rrggbb, easy to see on bg"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Do, Theme, Font, Name, BG, Text, Accent string }) (string, error) {
			colors := in.BG + in.Text + in.Accent
			switch in.Do {
			case "show", "back":
				if in.Theme+in.Font+in.Name+colors != "" {
					return "", fmt.Errorf("%s takes nothing else", in.Do)
				}
			case "set":
				if in.Name+colors != "" || in.Theme+in.Font == "" {
					return "", errors.New("set takes theme, font or both, and nothing else")
				}
			case "make":
				if in.Theme != "" || in.Name == "" || in.BG == "" || in.Text == "" || in.Accent == "" {
					return "", errors.New("make needs name, bg, text and accent, and takes no theme")
				}
			case "change":
				if in.Theme == "" || in.Name+colors == "" {
					return "", errors.New("change needs theme, and what is to change: name, bg, text or accent")
				}
			default:
				return "", fmt.Errorf("there is no %q: it is show, set, make, change or back", in.Do)
			}
			var l wire.Look
			var err error
			switch in.Do {
			case "show":
				kept, err := b.core.Look(ctx)
				if err != nil {
					return "", err
				}
				return allOfLook(kept.Look), nil
			case "back":
				l, err = b.core.LookBefore(ctx)
			default:
				l, err = b.core.ChangeLook(ctx, func(l *wire.Look) error {
					if in.Font == "theme" {
						l.Font = ""
					} else if in.Font != "" {
						l.Font = in.Font
					}
					if in.Do == "make" {
						t := core.NewTheme(wire.Theme{Name: in.Name, BG: in.BG, Text: in.Text, Accent: in.Accent})
						l.Own, l.Theme = append(l.Own, t), t.ID
						return nameFree(l.Own, t)
					}
					if in.Theme == "" {
						return nil
					}
					t, err := themeOf(l.Own, in.Theme)
					if err != nil {
						return err
					}
					if in.Do == "set" {
						l.Theme = t.ID
						return nil
					}
					i := slices.IndexFunc(l.Own, func(o wire.Theme) bool { return o.ID == t.ID })
					if i < 0 {
						return fmt.Errorf("%s is a ready theme and stays as it is: make one of their own that is like it", t.Name)
					}
					for _, c := range []struct {
						to *string
						is string
					}{{&t.Name, in.Name}, {&t.BG, in.BG}, {&t.Text, in.Text}, {&t.Accent, in.Accent}} {
						if c.is != "" {
							*c.to = c.is
						}
					}
					if l.Own[i] = t; colors != "" {
						l.Theme = t.ID
					}
					if in.Name == "" {
						return nil
					}
					return nameFree(l.Own, t)
				})
			}
			if err != nil {
				return "", err
			}
			return "Saved, and the app hears of it at once. " + shortLook(l), nil
		}),
}

// themeOf finds a theme by its ID or its name.
func themeOf(own []wire.Theme, is string) (wire.Theme, error) {
	is = strings.TrimSpace(is)
	var found []wire.Theme
	for _, t := range slices.Concat(core.ReadyThemes, own) {
		if t.ID == is {
			return t, nil
		}
		if strings.EqualFold(t.Name, is) {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 0:
		return wire.Theme{}, fmt.Errorf("there is no theme %q: show gives all of them", is)
	case 1:
		return found[0], nil
	}
	return wire.Theme{}, fmt.Errorf("%d themes are called %q: give the ID, which show has", len(found), is)
}

// nameFree refuses a name that another theme has: the person could not tell them apart.
func nameFree(own []wire.Theme, is wire.Theme) error {
	name := strings.Join(strings.Fields(is.Name), " ")
	for _, t := range slices.Concat(core.ReadyThemes, own) {
		if t.ID != is.ID && strings.EqualFold(t.Name, name) {
			return fmt.Errorf("there is a theme %q already: take another name, or change that one if they mean it and it is their own", t.Name)
		}
	}
	return nil
}

func shortLook(l wire.Look) string {
	font := map[string]string{"": "that of the theme", wire.Lato: "Lato", wire.JetBrains: "JetBrains Mono"}[l.Font]
	t, _ := themeOf(l.Own, l.Theme) // it was checked
	return fmt.Sprintf("The theme is %s now, and the font is %s.", colorsOf(t), font)
}

func colorsOf(t wire.Theme) string {
	return fmt.Sprintf("%q (ID %s, bg %s, text %s, accent %s)", t.Name, t.ID, t.BG, t.Text, t.Accent)
}

func allOfLook(l *wire.Look) string {
	text := ""
	if l == nil {
		usual := core.UsualLook()
		l, text = &usual, "No app has told Swarm its look yet, so this is the usual one, and can be another than they see. "
	}
	text += shortLook(*l) + "\n\nReady themes; Ink has JetBrains Mono by itself, all others Lato:"
	for _, t := range core.ReadyThemes {
		text += "\n- " + colorsOf(t)
	}
	text += "\n\nTheir own:"
	for _, t := range l.Own {
		text += "\n- " + colorsOf(t)
	}
	if len(l.Own) == 0 {
		text += " none"
	}
	return text
}
