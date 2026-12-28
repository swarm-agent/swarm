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
// other computers. servers have tools for threads.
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
	pc     pc // like the desk's, and with the projects that are elsewhere
	core   *core.Core
	files  *core.Shelf
	chat   wire.Session
	can    []tools.Tool[*bench]
	use    *mcp.Use // nil for the companion
	system string
	afield bool // the call that runs had something from another computer
}

func (d *Desk) Open(ctx context.Context, c *core.Core, chat wire.Session) (core.Bench, error) {
	b := &bench{Desk: d, pc: d.pc, core: c, files: c.Shelf(chat.ID), chat: chat, can: all}
	if chat.Kind == wire.Companion {
		b.can = companionTools
	} else {
		b.use = mcp.NewUse(d.servers)
		b.can = append(all[:len(all):len(all)], mcp.Offer[*bench](b.use)...)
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

func (b *bench) Branch() string         { return "" }
func (b *bench) System() string         { return b.system }
func (b *bench) Tools() []provider.Tool { return tools.Offer(b.can) }

// Judged is only needed for tools of MCP servers: the others change only what Swarm itself keeps, and files with all their versions.
func (b *bench) Judged(ctx context.Context, call provider.Call) (permit.Command, bool) {
	if b.use == nil {
		return permit.Command{}, false
	}
	cmd, ok := b.use.Judged(ctx, call)
	cmd.Title = b.chat.Title
	return cmd, ok
}

func (b *bench) Run(ctx context.Context, call provider.Call) provider.Result {
	b.afield = false
	if err := b.astray(ctx, call); err != nil {
		return provider.Result{ID: call.ID, Name: call.Name, Text: err.Error(), Failed: true, Afar: true}
	}
	if err := b.borrowed(ctx, call); err != nil {
		return provider.Result{ID: call.ID, Name: call.Name, Text: err.Error(), Failed: true}
	}
	r := tools.Run(ctx, b.can, b, call)
	r.Afar = b.afield
	return r
}

// borrowed refuses what would make a thing that the companion learned by itself look like the word of the person: threads, goals and
// what is remembered count as that later, see SaidBefore in the core. It finds what is there word for word. The rest is in the rules.
func (b *bench) borrowed(ctx context.Context, call provider.Call) error {
	if b.chat.Kind != wire.Companion {
		return nil
	}
	switch call.Name {
	case "remember":
		if theirs, _, err := b.core.Begun(ctx, false); err != nil {
			return err
		} else if !theirs {
			return errors.New("the person did not begin this turn. What is remembered of them changes only when they say so to you")
		}
	case "start_thread", "write_thread", "add_goal", "change_goal", "finish_goal", "answer_question", "write", "edit": // agents and threads read the files too
	default:
		return nil
	}
	var in map[string]any
	json.Unmarshal(call.Input, &in) // what it cannot read the tool refuses
	delete(in, "forget")
	if call.Name == "edit" {
		delete(in, "old") // it goes
	}
	var texts []string
	for _, v := range in {
		switch v := v.(type) {
		case string:
			texts = append(texts, v)
		case []any:
			for _, x := range v {
				if s, ok := x.(string); ok {
					texts = append(texts, s)
				}
			}
		}
	}
	item, err := b.core.Borrowed(ctx, texts...)
	if err == nil && item != "" {
		err = fmt.Errorf("nothing was done: this has something that you learned by yourself, %q, and it would count as the word of the person there. Leave it out, or ask them first if it matters", item)
	}
	return err
}

func (b *bench) Resume(context.Context, func(string) ([]provider.Call, error)) error { return nil }

// Everything a chat does is saved at once, so there is nothing to clean up.

func (b *bench) Save(context.Context) (bool, error) { return false, nil }
func (b *bench) Unfinished() bool                   { return false }
func (b *bench) Repeats(provider.Call) bool         { return false }
func (b *bench) Setup() (permit.Command, bool)      { return permit.Command{}, false }
func (b *bench) Begin(context.Context)              {}
func (b *bench) Hold() string                       { return "" }
func (b *bench) Unhold()                            {}
func (b *bench) Open() string                       { return "" }
func (b *bench) WithNews(text string) string        { return text }
func (b *bench) Untold() string                     { return "" }
func (b *bench) Close()                             {}
func (b *bench) Leave() error                       { return nil }
