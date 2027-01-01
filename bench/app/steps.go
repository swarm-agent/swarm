package main

import (
	"cmp"
	"encoding/json"
	"errors"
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
	"swarm/bench/services/standin"
	"swarm/internal/provider"
	"swarm/wire"
)

type doing struct {
	name string
	do   func(*person)
}

// talking is what goes on in the other window.
var talking = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"voice mode", (*person).talks},
	{"close the window", (*person).closes},
}

// over is somebody who talks over Swarm, in a window of its own.
var over = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"over the first answer", (*person).overTheFirst},
	{"a single yes", (*person).saysYes},
	{"talking over it", (*person).overIt},
	{"close the window", (*person).closes},
}

// echoes is Swarm that hears itself, in one more window.
var echoes = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"its own voice", (*person).itself},
	{"close the window", (*person).closes},
}

// forgets is voice mode that nobody turns off.
var forgets = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"nobody says anything", (*person).silence},
	{"close the window", (*person).closes},
}

// looking is what goes on in one more: what voice mode looks like.
var looking = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"marks stay with their words", (*person).marksStay},
	{"words", (*person).looksLikeWords},
	{"close the window", (*person).closes},
}

// anywhere is the key that works from any program, alone.
var anywhere = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"new thread", (*person).newThread},
	{"a key from any program", (*person).fromAnywhere},
	{"close the window", (*person).closes},
}

var steps = []doing{
	{"first start", (*person).firstStart},
	{"a key in the first start", (*person).firstKey},
	{"first project", (*person).firstProject},
	{"new thread", (*person).newThread},
	{"copy text", (*person).copies},
	{"task goes in", (*person).task},
	{"change an agent model", (*person).agentModel},
	{"command waits for an OK", (*person).asks},
	{"stop an agent", (*person).stops},
	{"speak to Swarm", (*person).speaks},
	{"automations", (*person).automations},
	{"usage", (*person).usage},
	{"settings", (*person).settings},
	{"sign in on a page", (*person).signsIn},
	{"connect with a key", (*person).connects},
	{"choose a model", (*person).chooses},
	{"fold both sides", (*person).folds},
	{"pull an edge", (*person).widens},
	{"move a panel", (*person).moves},
	{"links and tables", (*person).linksAndTables},
	{"choose models in the composer", (*person).composerModels},
	{"how an agent waits", (*person).waits},
	{"one model with two names", (*person).twoNames},
	{"close the window", (*person).closes},
}

// accompanied is the companion, in a window of its own beside the others.
var accompanied = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"new thread", (*person).newThread},
	{"command waits for an OK", (*person).asks},
	{"the companion", (*person).companion},
	{"what the companion is called", (*person).callsIt},
	{"the companion has it done", (*person).wholePath},
	{"goals", (*person).keepsGoals},
	{"a thread of a goal is taken over", (*person).takesOver},
	{"a goal waits", (*person).goalWaits},
	{"why the companion failed", (*person).keepsReason},
	{"the companion changes its character", (*person).changesCharacter},
	{"a key from any program", (*person).fromAnywhere},
	{"talk with the companion", (*person).talksToCompanion},
	{"close the window", (*person).closes},
}

// Where things are in the window, from app/src/home: mod.rs, sides.rs and settings.rs. Main
// buttons are not here: they are found by their color.
var (
	window = image.Rect(0, 0, width, height)
	left   = image.Rect(0, 0, 250, height)
	right  = image.Rect(width-290, 0, width, height)
	middle = image.Rect(left.Max.X, 52, right.Min.X, height-126) // what is said, without the head and the box to write in
	page   = image.Rect(left.Max.X, 52, width, height)           // a page goes on where the agents are in a thread
	reply  = image.Rect(left.Max.X+28, 125, left.Max.X+328, 165) // the first answer; what the person said is above it, at the right

	box           = image.Pt(500, height-84)
	stopIt        = image.Pt(right.Min.X-72, height-49) // at the end of the box, while something works
	agent         = image.Pt(right.Min.X+110, 112)      // the first agent at the right
	agentRow      = image.Rect(right.Min.X+10, agent.Y-16, width-10, agent.Y+16)
	toThreads     = image.Pt(80, 67)         // the line that shows all threads or hides them
	toAutomations = image.Pt(140, height-48) // the names at the lower edge, as the next two
	toUsage       = image.Pt(23, height-20)
	toSettings    = image.Pt(140, height-20)
	closePage     = image.Pt(width-38, 26)
	foldLeft      = image.Pt(left.Max.X-28, 26) // in the heads of the panels, at the edge to the middle
	foldRight     = image.Pt(right.Min.X+28, 26)
	backLeft      = image.Pt(strip/2, 26) // in what is left of them
	backRight     = image.Pt(width-strip/2, 26)
	pauseAll      = image.Pt(width-93, 95)
	graphite      = image.Pt(420, 149) // the first and the last theme, at the top of the settings
	sand          = image.Pt(996, 149)
	keys          = image.Rect(page.Max.X-240, page.Min.Y, page.Max.X, 520) // the buttons for a key in the settings, at the right of those under Voice
	allow         = image.Pt(0, 40)                                         // from the button of the first provider to where it is once somebody is signed in
	talk          = image.Rect(220, 0, 980, height-70)                      // the page with the providers, above the button that goes on
	another       = image.Pt(280, 517)                                      // below the provider that is ready, on the page for it
	foot          = image.Rect(0, height-80, width, height)                 // of a page of the first start
)

const strip = 46 // the width of a folded panel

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

type panel struct {
	Over bool // on the other side
	Wide float64
}

type look struct {
	Theme   string
	NoLeft  bool `json:"no_left"`
	NoRight bool `json:"no_right"`
	Threads panel
	Agents  panel
	List    bool // all threads are at the left
}

// looks reads how the window looks from the file in which the app keeps it: app/src/place.rs.
// Swarm does not know it.
func (p *person) looks() look {
	var known struct{ Look look }
	b, err := os.ReadFile(filepath.Join(p.home, ".config", "swarm-app.json"))
	if errors.Is(err, os.ErrNotExist) {
		return known.Look // nothing was chosen yet
	}
	need(0, err)
	need(0, json.Unmarshal(b, &known))
	return known.Look
}

// threads shows all threads at the left, or only what waits and what works.
func (p *person) threads(all bool) {
	if p.looks().List == all {
		return
	}
	p.click(toThreads)
	p.until(fmt.Sprint("a click on the line at the left does not do this: all threads are there ", all), func() bool { return p.looks().List == all })
	p.stillBut(middle) // the companion can be there, who always moves before anything is said
}

// inThreads is the first line of the open list. What works, what waits for the person and what automations run in is above it.
func (p *person) inThreads() image.Point {
	return p.inList(len(p.listed()) - 1)
}

// listed are the threads of the open list from the first line to the last, without those that are pinned, which stand higher.
func (p *person) listed() (list []wire.Session) {
	above := map[string]bool{}
	for _, s := range p.sessions() {
		if s.Status == wire.Running && s.Asks == nil {
			above[cmp.Or(s.Chat, s.ID)] = true
		} else if s.Asks != nil {
			above[s.ID] = true
		}
	}
	for _, a := range need(p.C.Automations(bg)) {
		above[a.Chat] = true
	}
	var settings []wire.Setting
	need(0, p.C.Settings(bg, &settings))
	for _, s := range settings {
		if _, on := s.Mark(); on {
			above[strings.TrimPrefix(strings.TrimPrefix(s.Key, wire.Pinned), wire.Archived)] = true
		}
	}
	for _, s := range p.sessions() {
		if s.Kind == wire.Chat && !above[s.ID] {
			list = append(list, s)
		}
	}
	slices.SortStableFunc(list, func(a, b wire.Session) int { return cmp.Compare(b.Updated, a.Updated) })
	return
}

// sides waits until the panels reach this far into the window.
func (p *person) sides(what string, l, r int) {
	p.until(fmt.Sprintf("the window does not show %s: its panels do not reach %d and %d into it", what, l, r), func() bool {
		nowL, nowR := p.look().sides()
		return nowL == l && nowR == r
	})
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

// still waits until nothing moves but Pip, who always does a little.
func (p *person) still() { p.stillBut(image.Rectangle{}) }

// stillBut is the same where something else is meant to move too.
func (p *person) stillBut(in image.Rectangle) {
	p.until("the window does not come to rest", func() bool {
		was := p.look()
		time.Sleep(200 * time.Millisecond)
		now := p.look()
		return now.changed(was, p.view)-now.changed(was, pip)-now.changed(was, in) < 100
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

// lastKey finds the button for a key of the last provider that has a button, however many there
// are and whatever they say. It comes from the end, and leaves the button less than 100 above the
// lower edge of this part of the window.
func (p *person) lastKey(in image.Rectangle) (at image.Point) {
	p.wheel("5", 40)
	p.still()
	p.until("the last button for a key does not come down to the lower edge", func() bool {
		if now, there := p.look().quiet(in); there && now.Y+100 > in.Max.Y {
			at = now
			return true
		}
		p.wheel("4", 1) // moves it by about 80
		p.still()
		return false
	})
	return
}

// firstProvider finds the button of the first provider in the settings, whatever is above it, and leaves room below it.
func (p *person) firstProvider() (at image.Point) {
	p.wheel("4", 40)
	p.still()
	p.until("the button of the first provider does not come up from the lower edge", func() bool {
		var there bool
		if at, there = p.look().highestFill(page, 38); there && at.Y < height/2 {
			return true
		}
		p.wheel("5", 1) // moves it by about 80
		p.still()
		return false
	})
	return
}

// wheel turns it down with 5 and up with 4.
func (p *person) wheel(way string, times int) {
	p.xdo("mousemove", "600", "400", "click", "--repeat", fmt.Sprint(times), "--delay", "10", way, "mousemove", fmt.Sprint(width/2), "2")
}

// opensNewest clicks the first line of the open list, where the thread stands in which something happened last.
func (p *person) opensNewest() {
	p.threads(true)
	p.stillBut(middle)
	p.opensLine(p.inThreads())
}

func (p *person) opensLine(at image.Point) {
	p.click(at)
	p.until("a click did not open the thread at the left", func() bool {
		s := p.look()
		return !p.companionOpen() && apart(s.at(12, at.Y), s.at(3, at.Y)) > 15
	})
}

// opensThread clicks the line of this one in the open list.
func (p *person) opensThread(id string) {
	p.threads(true)
	p.stillBut(middle)
	list := p.listed()
	i := slices.IndexFunc(list, func(s wire.Session) bool { return s.ID == id })
	if i < 0 {
		fail("the thread %s is not in the list", id)
	}
	p.opensLine(p.inList(len(list) - 1 - i))
}

// roomFor is how many threads the open list has at most, so that all of its lines are in sight.
const roomFor = 12

// fresh is a thread in which nothing was said yet, and it is open. The app begins none, so another client makes it, and
// the person opens it at the left.
func (p *person) fresh() (chat wire.Session) {
	if list := p.listed(); len(list) >= roomFor {
		for _, s := range list[roomFor-1:] {
			p.set("archived:"+s.ID, true)
		}
	}
	chat = need(p.C.Create(bg, wire.NewSession{Kind: wire.Chat}))
	p.opensNewest()
	return
}

// say writes the first message of a new thread and gives the thread, once it has answered.
func (p *person) say(text string) (chat wire.Session) {
	chat = p.fresh()
	p.click(box)
	p.write(text)
	p.key("Return")
	p.until("the thread has not answered", func() bool {
		chat = need(p.C.Session(bg, chat.ID))
		return chat.Status != wire.Running && chat.Messages > 1
	})
	if chat.Status != wire.Idle || chat.Error != "" {
		fail("the thread is %s: %s", chat.Status, chat.Error)
	}
	if got := p.messages(chat.ID, "user"); len(got) != 1 || got[0] != text {
		fail("%q was written, and Swarm got %q", text, got)
	}
	p.thread = chat.ID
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

// hasShop puts a small repository into the home folder.
func (p *person) hasShop() {
	need(0, os.Mkdir(filepath.Join(p.home, "shop"), 0o755))
	need(0, os.WriteFile(filepath.Join(p.home, "shop", "README.md"), []byte("A shop for tea.\n"), 0o644))
	p.git("init", "-q", "-b", "main")
	p.git("add", "-A")
	p.git("commit", "-q", "-m", "first")
}

func (p *person) firstStart() {
	p.hasShop()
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
	if !older {
		p.press("to begin", window)
		p.until("the providers have no page", func() bool { return p.asksAbout() == "Provider" })
	}
}

// firstKey opens the field for a key at the last service that takes one, far down on the page with the
// providers. The field, its button and what is wrong have to be above the button that goes on.
func (p *person) firstKey() {
	p.view.Min.X = 350 // the companion at the left of it moves
	defer func() { p.view.Min.X = 0 }()
	p.still()
	was := p.look()
	p.click(another)
	p.shows("all providers", talk, was)
	at := p.lastKey(talk)
	was = p.look()
	p.click(at)
	p.shows("the field for a key", talk, was)
	wrong := "made-up-wrong-" + p.good[len(p.good)-9:]
	seen := func(what string) {
		p.write(wrong)
		p.until("the button to connect is not in view "+what, func() bool { _, there := p.look().button(talk); return there })
	}
	seen("once the field is open")
	p.key("Return")
	red := func() bool { return p.look().reds(talk) > 100 }
	p.until("what is wrong with the key is not in view", red)
	seen("below what is wrong")
	if !red() {
		fail("what is wrong with the key is not in view while another one is written")
	}
	if p.all != "" {
		p.keep(p.all, "wrong key in the first start")
	}
	p.key("Escape")
	p.until("the form is still open", func() bool { _, there := p.look().button(talk); return !there })
	p.until("what was wrong with the key stays without the form", func() bool { return !red() })
	p.wheel("5", 40)
	p.still()
}

// firstProject goes through the pages that are left, with what is chosen on them.
func (p *person) firstProject() {
	was := p.look()
	if older {
		p.suggestedProject()
	} else {
		p.press("to go on with the provider", foot)
		p.until("the companion has no page", func() bool { return p.asksAbout() == "Companion" })
		p.press("to keep the companion", foot)
		p.until("the projects have no page", func() bool { return p.asksAbout() == "Projects" })
		p.press("to add the project", foot)
	}
	p.until("the project was not added", func() bool {
		list := need(p.C.Projects(bg))
		return len(list) == 1 && strings.EqualFold(list[0].Name, "Shop") && len(list[0].Folders) == 1 && list[0].Folders[0] == filepath.Join(p.home, "shop")
	})
	if !older {
		p.until("Auto and Bypass have no page", func() bool { return p.asksAbout() == "Safety" })
		p.press("to go on with Auto", foot)
		p.until("the first start does not end at the companion", p.companionOpen)
		var name string
		if p.setting(wire.CompanionName, &name); name == "" {
			fail("the companion has no name after the first start")
		}
	}
	for name, part := range map[string]image.Rectangle{"the threads": left, "the agents": right, "the main screen": middle} {
		p.shows(name, part, was)
	}
}

// suggestedProject is the first start before 0.2.0, where a model looks for the projects.
func (p *person) suggestedProject() {
	talk := image.Rect(0, 0, width/2, height) // without the buttons of the providers
	first := p.press("to look for repositories", talk)
	p.until("the Orchestrator suggested no project", func() bool {
		list := p.sessions()
		return len(list) == 1 && list[0].Status == wire.Idle && len(p.messages(list[0].ID, "assistant")) == 2
	})
	p.press("to add the project", talk, first)
}

// companionToCome is what the app keeps while the first start is not over.
func (p *person) companionToCome() bool { return p.asksAbout() != "" }

// asksAbout is the page of the first start.
func (p *person) asksAbout() string {
	var known struct{ Step string }
	b, _ := os.ReadFile(filepath.Join(p.home, ".config", "swarm-app.json"))
	json.Unmarshal(b, &known)
	return known.Step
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

const answer = "Your shop sells tea. It has one file, and nothing in it is broken."

func (p *person) newThread() {
	model := plays(answer)
	model.Model += "&as=anthropic/claude-haiku-5-5&in=2000&out=500" // so the page usage has something to show
	p.set("orchestrator", model)
	p.threads(true)
	chat := p.say("What does my shop do?")
	if got := p.messages(chat.ID, "assistant"); len(got) != 1 || got[0] != answer {
		fail("the answer is %q", got)
	}
	p.still() // the text that is written live gives way to the message
	p.shows("the answer", reply, p.before)
	p.shows("the new thread at the left", left, p.before)
}

// copies selects the beginning of the answer, copies it into the box, and sends it: so Swarm
// can say what was in the box.
func (p *person) copies() {
	line := image.Rect(reply.Min.X, 140, reply.Min.X+140, 158)
	rest := image.Rect(line.Max.X+15, line.Min.Y, right.Min.X, line.Max.Y)
	p.pull(image.Pt(line.Min.X, 149), image.Pt(line.Max.X, 149))
	p.until("the window does not show which text is selected", func() bool {
		s := p.look()
		return s.changed(p.before, line) > line.Dx()*line.Dy()/2 && s.changed(p.before, rest) < least(rest)
	})
	p.key("ctrl+c")
	p.click(box)
	p.still()
	was := p.look()
	p.key("ctrl+v")
	p.shows("the copied text in the box", image.Rect(reply.Min.X, box.Y-100, stopIt.X-50, box.Y+20), was) // it grows with long text
	was = p.look()
	p.key("Return")
	var got []string
	p.until("the copied text did not arrive, or got no answer", func() bool {
		got = p.messages(p.thread, "user")
		return len(got) == 2 && len(p.messages(p.thread, "assistant")) == 2 && need(p.C.Status(bg)).Running == 0
	})
	if n := len(got[1]); n < 10 || n > 40 || !strings.HasPrefix(answer, got[1]) {
		fail("the beginning of %q was selected and copied, and Swarm got %q", answer, got[1])
	}
	p.shows("the copied text in the thread", image.Rect(middle.Min.X, reply.Max.Y, middle.Max.X, middle.Max.Y), was)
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
	p.until("the icon of the companion does not say that something waits", func() bool { return p.look().accents(companionWaits) > 40 })
	p.wholeCard()
	if _, err := os.Stat(done); err == nil {
		fail("the command ran before anybody said yes")
	}
	p.click(center(companionIcon)) // one click from there it can be allowed too
	p.until("a click did not open the companion", p.companionOpen)
	// Pip waves above it, so the window does not come to rest.
	p.until("the companion does not show the command", func() bool { _, there := p.look().button(foot); return there })
	p.modelPicture("companion, a command waits")
	time.Sleep(time.Second) // to read it: a click that comes sooner does not count
	p.press("to allow the command", foot)
	p.agentOf(chat.ID, "did not go on after the OK", func(t wire.Session) bool { return t.Asks == nil && t.Status == wire.Idle })
	if _, err := os.Stat(done); err != nil {
		fail("the command was allowed and did not run: %v; the agent heard %q", err, p.messages(t.ID, "tools"))
	}
	p.until("the window still shows the command that waited", func() bool { _, there := p.look().button(foot); return !there })
}

// wholeCard looks at what the left says while a command waits, at its usual width. A line that is cut goes on until
// less than a letter fits before its end, or before the button beside it.
func (p *person) wholeCard() {
	const gap = 30                                                                          // more than a letter, the 8 before the button and the 7 in it
	first, waits, from, to := image.Rect(0, 58, 0, 76), image.Rect(0, 112, 0, 130), 36, 233 // how much works is between them
	p.until("the left does not say that something waits", func() bool { return p.look().accents(image.Rect(16, waits.Min.Y, from-6, waits.Max.Y)) > 60 })
	s := p.look()
	// free is the widest room without ink in a line, from its first word to the end.
	free := func(line image.Rectangle, from, to int) (most int) {
		last := from
		for x := from; x <= to; x++ {
			if x == to || s.ink(image.Rect(x, line.Min.Y, x+1, line.Max.Y)) > 0 {
				most, last = max(most, x-last), x
			}
		}
		return
	}
	for what, room := range map[string]int{"how many work": free(first, from, to), "what waits": free(waits, from, to)} {
		if room < gap {
			fail("at the left %s is cut: %d free beside it", what, room)
		}
	}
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
	p.workingModel(chat.ID)
	time.Sleep(time.Second) // Stop takes no click before a person can have read it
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

// goTo opens a page with the mouse. Its name at the left is lit while it is there, more than
// the one under the mouse is.
func (p *person) goTo(name string, line image.Point) {
	was := p.look()
	p.click(line)
	p.until("the name at the left does not say that the page "+name+" is open", func() bool {
		s := p.look()
		return apart(s.at(line.X-12, line.Y), s.at(left.Min.X+3, line.Y)) > 15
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

	p.still()
	top := p.look()
	turn := func(way string) {
		p.xdo("mousemove", fmt.Sprint(page.Min.X+400), "500", "click", "--repeat", "40", "--delay", "10", way, "mousemove", fmt.Sprint(width/2), "2")
	}
	turn("5")
	p.changes("the end of the page after the wheel", page, top)
	turn("4")
	p.as("the wheel did not bring back the top of the page", page, top)

	// Their colors behind the page and in the panels, from app/src/theme.rs.
	themes := []struct {
		id          string
		at          image.Point
		page, panel uint32
	}{{"sand", sand, 0xfbf8f2, 0xf3ede2}, {"graphite", graphite, 0x18191b, 0x1f2023}}
	for _, t := range themes {
		p.click(t.at)
		p.until("the theme "+t.id+" was not chosen", func() bool { return p.looks().Theme == t.id })
		p.until("the window does not have the colors of the theme "+t.id, func() bool {
			s := p.look()
			return s.back(page) == t.page && s.back(left) == t.panel && s.ink(page) >= least(page) && s.ink(left) >= least(left)
		})
	}
	p.as("the page is not back as it was before the other theme", window, top)
}

// service is the last one that is connected with a key, and paged one with a page to sign in on.
const service, paged = "openrouter", "chatgpt"

// signsIn goes the way of the browser: out to a page, and back to the app, which brings the answer
// to Swarm. At first the person does not allow the use of the plan, which is a state of its own.
func (p *person) signsIn() {
	is := func() wire.Provider { return need(p.C.Providers(bg))[paged] }
	p.shop.Account.Be(standin.Person{Name: "ada", Lasts: 3600, NoPlan: true})
	signIn := p.firstProvider()
	was := p.look()
	p.click(signIn)
	p.shows("that it waits for the browser", page, was)
	p.visits(1)
	if now := is(); !now.Connected || now.Ready {
		fail("signed in without the use of the plan, but it is %+v", now)
	}
	red := func() bool { return p.look().reds(page) > 100 }
	p.until("the window does not say that the plan cannot be used", red)
	if p.all != "" {
		p.keep(p.all, "signed in without the plan")
	}
	p.shop.Account.Be(standin.Person{Name: "ada", Lasts: 3600})
	p.click(signIn.Add(allow))
	p.visits(2)
	if now := is(); !now.Ready || now.Use == nil {
		fail("signed in, but it is %+v", now)
	}
	p.until("the window still says that the plan cannot be used", func() bool { return !red() })
	p.press("after the first sign-in", image.Rect(page.Min.X+400, signIn.Y, page.Max.X, height))
	p.until("the message after the first sign-in is still there", func() bool {
		_, there := p.look().button(image.Rect(page.Min.X+400, signIn.Y, page.Max.X, height))
		return !there
	})
}

// connects pastes a key that is wrong and one that is right, and looks for them everywhere.
func (p *person) connects() {
	is := func() wire.Provider { return need(p.C.Providers(bg))[service] }
	p.paste = p.lastKey(keys) // the models below it are in view too
	was := p.look()
	p.click(p.paste)
	p.shows("the field for a key", page, was)
	form := p.look()
	wrong := "made-up-wrong-" + p.good[len(p.good)-9:]
	p.write(wrong)
	p.key("Return")
	red := func() bool { return p.look().reds(page) > 100 }
	p.until("the window does not say that the key is wrong", red)
	p.as("the field is not empty after the wrong key", image.Rect(page.Min.X, p.paste.Y+20, page.Max.X, p.paste.Y+70), form)
	if is().Connected {
		fail("a wrong key was kept")
	}
	p.write(p.good)
	p.press("to connect", page)
	p.until("the provider is not ready with a good key", func() bool { return is().Ready })
	p.until("the window still says that the key is wrong", func() bool { return !red() })
	// Another one is in use, and a model was chosen by hand. Both stay until the person says so.
	used := func() (name string) { p.setting(wire.InUse, &name); return }
	chosen := func() (a wire.Agent) { p.setting("orchestrator", &a); return }
	if used() != paged || !strings.HasPrefix(chosen().Model, "script/") {
		fail("after another provider was connected %q is in use, and the Orchestrator has %q", used(), chosen().Model)
	}
	row := image.Rect(page.Max.X-400, p.paste.Y-20, page.Max.X, p.paste.Y+60)
	p.press("to use this one", row)
	p.until("the new provider is not in use", func() bool { return used() == service && chosen().Model == "" })
	p.until("the button to use it is still there", func() bool { _, there := p.look().button(row); return !there })
	p.set("checks", wire.Agent{Model: "script/judge=RISKY"})
	secrets := append(p.shop.Account.Saw().Secrets, p.good, wrong)
	filepath.WalkDir(p.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == filepath.Join(p.swarm, "keys") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, key := range secrets {
			if strings.Contains(string(b), key) {
				fail("a key, or a part of a sign-in, is in the file %s", strings.TrimPrefix(path, p.dir))
			}
		}
		return nil
	})
}

// chooses searches in the models of all providers, takes one with Enter, and then another effort.
func (p *person) chooses() {
	p.wheel("5", 2) // the last buttons for a key are above where that of the service was, and its models are in view
	p.still()
	now := func() (a wire.Agent) { p.setting("orchestrator", &a); return }
	was := p.look()
	model, there := was.highestFill(image.Rect(page.Min.X, p.paste.Y, page.Max.X, height), 28)
	if !there {
		fail("there is no button for the model of the Orchestrator")
	}
	p.click(model)
	p.shows("the models", page, was)
	p.until("the end of the list of models, with the effort below it, is not in view", func() bool {
		return p.look().accents(image.Rect(page.Min.X, 500, page.Max.X, height)) > 500
	})
	p.write(flashWords)
	p.still()
	if p.all != "" {
		p.keep(p.all, "models")
	}
	p.key("Return")
	p.until("the model was not chosen", func() bool { return now().Model == flashModel })
	p.still()
	effort := now().Effort
	first, there := p.look().highestFill(image.Rect(page.Min.X+170, page.Min.Y, page.Min.X+450, height), 28) // not the button of a model or a provider
	if !there {
		fail("there is no button for an effort")
	}
	p.click(first)
	p.until("the effort was not chosen", func() bool { a := now(); return a.Model == flashModel && a.Effort != effort && a.Effort != "" })
}

// folds folds both panels away and brings them back: with the buttons, and with the keys.
func (p *person) folds() {
	p.key("Escape")
	p.shows("the thread", middle, p.before)
	p.shows("the agents", right, p.before)
	p.still()
	open := p.look()
	key := func(k string) func() { return func() { p.key(k) } }
	click := func(at image.Point) func() { return func() { p.click(at) } }
	for _, way := range []struct {
		name                      string
		left, right, backL, backR func()
	}{
		{"the button", click(foldLeft), click(foldRight), click(backLeft), click(backRight)},
		{"the key", key("ctrl+b"), key("ctrl+alt+b"), key("ctrl+b"), key("ctrl+alt+b")},
	} {
		for _, s := range []struct {
			do       func()
			what     string
			noL, noR bool
		}{
			{way.left, "fold the threads", true, false},
			{way.right, "fold the agents", true, true},
			{way.backL, "bring the threads back", false, true},
			{way.backR, "bring the agents back", false, false},
		} {
			s.do()
			p.until(way.name+" did not "+s.what, func() bool { k := p.looks(); return k.NoLeft == s.noL && k.NoRight == s.noR })
			l, r := left.Dx(), right.Dx()
			if s.noL {
				l = strip
			}
			if s.noR {
				r = strip
			}
			p.sides("that "+way.name+" did "+s.what, l, r)
			if s.noL && s.noR {
				p.shows("the thread between folded sides", window, open)
			}
		}
		p.as("the window is not as it was before folding with "+way.name, window, open)
	}
}

// widens pulls the edge of the threads into the middle, and back.
func (p *person) widens() {
	const more = 80
	for _, wide := range []int{left.Dx() + more, left.Dx()} {
		now, _ := p.look().sides()
		p.pull(image.Pt(now, 400), image.Pt(wide, 400))
		p.until(fmt.Sprintf("pulling the edge of the threads did not make them %d wide", wide), func() bool { return p.looks().Threads.Wide == float64(wide) })
		p.still() // while it is pulled it has that width too
		p.sides("the threads as wide as they were pulled", wide, right.Dx())
	}
	p.as("the window is not as it was before the edge was pulled", window, p.before)
}

// moves pulls the agents by their head to the side of the threads, and back.
func (p *person) moves() {
	const y = 26
	p.pull(image.Pt(right.Min.X+150, y), image.Pt(300, y))
	p.until("pulling the head of the agents did not put them at the left", func() bool { return p.looks().Agents.Over })
	p.sides("both panels at the left", left.Dx()+right.Dx(), 0)
	p.shows("the agents beside the threads", image.Rect(left.Max.X, 52, left.Max.X+right.Dx(), height), p.before)
	p.as("the threads did not stay where they were", left, p.before)
	p.pull(image.Pt(left.Max.X+120, y), image.Pt(width-200, y))
	p.until("pulling the head of the agents did not put them back at the right", func() bool { return !p.looks().Agents.Over })
	p.sides("the agents at the right again", left.Dx(), right.Dx())
	p.as("the window is not as it was before the agents were moved", window, p.before)
}

func (p *person) closes() {
	had := len(p.sessions())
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
	if n := len(p.sessions()); n != had || n == 0 {
		fail("Swarm goes on without the window, but has %d sessions and had %d", n, had)
	}
}
