package main

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	known "swarm/internal/keys" // keys is a part of the window here
	"swarm/wire"
)

// newcomers is somebody who never had Swarm: every page of the first start with nothing but a key for one provider, or a sign-in there,
// one small change by an agent, and a picture and a PDF for the model. No script plays a model. It looks at what is there afterwards,
// and at no words of a model but the numbers that only those two files have.
var newcomers = []doing{
	{"the first page", (*person).firstPage},
	{"connect the provider", func(p *person) { p.seller.connect(p) }},
	{"meet the companion", (*person).meetsCompanion},
	{"add the project", (*person).addsProject},
	{"go on with Auto", (*person).takesAuto},
	{"choose a cheap model", (*person).choosesCheap},
	{"get a small change", (*person).getsChange},
	{"send a picture and a PDF", (*person).sendsFiles}, // see sees.go
	{"close the window", func(p *person) { p.closes(); p.leaksNothing(p.seller.name, p.seller.key, p.seller.real) }},
}

const (
	oneAnswer = 2 * time.Minute // for one answer with all that it looks at before
	allThree  = 4 * time.Minute // for a companion, a thread and an agent one after the other

	endOfButtons = width - 130 // where the buttons at the right of the settings have no words, and are as high as they are

	openingFile = "opening.txt"
	openingLine = "Open every day from 9 to 5"
)

// abovePlan is where a box to write in really is: higher where a line below it says whose plan is used.
func (p *person) abovePlan(bar image.Rectangle) image.Rectangle {
	if need(p.C.Providers(bg))[p.seller.id].Use != nil {
		bar = bar.Sub(image.Pt(0, 31))
	}
	return bar
}

var (
	getKey = image.Pt(95, 0)                 // from the button to connect
	offers = image.Rect(220, 0, 980, height) // the page with the providers before one is connected, which has no button that goes on
	saysSo = image.Rect(200, 0, 980, 180)    // the top of the page after that of the providers
)

// seller is a provider: the real one, or the stand-in for it.
type seller struct {
	id, name string
	base     string // the address of its API
	free     string // what it says about a key without money
	think    string // where its models answer, and
	question in     // the smallest question, without the model
	words    string // to find a cheap model in the list, for the threads and the agents
	cheap    string // that model

	signIn func(*person) // how somebody signs in, if it takes no key. Then there is only the stand-in: see signin.go

	key  string
	real bool

	// Only for the real Claude Code: see realClaude.
	program, folder string       // where it is, and where its sign-in is
	account         string       // the address that it is for, which nothing may show
	asks            func() error // why it does not answer without Swarm either
}

// sellers are all providers that have models. All that is special to one is in its line.
var sellers = []seller{
	// The cheapest one whose price is not about to change.
	{id: "google", name: "Google", base: "https://generativelanguage.googleapis.com/v1", free: "/models?pageSize=1000",
		think: "/interactions", question: in{"input": "Say yes.", "store": false}, words: "3.5 flash lite", cheap: "gemini-3.5-flash-lite"},
	{id: "openai", name: "OpenAI", base: "https://api.openai.com/v1", free: "/models",
		think: "/responses", question: in{"input": "Say yes.", "store": false}, words: "gpt-6 luna", cheap: "gpt-6-luna"},
	// At these two it is the one that Swarm recommends for agents. OpenRouter lists its models for anybody, so it is asked about the key.
	{id: "openrouter", name: "OpenRouter", base: "https://openrouter.ai/api/v1", free: "/key",
		think: "/chat/completions", question: chatQuestion, words: flashWords, cheap: "deepseek/deepseek-v4.1-flash-1214"},
	{id: "fireworks", name: "Fireworks", base: "https://api.fireworks.ai/inference/v1", free: "/models",
		think: "/chat/completions", question: chatQuestion, words: "flash 1214", cheap: "accounts/fireworks/models/deepseek-v4p1-flash-1214"},
	{id: "chatgpt", name: "ChatGPT", signIn: (*person).signsInToChatGPT, words: "6.2-sol", cheap: "gpt-6.2-sol"},
	{id: "claude", name: "Claude", signIn: (*person).signsInToClaude, words: "haiku", cheap: "haiku"},
}

var chatQuestion = in{"messages": []in{{"role": "user", "content": "Say yes."}}}

// newcomersOf goes through it with the stand-in for the provider with this name, or for each of them at the same time if there is none.
func newcomersOf(tmp, id string) {
	var all sync.WaitGroup
	for _, s := range sellers {
		if id == "" || id == s.id {
			if s.signIn == nil {
				s.key = "made-up-" + strings.ToLower(rand.Text())
			}
			all.Go(func() { newRun(tmp).newcomer(s) })
		}
	}
	all.Wait()
}

// newcomerFor goes through it with the real provider. The key comes in over the standard input, where no other process sees
// it. A provider that does not answer, or not for this key, ends the program without a result.
//
// For Claude there is no key. It gets the program and the folder with the sign-in, and over the standard input the address of the account.
func newcomerFor(tmp, id string, claude ...string) {
	s := sellers[slices.IndexFunc(sellers, func(s seller) bool { return s.id == id })]
	s.key, s.real = strings.TrimSpace(string(Must(io.ReadAll(io.LimitReader(os.Stdin, 4096))))), true
	if len(claude) > 0 {
		s.program, s.folder, s.account, s.key = claude[0], claude[1], s.key, ""
	}
	newRun(tmp).newcomer(s)
}

func (r *run) newcomer(s seller) {
	r.seller = &s
	defer r.end()
	var all string
	if s.program == "" {
		all = Must(os.MkdirTemp(r.tmp, "swarm-newcomer-"+s.id+"-"))
		fmt.Printf("  %s: pictures of every step are in %s\n", s.name, all)
	} else {
		all = filepath.Join(r.dir, "pictures")
		Must(0, os.Mkdir(all, 0o700))
		defer r.keepsNameless(all)
	}
	r.goesWith(s.name+": ", newcomers, all, func(p *person) {
		p.onlyOwnClaude()
		if s.signIn == nil {
			Must(0, p.seller.lists())
		}
	})
}

// keepsNameless takes the pictures out of the folder of the run, which is removed. Claude Code tells the model the address of the account, so
// it could be in an answer, and then in a picture. So there are none if any file of the run has it, or if the test ended without a result.
func (r *run) keepsNameless(pictures string) {
	found := r.seller.account == ""
	err := filepath.WalkDir(r.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		b, _ := os.ReadFile(path)
		found = found || bytes.Contains(b, []byte(r.seller.account))
		return nil
	})
	if found || err != nil {
		fmt.Printf("  %s: no pictures are kept, because the address of the account could be in them\n", r.seller.name)
		return
	}
	all := Must(os.MkdirTemp(r.tmp, "swarm-newcomer-"+r.seller.id+"-"))
	Must(0, os.CopyFS(all, os.DirFS(pictures)))
	fmt.Printf("  %s: pictures of every step are in %s\n", r.seller.name, all)
}

func (s *seller) connect(p *person) {
	p.view.Min.X = 350 // the companion at the left of the page moves
	defer func() { p.view.Min.X = 0 }()
	if s.signIn != nil {
		s.signIn(p)
	} else {
		p.connectsByKey()
	}
}

func (s *seller) model() string { return s.id + "/" + s.cheap }

// begins gives what Swarm is started with.
func (s *seller) begins(shop *standin.Server) string {
	if s.real {
		return ""
	}
	s.base = shop.URL + "/" + s.id
	shop.Take(s.id, s.key)
	shop.Answers(newcomersModel)
	return `--stand-in "` + shop.URL + `"`
}

// ask gives what the provider itself says, not what Swarm makes of it. No error has the key or an answer in it.
func (s *seller) ask(method, path string, body []byte) (int, error) {
	q, err := http.NewRequestWithContext(bg, method, s.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if s.id == "google" {
		q.Header.Set("X-Goog-Api-Key", s.key)
	} else {
		q.Header.Set("Authorization", "Bearer "+s.key)
	}
	q.Header.Set("Content-Type", "application/json")
	a, err := (&http.Client{Timeout: time.Minute}).Do(q)
	if err != nil {
		return 0, fmt.Errorf("%s cannot be reached: %w", s.name, err)
	}
	a.Body.Close()
	return a.StatusCode, nil
}

// lists asks for something that costs nothing and needs the key.
func (s *seller) lists() error {
	code, err := s.ask("GET", s.free, nil)
	if err == nil && code != 200 {
		err = fmt.Errorf("%s does not take this key now: it answers with %d", s.name, code)
	}
	return err
}

// thinks says why a model there does not answer at all: no money, a limit, or trouble there.
func (s *seller) thinks() error {
	if !s.real {
		return nil // the stand-in always does
	}
	if s.asks != nil {
		return s.asks()
	}
	question := maps.Clone(s.question)
	question["model"] = s.cheap
	code, err := s.ask("POST", s.think, Must(json.Marshal(question)))
	if err == nil && (slices.Contains([]int{401, 402, 403, 412, 429}, code) || code >= 500) {
		err = fmt.Errorf("%s gives no answers for this key now: it answers with %d", s.name, code)
	}
	return err
}

// untilSeller waits for something that a model has to do. If it does not come because of the provider, nothing is said about Swarm.
func (p *person) untilSeller(most time.Duration, what string, is func() bool) {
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
				Must(0, fmt.Errorf("%s, because %s has no room for this key now: %s", what, p.seller.name, s.Error))
			}
		}
		if err := p.seller.thinks(); err != nil {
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
		if (is.Ready || is.Connected) && (name != p.seller.id || p.seller.program == "") {
			fail("%s is connected before anybody connected it", name)
		}
	}
	p.drawn()
	p.shows("the first start", window, p.before)
	p.press("to begin", window)
	p.asked("Provider")
	if p.seller.program == "" { // else the one that is connected stands there alone
		p.until("the first start has no provider to connect", func() bool { _, there := p.look().quiet(offers); return there })
	}
}

// asked waits for a page of the first start.
func (p *person) asked(page string) {
	p.until("the first start does not come to the page "+page, func() bool { return p.asksAbout() == page })
}

// asksToConnect clicks the button of the provider, which it finds by its place among them, and gives what was there before.
func (p *person) asksToConnect(id string) *picture {
	var below int // so many providers come after it, each with a button
	for name, is := range need(p.C.Providers(bg)) {
		if name > id && !is.VoiceOnly {
			below++
		}
	}
	p.wheel("5", 40)
	p.still()
	view := offers
	for range below {
		at, there := p.look().quiet(view)
		if !there {
			fail("the first start does not have a button for each provider")
		}
		view.Max.Y = at.Y - 19 // above this button
	}
	at, there := p.look().quiet(view)
	if !there {
		fail("the first start has no button for %s", id)
	}
	was := p.look()
	p.click(at)
	return was
}

// isConnected waits until the first start goes on with the provider, and says so.
func (p *person) isConnected(id string) {
	p.untilSeller(patience, id+" is not ready", func() bool { return need(p.C.Providers(bg))[id].Ready })
	p.until(id+" is ready, and not in use", func() bool { var used string; p.setting(wire.InUse, &used); return used == id })
	if p.seller.program == "" {
		p.asked("Companion")
		p.until("nothing says that "+id+" is connected", func() bool { return p.look().greens(saysSo) > 3 })
		return
	}
	// What was connected before is only shown, unless the page came before it was known.
	p.until("nothing goes on with "+id, func() bool { _, there := p.look().button(foot); return there || p.asksAbout() == "Companion" })
	if p.asksAbout() == "Provider" {
		p.press("to go on with "+id, foot)
	}
	p.asked("Companion")
}

// greens is how many dots have the color of what went well, in the usual theme.
func (p *picture) greens(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if !far(p.dots[i], 0x7fc8a0) {
			n++
		}
	})
	return
}

func (p *person) connectsByKey() {
	was := p.asksToConnect(p.seller.id)
	p.shows("the field for a key", offers, was)
	p.givesKey(offers, p.seller.id, p.seller.key)
	p.isConnected(p.seller.id)
}

// givesKey pastes the key into the form that is open in this part of the window. Before it is written, the page for a key that the form opens has to be that of the provider:
// no other service may ever get it, and nothing but the hidden field.
func (p *person) givesKey(in image.Rectangle, id, key string) {
	p.write("x")
	p.until("what is written does not go into the field for the key", func() bool { _, there := p.look().button(in); return there })
	p.still()
	give, _ := p.look().button(in)
	connect := func() bool { at, there := p.look().button(in); return there && at == give }
	empty := func() {
		p.key("BackSpace")
		p.until("the field for the key does not get empty", func() bool { return !connect() })
	}
	empty()
	// Nothing is clicked between Get a key and the key, as somebody pastes it. A letter goes first, and only if the hidden field has it
	// does the key follow: the button to connect can only be pressed then.
	p.click(give.Add(getKey))
	p.write("x")
	p.until("after Get a key, what is written does not go into the field for the key", connect)
	p.until("Get a key opens no page", func() bool { return p.log("opened") != "" })
	if page := p.log("opened"); page == "" || page != need(p.C.Providers(bg))[id].KeyPage {
		fail("the button for %s opens the form of another provider, with the page %s", id, page)
	}
	empty()
	p.writeSecret(key)
	p.press("to connect", in)
}

// meetsCompanion goes on with the character and the name that are there.
func (p *person) meetsCompanion() {
	p.press("to go on with the companion", foot)
	p.asked("Projects")
	p.until("the companion has no name", func() bool { var name string; p.setting(wire.CompanionName, &name); return name != "" })
}

// addsProject takes what the app found in the home folder by itself.
func (p *person) addsProject() {
	p.press("to add the project", foot)
	p.until("the project was not added", func() bool {
		list := need(p.C.Projects(bg))
		return len(list) == 1 && slices.Equal(list[0].Folders, []string{filepath.Join(p.home, "shop")})
	})
	p.asked("Safety")
}

// takesAuto ends the first start, where the person can write at once.
func (p *person) takesAuto() {
	p.press("to go on with Auto", foot)
	p.until("the first start is not over", func() bool { return !p.companionToCome() })
	p.until("the conversation with the companion is not open", p.companionOpen)
	for name, part := range map[string]image.Rectangle{"the threads": left, "the agents": right, "the companion": middle} {
		p.shows(name, part, p.before)
	}
	var way string
	if p.setting(wire.Permissions, &way); way != "" && way != wire.Auto {
		fail("Auto was taken, and commands of agents are at %q", way)
	}
	if used := need(p.C.Usage(bg, "model")); len(used) > 0 {
		fail("the first start needs no AI, and asked one: %+v", used)
	}
	p.stillBut(middle)
	bar := p.abovePlan(p.composer())
	words, empty := image.Rect(bar.Min.X+10, bar.Min.Y+10, bar.Max.X-10, bar.Min.Y+46), p.look()
	p.write("Hello")
	p.until("after the first start, what is written does not go into the box", func() bool { return p.look().changed(empty, words) > 60 })
	for range "Hello" {
		p.key("BackSpace")
	}
	p.until("the box does not get empty", func() bool { return p.look().changed(empty, words) < 30 })
}

// choosesCheap takes the same model for the companion and all threads, and for all agents, in the settings: the first start asks for none.
func (p *person) choosesCheap() {
	p.goTo("settings", toSettings)
	for n, of := range []string{"orchestrator", "tasks"} {
		at := p.modelOf(n)
		was := p.look()
		p.click(at)
		p.shows("the models for "+of, page, was)
		p.still()
		p.write(p.seller.words)
		p.still()
		p.keep(p.all, "the models for "+of)
		p.key("Return")
		p.until("the model was not chosen for "+of, func() bool { return p.modelSetting(of).Model == p.seller.model() })
		p.still()
	}
	p.key("Escape")
	p.until("the companion is not there after the settings", p.companionOpen)
}

// modelOf finds the button for the model of the Orchestrator, or with 1 that of the agents, from the top down. They are the first small buttons
// at the right below the last large one for connecting a provider, whichever that is.
func (p *person) modelOf(n int) (at image.Point) {
	p.wheel("4", 60)
	p.still()
	p.until("the settings have no button for a model", func() bool {
		var small []int
		connects := false
		s, from := p.look(), page.Min.Y
		for y := from; y < height; y++ {
			if apart(s.at(endOfButtons, y), fill) < 3 {
				continue
			}
			switch high := y - from; {
			case high >= 36 && high <= 40:
				connects, small = true, nil
			case high >= 28 && high <= 34:
				small = append(small, (from+y)/2)
			}
			from = y + 1
		}
		if !connects || len(small) < 2 {
			p.wheel("5", 2)
			p.still()
			return false
		}
		at = image.Pt(endOfButtons, small[n])
		return true
	})
	return
}

// getsChange asks the companion.
func (p *person) getsChange() {
	p.write("In the project with my shop, add a file " + openingFile + " with exactly this one line in it: " + openingLine)
	p.key("Return")
	var did wire.Session
	p.untilSeller(allThree, "no agent brought in the change", func() bool {
		for _, s := range p.sessions() {
			if s.Kind == wire.Task && s.Status == wire.Idle && s.Merged != "" {
				did = s
			}
		}
		return did.ID != ""
	})
	p.untilSeller(oneAnswer, "the threads did not end after the change", func() bool { return need(p.C.Status(bg)).Running == 0 })
	if did = need(p.C.Session(bg, did.ID)); did.Unfinished || did.Error != "" || did.Waits != "" || did.Status != wire.Idle {
		fail("the task did not end well: %+v", did)
	}
	got := "" // also if there is no such file
	if p.git("ls-tree", "main", openingFile) != "" {
		got = p.git("show", "main:"+openingFile)
	}
	if got != openingLine {
		p.printsMessages()
		if got == "" || !wrote(need(p.C.Messages(bg, did.ID, 0, 1000)), got) {
			fail("%s in the branch main has %q", openingFile, p.nothingPrivate(got))
		}
		p.slips("%s in the branch main has %q, as the model wrote it", openingFile, p.nothingPrivate(got))
	}
	if got := p.git("show", "main:README.md"); got != "A shop for tea." || p.git("status", "--porcelain") != "" {
		fail("more than the asked-for file is different: README.md has %q, and git status says %q", got, p.git("status", "--porcelain"))
	}
	p.shows("the answer of the companion", middle, p.before)
	p.spent()
}

// slips notes that a real model answered wrong, and goes on, so that whatever else is wrong still shows. Only after that does bench/release
// try the same again. A stand-in says what it is told to, so there it is a fault like any other.
func (p *person) slips(f string, a ...any) {
	why := fmt.Sprintf(f, a...)
	if !p.seller.real {
		fail("%s", why)
	}
	Slip("%s: %s", p.step, why)
	p.keepFailed()
}

var (
	// writes is a command that puts something into openingFile, and does not only read it.
	writes = regexp.MustCompile(`(?:>|\btee(?: -a)?)\s*["']?[^\s"'|;&<>]*` + regexp.QuoteMeta(openingFile))
	// changes is one that could make something else of what is there, or of what it writes.
	changes = regexp.MustCompile(`\b(?:sed|perl|python3?|ruby|node|awk|ed|ex|truncate|mv|cp|rm|install|dd|patch|apply|checkout|restore|reset|stash|revert)\b`)
	marks   = regexp.MustCompile("[`\"'*“”„‘’]")
)

// wrote says whether the agent itself put this into openingFile last. If it was told that wrong line, as when it changed on its way from
// the person, if its tools were given something else, or if nobody can tell, the model is not to blame.
func wrote(messages []wire.Message, got string) bool {
	has := func(text, line string) bool {
		if line != openingLine && strings.Contains(openingLine, line) { // a part of the right line is not the wrong one
			text = strings.ReplaceAll(text, openingLine, "")
		}
		return strings.Contains(text, line)
	}
	now, exact := "", false // exact: the right line reached it
	for _, m := range messages {
		if m.Role == "tools" {
			continue
		}
		if m.Role != "assistant" {
			// Also with marks around the line, as in: "Open every day from 9 to 5".
			exact = exact || strings.Contains(m.Text, openingLine)
			if has(m.Text, got) || has(marks.ReplaceAllString(m.Text, ""), marks.ReplaceAllString(got, "")) {
				return false
			}
			continue
		}
		for _, c := range m.Calls {
			var input struct{ Path, Text, Old, New, Command string }
			if json.Unmarshal(c.Input, &input) != nil {
				continue
			}
			its := filepath.Base(input.Path) == openingFile
			switch {
			case c.Name == "write" && its:
				now = input.Text
			case c.Name == "edit" && its && input.Old != "":
				now = strings.ReplaceAll(now, input.Old, input.New)
			case c.Name == "bash" && strings.Contains(input.Command, openingFile):
				wrong := has(input.Command, got)
				right := strings.Contains(input.Command, openingLine)
				if strings.Contains(got, openingLine) { // the right line is in the wrong one
					right = strings.Contains(strings.ReplaceAll(input.Command, got, ""), openingLine)
				}
				switch into := writes.MatchString(input.Command); {
				case into && wrong && !right && !changes.MatchString(input.Command):
					now = got
				case into || wrong || right || changes.MatchString(input.Command):
					now = "" // nobody can tell
				}
			}
		}
	}
	return exact && strings.TrimSpace(now) == got
}

// printsMessages shows on which way the line was changed: what each session was told, said and gave its tools. What the tools answered is
// left out, because a command can show anything of this computer.
func (p *person) printsMessages() {
	for _, s := range append([]wire.Session{need(p.C.Companion(bg)).Session}, p.sessions()...) {
		fmt.Printf("  messages of %s %s:\n", s.Kind, s.ID)
		for _, m := range need(p.C.Messages(bg, s.ID, 0, 1000)) {
			if m.Role == "tools" {
				continue
			}
			if m.Text != "" {
				fmt.Printf("    %s: %.4000q\n", m.Role, p.nothingPrivate(m.Text))
			}
			for _, c := range m.Calls {
				var input any // read first, as a value can be written in another way in JSON
				if json.Unmarshal(c.Input, &input) != nil {
					input = "(not readable)"
				}
				fmt.Printf("    %s uses %s: %.4000q\n", m.Role, c.Name, p.nothingPrivate(fmt.Sprint(input)))
			}
		}
	}
}

var mailAddress = regexp.MustCompile(`[\p{L}\p{N}._%+-]+(?:@|%40)[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)+`)

// nothingPrivate takes out of a text what must not be in the log of a run: all that leaksNothing looks for, what internal/keys knows,
// and every mail address, as Claude Code tells the model that of the account.
func (p *person) nothingPrivate(text string) string {
	const gone = "[hidden]"
	for _, s := range append(p.secrets(p.seller.key), p.seller.account) {
		if s != "" {
			text = strings.ReplaceAll(text, s, gone)
		}
	}
	text = claudeToken.ReplaceAllString(text, gone)
	_, text = known.Unpublishable(known.Hide(text))
	return mailAddress.ReplaceAllString(text, gone)
}

// spent says what all of it took so far, and that nobody else was asked.
func (p *person) spent() {
	for _, u := range need(p.C.Usage(bg, "provider,model")) {
		if u.Group["provider"] != p.seller.id {
			fail("another provider than %s was used: %+v", p.seller.name, u)
		}
		fmt.Printf("  %s: %s: %d steps so far, %+v, %.4f dollars by the list price, %d steps without a price\n", p.seller.name, u.Group["model"], u.Steps, u.Tokens, float64(u.Cost)/1e9, u.Unpriced)
		if p.seller.program != "" && u.Plan < u.Cost {
			fmt.Printf("  %s: only %.4f dollars of that are in the plan, so the rest can cost money\n", p.seller.name, float64(u.Plan)/1e9)
		}
	}
}

// claudeToken is a part of the sign-in of a real Claude Code. The test looks for its kind, and never reads the sign-in itself.
var claudeToken = regexp.MustCompile(`sk-ant-o[a-z]+[0-9]+-[A-Za-z0-9_-]{20,}`)

// secrets are the key, if there is one, and what the stand-in gave out for the sign-in with ChatGPT.
func (p *person) secrets(key string) []string {
	list := p.shop.Account.Saw().Secrets
	if key != "" {
		list = append(list, key)
	}
	return list
}

// leaksNothing looks into every file of this Swarm, its home and the agent's work.
func (p *person) leaksNothing(name, key string, real bool) {
	if !real {
		if _, wrong := p.shop.Seen(); len(wrong) > 0 {
			fail("%s was not asked as it wants to be: %s", name, strings.Join(wrong, "; "))
		}
	}
	secrets := p.secrets(key)
	need(0, filepath.WalkDir(p.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == filepath.Join(p.swarm, "keys") {
			return nil
		}
		b, _ := os.ReadFile(path)
		if slices.ContainsFunc(secrets, func(s string) bool { return bytes.Contains(b, []byte(s)) }) || claudeToken.Match(b) {
			fail("the key, or a part of the sign-in, is in the file %s", strings.TrimPrefix(path, p.dir))
		}
		return nil
	}))
}

// newcomersModel is what the stand-in for a provider says: each does the one thing that it is there for, and then ends.
func newcomersModel(r standin.Request) standin.Turn {
	if t, asked := seesFiles(r); asked {
		return t
	}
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
	case has("write"):
		return does("write", in{"path": openingFile, "text": openingLine + "\n"})
	}
	return standin.Turn{Text: "It is done."}
}
