package orchestrator

import (
	"context"
	"fmt"

	"swarm/app/src/looks"
	"swarm/docs"
	"swarm/internal/tools"
)

// What the companion does with its own character and its name. A client draws it, and the core sees to it that nothing is worn that
// was not drawn.
var characterTools = []tools.Tool[*bench]{
	tools.Shows("character", "What you look like. read gives the design that you wear and how to write one. try has a design drawn: you get pictures of its nine states, or what is wrong with it. A new look gets a name of its own from you in its line name, such as Snail. wear puts on the design that you tried last, once you saw its pictures and nothing was wrong. name gives you the name that the person wants to call you.",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["read","try","wear","name"]},
			"design":{"type":"string","description":"with try: the whole text of the design"},
			"same":{"type":"boolean","description":"with try: true if this is still the look whose name it has, only a little changed, such as bigger eyes. Never for something else, such as a snail made from Pip"},
			"name":{"type":"string","description":"with name: your new name, at most 20 letters"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Do, Design, Name string
			Same             bool
		}) (a tools.Answer, err error) {
			if (in.Do == "try") != (in.Design != "") {
				return a, fmt.Errorf("design belongs to try, and only there: wear takes what you tried last")
			}
			if in.Same && in.Do != "try" {
				return a, fmt.Errorf("same belongs to try, and only there")
			}
			if (in.Do == "name") != (in.Name != "") {
				return a, fmt.Errorf("name belongs to name, and only there")
			}
			switch in.Do {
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
				d, err := b.core.WearTried(ctx)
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
				return a, fmt.Errorf("there is no %q: it is read, try, wear or name", in.Do)
			}
			return a, nil
		}),
}
