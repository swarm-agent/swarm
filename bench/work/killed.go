package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// What the next Swarm can know is what is on the disk. So between two things that Swarm writes
// down, only how far the command got tells one moment from another, and these are all of them:
const (
	atStart   = "start"   // it is written down that the command begins, and its line has not begun
	atHalf    = "halfway" // the line has done something and still runs
	atEnd     = "end"     // the line is over, and Swarm has not heard of it
	atGone    = "gone"    // its program has ended too
	atUnsaved = "unsaved" // Swarm knows how it ended and cannot write down the answer
	atSaved   = "saved"   // the answer is written down
)

// stands is a world in which commands stand still at a moment until Swarm is killed. No moment is
// hit by chance: a bash of its own holds a line before and after it, and the database refuses a change.
type stands struct {
	*world
	when, bin, shop string
}

func (w *stands) at(name string) string  { return filepath.Join(w.top, "at", name) }
func (w *stands) ran(name string) string { return filepath.Join(w.top, "ran", name) }

func newStands(when string) *stands {
	bin := Must(os.MkdirTemp("", "swarm-stands"))
	w := &stands{newWorld(2, 2, 100, "PATH="+bin+":"+os.Getenv("PATH")), when, bin, ""}
	real := Must(exec.LookPath("bash"))
	put(w.at("when"), when)
	put(w.at("closed"), "")
	put(w.ran("none"), "")
	put(w.at("stand"), fmt.Sprintf("test \"$(cat %[1]s)\" = $1 || exit 0\n: > %[2]s$2\nwhile test -e %[3]s; do sleep 0.02; done\n", w.at("when"), w.at("reached-"), w.at("closed")))
	put(filepath.Join(bin, "bash"), fmt.Sprintf(`#!%[1]s
name=$(expr "$2" : '.*hold-\([a-z]*\)') || exec %[1]s "$@"
sh %[2]s start $name
%[1]s "$@"
code=$?
sh %[2]s end $name
sh %[2]s gone $name
exit $code
`, real, w.at("stand")))
	Must(0, os.Chmod(filepath.Join(bin, "bash"), 0o755))
	w.shop = Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{w.repo}})).ID
	return w
}

// refuses starts a Swarm whose own database has one more step, a trigger that refuses the changes that Swarm has to stand still at.
func (w *stands) refuses(changes string) {
	w.End(syscall.SIGTERM)
	const file, end = "internal/core/db.go", "`}\n\nfunc openDB("
	code := string(Must(os.ReadFile(file)))
	if strings.Count(code, end) != 1 {
		Must(0, fmt.Errorf("%s does not have the end of the steps once", file))
	}
	put(w.at("db.go"), strings.Replace(code, end, "`, `\ncreate trigger stands "+changes+" begin select raise(abort,'held by the benchmark'); end;\n"+end, 1))
	put(w.at("overlay.json"), string(Must(json.Marshal(map[string]any{"Replace": map[string]string{Must(filepath.Abs(file)): w.at("db.go")}}))))
	w.Bin = w.at("swarm")
	if out, err := exec.Command("go", "build", "-trimpath", "-overlay", w.at("overlay.json"), "-o", w.Bin, "./cmd/swarm").CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("build: %s", out))
	}
	w.Start()
}

// refusesNoMore takes that step back, so that the next Swarm is the usual one again.
func (w *stands) refusesNoMore() {
	db := Must(sql.Open("sqlite3", "file:"+filepath.Join(w.Dir, "swarm.db")+"?_pragma=busy_timeout(5000)"))
	defer db.Close()
	var version int
	Must(0, db.QueryRow("pragma user_version").Scan(&version))
	Must(db.Exec(fmt.Sprintf("drop trigger stands; pragma user_version=%d", version-1)))
	w.Bin = ""
}

func (w *stands) end() {
	log := strings.Split(w.Log(), "\n") // what it refused itself is no fault of Swarm
	log = slices.DeleteFunc(log, func(l string) bool { return strings.Contains(l, "held by the benchmark") })
	put(filepath.Join(w.Dir, "log"), strings.Join(log, "\n"))
	w.world.end()
	os.RemoveAll(w.bin)
}

// line counts that it runs, and says so at its end.
func (w *stands) line(name string) string {
	return fmt.Sprintf("sh -c 'echo x >> %s; sh %s halfway %s; echo done-%s' # hold-%s", w.ran(name), w.at("stand"), name, name, name)
}

func (w *stands) times(name string) int {
	text, _ := os.ReadFile(w.ran(name))
	return strings.Count(string(text), "x\n")
}

func (w *stands) sql(do string) {
	db := Must(sql.Open("sqlite3", "file:"+filepath.Join(w.Dir, "swarm.db")+"?_pragma=busy_timeout(5000)"))
	defer db.Close()
	Must(db.Exec(do))
}

func (w *stands) env(name, setup string) {
	Must(w.C.CreateEnvironment(bg, wire.Environment{Name: name, About: "For a test", Projects: []string{w.shop}, Setup: setup}))
}

// kill kills Swarm. What stands still is let go only when the next one has ended it.
func (w *stands) kill() {
	w.End(syscall.SIGKILL)
	put(w.at("when"), "never")
}

func (w *stands) heard(id string) (all string) {
	for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
		if m.Role == "tools" || m.Role == wire.Update {
			all += m.Text + "\n"
		}
	}
	return all
}

const (
	unsure = "not known" // whether it ran, or how far it got
	begins = "before this had begun"
)

// judge says what became of a command: how often it ran, and whether its agent knows.
func (w *stands) judge(name, all string, ran int, whole bool, wants ...string) {
	what := ""
	switch n := w.times(name); {
	case n > max(ran, 1):
		what = "ran twice"
	case n != ran:
		what = fmt.Sprintf("ran %d times instead of %d", n, ran)
	case strings.Contains(all, "done-"+name+"\n") != whole:
		what = map[bool]string{true: "was lost: what it wrote is told nowhere", false: "has an answer that nobody can know"}[whole]
	}
	for _, want := range wants {
		if what == "" && !strings.Contains(all, want) {
			if what = "was lost without a word"; strings.Contains(all, unsure) {
				what = "is not told exactly"
			}
			what += fmt.Sprintf(": the agent does not hear %q", want)
		}
	}
	if what == "" && whole && strings.Contains(all, "while it ran") {
		what = "has an answer, and the agent is also told that it was cut off"
	}
	if what != "" {
		Wrong("killed at %s: %s %s. Its agent heard: %.1500q", w.when, name, what, all)
	}
}

// killed kills Swarm once at every moment in the life of a command, of every kind there is.
func killed() {
	fmt.Println("killed: Swarm is killed at each moment of a command")
	moments := []func(){askedBefore, checkedTwice, failsAfter}
	for _, when := range []string{atStart, atHalf, atEnd, atGone, atUnsaved, atSaved} {
		moments = append(moments, func() { moment(when) })
	}
	Each(len(moments), func(i int) { moments[i]() })
	Number("killed: moments", float64(len(moments)), 0)
}

func moment(when string) {
	w := newStands(when)
	defer w.end()
	w.env("once", w.line("setup"))
	w.env("gate", "until test -e "+w.at("open")+"; do sleep 0.05; done")
	Must(0, w.C.Set(bg, "tasks", map[string]string{"model": "script/tokens=1"}))
	if when == atUnsaved {
		w.refuses("before insert on messages when new.role='tools' and (new.text like '%done-%' or new.text='done' or new.text like 'Started %')")
	}
	// Each agent goes on afterwards, so it hears what there is to hear.
	rest := [][]provider.Call{bash("sleep 1"), bash("ls")}
	then := func(steps ...[]provider.Call) [][]provider.Call { return append(steps, rest...) }
	begin := func(title string, steps ...[]provider.Call) string {
		id := w.agent(title)
		w.send(id, steps...)
		return id
	}
	ids := map[string]string{
		"plain": begin("Plain", then(bash(w.line("plain")))...),
		"light": begin("Light", then(bash("echo x >> "+w.ran("light")+"; echo done-light; echo hold-light"))...),
		"batch": begin("Batch", then(append(bash(w.line("batch")), append(bash(w.line("next")), use("write", in{"path": "new.txt", "text": "x\n"})...)...))...),
		"asked": begin("Asked", then(bash(w.line("asked")+" RISKY"))...),
		"setup": w.task("once", "Setup", bash("ls"), bash(w.line("needs")), use("wait", in{}), bash("sleep 1"), bash("sh -c 'echo last'")),
		"on":    w.task("gate", "Goes on", then(bash(w.line("on")), use("wait", in{}))...),
	}
	Must(w.C.Answer(bg, ids["asked"], w.asks(ids["asked"]).Call, true))
	has("a command that waits for a setup", w.answer(ids["on"], 1, 30*time.Second).Text, "your command 1")
	if when != atUnsaved && when != atSaved {
		has("a command that waits for a setup", w.answer(ids["setup"], 2, 30*time.Second).Text, "your command 1")
	}
	put(w.at("open"), "")
	switch when {
	case atUnsaved:
		ids["edit"] = begin("Edit", then(use("edit", in{"path": "run.sh", "old": "ran", "new": "ran, ran"}))...)
		ids["starts"] = Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Starts", Model: "script/calls=1&tokens=1"})).ID
		w.send(ids["starts"], use("start_task", in{"project": "Shop", "title": "Started once", "brief": "x"}), use("list_tasks", in{}))
		until("a refused answer of each agent", 40*time.Second, func() bool {
			log := w.Log()
			for _, id := range ids {
				if !strings.Contains(log, "session "+id+": saving failed") {
					return false
				}
			}
			return true
		})
	case atSaved:
		for name, id := range ids {
			if name == "setup" {
				name = "needs"
			} else if name == "batch" {
				name = "next"
			}
			until("the answer to "+name, 40*time.Second, func() bool { return strings.Contains(w.heard(id), "done-"+name) })
		}
	default:
		for name := range ids {
			if name == "light" && when == atHalf { // it is nothing but built-in commands
				continue
			}
			until(name+" stands", 40*time.Second, func() bool { return there(w.at("reached-" + name)) })
		}
		if when == atGone { // Swarm hears nothing any more, and then they end
			w.Cmd.Process.Signal(syscall.SIGSTOP)
			os.Remove(w.at("closed"))
			time.Sleep(300 * time.Millisecond)
		}
	}
	w.kill()
	if when == atUnsaved {
		w.refusesNoMore()
	}
	w.Start()
	os.Remove(w.at("closed"))

	all := map[string]string{}
	for name, id := range ids {
		if s, _ := w.done(id, 0); s.Status != wire.Idle || s.Error != "" {
			Wrong("killed at %s: %s ended %s %s", when, name, s.Status, s.Error)
		}
		all[name] = w.heard(id)
	}
	ran, saved := 1, when == atSaved
	if when == atStart {
		ran = 0
	}
	sure := func(yes bool, want string) []string {
		if yes {
			return nil
		}
		return []string{want}
	}
	for _, name := range []string{"plain", "light", "asked", "batch"} {
		n := ran
		if name == "light" && when == atHalf { // it was over
			w.judge(name, all[name], 1, true)
			continue
		}
		w.judge(name, all[name], n, saved, sure(saved, unsure)...)
	}
	// What comes after a call that was cut off never began, and its agent hears just that.
	if saved {
		w.judge("next", all["batch"], 1, true)
	} else {
		w.judge("next", all["batch"], 0, false, begins)
	}
	// What an ended command wrote is kept beside the copy as soon as it goes on by itself.
	known := saved || when == atUnsaved
	w.judge("on", all["on"], ran, known, sure(known, "while it ran, so it is "+unsure)...)
	w.judge("setup", all["setup"], ran, false, sure(known, "the setup of the environment was cut off")...)
	if saved {
		w.judge("needs", all["setup"], 1, true)
	} else if known { // the agent waited for it
		w.judge("needs", all["setup"], 1, false, unsure)
	} else {
		w.judge("needs", all["setup"], 0, false, "before it began")
	}
	if !strings.Contains(all["setup"], "last\n") {
		Wrong("killed at %s: after a setup nothing runs: %.1000q", when, all["setup"])
	}
	if when != atUnsaved {
		return
	}
	// Other tools that change something.
	has("an edit without an answer", all["edit"], unsure)
	if s := Must(w.C.Session(bg, ids["edit"])); w.git("show", s.Branch+":run.sh") != "#!/bin/sh\necho ran, ran" {
		Wrong("an edit without an answer was made twice or is lost: %q", w.git("show", s.Branch+":run.sh"))
	}
	has("a task without an answer", all["starts"], unsure)
	list, _, err := w.C.Sessions(bg, 100)
	Must(0, err)
	started := 0
	for _, s := range list {
		if s.Title == "Started once" {
			started++
		}
	}
	if started != 1 {
		Wrong("a task was started %d times", started)
	}
}

// askedBefore kills Swarm right after the person's OK was written down, and before anything else
// was. If the command did not begin, that is known, so the OK still holds.
func askedBefore() {
	w := newStands("the person's OK")
	defer w.end()
	w.refuses(`before update on sessions when old.asks like '%"answer":"allowed"%'`)
	id := w.agent("Allowed")
	w.send(id, bash(w.line("allowed")+" RISKY"), bash("ls"))
	Must(w.C.Answer(bg, id, w.asks(id).Call, true))
	until("a refused change", 20*time.Second, func() bool { return strings.Contains(w.Log(), "session "+id+": saving failed") })
	before := w.times("allowed")
	w.kill()
	w.refusesNoMore()
	w.Start()
	w.done(id, 0)
	if before == 0 {
		w.judge("allowed", w.heard(id), 1, true)
	} else {
		w.judge("allowed", w.heard(id), 1, false, unsure)
	}
}

// checkedTwice kills Swarm while a command is checked, and again when it runs. In between the person
// chose Bypass, so it begins without another check.
func checkedTwice() {
	w := newStands(atHalf)
	defer w.end()
	w.refuses("before update on sessions when old.asks like '%checked%'")
	id := w.agent("Checked")
	w.send(id, bash(w.line("checked")), bash("ls"))
	until("a refused change", 20*time.Second, func() bool { return strings.Contains(w.Log(), "session "+id+": saving failed") })
	w.End(syscall.SIGKILL)
	w.refusesNoMore()
	w.sql("insert or replace into settings(key,value) values('permissions','\"bypass\"')")
	w.Start()
	until("the command stands", 20*time.Second, func() bool { return there(w.at("reached-checked")) })
	w.kill()
	w.Start()
	os.Remove(w.at("closed"))
	w.done(id, 0)
	w.judge("checked", w.heard(id), 1, false, unsure)
}

// failsAfter kills Swarm while a command goes on by itself and the model writes. Before the agent
// can hear of the command, its turn ends, once with a fault and once by the person.
func failsAfter() {
	w := newStands(atHalf)
	defer w.end()
	w.env("gate", "until test -e "+w.at("open")+"; do sleep 0.05; done")
	begin := func(name, model string) string {
		return Must(w.C.StartTask(bg, wire.NewTask{Project: "Shop", Environment: "gate", Title: name, Model: "script/calls=1&tokens=3&rate=1000&wait=3000" + model,
			Brief: script.Calls(bash(w.line(name)), bash("ls"), bash("ls"), bash("ls"))})).ID
	}
	ids := map[string]string{"fails": begin("fails", "&fail=2"), "stopped": begin("stopped", "")}
	for _, id := range ids {
		has("a command that waits for a setup", w.answer(id, 1, 30*time.Second).Text, "your command 1")
	}
	put(w.at("open"), "")
	for name := range ids {
		until(name+" stands", 10*time.Second, func() bool { return there(w.at("reached-" + name)) })
	}
	w.kill()
	w.Start()
	os.Remove(w.at("closed"))
	Must(w.C.Stop(bg, ids["stopped"]))
	for name, id := range ids {
		if s, a := w.done(id, 0); s.Status == wire.Idle || len(a) != 1 {
			Wrong("%s did not end before it could hear of its command: %s, %d answers", name, s.Status, len(a))
		}
		w.send(id, bash("ls"))
		w.done(id, 0)
		w.judge(name, w.heard(id), 1, false, "while it ran, so it is "+unsure)
	}
}
