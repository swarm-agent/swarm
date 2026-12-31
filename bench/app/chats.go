package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/wire"
)

// server is a second computer of the person. Its ssh is a script: it only comes in while the server is there, and its
// way leads to a Swarm here. That way takes as long as a real one, so what comes later is seen to come later.
type server struct {
	p *person
	*Swarm
}

const (
	named   = "box" // the server
	many    = 2500  // messages in a long chat
	oldest  = "https://example.com/oldest"
	newest  = "https://example.com/newest"
	turnOf  = 10 // messages of a turn there
	heyHere = "This is your own computer."
	heyBox  = "This is the server."
)

// links is where answers have them. Further to the right is what gives a thread back.
var links = image.Rect(middle.Min.X, middle.Min.Y, middle.Min.X+300, middle.Max.Y)

func (p *person) serves(dir, says string) *Swarm {
	need(0, os.MkdirAll(dir, 0o700))
	s := &Swarm{Dir: dir, Args: []string{"--home", p.home, "--stand-in", p.shop.URL}, Env: p.env}
	s.Start()
	need(0, s.C.Set(bg, "checks", wire.Agent{Model: "script/judge=RISKY"}))
	need(0, s.C.Set(bg, "orchestrator", plays(says)))
	if !need(s.C.Providers(bg))["script"].Ready {
		fail("the script is not ready")
	}
	return s
}

func (s *server) goes() {
	need(0, os.WriteFile(s.p.path("away"), nil, 0o600))
	if pid, err := strconv.Atoi(s.p.log("ssh")); err == nil {
		syscall.Kill(pid, syscall.SIGTERM)
	}
	s.End(syscall.SIGTERM)
}

func (s *server) comes() {
	s.Start()
	need(0, os.Remove(s.p.path("away")))
	s.p.until("the app did not connect to the server", func() bool { return need(s.C.Status(bg)).Clients > 0 })
	time.Sleep(1500 * time.Millisecond) // what it reads there is on its way; nobody knows when a large Pip rests
}

// oneChat is a person with two computers and chats that never end: the companion is one of these, always the same.
func (r *run) oneChat(pictures string) {
	defer r.end()
	p := r.sit()
	p.all = pictures
	p.swarm = filepath.Join(p.home, ".swarm")
	need(0, os.Mkdir(p.path("way"), 0o700))
	program(p.path("bin", "ssh"), `while [ -e "`+p.path("away")+`" ]; do sleep 0.1; done
echo $$ > "`+p.path("ssh")+`"
echo "swarm-zone +0000"
echo "swarm-home `+p.home+`"
echo swarm-link
exec "`+Bin+`" link --dir "`+p.path("way")+`"`)
	here := p.serves(p.swarm, heyHere)
	p.C = here.C
	s := &server{p, p.serves(p.path("box"), heyBox)}
	defer distance(p.path("way", "swarm.sock"), filepath.Join(s.Dir, "swarm.sock")).Close()
	thread := p.old(here, false)
	p.old(here, true)
	far := p.old(s.Swarm, false)
	s.goes()

	began := time.Now()
	for _, x := range []doing{
		{"one companion", func(p *person) { p.oneCompanion(here, s) }},
		{"long chats", func(p *person) { p.longChats(thread) }},
		{"a long chat on a server", func(p *person) { p.longThere(s, far) }},
	} {
		start := time.Now()
		p.step = "one chat: " + x.name
		if !p.try(func() { x.do(p) }) {
			p.keepFailed()
			break
		}
		Number(p.step+", s", time.Since(start).Seconds(), 0)
	}
	Number("one chat: all steps, s", time.Since(began).Seconds(), 0)
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
	here.End(syscall.SIGTERM)
	s.End(syscall.SIGTERM)
}

// old puts a chat of many messages into a Swarm, as if it had gone on for weeks: a thread that the companion began and
// the person took over, or the companion. Every second turn of the companion is by itself, with nothing to report.
func (p *person) old(s *Swarm, companion bool) (id string) {
	if companion {
		id = need(s.C.Companion(bg)).Session.ID
	} else {
		id = need(s.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "An old thread"})).ID
	}
	s.End(syscall.SIGTERM)
	defer s.Start()
	db := need(sql.Open("sqlite3", filepath.Join(s.Dir, "swarm.db")))
	defer db.Close()
	t := need(db.Begin())
	put := need(t.Prepare("insert into messages(session,n,step,try,role,model,text,think,calls,cut,quiet,at) values(?,?,?,1,?,'',?,'',?,0,?,?)"))
	at, step := time.Now().Add(-time.Hour).UnixMilli(), 1
	for n := 1; n <= many; n++ {
		turn, i := (n-1)/turnOf, (n-1)%turnOf
		alone := companion && turn%2 == 1
		role, text, calls, quiet := "assistant", "", "", false
		c := []wire.Call{{ID: fmt.Sprint("old-", (n-1)/2*2), Name: "read"}}
		switch {
		case i == 0:
			role, text = "user", fmt.Sprintf("Question %d", turn)
			if alone {
				role, text = wire.Update, "- The thread s1, \"Tea\", has ended."
			}
		case i == turnOf-1:
			text, quiet = fmt.Sprintf("This is answer %d.", turn), alone
			if n == turnOf {
				text = "[The first answer](" + oldest + ")"
			} else if n == many {
				text, quiet = "[The last answer]("+newest+")", false
			}
		case i%2 == 1:
			c[0].ID = fmt.Sprint("old-", n)
			c[0].Input = json.RawMessage(fmt.Sprintf(`{"path":"/tea/part%d/list.txt"}`, n))
			calls = string(need(json.Marshal(c)))
		default:
			role, text = "tools", "tea"
			c[0].ID = fmt.Sprint("old-", n-1)
			calls = string(need(json.Marshal(c)))
			step++
		}
		need(put.Exec(id, n, step, role, text, calls, quiet, at+int64(n)))
		if i == turnOf-1 {
			step++
		}
	}
	need(t.Exec("update sessions set messages=?, steps=? where id=?", many, step-1, id))
	if !companion {
		need(t.Exec("update sessions set lead=? where id=?", fmt.Sprintf(`{"started":true,"taken":%d}`, turnOf+1), id))
	}
	need(0, t.Commit())
	return
}

// got are the last words of a session by somebody.
func got(c *client.Client, id, role string) (text string) {
	n := need(c.Session(bg, id)).Messages
	for _, m := range need(c.Messages(bg, id, max(n-30, 0), 1000)) {
		if m.Role == role {
			text = m.Text
		}
	}
	return
}

// wrote is how often the person said this lately.
func (p *person) wrote(id, text string) (n int) {
	have := need(p.C.Session(bg, id)).Messages
	for _, m := range need(p.C.Messages(bg, id, max(have-30, 0), 1000)) {
		if m.Role == "user" && m.Text == text {
			n++
		}
	}
	return
}

func (p *person) begins() {
	p.app = p.command("swarm-app") // with the servers that it knows
	need(0, p.start(p.app, "app.log"))
	p.ended = make(chan struct{})
	go func() { p.appEnd = p.app.Wait(); close(p.ended) }()
	p.drawn()
	p.until("the threads are not there", func() bool { l, _ := p.look().sides(); return l == left.Dx() })
	time.Sleep(time.Second) // until it knows who can answer
	p.still()
}

func (p *person) quits() {
	p.key("alt+F4")
	p.until("the app did not end", func() bool {
		select {
		case <-p.ended:
			p.ended = nil
			return true
		default:
			return false
		}
	})
}

// oneCompanion: whatever comes and goes, what the person writes to the companion is in one conversation.
func (p *person) oneCompanion(here *Swarm, s *server) {
	id, other := p.companionID(), ""
	knows := func(text string) {
		need(0, os.MkdirAll(filepath.Join(p.home, ".config"), 0o700))
		need(0, os.WriteFile(filepath.Join(p.home, ".config", "swarm-app.json"), []byte(text), 0o600))
	}
	opens := func(when string) {
		p.click(center(companionIcon))
		p.until("a click did not open the companion "+when, p.companionOpen)
	}
	arrives := func(text string) {
		time.Sleep(500 * time.Millisecond) // the companion of the server has a large Pip, who never rests
		p.write(text)
		p.key("Return")
		p.until(fmt.Sprintf("%q did not arrive at the companion of this computer, or was not answered", text), func() bool {
			if _, err := s.C.Status(bg); other != "" && err == nil {
				if t := got(s.C, other, "user"); t != "" {
					fail("%q went to the companion of the server", t)
				}
			}
			return got(p.C, id, "user") == text && got(p.C, id, "assistant") == heyHere && need(p.C.Session(bg, id)).Status == wire.Idle
		})
		p.still()
	}
	leaves := func() {
		p.key("ctrl+n")
		p.until("the companion is still open", func() bool { return !p.companionOpen() })
	}

	// What happened to the person: they wrote before the server was connected, and again after it was.
	knows(`{"servers": ["` + named + `"]}`)
	p.begins()
	opens("before the server is there")
	arrives("hey")
	p.modelPicture("the companion before the server is there")
	p.click(p.inList(0))
	p.until("a click did not open the thread", func() bool { return !p.companionOpen() })
	s.comes()
	other = need(s.C.Companion(bg)).Session.ID
	opens("after the server came")
	time.Sleep(500 * time.Millisecond)
	p.modelPicture("the companion after the server came")
	arrives("is that still you")

	// It stays while it is open, and when the server went and came in the meantime.
	s.goes()
	arrives("the server is gone")
	s.comes()
	arrives("the server is there again")
	leaves()
	s.goes()
	p.still()
	s.comes()
	opens("after the server went and came")
	arrives("and once more")

	// New threads go to this computer, and then to the server.
	for _, to := range []string{"", named} {
		leaves()
		p.newThreadsGo(to)
		p.key("ctrl+alt+space")
		p.until("the key did not open the companion", p.companionOpen)
		arrives("new threads go to " + strings.ToUpper(to) + " now")
	}

	// Its computer does not answer: what is known is there, and no other one opens.
	leaves()
	here.End(syscall.SIGTERM)
	p.until("the window does not show that this computer is away", func() bool { return p.look().ink(image.Rect(right.Min.X, height-90, width, height)) > 0 })
	time.Sleep(3 * time.Second)
	opens("while its computer is away")
	p.still()
	p.modelPicture("the companion, and its computer is away")
	if n := p.look().ink(image.Rect(middle.Min.X, 200, middle.Max.X, middle.Max.Y-60)); n < 500 {
		fail("nothing of the conversation is there while its computer does not answer")
	}
	p.write("is anybody there")
	p.key("Return")
	time.Sleep(time.Second)
	p.xdo("key", "ctrl+a", "key", "BackSpace")
	here.Start()
	p.until("the app does not have this computer again", func() bool { return need(p.C.Status(bg)).Clients > 0 })
	time.Sleep(time.Second)
	arrives("there you are")

	// After a start it is the same. Opened before its computer answers, it opens by itself.
	p.quits()
	here.End(syscall.SIGTERM)
	p.begins()
	p.until("the app did not connect to the server", func() bool { return need(s.C.Status(bg)).Clients > 0 })
	opens("before its computer is there")
	p.still()
	p.modelPicture("the companion, and nothing is known of it")
	here.Start()
	p.until("the app does not have this computer again", func() bool { return need(p.C.Status(bg)).Clients > 0 })
	time.Sleep(time.Second)
	arrives("the same after a start")
	p.quits()

	// Whoever wrote to that of the server last goes on with the one that works in its place. Enter before the server is
	// there sends nothing and says so, also after the app went over. Then it goes to the one that is on the screen, once.
	knows(`{"servers": ["` + named + `"], "companion": "` + named + `", "threads": ""}`)
	s.goes()
	p.begins()
	opens("that is on a server which is away")
	time.Sleep(500 * time.Millisecond) // a sign that it connects moves all the time
	p.modelPicture("the companion of a server that is away")
	p.write("hey server")
	p.key("Return")
	p.until("nothing says why the words are still in the box", func() bool { return strings.Contains(p.log("app.log"), "kept Not sent: ") })
	p.modelPicture("what was not sent")
	s.comes()
	p.until("the app did not go over to the companion of this computer, or does not say that the words were not sent", func() bool {
		return strings.Contains(p.log("app.log"), "kept The companion on this PC works in place of ")
	})
	time.Sleep(1500 * time.Millisecond) // before that Enter could still mean the one before
	p.modelPicture("what was not sent, and another companion")
	if t := got(p.C, id, "user"); t != "the same after a start" {
		fail("%q was sent without the person", t)
	}
	p.key("Return")
	p.until("what is in the box did not arrive at the companion of this computer, or was not answered", func() bool {
		return got(p.C, id, "user") == "hey server" && got(p.C, id, "assistant") == heyHere && need(p.C.Session(bg, id)).Status == wire.Idle
	})
	p.key("Return")
	time.Sleep(time.Second)
	if n := p.wrote(id, "hey server"); n != 1 {
		fail("the companion of this computer got it %d times", n)
	}
	if t := got(s.C, other, "user"); t != "" {
		fail("%q went to the companion of the server", t)
	}
	p.quits()
	knows(`{"servers": ["` + named + `"]}`)
	p.begins()
}

// newThreadsGo chooses where new threads go, "" for this computer.
func (p *person) newThreadsGo(to string) {
	bar := p.composer()
	at := image.Pt(bar.Min.X+365, bar.Max.Y-29) // "on this PC"
	p.still()
	p.click(at)
	p.still()
	p.modelPicture("where new threads go")
	row := 44 // the server is the lower one of two
	if to == "" {
		row = 78
	}
	p.click(at.Sub(image.Pt(0, row)))
	p.until("new threads do not go to "+to, func() bool {
		var known struct{ Threads *string }
		need(0, json.Unmarshal(need(os.ReadFile(filepath.Join(p.home, ".config", "swarm-app.json"))), &known))
		return known.Threads != nil && *known.Threads == to
	})
}

// opensLink clicks the highest or lowest link in the conversation, which has to be this one.
func (p *person) opensLink(what, link string, lowest bool) {
	was := len(strings.Fields(p.log("opened")))
	var at image.Point
	p.until(what+" is not in sight", func() (ok bool) {
		if at, ok = p.look().lowestAccent(links); !lowest && ok {
			at, ok = p.look().highestAccent(links)
		}
		return
	})
	p.click(at)
	p.until(what+" is not what was clicked", func() bool {
		all := strings.Fields(p.log("opened"))
		return len(all) > was && all[len(all)-1] == link
	})
}

// highestAccent finds the first link. Letters have a few dots of its color too.
func (p *picture) highestAccent(in image.Rectangle) (at image.Point, ok bool) {
	for y := in.Min.Y; y < in.Max.Y; y += 2 {
		if line := image.Rect(in.Min.X, y, in.Max.X, y+12); p.accents(line) > 20 {
			at, ok = p.lowestAccent(line)
			return at, ok
		}
	}
	return
}

// toFirst turns the wheel up until the first answer is there.
func (p *person) toFirst(what string) {
	p.wheel("4", 10)
	p.still()
	if _, there := p.look().highestAccent(links); there {
		fail("the last answer of %s does not go away when the wheel is turned", what)
	}
	start := time.Now()
	for {
		if _, there := p.look().highestAccent(links); there {
			p.still() // under the mouse there is a button for a moment
			if _, there := p.look().highestAccent(links); there {
				break
			}
		}
		if time.Since(start) > 90*time.Second {
			fail("the wheel does not lead to the first message of %s", what)
		}
		p.wheel("4", 60)
	}
	Number("from the last to the first message of "+what+", s", time.Since(start).Seconds(), 0)
	p.wheel("4", 60)
	p.still()
	p.modelPicture("the first messages of " + what)
	p.opensLink("the first answer of "+what, oldest, false)
	Number(what+" with all its messages, one wheel each 0.1 s, % of a core", func() float64 {
		go p.xdo("mousemove", "600", "400", "click", "--repeat", "20", "--delay", "100", "5")
		return p.uses(2 * time.Second)
	}(), 0)
}

// longChats: the newest messages are there at once, and the wheel leads to the first.
func (p *person) longChats(thread string) {
	p.click(center(companionIcon))
	p.until("a click did not open the companion", p.companionOpen)
	p.still()
	at := p.inList(0) // it opens the list first, which is no part of the time
	start := time.Now()
	p.click(at)
	p.until("the last answer of the thread is not there", func() bool {
		return p.look().accents(image.Rect(middle.Min.X, middle.Max.Y-120, middle.Max.X, middle.Max.Y)) > 40
	})
	Number("a thread with 2500 messages is there after, ms", float64(time.Since(start).Milliseconds()), 0)
	p.still()
	p.modelPicture("a long thread")
	p.opensLink("the last answer of the thread", newest, true)
	p.toFirst("the thread")
	p.wheel("4", 60)
	p.still()
	at, _ = p.look().rightAccent()
	p.click(at)
	p.until("a thread that was taken over long ago was not given back", func() bool { return need(p.C.Session(bg, thread)).Lead.Taken == 0 })

	// The companion in voice mode, and its thread after that.
	id := p.companionID()
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	need(p.C.SetModel(bg, id, plays("[The last answer]("+newest+")")))
	p.hears(standin.Voice{Words: "how are things", Drawl: drawl})
	time.Sleep(time.Second) // the app hears of the voices with the settings
	p.key("ctrl+n")
	p.still()
	p.key("ctrl+alt+space")
	p.listens()
	n := need(p.C.Session(bg, id)).Messages
	p.stillBut(bigPip) // while he listens he never stands quite still
	p.modelPicture("a long chat in voice mode")
	if p.look().ink(image.Rect(middle.Min.X+20, 20, middle.Max.X-20, 56)) < 60 {
		fail("voice mode does not show what the companion said last")
	}
	p.words <- 3
	if m := p.said(id, n); m.Text != "how are things" {
		fail("the companion got %q", m.Text)
	}
	p.until("the companion did not answer", func() bool { return need(p.C.Session(bg, id)).Messages == n+2 })
	p.listens()
	p.key("Escape")
	p.isThread()
	p.still()
	p.modelPicture("a long chat after voice mode")
	p.opensLink("the last answer of the companion", newest, true)
	p.toFirst("the companion")
}

// rightAccent is the link at the right, below what the person said.
func (p *picture) rightAccent() (at image.Point, ok bool) {
	return p.lowestAccent(image.Rect(middle.Max.X-130, middle.Min.Y, middle.Max.X, middle.Max.Y))
}

// inList is a line of the open list at the left, by the sign before it, counted from the last one. The old thread here has the last one, and
// that of the server the one above it.
func (p *person) inList(i int) (at image.Point) {
	p.threads(true)
	list := image.Rect(16, toThreads.Y+35, 30, height-100)
	p.until(fmt.Sprintf("the list has less than %d lines", i+1), func() bool {
		s, lines, free, end := p.look(), []int{}, 9, list.Min.Y
		for end < list.Max.Y && s.at(4, end) == s.at(4, list.Min.Y) { // what is said below the list, such as that there is a release, has an edge above it
			end++
		}
		for y := end; y > list.Min.Y; y-- {
			if s.ink(image.Rect(list.Min.X, y, list.Max.X, y+1)) == 0 {
				free++
				continue
			}
			if free > 8 { // a sign can have two parts
				lines = append(lines, y-2)
			}
			free = 0
		}
		if len(lines) > i {
			at = image.Pt(120, lines[i])
		}
		return len(lines) > i
	})
	return
}

// longThere: the older messages come late from a server, and what is read stays where it is.
func (p *person) longThere(s *server, thread string) {
	p.until("the server is not connected", func() bool { return need(s.C.Status(bg)).Clients > 0 })
	p.click(p.inList(1))
	p.until("a click did not open the thread", func() bool { return !p.companionOpen() })
	p.until("the last answer there is not in sight", func() bool {
		return p.look().accents(image.Rect(middle.Min.X, middle.Max.Y-120, middle.Max.X, middle.Max.Y)) > 40
	})
	p.still()
	p.modelPicture("a long thread on a server")
	// So far the wheel goes beyond the messages that come first, and stands still when the older ones come.
	for i := range 14 {
		was := p.look()
		p.wheel("4", 8)
		p.changes("what is further up", middle, was)
		for rest := 0; rest < 5; rest++ { // the last of the wheel can be late too
			time.Sleep(60 * time.Millisecond)
			now := p.look()
			if now.changed(was, middle) > 0 {
				rest = 0
			}
			was = now
		}
		time.Sleep(4*way + 200*time.Millisecond)
		if n := p.look().changed(was, middle); n > 200 {
			was.save(filepath.Join(p.all, "before it moved.png"), p.view)
			p.modelPicture("what moved")
			fail("what is read moved when older messages came, at turn %d of the wheel: %d dots", i, n)
		}
	}
	// No more can come now, and what holds for the whole thread is said above those that are there.
	s.goes()
	p.wheel("4", 400)
	time.Sleep(time.Second)
	p.modelPicture("the older ones of a server that is away")
	if p.look().ink(image.Rect(middle.Min.X, middle.Min.Y, middle.Max.X, middle.Min.Y+80)) < 200 {
		fail("nothing says that there are older messages")
	}
	p.quits()
	s.Start() // it is ended with the other one
}
