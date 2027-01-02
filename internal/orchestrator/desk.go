// Package orchestrator is what the person talks to: a chat that knows every
// project and hands out work. Here is only what it is told and what it can do; the
// core runs it like any other agent.
//
// Each group of tools is one file. A tool changes nothing itself: it asks the core,
// which other clients use through the API in the same way.
package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"swarm/internal/afar"
	"swarm/internal/core"
	"swarm/internal/mcp"
	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/internal/tools"
	"swarm/wire"
)

// Desk is where all chats work.
type Desk struct {
	pc      pc
	far     *afar.Far
	servers *mcp.Servers
}

// New makes the desk. home is the folder below which the person keeps projects, and far what the companion sees of
// other computers. servers have tools for threads and the companion.
func New(home string, far *afar.Far, servers *mcp.Servers) (*Desk, error) {
	p, err := newPC(home)
	return &Desk{p, far, servers}, err
}

// all is everything the Orchestrator can do.
var all = join(projectTools, environmentTools, taskTools, questionTools, laterTools, lookTools, tools.Browses(func(b *bench) tools.Chrome { return b.core.Browser(b.chat.ID) }))

func join(groups ...[]tools.Tool[*bench]) (list []tools.Tool[*bench]) {
	for _, g := range groups {
		list = append(list, g...)
	}
	return
}

// bench is the place of one chat.
type bench struct {
	*Desk
	pc      pc // like the desk's, and with the projects that are elsewhere
	core    *core.Core
	files   *core.Shelf
	chat    wire.Session
	can     []tools.Tool[*bench]
	use     *mcp.Use
	system  string
	wait    *core.Wait // what wait_for was judged for last, and why there is none
	waitErr error
	afield  bool // the call that runs had something from another computer
}

func (d *Desk) Open(ctx context.Context, c *core.Core, chat wire.Session) (core.Bench, error) {
	shelf := c.Shelf(chat.ID)
	b := &bench{Desk: d, pc: d.pc, core: c, files: shelf, chat: chat, can: all, use: mcp.NewUse(d.servers, shelf)}
	if chat.Kind == wire.Companion {
		b.can = append(companionTools[:len(companionTools):len(companionTools)], mcp.Offer[*bench](b.use, "When the person writes to you, Swarm tells you which there are.")...)
	} else {
		b.can = append(all[:len(all):len(all)], mcp.Offer[*bench](b.use, d.servers.AtFirst())...)
	}
	b.pc.elsewhere = func(ctx context.Context) (folders []string) {
		list, _ := c.Projects(ctx) // without them, less can be read
		for _, p := range list {
			folders = append(folders, p.Folders...)
		}
		return
	}
	var err error
	b.system, err = b.prompt(ctx)
	return b, err
}

// Others and Said are for learning about the person: see internal/core/learn.go.
func (d *Desk) Others() (list [][2]string) {
	for _, c := range d.far.Computers() {
		if c.Answers {
			list = append(list, [2]string{c.ID, c.Name})
		}
	}
	return
}

func (d *Desk) Marks() map[string]bool {
	all := map[string]bool{}
	for _, c := range d.far.Computers() {
		maps.Copy(all, c.Marks)
	}
	return all
}

func (d *Desk) Said(ctx context.Context, computer string, in wire.SaidAsked) (wire.Said, error) {
	for _, c := range d.far.Computers() {
		if c.ID == computer {
			return c.Said(ctx, in)
		}
	}
	return wire.Said{}, errors.New("this computer is no longer in the list")
}

func (d *Desk) Servers() string { return d.servers.Now() }

func (b *bench) Branch() string         { return "" }
func (b *bench) System() string         { return b.system }
func (b *bench) Tools() []provider.Tool { return tools.Offer(b.can) }

// Judged is only needed for tools of MCP servers, files from there and what a thread waits for: the others change only what Swarm itself keeps, and files with all their versions.
func (b *bench) Judged(ctx context.Context, call provider.Call) (permit.Command, bool) {
	if mcp.Calls(call) && (b.astray(ctx, call) != nil || b.borrowed(ctx, call) != nil) { // Run says why, and nobody is asked
		b.use.Drop()
		return permit.Command{}, false
	}
	b.wait, b.waitErr = nil, nil
	cmd, ok := b.use.Judged(ctx, call)
	if call.Name == "wait_for" && b.chat.Kind == wire.Chat {
		cmd, ok = b.aim(call.Input)
	}
	cmd.Title = b.chat.Title
	return cmd, ok
}

func (b *bench) Run(ctx context.Context, call provider.Call, _ string) provider.Result {
	b.afield = false
	if err := b.astray(ctx, call); err != nil {
		return provider.Result{ID: call.ID, Name: call.Name, Text: err.Error(), Failed: true, Afar: true}
	}
	if err := b.borrowed(ctx, call); err != nil {
		return provider.Result{ID: call.ID, Name: call.Name, Text: err.Error(), Failed: true}
	}
	r := tools.Run(ctx, b.can, b, call)
	if b.chat.Kind == wire.Companion && mcp.Calls(call) && len(r.Text) > mostAnswer {
		r.Text = strings.ToValidUTF8(r.Text[:mostAnswer], "") + fmt.Sprintf("\n[Swarm: the answer was cut after %d bytes, as it stays in your conversation. Ask for less, or have a thread do it, which gets more]", mostAnswer)
	}
	r.Afar = b.afield
	return r
}

// mostAnswer is how many bytes the companion gets of what a tool of an MCP server answered.
const mostAnswer = 20_000

// borrowed refuses what would make a thing that the companion learned by itself look like the word of the person: threads, goals and
// what is remembered count as that later, see SaidBefore in the core. It finds what is there word for word. The rest is in the rules.
// It also refuses what only the person can have begun.
func (b *bench) borrowed(ctx context.Context, call provider.Call) error {
	if b.chat.Kind != wire.Companion {
		return nil
	}
	would, own := "count as the word of the person there", false
	switch {
	case mcp.Calls(call):
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("nothing was called: the person did not begin this turn, and nothing else is a reason to use a tool of an MCP server. Tell them what you would do, or ask with ask: their answer lets you")
		}
		would = "go to the MCP server"
	case call.Name == "appearance":
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("the look stays as it is: the person did not begin this turn, and nothing else is a reason to change it")
		}
		return nil
	case call.Name == "agents_model", call.Name == "start_thread" && choosesModel(call):
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("nothing was done, and every model stays as it is: the person did not begin this turn, and nothing else is a reason to choose a model")
		}
		if call.Name == "agents_model" {
			return nil
		}
	case call.Name == "voice":
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("no voice was made or saved: the person did not begin this turn. It costs them credits, and nothing else is a reason for it")
		}
		would = "go to the service that makes voices"
	case call.Name == "remember":
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("the person did not begin this turn. What is remembered of them changes only when they say so to you")
		}
		own = true
	case slices.Contains([]string{"add_goal", "change_goal", "finish_goal", "answer_question"}, call.Name):
		own = true
	case slices.Contains([]string{"start_thread", "write_thread", "write", "edit"}, call.Name): // agents and threads read the files too
	default:
		return nil
	}
	var in map[string]any
	json.Unmarshal(call.Input, &in) // what it cannot read the tool refuses
	for _, goes := range []string{"forget", "forget_about", "words"} {
		delete(in, goes)
	}
	if call.Name == "edit" {
		delete(in, "old") // it goes
	}
	item, err := b.core.Borrowed(ctx, own, textsIn(in)...)
	if err == nil && item != "" {
		err = fmt.Errorf("nothing was done: this has something that is only in your own memory, %q, and it would %s. Leave it out, or ask them first if it matters", item, would)
	}
	return err
}

func textsIn(v any) (list []string) {
	switch v := v.(type) {
	case string:
		list = []string{v}
	case []any:
		for _, x := range v {
			list = append(list, textsIn(x)...)
		}
	case map[string]any:
		for _, x := range v {
			list = append(list, textsIn(x)...)
		}
	}
	return
}

func (b *bench) Resume(context.Context, func(string) ([]provider.Call, error)) error { return nil }

// Everything a chat does is saved at once, so there is nothing to clean up.

func (b *bench) Save(context.Context) (bool, error) { return false, nil }
func (b *bench) Unfinished() bool                   { return false }
func (b *bench) Repeats(provider.Call) bool         { return false }
func (b *bench) Setup() (permit.Command, bool)      { return permit.Command{}, false }
func (b *bench) Begin(context.Context, string)      {}
func (b *bench) Fill(_ context.Context, do func()) error {
	do()
	return nil
}
func (b *bench) Astray() bool                { return false }
func (b *bench) Hold() string                { return "" }
func (b *bench) Unhold()                     {}
func (b *bench) Open() string                { return "" }
func (b *bench) WithNews(text string) string { return text }
func (b *bench) Untold() string              { return "" }
func (b *bench) Close()                      {}
func (b *bench) Leave() error                { return nil }
