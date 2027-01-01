package main

import (
	"archive/tar"
	"bytes"
	"cmp"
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

	_ "github.com/ncruces/go-sqlite3/driver"

	. "swarm/bench/kit"
	"swarm/wire"
)

// updating is a Swarm that was installed ready-built and goes over to newer releases, which a server on this
// computer has: docs/updates.md. The person has all that a real one has before: a project, threads, an agent, a changed setting, and what
// kit.Lived says.
var updating = []doing{
	{"first start of 0.2.0", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"an agent's work goes into the project", (*person).task},
	{"what a real person has", (*person).lives},
	{"a thread of their own", (*person).ownThread},
	{"change a setting", (*person).changesSetting},
	{"no release, a broken download, no network", nothingComes("0.2.0", "0.2.1")},
	{"one click goes over while an agent works", goesOver("0.2.0", "0.2.1")},
	{"a release that does not start", comesBackFrom("0.2.1", "0.2.2")},
	{"the content of an old version is missing", (*person).goesOverWithout},
	{"close the window of the new app", closesNew("0.2.3")},
}

// The programs of the releases, and what a server on this computer has of them.
type releases struct {
	mu     sync.Mutex
	latest string
	files  map[string][]byte // by their address
	asked  map[string]int    // how often, by the address
	made   map[string]string // the folder with the programs of a version
	packed map[string][]byte // the archive of a version
	sums   map[string]string // and what its checksum file says
	server *httptest.Server
	lived  *Lived // what the person has
}

var shelf *releases

// older says that the app in the window is one from before 0.2.0. Its first start does not end at the companion, and it has a
// line New thread at the left, above that of all threads.
var older bool

const newThreadLine = 30

// shows tells the steps which app is in the window now. From 0.2.0 on it has to be as the present one is.
func shows(version string) {
	if is := after020(version); is == older {
		older = !is
		toThreads.Y += map[bool]int{true: newThreadLine, false: -newThreadLine}[older]
	}
}

func after020(version string) bool {
	var a, b, c int
	Must(fmt.Sscanf(version, "%d.%d.%d", &a, &b, &c))
	return a > 0 || b >= 2
}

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
	r.asked[q.URL.Path]++
	b, ok := r.files[q.URL.Path]
	if !ok {
		http.NotFound(w, q)
		return
	}
	w.Write(b)
}

const archive = "swarm-linux-x86_64.tar.gz"

func address(version string) string { return "/download/v" + version + "/" + archive }

// pack makes an archive of a version, with more at the end of Swarm.
func (r *releases) pack(version, more string) []byte {
	var b bytes.Buffer
	z := Must(gzip.NewWriterLevel(&b, gzip.BestSpeed))
	t := tar.NewWriter(z)
	for _, name := range []string{"swarm", "swarm-app"} {
		data := Must(os.ReadFile(filepath.Join(r.made[version], name)))
		if name == "swarm" {
			data = append(data, more...)
		}
		Must(0, t.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))}))
		Must(t.Write(data))
	}
	Must(0, t.Close())
	Must(0, z.Close())
	return b.Bytes()
}

// publish puts a version on the server with this archive, which is a broken one if its checksum is another.
func (r *releases) publish(version string, file []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files[address(version)], r.files[address(version)+".sha256"], r.latest = file, []byte(r.sums[version]), version
}

func newReleases() *releases {
	r := &releases{files: map[string][]byte{}, asked: map[string]int{}, made: map[string]string{}, packed: map[string][]byte{}, sums: map[string]string{}}
	r.server = httptest.NewServer(r)
	return r
}

// takes has a release as release.sh made it in that folder, and says its version.
func (r *releases) takes(tmp, folder string) (version string) {
	dir := Must(os.MkdirTemp(tmp, "release"))
	if out, err := exec.Command("tar", "-xzf", filepath.Join(folder, archive), "-C", dir).CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("unpack %s: %s", folder, out))
	}
	said := strings.Fields(string(Must(exec.Command(filepath.Join(dir, "swarm"), "version").Output())))
	if len(said) < 2 {
		Must(0, fmt.Errorf("the Swarm in %s does not say its version", folder))
	}
	version = said[1]
	r.made[version], r.packed[version] = dir, Must(os.ReadFile(filepath.Join(folder, archive)))
	r.sums[version] = string(Must(os.ReadFile(filepath.Join(folder, archive+".sha256"))))
	return
}

// builds makes a version from the code as it is, whose database has some steps more. One that does not start ends as
// soon as it has opened that. What is different in it is only in this build.
func (r *releases) builds(tmp, version string, more int, starts bool) {
	change := func(file, old, new string) (path, text string) {
		b := string(Must(os.ReadFile(file)))
		if strings.Count(b, old) != 1 {
			Must(0, fmt.Errorf("%s does not have %q once", file, old))
		}
		return Must(filepath.Abs(file)), strings.Replace(b, old, new, 1)
	}
	dir := filepath.Join(tmp, version)
	Must(0, os.Mkdir(dir, 0o700))
	replace := map[string]string{}
	put := func(path, text string) {
		at := filepath.Join(dir, filepath.Base(path))
		Must(0, os.WriteFile(at, []byte(text), 0o600))
		replace[path] = at
	}
	steps := ""
	for n := range more {
		steps += fmt.Sprintf("`, `\ncreate table later%d(n int);\n", n)
	}
	put(change("internal/core/db.go", "`}\n\nfunc openDB(", steps+"`}\n\nfunc openDB("))
	if !starts {
		put(change("cmd/swarm/main.go", "\tgo seen.Serve(", "\tif len(dir) > 0 {\n\t\treturn errors.New(\"this one cannot run\")\n\t}\n\tgo seen.Serve("))
	}
	overlay := filepath.Join(dir, "overlay.json")
	Must(0, os.WriteFile(overlay, Must(json.Marshal(map[string]any{"Replace": replace})), 0o600))
	if out, err := exec.Command("go", "build", "-trimpath", "-overlay", overlay, "-ldflags=-X swarm/internal/dev.release="+version, "-o", filepath.Join(dir, "swarm"), "./cmd/swarm").CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("build %s: %s", version, out))
	}
	// The same app, but another file.
	app := append(Must(os.ReadFile(cmp.Or(os.Getenv(Window), "app/target/release/swarm-app"))), version...)
	Must(0, os.WriteFile(filepath.Join(dir, "swarm-app"), app, 0o700))
	r.made[version] = dir
	r.packed[version] = r.pack(version, "")
	r.sums[version] = fmt.Sprintf("%x  %s\n", sha256.Sum256(r.packed[version]), archive)
}

// database is the number of the database that a version makes by itself.
func (r *releases) database(version string) int {
	dir := need(os.MkdirTemp(r.made[version], "new"))
	need(0, os.WriteFile(filepath.Join(dir, "swarm.db"), nil, 0o600)) // check wants one, and an empty one is new
	if out, err := exec.Command(filepath.Join(r.made[version], "swarm"), "check", "--dir", dir).CombinedOutput(); err != nil {
		fail("Swarm %s makes no database: %s", version, out)
	}
	return databaseIn(dir)
}

func databaseIn(dir string) (n int) {
	db := need(sql.Open("sqlite3", "file:"+dir+"/swarm.db?mode=ro&_pragma=busy_timeout(5000)"))
	defer db.Close()
	need(0, db.QueryRow("pragma user_version").Scan(&n))
	return
}

// after is the version that comes after this one.
func after(version string) string {
	var a, b, c int
	Must(fmt.Sscanf(version, "%d.%d.%d", &a, &b, &c))
	return fmt.Sprintf("%d.%d.%d", a, b, c+1)
}

// updates starts with 0.2.0, as the code is. 0.2.1 has a newer database. 0.2.2 has one more step and does
// not start, and 0.2.3 has one more again and runs.
func (r *run) updates(pictures string) {
	defer r.end()
	shelf = newReleases()
	shelf.builds(r.dir, "0.2.0", 0, true)
	shelf.builds(r.dir, "0.2.1", 1, true)
	shelf.builds(r.dir, "0.2.2", 2, false)
	shelf.builds(r.dir, "0.2.3", 3, true)
	r.installed("update: ", "0.2.0", updating, pictures)
}

// packed does one thing with releases that are packed, each in a folder as release.sh makes it: "over" goes from the
// first to the second, "back" from the first to a newer one that does not start, and "broken" gets broken downloads.
func (r *run) packed(what string, folders []string) {
	defer r.end()
	shelf = newReleases()
	first := shelf.takes(r.dir, folders[0])
	next, runs := after(first), first
	list := []doing{
		{"first start of " + first, (*person).firstStart},
		{"first project", (*person).firstProject},
		{"an agent's work goes into the project", (*person).task},
		{"what a real person has", (*person).lives},
		{"a thread of their own", (*person).ownThread},
		{"change a setting", (*person).changesSetting},
	}
	switch {
	case what == "over" && len(folders) == 2:
		runs = shelf.takes(r.dir, folders[1])
		list = append(list, doing{"one click goes over while an agent works", goesOver(first, runs)},
			doing{"after a new start all is there", startsAgain(runs)})
	case what == "back" && len(folders) == 1:
		shelf.builds(r.dir, next, 1, false)
		list = append(list, doing{"a release that does not start", comesBackFrom(first, next)})
	case what == "broken" && len(folders) == 1:
		shelf.builds(r.dir, next, 1, true)
		list = append(list, doing{"no release, a broken download, no network", nothingComes(first, next)},
			doing{"the same release, whole", func(p *person) { p.offered(next) }}) // so it was only refused for what was broken
	default:
		Must(0, fmt.Errorf("%q with %d folders is not known", what, len(folders)))
	}
	r.installed(what+": ", first, append(list, doing{"close the window", closesNew(runs)}), "")
}

// installed puts a version in one folder, and starts it there.
func (r *run) installed(name, version string, steps []doing, pictures string) {
	Bin = r.dir + "/bin/swarm"
	shows(version)
	r.goesWith(name, steps, pictures, func(p *person) {
		p.install(version)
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
	look               look   // what the app keeps by itself
}

// has looks at it, with what was said in that thread.
func (p *person) has(thread string) (h had) {
	h.thread = thread
	b := need(json.Marshal(need(p.C.Projects(bg))))
	h.projects = string(b)
	h.messages = strings.Join(append(p.messages(thread, "user"), p.messages(thread, "assistant")...), "\n")
	learns := true // as long as nobody has changed it, it is not in the list
	p.setting(wire.Learning, &learns)
	h.lived, h.look = need(shelf.lived.Now()), p.looks()
	h.learns, h.pid = learns, need(p.C.Status(bg)).PID
	h.database = databaseIn(p.swarm)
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

// neverNew sees that the app does not ask who was set up before how to begin. It keeps the page of the first start from when that comes until it is over.
func (p *person) neverNew() {
	if page := p.asksAbout(); page != "" {
		fail("somebody who was set up long ago is at the page %s of the first start", page)
	}
}

// opens has the window show the newest version of the file.
func (p *person) opens() {
	seen := len(p.log("shown"))
	p.goTo("files", toFiles)
	p.still()
	find := p.findFile()
	second := image.Rect(page.Min.X+60, find.Y+173, page.Max.X-60, find.Y+248)
	p.until("the page does not have both files", func() bool { return p.look().ink(second) >= least(second) })
	p.click(find)
	p.write("shop")
	p.until("the page does not have only the file that was looked for", func() bool { return p.look().ink(second) == 0 })
	p.still()
	p.click(p.onFiles(firstFile))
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

func (p *person) changesSetting() {
	if !p.has(p.thread).learns {
		fail("the setting was changed already")
	}
	p.set(wire.Learning, false)
	if p.has(p.thread).learns {
		fail("the setting did not change")
	}
}

// nothingComes is every way in which a newer release does not arrive.
func nothingComes(runs, next string) func(*person) {
	return func(p *person) {
		before := p.has(p.thread)
		same := func(when string) {
			p.looksNow()
			if now := p.has(before.thread); now != before || !p.runs(runs) {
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
		broken := func(when string, file []byte) {
			shelf.mu.Lock()
			asked := shelf.asked[address(next)]
			shelf.mu.Unlock()
			shelf.publish(next, file)
			same(when)
			shelf.mu.Lock()
			defer shelf.mu.Unlock()
			if shelf.asked[address(next)] == asked {
				fail("%s: Swarm did not even load it", when)
			}
		}
		whole := shelf.packed[next]
		broken("half a file", whole[:len(whole)/2])
		broken("a changed file that would work", shelf.pack(next, "changed"))
		at := shelf.server.Listener.Addr().String()
		shelf.server.Close()
		same("no network")
		l := need(net.Listen("tcp", at))
		shelf.server = &httptest.Server{Listener: l, Config: &http.Server{Handler: shelf}}
		shelf.server.Start()
	}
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

// offered publishes a version and waits until the window offers it.
func (p *person) offered(version string) (at image.Point) {
	shelf.publish(version, shelf.packed[version])
	p.looksNow()
	p.long("the window does not offer the release", func() (ok bool) { at, ok = p.offer(); return })
	return
}

// clicksUpdate waits until the window offers a release, sees that nothing happens before, and takes it while an agent works.
func (p *person) clicksUpdate(now, version, file string) (chat wire.Session) {
	at := p.offered(version)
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

// ownThread is what the person looks for later. An older app begins it as people did there, with Ctrl N.
func (p *person) ownThread() {
	if !older {
		p.newThread()
		return
	}
	const text = "What does my shop do?"
	had := map[string]bool{}
	for _, s := range p.sessions() {
		had[s.ID] = true
	}
	p.set("orchestrator", plays(answer))
	p.key("ctrl+n")
	p.click(box)
	p.write(text)
	p.key("Return")
	var chat wire.Session
	p.until("no new thread has answered", func() bool {
		for _, s := range p.sessions() {
			if s.Kind == wire.Chat && !had[s.ID] {
				chat = s
			}
		}
		return chat.ID != "" && chat.Status == wire.Idle && chat.Messages > 1
	})
	if asked, said := p.messages(chat.ID, "user"), p.messages(chat.ID, "assistant"); !slices.Equal(asked, []string{text}) || !slices.Equal(said, []string{answer}) {
		fail("%q was written, and Swarm got %q and answered %q", text, asked, said)
	}
	p.still()
	p.shows("the answer", reply, p.before)
	p.thread = chat.ID
}

// findsAgain opens a thread from before at the left, copies the beginning of the answer that the window shows, and sends that
// there. So Swarm says whether it was the right thread, whether it can be read, and whether it goes on.
func (p *person) findsAgain(thread string) {
	p.threads(true)
	p.stillBut(middle)
	list := p.listed()
	i := slices.IndexFunc(list, func(s wire.Session) bool { return s.ID == thread })
	if i < 0 {
		fail("the thread from before is not in the list: %+v", list)
	}
	p.opensLine(p.inList(len(list) - 1 - i))
	p.still()
	p.modelPicture("a thread from before")
	p.before, p.thread = p.look(), thread
	p.copies()
}

// startsAgain closes the app and opens it, as on the next day.
func startsAgain(version string) func(*person) {
	return func(p *person) {
		before := p.has(p.thread)
		if log := p.log("app.log"); strings.Contains(log, "panicked") {
			fail("the app's log has a panic: %s", last(log))
		}
		closesNew(version)(p)
		p.until("the window is still on the screen", func() bool { return p.look().ink(window) == 0 })
		empty := p.look()
		p.open()
		p.until("the app does not open on the companion", func() bool { p.neverNew(); return p.companionOpen() })
		p.shows("the threads after a new start", left, empty)
		p.shows("the conversation with the companion after a new start", middle, empty)
		p.stillBut(middle)
		if len(p.running("swarm-app", version)) != 1 {
			fail("the app that was opened is not %s", version)
		}
		if now := p.has(before.thread); now != before {
			fail("before the new start there was %+v, and now %+v", before, now)
		}
		p.findsAgain(before.thread)
		p.neverNew()
	}
}

// allThere sees that all is there as it was, that a thread from before goes on, and that a new one gets an answer.
func (p *person) allThere(before had, database int) {
	now := p.has(before.thread)
	before.pid, now.pid, before.database = 0, 0, database
	if now != before {
		fail("before there was %+v, and now %+v", before, now)
	}
	p.findsAgain(before.thread)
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

func goesOver(now, version string) func(*person) {
	return func(p *person) { p.goesTo(now, version, "over.txt") }
}

// goesOverWithout goes over once the content of an old version is gone. That is no fault of the new Swarm.
func (p *person) goesOverWithout() {
	back := need(shelf.lived.Lose())
	p.goesTo("0.2.1", "0.2.3", "without.txt")
	need(0, back())
}

// goesTo takes a release.
func (p *person) goesTo(now, version, file string) {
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
		p.neverNew()
		return len(p.running("swarm-app", version)) == 1 && len(p.running("swarm-app", now)) == 0
	})
	shows(version)
	if pid := need(p.C.Status(bg)).PID; pid != before.pid {
		fail("Swarm was process %d and is %d", before.pid, pid)
	}
	p.comesIn(chat, file)
	p.long("Swarm does not say that it is the newest one", func() bool {
		r := need(p.C.Status(bg)).Release
		return r != nil && r.Runs == version && r.State == wire.DevNewest
	})
	p.still()
	p.neverNew()
	p.opens()
	p.allThere(before, shelf.database(version))
	p.runsGiven(version)
}

func comesBackFrom(runs, next string) func(*person) {
	return func(p *person) {
		before := p.has(p.thread)
		app := p.running("swarm-app", runs)
		chat := p.clicksUpdate(runs, next, "back.txt")
		p.long("Swarm did not note that "+next+" does not start", func() bool {
			s, err := p.C.Status(bg)
			return err == nil && s.Release != nil && s.Release.Failed != nil && s.Release.Failed.Commit == next
		})
		p.long("Swarm "+runs+" does not run again", func() bool { return p.runs(runs) })
		p.leads()
		p.comesIn(chat, "back.txt")
		if p.all != "" {
			time.Sleep(3 * time.Second) // the window asks every few seconds
			p.keep(p.all, "after going back")
		}
		if now := p.running("swarm-app", runs); !slices.Equal(app, now) {
			fail("the app was process %v and is %v", app, now)
		}
		p.still()
		p.allThere(before, before.database)
		if left, _ := filepath.Glob(p.path("bin", "*.next")); len(left) > 0 {
			fail("programs were left: %v", left)
		}
	}
}

// closesNew closes an app that the one before it may have started.
func closesNew(version string) func(*person) {
	return func(p *person) {
		p.ended = nil
		p.key("alt+F4")
		p.until("the app did not end", func() bool { return len(p.running("swarm-app", version)) == 0 })
		p.until("Swarm still counts the app as connected", func() bool { return need(p.C.Status(bg)).Clients == 0 })
	}
}
