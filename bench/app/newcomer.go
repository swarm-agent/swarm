package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/wire"
)

// newcomers is somebody who never had Swarm: the whole first start with nothing but a key for Google, and one small
// change by an agent. No script plays a model. It looks at what is there afterwards, and at no words of a model.
var newcomers = []doing{
	{"the first page", (*person).firstPage},
	{"connect Google", (*person).connectsGoogle},
	{"choose a cheap model", (*person).choosesCheap},
	{"add the project", (*person).addsProject},
	{"make the companion", (*person).makesCompanion},
	{"get a small change", (*person).getsChange},
	{"close the window", func(p *person) { p.closes(); p.leaksNothing() }},
}

const (
	// The cheapest one whose price is not about to change, for the threads and the agents.
	cheapWords = "3.5 flash lite"
	cheapModel = "google/gemini-3.5-flash-lite"

	oneAnswer = 2 * time.Minute // for one answer with all that it looks at before
	allThree  = 4 * time.Minute // for a companion, a thread and an agent one after the other

	openingFile = "opening.txt"
	openingLine = "Open every day from 9 to 5"
)

// firstBar is the box to write in on the first start, which has no panels beside it.
var firstBar = image.Rect((width-720)/2, height-20-92, (width+720)/2, height-20)

var (
	talkLeft = image.Rect(0, 0, width/2, height)       // without the buttons of the providers
	goOn     = image.Rect(0, height-80, width, height) // the foot of the step for the companion
	getKey   = image.Pt(95, 0)                         // from the button to connect
	keyField = image.Pt(300, -91)                      // and its field from there
)

// google is the real one, or the stand-in for it.
type google struct {
	key  string
	base string // the address of its API
	real bool
}

// newcomer goes through it with the stand-in, or with the real Google: then the key comes in over the standard input, where no
// other process sees it. A Google that does not answer, or not for this key, ends the program without a result.
func (r *run) newcomer(real bool) {
	r.google = &google{key: "made-up-" + strings.ToLower(filepath.Base(r.dir)), real: real, base: "https://generativelanguage.googleapis.com/v1"}
	if real {
		r.google.key = strings.TrimSpace(string(Must(io.ReadAll(io.LimitReader(os.Stdin, 4096)))))
	}
	all := Must(os.MkdirTemp(r.tmp, "swarm-newcomer"))
	fmt.Println("  pictures of every step are in", all)
	defer r.end()
	r.goesWith("", newcomers, all, func(p *person) { Must(0, p.google.lists()) })
}

// begins gives what Swarm is started with.
func (g *google) begins(shop *standin.Server) string {
	if g.real {
		return ""
	}
	g.base = shop.URL + "/google"
	shop.Take("google", g.key)
	shop.Answers(newcomersModel)
	return `--stand-in "` + shop.URL + `"`
}

// ask gives what Google itself says, not what Swarm makes of it. No error has the key or an answer of Google in it.
func (g *google) ask(method, path string, body []byte) (int, error) {
	q, err := http.NewRequestWithContext(bg, method, g.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	q.Header.Set("X-Goog-Api-Key", g.key)
	q.Header.Set("Content-Type", "application/json")
	a, err := (&http.Client{Timeout: time.Minute}).Do(q)
	if err != nil {
		return 0, fmt.Errorf("Google cannot be reached: %w", err)
	}
	a.Body.Close()
	return a.StatusCode, nil
}

// lists asks for the models, which costs nothing.
func (g *google) lists() error {
	code, err := g.ask("GET", "/models?pageSize=1000", nil)
	if err == nil && code != 200 {
		err = fmt.Errorf("Google does not take this key now: it answers with %d", code)
	}
	return err
}

// thinks says why a model at Google does not answer at all: no money, a limit, or trouble there.
func (g *google) thinks() error {
	b := Must(json.Marshal(in{"model": strings.TrimPrefix(cheapModel, "google/"), "input": "Say yes.", "store": false}))
	code, err := g.ask("POST", "/interactions", b)
	if err == nil && (code == 401 || code == 402 || code == 403 || code == 429 || code >= 500) {
		err = fmt.Errorf("Google gives no answers for this key now: it answers with %d", code)
	}
	return err
}

// untilGoogle waits for something that a model has to do. If it does not come because of Google, nothing is said about Swarm.
func (p *person) untilGoogle(most time.Duration, what string, is func() bool) {
	wrong := ""
	end := time.Now().Add(most)
	p.untilFor(most+time.Minute, what, func() bool {
		if is() {
			return true
		}
		all := append(p.sessions(), need(p.C.Companion(bg)).Session)
		for _, s := range all {
			switch {
			case s.Status == wire.Failed:
				wrong = fmt.Sprintf("%q failed: %s", s.Title, s.Error)
			case s.Asks != nil:
				wrong = fmt.Sprintf("%q waits for an OK, which nothing here needs: %s", s.Title, s.Asks.Command)
			}
		}
		if wrong == "" && time.Now().Before(end) {
			return false
		}
		p.keep(p.all, "where it stopped")
		for _, s := range all {
			said := p.messages(s.ID, "assistant")
			fmt.Printf("  %s %q with %s is %s %s, and said last: %.300q\n", s.Kind, s.Title, s.Model, s.Status, s.Error, strings.Join(said[max(0, len(said)-1):], ""))
			if s.Rests > 0 {
				Must(0, fmt.Errorf("%s, because Google has no room for this key now: %s", what, s.Error))
			}
		}
		if err := p.google.thinks(); err != nil {
			Must(0, fmt.Errorf("%s: %w", what, err))
		}
		fail("%s: %s", what, cmp.Or(wrong, fmt.Sprint("not even after ", most)))
		return false
	})
}

func (p *person) firstPage() {
	p.hasShop()
	p.open()
	p.until("the app started no Swarm", func() bool { _, err := p.C.Status(bg); return err == nil })
	for name, is := range need(p.C.Providers(bg)) {
		if is.Ready || is.Connected {
			fail("%s is connected before anybody connected it", name)
		}
	}
	p.drawn()
	p.shows("the first start", window, p.before)
	p.until("the first start has no provider to connect", func() bool { _, there := p.look().quiet(window); return there })
	p.still()
}

// connectsGoogle finds the button by its place among the providers. Before the key is written, the page for a key that this form
// opens has to be Google's: no other service may ever get it, and nothing but the hidden field.
func (p *person) connectsGoogle() {
	all := need(p.C.Providers(bg))
	var below int // so many providers come after it, each with a button
	for name, is := range all {
		if name > "google" && !is.VoiceOnly {
			below++
		}
	}
	p.wheel("5", 40)
	p.still()
	view := talk
	for range below {
		at, there := p.look().quiet(view)
		if !there {
			fail("the first start does not have a button for each provider")
		}
		view.Max.Y = at.Y - 19 // above this button
	}
	at, there := p.look().quiet(view)
	if !there {
		fail("the first start has no button for Google")
	}
	was := p.look()
	p.click(at)
	p.shows("the field for a key", talk, was)
	connect := func() bool { _, there := p.look().button(talk); return there }
	p.write("x")
	p.until("what is written does not go into the field for the key", connect)
	p.still()
	give, _ := p.look().button(talk)
	p.click(give.Add(getKey))
	p.until("Get a key opens no page", func() bool { return p.log("opened") != "" })
	if page := p.log("opened"); page != all["google"].KeyPage || page == "" {
		fail("the button for Google opens the form of another provider, with the page %s", page)
	}
	// The app gives the keyboard to the box for messages at that click, so a key that is pasted right after it can be read there.
	// That is a fault of the app. Until it is gone, a person has to click into the field again, and so does this, whether the fault is there or not.
	fmt.Println("  known fault of the app, not judged here: after Get a key a person has to click into the field for the key again")
	p.click(give.Add(keyField))
	p.key("BackSpace")
	p.until("the field for the key does not get empty", func() bool { return !connect() })
	p.writeSecret(p.google.key)
	p.press("to connect", talk)
	p.untilGoogle(patience, "Google is not ready with its key", func() bool { return need(p.C.Providers(bg))["google"].Ready })
	p.until("Google is ready, and not in use", func() bool { var used string; p.setting(wire.InUse, &used); return used == "google" })
	p.until("nothing goes on once Google is connected", func() bool { _, there := p.look().button(talkLeft); return there })
	p.still()
}

// choosesCheap takes the same model for the threads and for the agents, in the list above the box to write in.
func (p *person) choosesCheap() {
	at := image.Pt(firstBar.Min.X+36, firstBar.Max.Y-27)
	p.openModels(firstBar, at)
	p.takeModel(firstBar, cheapWords)
	p.until("the model for threads was not chosen", func() bool { return p.modelSetting("orchestrator").Model == cheapModel })
	p.still()
	p.openModels(firstBar, at)
	p.showsWhose(firstBar, false)
	p.otherModels(firstBar)
	p.takeModel(firstBar, cheapWords)
	p.until("the model for agents was not chosen", func() bool { return p.modelSetting("tasks").Model == cheapModel })
	p.still()
}

// addsProject has the Orchestrator look, and takes what it suggests.
func (p *person) addsProject() {
	p.press("to look for repositories", talkLeft)
	p.untilGoogle(oneAnswer, "the Orchestrator did not end its look at the repositories", func() bool {
		list := p.sessions()
		return len(list) == 1 && list[0].Status == wire.Idle && list[0].Messages > 1
	})
	p.still()
	p.keep(p.all, "4 a project is suggested")
	for range 10 { // a model can say much below it
		if _, there := p.look().button(talkLeft); there {
			break
		}
		p.wheel("4", 2)
		p.still()
	}
	p.press("to add the project", talkLeft)
	p.until("the project was not added", func() bool {
		list := need(p.C.Projects(bg))
		return len(list) == 1 && slices.Equal(list[0].Folders, []string{filepath.Join(p.home, "shop")})
	})
	p.until("the step for the companion does not come", p.companionToCome)
	p.until("the step for the companion has no button", func() bool { _, there := p.look().button(goOn); return there })
	time.Sleep(time.Second) // its character moves, so the window never rests
}

// makesCompanion goes on with the character and the name that are there.
func (p *person) makesCompanion() {
	p.press("to go on with the companion", goOn)
	p.until("the first start is not over", func() bool { return !p.companionToCome() })
	p.until("the companion has no name", func() bool { var name string; p.setting(wire.CompanionName, &name); return name != "" })
	p.until("the conversation with the companion is not open", p.companionOpen)
	for name, part := range map[string]image.Rectangle{"the threads": left, "the agents": right, "the companion": middle} {
		p.shows(name, part, p.before)
	}
}

// getsChange asks where the first start ends, which is at the companion.
func (p *person) getsChange() {
	p.write("In the project with my shop, add a file " + openingFile + " with exactly this one line in it: " + openingLine)
	p.key("Return")
	var did wire.Session
	p.untilGoogle(allThree, "no agent brought in the change", func() bool {
		for _, s := range p.sessions() {
			if s.Kind == wire.Task && s.Status == wire.Idle && s.Merged != "" {
				did = s
			}
		}
		return did.ID != ""
	})
	p.untilGoogle(oneAnswer, "the threads did not end after the change", func() bool { return need(p.C.Status(bg)).Running == 0 })
	if did = need(p.C.Session(bg, did.ID)); did.Unfinished || did.Error != "" || did.Waits != "" || did.Status != wire.Idle {
		fail("the task did not end well: %+v", did)
	}
	if got := p.git("show", "main:"+openingFile); got != openingLine {
		fail("%s in the branch main has %q", openingFile, got)
	}
	if got := p.git("show", "main:README.md"); got != "A shop for tea." || p.git("status", "--porcelain") != "" {
		fail("more than the asked-for file is different: README.md has %q, and git status says %q", got, p.git("status", "--porcelain"))
	}
	p.shows("the answer of the companion", middle, p.before)
	for _, u := range need(p.C.Usage(bg, "provider,model")) {
		if u.Group["provider"] != "google" {
			fail("another provider than Google was used: %+v", u)
		}
		fmt.Printf("  %s: %d steps, %+v, %.4f dollars by the list price, %d steps without a price\n", u.Group["model"], u.Steps, u.Tokens, float64(u.Cost)/1e9, u.Unpriced)
	}
}

// leaksNothing looks into every file of this Swarm, its home and the agent's work.
func (p *person) leaksNothing() {
	if !p.google.real {
		if _, wrong := p.shop.Seen(); len(wrong) > 0 {
			fail("Google was not asked as it wants to be: %s", strings.Join(wrong, "; "))
		}
	}
	need(0, filepath.WalkDir(p.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == filepath.Join(p.swarm, "keys") {
			return nil
		}
		if b, _ := os.ReadFile(path); bytes.Contains(b, []byte(p.google.key)) {
			fail("the key is in the file %s", strings.TrimPrefix(path, p.dir))
		}
		return nil
	}))
}

// newcomersModel is what the stand-in for Google says: each does the one thing that it is there for, and then ends.
func newcomersModel(r standin.Request) standin.Turn {
	called := slices.ContainsFunc(r.Messages, func(m standin.Message) bool { return len(m.Calls) > 0 })
	does := func(name string, input in) standin.Turn {
		return standin.Turn{Text: "I do that now.", Calls: []standin.Call{{Name: name, Input: input}}}
	}
	has := func(tool string) bool { return !called && slices.Contains(r.Tools, tool) }
	switch {
	case has("start_thread"):
		return does("start_thread", in{"title": "Write the opening hours", "text": "Add " + openingFile + " to the shop, with this line: " + openingLine})
	case has("start_task") && len(r.Messages) > 0 && strings.Contains(r.Messages[len(r.Messages)-1].Text, openingFile):
		return does("start_task", in{"project": "Shop", "title": "Write the opening hours", "brief": "Add " + openingFile})
	case has("suggest_projects"):
		return does("suggest_projects", in{"projects": []in{{"name": "Shop", "about": "A shop for tea.", "folders": []string{"~/shop"}}}})
	case has("write"):
		return does("write", in{"path": openingFile, "text": openingLine + "\n"})
	}
	return standin.Turn{Text: "It is done."}
}
