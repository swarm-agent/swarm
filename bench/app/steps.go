package main

import (
	"encoding/json"
	"fmt"
	"image"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/wire"
)

var steps = []struct {
	name string
	do   func(*person)
}{
	{"first start", (*person).firstStart},
	{"new thread", (*person).newThread},
	{"task goes in", (*person).task},
	{"command waits for an OK", (*person).asks},
	{"stop an agent", (*person).stops},
	{"automations", (*person).automations},
	{"usage", (*person).usage},
	{"settings", (*person).settings},
	{"fold both sides", (*person).folds},
	{"close the window", (*person).closes},
}

// Where things are in the window, from app/src/home/mod.rs. Main buttons are not here:
// they are found by their color.
var (
	window = image.Rect(0, 0, width, height)
	left   = image.Rect(0, 0, 250, height)
	right  = image.Rect(width-290, 0, width, height)
	middle = image.Rect(left.Max.X, 52, right.Min.X, height-90)  // what is said, without the head and the box to write in
	page   = image.Rect(left.Max.X, 52, width, height)           // a page goes on where the agents are in a thread
	reply  = image.Rect(left.Max.X+28, 125, left.Max.X+328, 165) // the first answer; what the person said is above it, at the right

	box           = image.Pt(500, height-49)
	stopIt        = image.Pt(right.Min.X-72, height-49) // at the end of the box, while something works
	agent         = image.Pt(right.Min.X+110, 112)      // the first agent at the right
	agentRow      = image.Rect(right.Min.X+10, agent.Y-16, width-10, agent.Y+16)
	toAutomations = image.Pt(60, height-98)
	toUsage       = image.Pt(60, height-62)
	toSettings    = image.Pt(60, height-26)
	closePage     = image.Pt(width-38, 26)
	foldLeft      = image.Pt(left.Max.X+29, 26)
	foldRight     = image.Pt(right.Min.X-29, 26)
	pauseAll      = image.Pt(width-93, 95)
	dark          = image.Pt(380, height-39) // at the end of the settings
	light         = image.Pt(435, height-39)
)

type in = map[string]any

func call(name string, input in) provider.Call {
	return provider.Call{Name: name, Input: Must(json.Marshal(input))}
}

// plays is a model that uses these tools in answer to the first message, one after the
// other, and then says something.
func plays(says string, calls ...provider.Call) wire.Agent {
	list := [][]provider.Call{}
	for _, c := range calls {
		list = append(list, []provider.Call{c})
	}
	return wire.Agent{Model: "script/" + url.Values{"do": {string(Must(json.Marshal(list))), "[]"}, "say": {says}}.Encode()}
}

func (p *person) set(key string, value any) { need(0, p.C.Set(bg, key, value)) }

func (p *person) sessions() []wire.Session {
	list, _, err := p.C.Sessions(bg, 100)
	return need(list, err)
}

// setting reads one setting of Swarm.
func (p *person) setting(key string, into any) {
	var list []struct {
		Key   string
		Value json.RawMessage
	}
	need(0, p.C.Settings(bg, &list))
	for _, s := range list {
		if s.Key == key {
			need(0, json.Unmarshal(s.Value, into))
		}
	}
}

type look struct {
	Light   bool
	NoLeft  bool `json:"no_left"`
	NoRight bool `json:"no_right"`
}

func (p *person) looks() (l look) {
	p.setting("app", &l)
	return
}

// shows waits until a part of the window has something in it and is no longer as it was.
func (p *person) shows(what string, in image.Rectangle, old *picture) {
	p.until("the window does not show "+what, func() bool {
		s := p.look()
		return s.ink(in) >= least(in) && s.changed(old, in) >= least(in)
	})
}

// changes waits until a part of the window is no longer as it was, and as waits until it is
// again. What moves by itself, such as the cursor, is less than that.
func (p *person) changes(what string, in image.Rectangle, old *picture) {
	p.until("the window does not show "+what, func() bool { return p.look().changed(old, in) >= least(in) })
}

func (p *person) as(what string, in image.Rectangle, old *picture) {
	p.until(what, func() bool { return p.look().changed(old, in) < least(in) })
}

func least(in image.Rectangle) int { return in.Dx() * in.Dy() / 400 }

// still waits until nothing moves.
func (p *person) still() {
	p.until("the window does not come to rest", func() bool {
		was := p.look()
		time.Sleep(200 * time.Millisecond)
		return p.look().changed(was, window) < 100
	})
}

// press clicks the main button in a part of the window as soon as there is one that stays
// where it is, and gives the place. It is another one than the button that was at not.
func (p *person) press(what string, in image.Rectangle, not ...image.Point) (at image.Point) {
	same := 0
	p.until("there is no button "+what, func() bool {
		now, ok := p.look().button(in)
		if same++; !ok || now != at || slices.Contains(not, now) {
			at, same = now, 0
		}
		return same == 5
	})
	p.click(at)
	return
}

// say writes into the box of a new thread and gives the thread, once it has answered.
func (p *person) say(text string) (chat wire.Session) {
	old := map[string]bool{}
	for _, s := range p.sessions() {
		old[s.ID] = true
	}
	p.key("ctrl+n")
	p.click(box)
	p.write(text)
	p.key("Return")
	p.until("no new thread has answered", func() bool {
		for _, s := range p.sessions() {
			if s.Kind == wire.Chat && !old[s.ID] {
				chat = s
			}
		}
		return chat.ID != "" && chat.Status != wire.Running && chat.Messages > 1
	})
	if chat.Status != wire.Idle || chat.Error != "" {
		fail("the thread is %s: %s", chat.Status, chat.Error)
	}
	if got := p.messages(chat.ID, "user"); len(got) != 1 || got[0] != text {
		fail("%q was written, and Swarm got %q", text, got)
	}
	return
}

func (p *person) messages(session string, role string) (list []string) {
	for _, m := range need(p.C.Messages(bg, session, 0, 1000)) {
		if m.Role == role {
			list = append(list, m.Text)
		}
	}
	return
}

// agentOf waits for the one agent of a thread to be as wanted.
func (p *person) agentOf(chat, what string, is func(wire.Session) bool) (t wire.Session) {
	p.until("the agent "+what, func() bool {
		list := need(p.C.Tasks(bg, chat))
		if len(list) == 1 {
			t = list[0]
		}
		if t.Status == wire.Failed {
			fail("the agent failed: %s", t.Error)
		}
		return len(list) == 1 && is(t)
	})
	return
}

func (p *person) git(args ...string) string {
	c := exec.Command("git", append([]string{"-C", filepath.Join(p.home, "shop"), "-c", "user.name=Person", "-c", "user.email=person@example.com"}, args...)...)
	c.Env = p.env
	out, err := c.CombinedOutput()
	if err != nil {
		fail("git %s: %s", strings.Join(args, " "), out)
	}
	return strings.TrimSpace(string(out))
}

func (p *person) firstStart() {
	need(0, os.Mkdir(filepath.Join(p.home, "shop"), 0o755))
	need(0, os.WriteFile(filepath.Join(p.home, "shop", "README.md"), []byte("A shop for tea.\n"), 0o644))
	p.git("init", "-q", "-b", "main")
	p.git("add", "-A")
	p.git("commit", "-q", "-m", "first")

	p.open()
	p.until("the app started no Swarm", func() bool { _, err := p.C.Status(bg); return err == nil })
	// Before anything is asked: a script is every model, also the one that looks at commands.
	p.set("orchestrator", plays("I put your shop together. Add it, or tell me what to change.", call("suggest_projects",
		in{"projects": []in{{"name": "Shop", "about": "A shop for tea.", "folders": []string{"~/shop"}}}})))
	p.set("tasks", plays("There is nothing to do."))
	p.set("checks", wire.Agent{Model: "script/judge=RISKY"})
	if all := need(p.C.Providers(bg)); all["claude"].Ready || !all["script"].Ready {
		fail("only the script should be ready: %+v", all)
	}
	p.drawn()
	p.shows("the first start", window, p.before)
	talk := image.Rect(0, 0, width/2, height) // without the button that signs in
	first := p.press("to look for repositories", talk)
	p.until("the Orchestrator suggested no project", func() bool {
		list := p.sessions()
		return len(list) == 1 && list[0].Status == wire.Idle && len(p.messages(list[0].ID, "assistant")) == 2
	})
	was := p.look()
	p.press("to add the project", talk, first)
	p.until("the project was not added", func() bool {
		list := need(p.C.Projects(bg))
		return len(list) == 1 && list[0].Name == "Shop" && len(list[0].Folders) == 1 && list[0].Folders[0] == filepath.Join(p.home, "shop")
	})
	for name, part := range map[string]image.Rectangle{"the threads": left, "the agents": right, "the main screen": middle} {
		p.shows(name, part, was)
	}
}

// drawn waits for the first picture of the window. On a busy computer it can stay away until the
// mouse moves, which is a fault, but another one than a window that never shows anything.
func (p *person) drawn() {
	black := func() bool { return p.look().ink(window) == 0 }
	for end := time.Now().Add(patience); black(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			p.xdo("mousemove", "600", "300")
			if time.Sleep(2 * time.Second); !black() {
				fail("the window stayed black for %v, until the mouse moved", patience)
			}
			return
		}
	}
}

func (p *person) newThread() {
	const answer = "Your shop sells tea. It has one file, and nothing in it is broken."
	model := plays(answer)
	model.Model += "&as=anthropic/claude-haiku-5-5&in=2000&out=500" // so the page usage has something to show
	p.set("orchestrator", model)
	chat := p.say("What does my shop do?")
	if got := p.messages(chat.ID, "assistant"); len(got) != 1 || got[0] != answer {
		fail("the answer is %q", got)
	}
	p.still() // the text that is written live gives way to the message
	p.shows("the answer", reply, p.before)
	p.shows("the new thread at the left", left, p.before)
}

// starts lets the Orchestrator start one agent, which plays this.
func (p *person) starts(text, title string, agent wire.Agent) (chat wire.Session) {
	p.set("orchestrator", plays("An agent does it.", call("start_task", in{"project": "Shop", "title": title, "brief": title})))
	p.set("tasks", agent)
	return p.say(text)
}

func (p *person) task() {
	chat := p.starts("Greet the people in my shop", "Write a greeting", plays("The greeting is there.", call("write", in{"path": "greeting.txt", "text": "Welcome!\n"})))
	t := p.agentOf(chat.ID, "did not bring its work in", func(t wire.Session) bool { return t.Status == wire.Idle && t.Merged != "" })
	if got := p.git("show", "main:greeting.txt"); got != "Welcome!" || p.git("rev-parse", "main") != t.Merged {
		fail("the branch main has %q at %s, and the work went in as %s", got, p.git("rev-parse", "main"), t.Merged)
	}
	if b, err := os.ReadFile(filepath.Join(p.home, "shop", "greeting.txt")); err != nil || p.git("status", "--porcelain") != "" {
		fail("the folder with the open branch does not have the work: %q %v", b, err)
	}
	p.shows("the thread with its agent", middle, p.before)
	p.shows("the agent at the right", agentRow, p.before)
}

func (p *person) asks() {
	done := filepath.Join(p.home, "opened")
	chat := p.starts("Open the shop", "Open the shop", plays("It is open.", call("bash", in{"command": "touch " + done + " # RISKY"})))
	t := p.agentOf(chat.ID, "does not wait for an OK", func(t wire.Session) bool { return t.Asks != nil })
	if !strings.Contains(t.Asks.Command, done) {
		fail("the agent asks for another command: %s", t.Asks.Command)
	}
	foot := image.Rect(middle.Min.X, 300, middle.Max.X, height-90)
	p.shows("the command that waits", foot, p.before)
	if _, err := os.Stat(done); err == nil {
		fail("the command ran before anybody said yes")
	}
	p.press("to allow the command", foot)
	p.agentOf(chat.ID, "did not go on after the OK", func(t wire.Session) bool { return t.Asks == nil && t.Status == wire.Idle })
	if _, err := os.Stat(done); err != nil {
		fail("the command was allowed and did not run: %v; the agent heard %q", err, p.messages(t.ID, "tools"))
	}
	p.until("the window still shows the command that waited", func() bool { _, there := p.look().button(foot); return !there })
}

func (p *person) stops() {
	chat := p.starts("Count the tea leaves", "Count the tea leaves", wire.Agent{Model: "script/tokens=100000&rate=40"})
	p.agentOf(chat.ID, "does not work", func(t wire.Session) bool { return t.Status == wire.Running })
	// Its dot, and not the row of another one that was there a moment ago.
	dot := image.Rect(agentRow.Min.X, agentRow.Min.Y, agentRow.Min.X+20, agentRow.Max.Y)
	p.until("the window does not show at the right that the agent works", func() bool { return p.look().accents(dot) > 20 })
	was := p.look()
	p.click(agent)
	p.shows("the page of the agent", middle, was)
	was = p.look()
	p.shows("how the agent goes on writing", middle, was)
	p.click(stopIt)
	p.agentOf(chat.ID, "was not stopped", func(t wire.Session) bool { return t.Status == wire.Stopped })
	// The Orchestrator hears of the stop, and has nothing more to do.
	p.until("something still works after the stop", func() bool { return need(p.C.Status(bg)).Running == 0 })
	p.until("the window goes on changing after the stop", func() bool {
		was := p.look()
		time.Sleep(400 * time.Millisecond)
		return p.look().changed(was, middle) == 0
	})
}

// goTo opens a page with the mouse. Its line at the left is lit while it is there.
func (p *person) goTo(name string, line image.Point) {
	was := p.look()
	p.click(line)
	p.until("the line at the left does not say that the page "+name+" is open", func() bool {
		s := p.look()
		return far(s.at(left.Min.X+12, line.Y), s.at(left.Min.X+3, line.Y))
	})
	p.shows("the page "+name, page, was)
	if p.all != "" {
		p.keep(p.all, "page "+name)
	}
}

func (p *person) automations() {
	p.set("orchestrator", plays("I look after it every day.", call("set_automation", in{"name": "Water the tea", "note": "Water the tea.", "project": "Shop", "every_minutes": 1440})))
	p.say("Water the tea every day")
	if list := need(p.C.Automations(bg)); len(list) != 1 || list[0].Name != "Water the tea" || list[0].At < time.Now().UnixMilli() {
		fail("the automations are %+v", list)
	}
	p.goTo("automations", toAutomations)
	is := func(want bool) func() bool {
		return func() bool {
			var now struct{ Paused bool }
			p.setting("automations", &now)
			return now.Paused == want
		}
	}
	was := p.look()
	p.click(pauseAll)
	p.until("the automations were not paused", is(true))
	p.changes("that they are paused", page, was)
	p.press("to let the automations go on", page)
	p.until("the automations do not go on", is(false))
	p.until("the page still shows that they are paused", func() bool { _, there := p.look().button(page); return !there })
}

func (p *person) usage() {
	p.goTo("usage", toUsage)
	list, err := p.C.Usage(bg, "chat")
	var cost int64
	for _, u := range need(list, err) {
		cost += u.Cost
	}
	if cost == 0 {
		fail("Swarm counted nothing of what the threads used: %+v", list)
	}
	p.until("the page usage shows no bars, though something was used", func() bool { return p.look().accents(page) > 1000 })
	was := p.look()
	p.click(closePage)
	p.shows("the thread after the page was closed", middle, was)
	p.shows("the agents after the page was closed", right, was)
}

func (p *person) settings() {
	was := p.look()
	p.key("ctrl+comma")
	p.shows("the page settings", page, was)
	shown := p.look()
	p.key("Escape")
	p.shows("the thread after Escape", middle, shown)
	p.goTo("settings", toSettings)

	was = p.look()
	p.xdo("mousemove", fmt.Sprint(page.Min.X+400), "500", "click", "--repeat", "40", "--delay", "10", "5")
	p.changes("the end of the page after the wheel", page, was)
	p.still()
	p.click(light)
	p.until("light was not chosen", func() bool { return p.looks().Light })
	p.until("the window did not become light", func() bool { return p.look().back(page)&0xff > 0x80 })
	p.click(dark)
	p.until("dark was not chosen", func() bool { return !p.looks().Light })
	p.until("the window did not become dark again", func() bool {
		s := p.look()
		return s.back(page)&0xff < 0x40 && s.ink(page) >= least(page)
	})
}

func (p *person) folds() {
	p.key("Escape")
	p.shows("the thread", middle, p.before)
	p.shows("the agents", right, p.before)
	p.still()
	open := p.look()
	folded := func(l, r bool) func() bool {
		return func() bool { k := p.looks(); return k.NoLeft == l && k.NoRight == r }
	}
	p.key("ctrl+b")
	p.until("Ctrl B did not fold the left side", folded(true, false))
	p.changes("that the left side is folded", left, open)
	p.key("ctrl+alt+b")
	p.until("Ctrl Alt B did not fold the right side", folded(true, true))
	p.changes("that the right side is folded", right, open)
	p.shows("the thread between folded sides", window, open)
	p.click(foldLeft.Sub(image.Pt(left.Dx(), 0)))
	p.until("a click did not bring the left side back", folded(false, true))
	p.click(foldRight.Add(image.Pt(right.Dx(), 0)))
	p.until("a click did not bring the right side back", folded(false, false))
	p.as("the left side is not back as it was", left, open)
	p.as("the thread is not back as it was", middle, open)
	p.as("the right side is not back as it was", right, open)
}

func (p *person) closes() {
	p.key("alt+F4") // i3 then asks the window to close, like the cross in a corner does
	p.until("the app did not end", func() bool {
		select {
		case <-p.ended:
			p.ended = nil
			return true
		default:
			return false
		}
	})
	if p.appEnd != nil {
		fail("the app ended with %v: %s", p.appEnd, last(p.log("app.log")))
	}
	p.until("the window is still on the screen", func() bool { return p.look().ink(window) == 0 })
	p.until("Swarm still counts the app as connected", func() bool { return need(p.C.Status(bg)).Clients == 0 })
	if n := len(p.sessions()); n < 5 {
		fail("Swarm goes on without the window, but has only %d sessions", n)
	}
}
