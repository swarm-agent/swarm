package orchestrator

import (
	"context"
	"fmt"

	"swarm/app/src/looks"
	"swarm/docs"
	"swarm/internal/tools"
)

// What the companion does with its own character. A client draws it, and the core sees to it that nothing is worn that
// was not drawn.
var characterTools = []tools.Tool[*bench]{
	tools.Shows("character", "What you look like. read gives the design that you wear and how to write one. try has a design drawn: you get pictures of its nine states, or what is wrong with it. wear puts on the design that you tried last, once you saw its pictures and nothing was wrong.",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["read","try","wear"]},
			"design":{"type":"string","description":"with try: the whole text of the design"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Do, Design string }) (a tools.Answer, err error) {
			if (in.Do == "try") != (in.Design != "") {
				return a, fmt.Errorf("design belongs to try, and only there: wear takes what you tried last")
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
				a.Text = "You wear this design:\n\n" + text + "\n\nHow to write one:\n\n" + docs.Avatar
			case "try":
				png, err := b.core.TryDesign(ctx, in.Design)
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
			default:
				return a, fmt.Errorf("there is no %q: it is read, try or wear", in.Do)
			}
			return a, nil
		}),
}
