package main

import (
	"fmt"
	"image"
	"os"
	"syscall"
	"time"

	. "swarm/bench/services/standin"
	"swarm/wire"
)

// waits has two agents that wait, one until an end that is known. Its line is the longer one:
// "Waits until 12:38 and then goes on", and "Tries again at 12:38" for the other.
func (p *person) waits() {
	chat := p.sessions()[0]
	for _, s := range p.sessions() {
		if s.Kind == wire.Chat && s.Created > chat.Created {
			chat = s
		}
	}
	end := time.Now().Add(time.Hour).UnixMilli()
	wide := map[string]int{}
	for _, why := range []string{"full", "busy"} {
		was := p.look()
		t := need(p.C.StartTask(bg, wire.NewTask{Chat: chat.ID, Project: "Shop", Title: why, Brief: "x", Model: fmt.Sprintf("script/tokens=20&%s=%d", why, end)}))
		p.until("the agent does not wait", func() bool {
			s := need(p.C.Session(bg, t.ID))
			return s.Rests > 0 && s.Tries == (why == "busy")
		})
		p.shows("the agent that waits", agentRow, was)
		p.still()
		p.modelPicture("an agent waits, " + why)
		s := p.look()
		// The line below its name, up to the gap before how long it works.
		for x, end := agentRow.Min.X+20, 0; x < agentRow.Max.X && (end == 0 || x < end+15); x++ {
			if s.ink(image.Rect(x, agentRow.Max.Y+2, x+1, agentRow.Max.Y+16)) > 0 {
				end = x
				wide[why] = x - agentRow.Min.X
			}
		}
		need(p.C.Stop(bg, t.ID))
	}
	if wide["busy"] < 60 || wide["busy"] > wide["full"]-30 {
		fail("the lines of agents that wait are %v wide", wide)
	}
	p.until("something still works after the stop", func() bool { return need(p.C.Status(bg)).Running == 0 })
}

// twoNames gives the thread and the settings both names of one model, with a list that has only
// the short one and with one that has the full one. The window looks the same with either.
func (p *person) twoNames() {
	var chat wire.Session
	for _, s := range p.sessions() {
		if s.Kind == wire.Chat && s.Created > chat.Created {
			chat = s
		}
	}
	p.set("tasks", wire.Agent{})
	for _, list := range []string{"short", "full"} {
		need(0, os.WriteFile(p.path("claude-list"), []byte(ClaudeHello(ClaudeLists[list])), 0o600))
		need(0, syscall.Kill(p.daemon(), syscall.SIGTERM)) // it keeps a list for minutes
		p.until("Swarm did not end", func() bool { return p.daemon() == 0 })
		again := p.command("swarm", "daemon", "--dir", p.swarm, "--home", p.home)
		again.Path = p.path("bin", "swarm")
		need(0, p.start(again, "again.log"))
		go again.Wait()
		p.until("Claude is not ready", func() bool {
			all, err := p.C.Providers(bg)
			return err == nil && all["claude"].Ready
		})
		p.until("the app did not come back to Swarm", func() bool { return need(p.C.Status(bg)).Clients > 0 })
		need(0, p.C.Set(bg, wire.InUse, "claude"))
		bar := p.composer()
		var first *picture
		for _, name := range []string{"claude/claude-opus-5-6", "claude/opus"} {
			a := wire.Agent{Model: name, Effort: "high"}
			p.set("orchestrator", a)
			need(p.C.SetModel(bg, chat.ID, a))
			p.still()
			p.openModels(bar, p.leadButton())
			p.showsChosen(bar)
			at := p.popup(bar, p.look())
			p.until("the thinking levels are not there for "+name, func() bool {
				return p.look().accents(image.Rect(at.Min.X, at.Max.Y-40, at.Max.X, at.Max.Y)) > 100
			})
			p.still()
			p.modelPicture(fmt.Sprintf("the list has the %s name, the thread %s", list, name[len("claude/"):]))
			if first == nil {
				first = p.look()
			} else if n := p.look().changed(first, bar.Union(at)); n > 100 { // the cursor blinks
				fail("with the %s name in the list, the window shows the two names differently: %d dots", list, n)
			}
			p.key("Escape")
			p.shutModels(bar)
		}
	}
}
