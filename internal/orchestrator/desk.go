// Package orchestrator is what the person talks to: a chat that knows every
// project and hands out work. Here is only what it is told and what it can do; the
// core runs it like any other agent.
//
// Each group of tools is one file. A tool changes nothing itself: it asks the core,
// which other clients use through the API in the same way.
package orchestrator

import (
	"context"

	"swarm/internal/afar"
	"swarm/internal/core"
	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/internal/tools"
	"swarm/wire"
)

// Desk is where all chats work.
type Desk struct {
	pc  pc
	far *afar.Far
}

// New makes the desk. home is the folder below which the person keeps projects, and far what the companion sees of
// other computers.
func New(home string, far *afar.Far) (*Desk, error) {
	p, err := newPC(home)
	return &Desk{p, far}, err
}

// all is everything the Orchestrator can do.
var all = join(projectTools, environmentTools, taskTools, questionTools, laterTools, lookTools)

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
	chat   wire.Session
	can    []tools.Tool[*bench]
	system string
	afield bool // the call that runs had something from another computer
}

func (d *Desk) Open(ctx context.Context, c *core.Core, chat wire.Session) (core.Bench, error) {
	b := &bench{Desk: d, pc: d.pc, core: c, chat: chat, can: all}
	if chat.Kind == wire.Companion {
		b.can = companionTools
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

func (b *bench) Branch() string         { return "" }
func (b *bench) System() string         { return b.system }
func (b *bench) Tools() []provider.Tool { return tools.Offer(b.can) }

// Judged is never needed: these tools change only what Swarm itself keeps.
func (b *bench) Judged(provider.Call) (permit.Command, bool) { return permit.Command{}, false }

func (b *bench) Run(ctx context.Context, call provider.Call) provider.Result {
	b.afield = false
	if err := b.astray(ctx, call); err != nil {
		return provider.Result{ID: call.ID, Name: call.Name, Text: err.Error(), Failed: true, Afar: true}
	}
	r := tools.Run(ctx, b.can, b, call)
	r.Afar = b.afield
	return r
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
