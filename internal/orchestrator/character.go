package orchestrator

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"swarm/app/src/looks"
	"swarm/docs"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with its own character and its name. A client draws it, and the core sees to it that nothing is worn that
// was not drawn, except the ready ones, which every client can draw.
var characterTools = []tools.Tool[*bench]{
	tools.Shows("character", "What you look like. list gives the ready characters, with what each looks like. wear with ready puts one of them on at once, without drawing. read gives the design that you wear and how to write one. try has a design drawn: you get pictures of its nine states, or what is wrong with it. A new look gets a name of its own from you in its line name, such as Snail. wear without ready puts on the design that you tried last, once you saw its pictures and nothing was wrong. name gives you the name that the person wants to call you.",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["list","read","try","wear","name"]},
			"ready":{"type":"string","description":"with wear: the name of a ready character, as list gives it"},
			"design":{"type":"string","description":"with try: the whole text of the design"},
			"same":{"type":"boolean","description":"with try: true if this is still the look whose name it has, only a little changed, such as bigger eyes. Never for something else, such as a snail made from Pip"},
			"name":{"type":"string","description":"with name: your new name, at most 20 letters"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Do, Ready, Design, Name string
			Same                    bool
		}) (a tools.Answer, err error) {
			if (in.Do == "try") != (in.Design != "") {
				return a, fmt.Errorf("design belongs to try, and only there: wear takes what you tried last")
			}
			if in.Ready != "" && in.Do != "wear" {
				return a, fmt.Errorf("ready belongs to wear, and only there")
			}
			if in.Same && in.Do != "try" {
				return a, fmt.Errorf("same belongs to try, and only there")
			}
			if (in.Do == "name") != (in.Name != "") {
				return a, fmt.Errorf("name belongs to name, and only there")
			}
			switch in.Do {
			case "list":
				all, err := b.core.Designs(ctx)
				if err != nil {
					return a, err
				}
				worn := looks.Pip
				if all.Worn != nil {
					worn = all.Worn.Text
				}
				a.Text = "The ready characters, with their main color and that of their light:\n"
				for _, l := range looks.All() {
					a.Text += "\n- " + l.Name + ": " + l.Like
					if strings.TrimSpace(l.Text) == strings.TrimSpace(worn) {
						a.Text += " (you wear this one)"
					}
				}
			case "read":
				all, err := b.core.Designs(ctx)
				if err != nil {
					return a, err
				}
				text := looks.Pip
				if all.Worn != nil {
					text = all.Worn.Text
				}
				a.Text = fmt.Sprintf("The person calls you %q. You wear this design:\n\n", b.chat.Title) + text + "\n\nHow to write one:\n\n" + docs.Avatar
			case "try":
				png, err := b.core.TryDesign(ctx, in.Design, in.Same)
				if err != nil {
					return a, err
				}
				a.Text = "It can be drawn, and you do not wear it yet. The picture has its nine states, from left to right: idle, listening, thinking in the first row, speaking, working, needs the person in the second, done, trouble, asleep in the third. " +
					"Is it what the person asked for? Is the face whole, in its place and easy to see in each, and is nothing cut off, torn or in the wrong place? Correct what is off and try again, or wear it."
				a.Pictures = [][]byte{png}
			case "wear":
				wear := b.core.WearTried
				if in.Ready != "" {
					all := looks.All()
					i := slices.IndexFunc(all, func(l looks.Look) bool { return strings.EqualFold(l.Name, strings.TrimSpace(in.Ready)) })
					if i < 0 {
						return a, fmt.Errorf("there is no ready character %q: list gives their names", in.Ready)
					}
					wear = func(ctx context.Context) (wire.Design, error) { return b.core.Wear(ctx, wire.Wear{Text: all[i].Text}) }
				}
				d, err := wear(ctx)
				if err != nil {
					return a, err
				}
				a.Text = "You wear " + d.Name + " now."
			case "name":
				name, err := b.core.Name(ctx, in.Name)
				if err != nil {
					return a, err
				}
				a.Text = "You are called " + name + " now. What you wear is as it was."
			default:
				return a, fmt.Errorf("there is no %q: it is list, read, try, wear or name", in.Do)
			}
			return a, nil
		}),
}
