package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	. "swarm/bench/kit"
	"swarm/wire"
)

// updating is a Swarm that was installed ready-built and goes over to newer releases, which a server on this
// computer has: docs/updates.md. The person has all that a real one has before: a project, threads, an agent, a changed setting, and what
// kit.Lived says.
var updating = []doing{
	{"first start of 0.2.0", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"new thread", (*person).newThread},
	{"an agent's work goes into the project", (*person).task},
	{"what a real person has", (*person).lives},
	{"no release, a broken download, no network", (*person).nothingComes},
	{"one click goes over while an agent works", (*person).goesOver},
	{"a release that does not start", (*person).comesBackFrom},
	{"the content of an old version is missing", (*person).goesOverWithout},
	{"close the window of the new app", (*person).closesNew},
}

// The programs of the releases, and what a server on this computer has of them.
type releases struct {
	mu     sync.Mutex
	latest string
	files  map[string][]byte // by their address
	made   map[string]string // the folder with the programs of a version
	server *httptest.Server
	lived  *Lived // what the person has
}

var shelf *releases

func (r *releases) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if q.URL.Path == "/latest" { // as GitHub does it
		to := "/"
		if r.latest != "" {
			to = "/tag/v" + r.latest
		}
		http.Redirect(w, q, to, http.StatusFound)
		return
	}
	b, ok := r.files[q.URL.Path]
	if !ok {
		http.NotFound(w, q)
		return
	}
	w.Write(b)
}

// publish puts a release on the server. A broken one is not what its checksum says.
func (r *releases) publish(version string, broken bool) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	for _, name := range []string{"swarm", "swarm-app"} {
		data := Must(os.ReadFile(filepath.Join(r.made[version], name)))
		Must(0, t.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))}))
		Must(t.Write(data))
	}
	Must(0, t.Close())
	Must(0, z.Close())
	at, sum := "/download/v"+version+"/swarm-linux-x86_64.tar.gz", fmt.Sprintf("%x  swarm-linux-x86_64.tar.gz\n", sha256.Sum256(b.Bytes()))
	file := b.Bytes()
	if broken {
		file = file[:len(file)/2]
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files[at], r.files[at+".sha256"], r.latest = file, []byte(sum), version
}

// makeReleases builds 0.2.0 as the code is, 0.2.1 whose database has one step more, 0.2.2 which has one more again
// and ends as soon as it has opened it, and 0.2.3 which has one more and runs. What is different in them is only in these builds.
func makeReleases(tmp string) *releases {
	r := &releases{files: map[string][]byte{}, made: map[string]string{}}
	change := func(file, old, new string) (path, text string) {
		b := string(Must(os.ReadFile(file)))
		if strings.Count(b, old) != 1 {
			Must(0, fmt.Errorf("%s does not have %q once", file, old))
		}
		return Must(filepath.Abs(file)), strings.Replace(b, old, new, 1)
	}
	for i, version := range []string{"0.2.0", "0.2.1", "0.2.2", "0.2.3"} {
		dir := filepath.Join(tmp, version)
		Must(0, os.Mkdir(dir, 0o700))
		replace := map[string]string{}
		put := func(path, text string) {
			at := filepath.Join(dir, filepath.Base(path))
			Must(0, os.WriteFile(at, []byte(text), 0o600))
			replace[path] = at
		}
		steps := ""
		for n := range i {
			steps += fmt.Sprintf("`, `\ncreate table later%d(n int);\n", n)
		}
		put(change("internal/core/db.go", "`}\n\nfunc openDB(", steps+"`}\n\nfunc openDB("))
		if version == "0.2.2" {
			put(change("cmd/swarm/main.go", "\tgo seen.Serve(", "\tif len(dir) > 0 {\n\t\treturn errors.New(\"this one cannot run\")\n\t}\n\tgo seen.Serve("))
		}
		overlay := filepath.Join(dir, "overlay.json")
		Must(0, os.WriteFile(overlay, Must(json.Marshal(map[string]any{"Replace": replace})), 0o600))
		if out, err := exec.Command("go", "build", "-trimpath", "-overlay", overlay, "-ldflags=-X swarm/internal/dev.release="+version, "-o", filepath.Join(dir, "swarm"), "./cmd/swarm").CombinedOutput(); err != nil {
			Must(0, fmt.Errorf("build %s: %s", version, out))
		}
		// The same app, but another file.
		app := append(Must(os.ReadFile("app/target/release/swarm-app")), version...)
		Must(0, os.WriteFile(filepath.Join(dir, "swarm-app"), app, 0o700))
		r.made[version] = dir
	}
	r.server = httptest.NewServer(r)
	return r
}

// updates installs 0.2.0 in one folder, and starts it there.
func (r *run) updates(pictures string) {
	defer r.end()
	shelf = makeReleases(r.dir)
	Bin = r.dir + "/bin/swarm"
	r.goesWith("update: ", updating, pictures, func(p *person) {
		p.install("0.2.0")
		need(0, os.MkdirAll(p.swarm, 0o700))
		c := p.command("swarm", "daemon", "--dir", p.swarm, "--home", p.home, "--script-model", "--stand-in", p.shop.URL, "--releases", shelf.server.URL)
		Must(0, p.start(c, "swarm/app-start.log"))
		go c.Wait()
		p.until("Swarm does not start", func() bool { _, err := p.C.Status(bg); return err == nil })
	})
}

func (p *person) install(version string) {
	for _, name := range []string{"swarm", "swarm-app"} {
		Must(0, os.WriteFile(p.path("bin", name+".new"), Must(os.ReadFile(filepath.Join(shelf.made[version], name))), 0o700))
		Must(0, os.Rename(p.path("bin", name+".new"), p.path("bin", name)))
	}
}

func sumOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return err.Error()
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// running is the processes of this run that are a program of that version.
func (p *person) running(name, version string) (pids []int) {
	want := sumOf(filepath.Join(shelf.made[version], name))
	for _, x := range marked(p.dir) {
		exe := fmt.Sprintf("/proc/%d/exe", x.pid)
		// It can end meanwhile. Swarm has other processes too, which are not looked for.
		if of, err := os.Readlink(exe); err == nil && strings.HasPrefix(of, p.path("bin", name)) && sumOf(exe) == want {
			pids = append(pids, x.pid)
		}
	}
	return
}

// runs says whether Swarm answers from a process of that version, and both programs have their place.
func (p *person) runs(version string) bool {
	s, err := p.C.Status(bg)
	if err != nil || !slices.Contains(p.running("swarm", version), s.PID) {
		return false
	}
	for _, name := range []string{"swarm", "swarm-app"} {
		if sumOf(p.path("bin", name)) != sumOf(filepath.Join(shelf.made[version], name)) {
			return false
		}
	}
	return true
}

func (p *person) long(what string, is func() bool) {
	for end := time.Now().Add(90 * time.Second); !is(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			fail("%s: %s", what, last(p.log("swarm/app-start.log")))
		}
	}
}

// had is what the person has in Swarm.
type had struct {
	thread             string
	projects, messages string
	learns             bool // the setting that was changed
	database, pid      int
	lived              string // see kit.Lived
}

// has looks at it, with what was said in that thread.
func (p *person) has(thread string) (h had) {
	h.thread = thread
	b := need(json.Marshal(need(p.C.Projects(bg))))
	h.projects = string(b)
	h.messages = strings.Join(append(p.messages(thread, "user"), p.messages(thread, "assistant")...), "\n")
	var learns bool
	p.setting(wire.Learning, &learns)
	h.lived = need(shelf.lived.Now())
	h.learns, h.pid = learns, need(p.C.Status(bg)).PID
	db := need(sql.Open("sqlite", "file:"+p.swarm+"/swarm.db?mode=ro&_pragma=busy_timeout(5000)"))
	defer db.Close()
	need(0, db.QueryRow("pragma user_version").Scan(&h.database))
	return
}

func (p *person) looksNow() {
	need(0, p.C.Update(bg, ""))
	p.long("Swarm does not finish looking", func() bool {
		r := need(p.C.Status(bg)).Release
		return r != nil && r.State != wire.DevLooks && r.State != wire.ReleaseLoads
	})
}

func (p *person) lives() {
	p.programs()
	// The terminal of the person, who presses Enter now and then.
	program(p.path("bin", "xdg-terminal-exec"), `while sleep 1; do echo; done | script -qec "$*" "`+p.path("terminal")+`"`)
	shelf.lived = need(Live(p.C, p.swarm, "Shop"))
}

// opens has the window show the newest version of the file.
func (p *person) opens() {
	seen := len(p.log("shown"))
	p.goTo("files", toFiles)
	p.still()
	second := image.Rect(page.Min.X+60, 345, page.Max.X-60, 420)
	p.until("the page does not have both files", func() bool { return p.look().ink(second) >= least(second) })
	p.click(findFile.Sub(image.Pt(0, 34))) // with one computer there is a line less above it than in findsFiles
	p.write("shop")
	p.until("the page does not have only the file that was looked for", func() bool { return p.look().ink(second) == 0 })
	p.still()
	p.click(firstFile)
	p.until("the file was not opened", func() bool { return len(p.log("shown")) > seen })
	if got, want := last(strings.TrimSpace(p.log("shown")[seen:])), "editor "+shelf.lived.Plan; got != want {
		fail("%q was opened, and not %q", got, want)
	}
	if p.all != "" {
		p.keep(p.all, "the file after an update")
	}
	p.key("Escape")
	p.still()
}

func (p *person) nothingComes() {
	p.set(wire.Learning, false)
	before := p.has(p.thread)
	if before.learns {
		fail("the setting did not change")
	}
	same := func(when string) {
		p.looksNow()
		if now := p.has(before.thread); now != before || !p.runs("0.2.0") {
			fail("%s: before there was %+v, and now %+v", when, before, now)
		}
		if at, there := p.offer(); there {
			fail("%s: the window offers something at %v", when, at)
		}
		if _, err := os.Stat(p.path("swarm", "dev", "release", "swarm.tar.gz")); err == nil {
			fail("%s: something stayed on the disk", when)
		}
	}
	same("no release")
	shelf.mu.Lock()
	shelf.latest = "0.1.59"
	shelf.mu.Unlock()
	same("only the old Swarm")
	shelf.publish("0.2.1", true)
	same("half a file")
	at := shelf.server.Listener.Addr().String()
	shelf.server.Close()
	same("no network")
	l := need(net.Listen("tcp", at))
	shelf.server = &httptest.Server{Listener: l, Config: &http.Server{Handler: shelf}}
	shelf.server.Start()
}

// offer finds the word in the line at the lower left that can be clicked.
func (p *person) offer() (at image.Point, there bool) {
	s, n := p.look(), 0
	in := image.Rect(left.Min.X+100, height-130, left.Max.X-2, height-62)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if !far(s.at(x, y), accent) {
				at, n = at.Add(image.Pt(x, y)), n+1
			}
		}
	}
	if n < 15 {
		return at, false
	}
	return at.Div(n), true
}

// clicksUpdate waits until the window offers a release, sees that nothing happens before, and takes it while an agent works.
func (p *person) clicksUpdate(now, version, file string) (chat wire.Session) {
	shelf.publish(version, false)
	p.looksNow()
	var at image.Point
	p.long("the window does not offer the release", func() (ok bool) { at, ok = p.offer(); return })
	if p.all != "" {
		p.keep(p.all, "offers "+version)
		p.click(toSettings)
		p.still()
		p.wheel("5", 60)
		p.still()
		p.keep(p.all, "offers "+version+" in the settings")
		p.key("Escape")
	}
	began := p.path("began-" + file)
	chat = p.starts("Write "+file, "Write "+file, plays("It is written.",
		call("bash", in{"command": "touch " + began + "; sleep 40"}), call("write", in{"path": file, "text": version + "\n"})))
	p.until("the agent does not run its command", func() bool { _, err := os.Stat(began); return err == nil })
	if !p.runs(now) {
		fail("Swarm went over without a click")
	}
	p.long("the window does not offer the release any more", func() (ok bool) { at, ok = p.offer(); return })
	p.click(at)
	return
}

func (p *person) comesIn(chat wire.Session, file string) {
	p.long("the work of the agent did not come in after the update", func() bool {
		list, err := p.C.Tasks(bg, chat.ID)
		return err == nil && len(list) == 1 && list[0].Status == wire.Idle && list[0].Merged != ""
	})
	if b, err := os.ReadFile(filepath.Join(p.home, "shop", file)); err != nil || len(b) == 0 {
		fail("%s is not in the project: %v", file, err)
	}
}

// allThere sees that all is there as it was, and that a new thread gets an answer.
func (p *person) allThere(before had, database int) {
	now := p.has(before.thread)
	before.pid, now.pid, before.database = 0, 0, database
	if now != before {
		fail("before there was %+v, and now %+v", before, now)
	}
	p.set("orchestrator", plays(answer))
	p.say("Are you still there?")
}

// leads sees that the link in Swarm's folder leads to the place of the program, and that this does what the ssh of another computer asks first.
func (p *person) leads() {
	at := filepath.Join(p.swarm, "program")
	if to, err := os.Readlink(at); err != nil || filepath.Base(to) != "swarm" {
		fail("%s leads to %q: %v", at, to, err)
	}
	if out, err := p.command(at, "link", "check").CombinedOutput(); err != nil {
		fail("%s link check: %v %s", at, err, out)
	}
}

// runsGiven runs a command that an AI gave, with one click that opens a terminal.
func (p *person) runsGiven(version string) {
	done, thread := p.path("given-"+version), p.thread
	p.set("orchestrator", plays("Run it, please.", call("give_command", in{"command": "touch " + done, "why": "It needs you."})))
	chat := p.say("Give me a command")
	p.still()
	time.Sleep(time.Second) // to read it: a click that comes sooner does not count
	p.press("to run the command in a terminal", middle)
	p.until("the command did not run in a terminal", func() bool { _, err := os.Stat(done); return err == nil })
	p.until("the AI did not hear how the command ended", func() bool {
		list, _, err := p.C.Questions(bg)
		return slices.ContainsFunc(need(list, err), func(q wire.Question) bool {
			return q.Way[0].Session == chat.ID && q.Run != nil && q.Run.State == wire.RunEnded && q.Run.Code == 0
		}) && need(p.C.Status(bg)).Running == 0
	})
	p.thread = thread
}

func (p *person) goesOver() { p.goesTo("0.2.0", "0.2.1", "over.txt", 1) }

// goesOverWithout goes over once the content of an old version is gone. That is no fault of the new Swarm.
func (p *person) goesOverWithout() {
	back := need(shelf.lived.Lose())
	p.goesTo("0.2.1", "0.2.3", "without.txt", 2)
	need(0, back())
}

// goesTo takes a release that changes the database in so many steps.
func (p *person) goesTo(now, version, file string, steps int) {
	before := p.has(p.thread)
	p.ended = nil // the app ends once the new one shows the same
	chat := p.clicksUpdate(now, version, file)
	p.long("Swarm "+version+" does not run", func() bool {
		p.leads() // at any time, also while the new one is tried
		return p.runs(version)
	})
	p.leads()
	if says := "Swarm " + version + " is running in "; !strings.Contains(p.log("swarm/app-start.log"), says) {
		fail("the log does not have %q: %s", says, last(p.log("swarm/app-start.log")))
	}
	p.long("the new app did not open by the same click, or the old one is still there", func() bool {
		return len(p.running("swarm-app", version)) == 1 && len(p.running("swarm-app", now)) == 0
	})
	if pid := need(p.C.Status(bg)).PID; pid != before.pid {
		fail("Swarm was process %d and is %d", before.pid, pid)
	}
	p.comesIn(chat, file)
	p.long("Swarm does not say that it is the newest one", func() bool {
		r := need(p.C.Status(bg)).Release
		return r != nil && r.Runs == version && r.State == wire.DevNewest
	})
	p.still()
	p.opens()
	p.allThere(before, before.database+steps)
	p.runsGiven(version)
}

func (p *person) comesBackFrom() {
	before := p.has(p.thread)
	app := p.running("swarm-app", "0.2.1")
	chat := p.clicksUpdate("0.2.1", "0.2.2", "back.txt")
	p.long("Swarm did not note that 0.2.2 does not start", func() bool {
		s, err := p.C.Status(bg)
		return err == nil && s.Release != nil && s.Release.Failed != nil && s.Release.Failed.Commit == "0.2.2"
	})
	p.long("Swarm 0.2.1 does not run again", func() bool { return p.runs("0.2.1") })
	p.leads()
	p.comesIn(chat, "back.txt")
	if p.all != "" {
		time.Sleep(3 * time.Second) // the window asks every few seconds
		p.keep(p.all, "after going back")
	}
	if now := p.running("swarm-app", "0.2.1"); !slices.Equal(app, now) {
		fail("the app was process %v and is %v", app, now)
	}
	p.still()
	p.allThere(before, before.database)
	if left, _ := filepath.Glob(p.path("bin", "*.next")); len(left) > 0 {
		fail("programs were left: %v", left)
	}
}

// closesNew closes an app that the one before it has started.
func (p *person) closesNew() {
	p.key("alt+F4")
	p.until("the app did not end", func() bool { return len(p.running("swarm-app", "0.2.3")) == 0 })
	p.until("Swarm still counts the app as connected", func() bool { return need(p.C.Status(bg)).Clients == 0 })
}
