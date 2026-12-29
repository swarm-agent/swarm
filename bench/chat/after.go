package main

import (
	"database/sql"
	"fmt"
	"net/url"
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

// Automations that start after work went in. That work is in and that it was counted is
// saved together, so what these parts look at does not depend on the speed of the computer:
// once a task has ended, its work is counted, or it never will be.

const hour = 60 * 60_000 // in milliseconds: longer than any part takes

type steps = [][]provider.Call

// plays makes a model that does one list of steps for each message, and nothing after
// the last one.
func plays(turns ...steps) string {
	v := url.Values{"say": {"Nothing to report."}, "rate": {"1000"}}
	for _, t := range append(turns, steps{}) {
		v.Add("do", script.Calls(t...))
	}
	return "script/" + v.Encode()
}

// fresh makes a change that is new in every run.
var fresh = bash("echo x > run-$(date +%s%N)")

// until keeps a task working until the file is there.
func until(file string) []provider.Call {
	return bash("while [ ! -e '" + file + "' ]; do sleep 0.02; done")
}

func (w *world) task(project, title, model string) string {
	return Must(w.C.StartTask(bg, wire.NewTask{Project: project, Title: title, Brief: "go", Model: model})).ID
}

// work lets a task change something, and waits until that is in.
func (w *world) work(project, title string) wire.Session {
	return w.in(w.task(project, title, plays(steps{write(title+".txt", title)})))
}

func (w *world) in(id string) wire.Session {
	s := w.wait(id)
	if s.Merged == "" || s.Status != wire.Idle {
		Wrong("the work of %q did not go in: %+v", s.Title, s)
	}
	return s
}

func (w *world) runsWith(model string) { Must(0, w.C.Set(bg, "tasks", wire.Agent{Model: model})) }
func (w *world) chatsWith(model string) {
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: model}))
}

func (w *world) makes(a wire.Automation) string {
	a.Note = "do it"
	return Must(w.C.CreateAutomation(bg, a)).ID
}

func (w *world) changes(id string, ch wire.AutomationChange) wire.Automation {
	return Must(w.C.ChangeAutomation(bg, id, ch))
}

// told is what each run of an automation was told, the oldest first.
func (w *world) told(a wire.Automation) (list []string) {
	if a.Project == "" {
		for _, u := range w.updates(a.Chat) {
			if strings.Contains(u, a.ID) && strings.Contains(u, " began. ") {
				list = append(list, u)
			}
		}
	} else {
		for _, r := range Must(w.C.Runs(bg, a.ID)) {
			list = append(list, Must(w.C.Messages(bg, r.ID, 0, 1))[0].Text)
		}
		slices.Reverse(list)
	}
	if len(list) != a.Runs {
		Wrong("%s has %d runs, and %d were told something", a.Name, a.Runs, len(list))
	}
	return
}

// ran checks that so many runs have ended, that the last one was told of exactly this
// work, and that nothing is left for another.
func (w *world) ran(id string, runs int, of ...wire.Session) {
	a := w.ended(id, runs)
	if a.Runs != runs || a.New != 0 || a.At != 0 {
		Wrong("%s should have %d runs and nothing new: %+v", a.Name, runs, a)
	}
	list := w.told(a)
	if len(list) < runs {
		return
	}
	text := list[runs-1]
	for _, s := range of {
		if !strings.Contains(text, fmt.Sprintf("%s (task %s, commit %s in %s of %s)", s.Title, s.ID, s.Merged, s.Into, s.Repo)) {
			Wrong("run %d of %s was not told of %q: %s", runs, a.Name, s.Title, text)
		}
	}
	if n := strings.Count(text, "(task "); n != len(of) {
		Wrong("run %d of %s was told of %d pieces of work, not %d: %s", runs, a.Name, n, len(of), text)
	}
}

// waits checks that a run is held back, and that so much work waits for it.
func (w *world) waits(id string, runs, new int, why string) {
	var a wire.Automation
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if a = w.automation(id); a.Runs > runs || a.Runs == runs && strings.Contains(a.Why, why) {
			break
		}
	}
	if a.Runs != runs || a.New != new || !strings.Contains(a.Why, why) {
		Wrong("%s should have %d runs and %d new, and wait with %q: %+v", a.Name, runs, new, why, a)
	}
}

func after() {
	fmt.Println("after: runs that start after work went in: what counts, one for several, and what each is told")
	w := newWorld("one", "two")
	defer w.end()
	one, two := w.project("One", "one"), w.project("Two", "two")
	c := w.chat("home")
	w.runsWith(plays())
	yes, no := true, false

	// What counts. It would wait for an hour, so nothing starts meanwhile.
	w.work("One", "before")
	id := w.makes(wire.Automation{Name: "Deploy", Chat: c, After: "one", Project: "Two", Wait: hour})
	last := w.automation(id)
	if last.After != one.ID || last.At != 0 || last.New != 0 {
		Wrong("a new one is %+v", last)
	}
	same := func(what string) {
		if a := w.automation(id); a.New != last.New || a.At != last.At || a.Runs != 0 {
			Wrong("%s should not count: %+v", what, a)
		}
	}
	var in []wire.Session
	counts := func(what string, s wire.Session) {
		a := w.automation(id)
		if a.New != last.New+1 || a.Runs != 0 || a.At <= last.At || a.At < s.Since+hour || a.At > time.Now().UnixMilli()+hour {
			Wrong("%s should count, and the run is due an hour later: %+v, before %+v", what, a, last)
		}
		last, in = a, append(in, s)
	}
	stays := func(s wire.Session, status string) wire.Session {
		if s.Merged != "" || s.Branch == "" || s.Status != status {
			Wrong("the work of %q should stay out: %+v", s.Title, s)
		}
		return s
	}
	w.work("Two", "elsewhere")
	same("work in another project")
	put(filepath.Join(w.home, "one", "mine.txt"), "mine")
	git(filepath.Join(w.home, "one"), "add", "mine.txt")
	git(filepath.Join(w.home, "one"), "commit", "-q", "-m", "mine")
	same("a commit of the person")
	if s := w.wait(w.task("One", "looks", plays())); s.Merged != "" || s.Status != wire.Idle {
		Wrong("a task that only looks has work: %+v", s)
	}
	same("a task that changed nothing")
	stays(w.wait(w.task("One", "fails", plays(steps{write("fails.txt", "x")})+"&fail=2")), wire.Failed)
	same("work of a task that failed")
	stays(w.wait(w.task("One", "asks", plays(steps{write("asks.txt", "x"), {call("not_done", map[string]any{})}}))), wire.Idle)
	same("work that is not finished")

	put(filepath.Join(w.home, "one", "README.md"), "The person writes here\n")
	s := stays(w.wait(w.task("One", "waits", plays(steps{write("README.md", "new\n")}))), wire.Idle)
	if s.Waits == "" {
		Wrong("the work should wait: %+v", s)
	}
	same("work that waits")
	git(filepath.Join(w.home, "one"), "checkout", "-q", "README.md")
	for end := time.Now().Add(time.Minute); s.Merged == "" && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		s = Must(w.C.Session(bg, s.ID))
	}
	counts("work that waited", s)

	Must(w.C.UpdateProject(bg, "One", wire.ProjectChange{ByHand: &yes}))
	kept := stays(w.wait(w.task("One", "kept", plays(steps{write("kept.txt", "x")}))), wire.Idle)
	other := stays(w.wait(w.task("One", "other", plays(steps{write("other.txt", "x")}))), wire.Idle)
	same("work that stays on its own branch")
	Must(w.C.Merge(bg, kept.ID))
	counts("work that was brought in by hand", w.in(kept.ID))

	git(filepath.Join(w.home, "one"), "branch", "release")
	release, main := "release", "main"
	Must(w.C.UpdateProject(bg, "One", wire.ProjectChange{ByHand: &no, Into: &release}))
	Must(w.C.Merge(bg, other.ID))
	if s := w.in(other.ID); s.Into != main {
		Wrong("it went into %s", s.Into)
	}
	same("work in another branch than the project's")
	s = w.work("One", "released")
	if s.Into != release {
		Wrong("it went into %s", s.Into)
	}
	counts("work in the branch that the project names", s)
	Must(w.C.UpdateProject(bg, "One", wire.ProjectChange{Into: &main}))

	// All of it is one run, and nothing else is in what it is told.
	in = append(in, w.work("One", "last"))
	was := w.automation(id)
	name, half, moment := "Deploy", was.Wait/2, int64(1)
	if a := w.changes(id, wire.AutomationChange{Name: &name}); a.At != was.At {
		Wrong("a new name moved the next run from %d to %d", was.At, a.At)
	}
	if a := w.changes(id, wire.AutomationChange{Wait: &half}); a.At != was.At-half {
		Wrong("half the waiting time moved the next run from %d to %d, not to %d", was.At, a.At, was.At-half)
	}
	w.changes(id, wire.AutomationChange{Wait: &moment}) // that time is over
	w.ran(id, 1, in...)
	if r := Must(w.C.Runs(bg, id)); len(r) != 1 || r[0].Project != two.ID || r[0].Kind != wire.Task {
		Wrong("its run is %+v", r)
	}

	// It waits as long as it says, but not for ever if more and more goes in.
	short := int64(300)
	w.changes(id, wire.AutomationChange{Wait: &short})
	s = w.work("One", "quiet")
	w.ran(id, 2, s)
	if a := w.automation(id); a.LastAt < s.Since+short {
		Wrong("a run began %d ms after work went in, not %d", a.LastAt-s.Since, short)
	}
	w.changes(id, wire.AutomationChange{Paused: &yes})
	first := w.work("One", "first")
	time.Sleep(time.Until(time.UnixMilli(first.Since + 5*short)))
	more := w.work("One", "more")
	if a := w.automation(id); a.At != first.Since+5*short {
		Wrong("with more and more work the run is due %d ms after the first, not %d", a.At-first.Since, 5*short)
	}
	w.changes(id, wire.AutomationChange{Paused: &no, Wait: &moment})
	w.ran(id, 3, first, more)

	// What goes in during a run is for one more run.
	open := filepath.Join(w.home, "open")
	w.runsWith(plays(steps{until(open)}))
	s = w.work("One", "begins")
	w.waits(id, 4, 0, "")
	first, more = w.work("One", "meanwhile"), w.work("One", "meanwhile too")
	w.waits(id, 4, 2, "not finished")
	if list := w.told(w.automation(id)); !strings.Contains(list[3], s.ID) || strings.Contains(list[3], first.ID) {
		Wrong("the run that works was told %q", list[3])
	}
	put(open, "")
	w.ran(id, 5, first, more)

	afterInput(w, c)
}

// afterInput checks what is refused, and changes between work and the clock.
func afterInput(w *world, c string) {
	at, every, wait, below, long, none := time.Now().UnixMilli()+hour, int64(hour), int64(1000), int64(-1), int64(hour+1), ""
	refused := func(what string, err error, want string) {
		if err == nil || !strings.Contains(err.Error(), want) {
			Wrong("%s should be refused with %q: %v", what, want, err)
		}
	}
	for what, x := range map[string]struct {
		a    wire.Automation
		want string
	}{
		"after and at":        {wire.Automation{After: "One", At: at}, "not both"},
		"after and every":     {wire.Automation{After: "One", Every: hour}, "not both"},
		"after and days":      {wire.Automation{After: "One", Days: []string{"mon"}}, "not both"},
		"after and until":     {wire.Automation{After: "One", Until: at}, "not both"},
		"a wait by the clock": {wire.Automation{At: at, Wait: wait}, "waits for more"},
		"a wait below zero":   {wire.Automation{After: "One", Wait: below}, "an hour at most"},
		"a wait too long":     {wire.Automation{After: "One", Wait: long}, "an hour at most"},
		"after nothing":       {wire.Automation{After: "Nobody"}, "no project"},
		"neither":             {wire.Automation{}, "already over"},
	} {
		x.a.Name, x.a.Note, x.a.Chat = "bad", "x", c
		_, err := w.C.CreateAutomation(bg, x.a)
		refused(what, err, x.want)
	}
	id := w.makes(wire.Automation{Name: "Change", Chat: c, After: "One"})
	if a := w.automation(id); a.Wait != 2*60_000 {
		Wrong("without a wait it waits %d ms", a.Wait)
	}
	one, two := "One", "Two"
	change := func(ch wire.AutomationChange) error { _, err := w.C.ChangeAutomation(bg, id, ch); return err }
	refused("a change to both", change(wire.AutomationChange{After: &two, At: &at}), "not both")
	refused("a change to no time", change(wire.AutomationChange{After: &none}), "when it runs first")
	refused("a change to an interval only", change(wire.AutomationChange{Every: &every}), "when it runs first")
	refused("a change to a wait too long", change(wire.AutomationChange{Wait: &long}), "an hour at most")
	w.work("One", "forgotten")
	if a := w.automation(id); a.New != 1 || a.After == "" {
		Wrong("after the refusals it is %+v", a)
	}
	if a := w.changes(id, wire.AutomationChange{After: &two}); a.New != 0 || a.At != 0 {
		Wrong("work of the project before still waits: %+v", a)
	}
	w.changes(id, wire.AutomationChange{After: &one})
	w.work("One", "forgotten too")
	if a := w.changes(id, wire.AutomationChange{At: &at, Every: &every}); a.After != "" || a.Wait != 0 || a.New != 0 || a.At != at || a.Every != every {
		Wrong("by the clock it is %+v", a)
	}
	w.work("One", "not watched")
	if a := w.automation(id); a.New != 0 || a.At != at {
		Wrong("by the clock it counts work: %+v", a)
	}
	if a := w.changes(id, wire.AutomationChange{After: &one}); a.After == "" || a.At != 0 || a.Every != 0 {
		Wrong("after work again it is %+v", a)
	}
	Must(0, w.C.DeleteAutomation(bg, id))

	// Through the tools.
	w.no(c, "set_automation", in{"name": "x", "note": "x", "after_work_in": "One", "every_minutes": 60}, "not both")
	w.no(c, "set_automation", in{"name": "x", "note": "x", "after_work_in": "Nobody"}, "no project")
	w.no(c, "set_automation", in{"name": "x", "note": "x", "at": time.UnixMilli(at).Format("2006-01-02 15:04"), "wait_minutes": 5}, "waits for more")
	said := w.yes(c, "set_automation", in{"name": "tool", "note": "x", "project": "Two", "after_work_in": "one", "wait_minutes": 5}, "each time a task in Two", "starts when work went into One", "5m0s", "nothing to start for now")
	id = strings.Fields(said)[1]
	w.work("One", "listed")
	w.yes(c, "automations", in{}, id, "new work in it: 1")
	w.yes(c, "set_automation", in{"automation": id, "after_work_in": "Two"}, "starts when work went into Two", "nothing to start for now")

	Must(0, w.C.DeleteProject(bg, "Two"))
	if a := w.automation(id); !a.Paused || !strings.Contains(a.Why, "removed") {
		Wrong("without the project that it watches it is %+v", a)
	}
}

// held checks that whatever holds runs back loses no work.
func held() {
	fmt.Println("held: pauses, failures, the limit of a day and a used-up plan hold work back, and one run gets all of it")
	w := newWorld("one", "two")
	defer w.end()
	w.project("One", "one")
	w.project("Two", "two")
	c := w.chat("home")
	w.runsWith(plays())
	yes, no := true, false
	id := w.makes(wire.Automation{Name: "Deploy", Chat: c, After: "One", Project: "Two", Wait: 1})
	pieces := func(name string) []wire.Session {
		return []wire.Session{w.work("One", name+" 1"), w.work("One", name+" 2")}
	}

	Must(w.C.StopAll(bg, "")) // it pauses all, also with none that has a time
	of := pieces("all paused")
	w.waits(id, 0, 2, "all automations are paused")
	Must(0, w.C.Set(bg, "automations", map[string]bool{"paused": false}))
	w.ran(id, 1, of...)

	// From here on Git stops in the second repository while there is a file "hold". So a
	// run is just starting for as long as this wants.
	hold, holds := filepath.Join(w.home, "hold"), filepath.Join(w.home, "holds")
	put(filepath.Join(w.home, "bin", "git"), "#!/bin/sh\ncase \"$PWD $*\" in *"+filepath.Join(w.home, "two")+"*) while [ -e '"+hold+"' ]; do touch '"+holds+"'; sleep 0.02; done;; esac\nexec "+Must(exec.LookPath("git"))+" \"$@\"\n")
	Must(0, os.Chmod(filepath.Join(w.home, "bin", "git"), 0o755))
	w.Env = append(w.Env, "PATH="+filepath.Join(w.home, "bin")+":"+os.Getenv("PATH"))

	w.changes(id, wire.AutomationChange{Paused: &yes})
	of = pieces("paused")
	w.End(syscall.SIGKILL)
	w.Start()
	time.Sleep(300 * time.Millisecond)
	w.waits(id, 1, 2, "")
	w.changes(id, wire.AutomationChange{Paused: &no})
	w.ran(id, 2, of...)

	// Work that goes in while a run is starting: that run is told of it, or the next one.
	starting := func() {
		for end := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(holds); err == nil {
				break
			} else if time.Now().After(end) {
				Wrong("no run is starting")
				break
			}
		}
	}
	put(hold, "")
	first := w.work("One", "starting")
	starting()
	more := w.work("One", "while it starts")
	Must(0, os.Remove(hold))
	w.ran(id, 3, first, more)
	long, short := int64(hour), int64(1)
	w.changes(id, wire.AutomationChange{Wait: &long})
	first = w.work("One", "started by hand")
	Must(0, os.Remove(holds))
	put(hold, "")
	began := make(chan error)
	go func() { _, err := w.C.RunAutomation(bg, id); began <- err }()
	starting()
	more = w.work("One", "while that starts")
	Must(0, os.Remove(hold))
	Must(0, <-began)
	if a := w.ended(id, 4); a.New != 1 || a.At == 0 {
		Wrong("work that went in while the person started a run is lost: %+v", a)
	}
	Must(w.C.RunAutomation(bg, id))
	w.ran(id, 5, more)
	if list := w.told(w.automation(id)); len(list) != 5 || !strings.Contains(list[3], first.Merged) || strings.Contains(list[3], more.Merged) {
		Wrong("the runs were told %q", list)
	}
	w.changes(id, wire.AutomationChange{Wait: &short})

	// A run that failed has begun, so it uses up its work. The third pauses it.
	w.runsWith("script/fail=1")
	for i := range 3 {
		w.ran(id, 6+i, w.work("One", fmt.Sprint("failure ", i)))
	}
	w.runsWith(plays())
	of = pieces("failed")
	time.Sleep(300 * time.Millisecond)
	w.waits(id, 8, 2, "3 times")
	w.changes(id, wire.AutomationChange{Paused: &no})
	w.ran(id, 9, of...)

	// The limit of a day, until it is higher or the day is over.
	most := w.automation(id).Today
	w.changes(id, wire.AutomationChange{Most: &most})
	of = pieces("limit")
	w.waits(id, 9, 2, "limit")
	most++
	w.changes(id, wire.AutomationChange{Most: &most})
	w.ran(id, 10, of...)
	of = pieces("midnight")
	w.waits(id, 10, 2, "limit")
	w.End(syscall.SIGTERM)
	db := Must(sql.Open("sqlite3", "file:"+filepath.Join(w.Dir, "swarm.db")))
	Must(db.Exec("update automations set body=json_set(body,'$.day','2020-01-01') where id=?", id))
	Must(0, db.Close())
	w.Start()
	w.ran(id, 11, of...)
	most = 100
	w.changes(id, wire.AutomationChange{Most: &most})

	// It cannot begin: that is a failure, but uses nothing up.
	Must(0, os.Rename(filepath.Join(w.home, "two"), filepath.Join(w.home, "gone")))
	first = w.work("One", "no folder")
	if a := w.ended(id, 12); a.State != wire.Failed || a.New != 1 || a.At != 0 || a.Last != "" {
		Wrong("one that could not begin is %+v", a)
	}
	Must(0, os.Rename(filepath.Join(w.home, "gone"), filepath.Join(w.home, "two")))
	of = append([]wire.Session{first}, w.work("One", "folder again"))
	a := w.ended(id, 13)
	if a.New != 0 || a.State != wire.Quiet {
		Wrong("after it could not begin it is %+v", a)
	}
	tells := func(run string, of ...wire.Session) {
		text := Must(w.C.Messages(bg, run, 0, 1))[0].Text
		for _, s := range of {
			if !strings.Contains(text, "commit "+s.Merged+" ") {
				Wrong("%s was not told of %q: %s", run, s.Title, text)
			}
		}
		if n := strings.Count(text, "(task "); n != len(of) {
			Wrong("%s was told of %d pieces of work, not %d: %s", run, n, len(of), text)
		}
	}
	tells(a.Last, of...)

	// Beyond the plan only the person starts one, and it takes along what waits.
	for _, paid := range []string{"plan", "money"} {
		s := Must(w.C.Create(bg, wire.NewSession{Title: paid, Model: "script/tokens=1&rate=1000&paid=" + paid + "&as=anthropic/claude-opus-5-6&in=10&out=10"})).ID
		Must(w.C.Send(bg, s, "", "x"))
		w.wait(s)
	}
	of = pieces("plan")
	w.waits(id, 13, 2, "cost money")
	Must(w.C.RunAutomation(bg, id))
	if a := w.ended(id, 14); a.New != 0 || a.At != 0 {
		Wrong("a run that the person started left %+v", a)
	}
	tells(w.automation(id).Last, of...)
}

// loops checks that no automation starts itself with its own work.
func loops() {
	fmt.Println("loops: the work of a run starts it no second time: not directly, through a chat, or through another automation")
	w := newWorld("one", "two")
	defer w.end()
	w.project("One", "one")
	w.project("Two", "two")
	c := w.chat("home")
	yes, no := true, false
	done := func(what string, runs ...wire.Session) {
		for _, r := range runs {
			if r.Merged == "" {
				Wrong("%s: the work of the run is not in, so this checks nothing: %+v", what, r)
			}
		}
	}

	w.runsWith(plays(steps{fresh}))
	id := w.makes(wire.Automation{Name: "Direct", Chat: c, After: "One", Project: "One", Wait: 1})
	for i := range 2 { // the second is no work of the run, and counts
		w.ran(id, i+1, w.work("One", fmt.Sprint("direct ", i)))
		done("direct", Must(w.C.Runs(bg, id))...)
	}
	Must(0, w.C.DeleteAutomation(bg, id))

	// A run's chat starts a task, sends another one on and brings in what a third has.
	sent := w.in(w.task("One", "sent on", plays(steps{write("sent.txt", "x")}, steps{fresh})))
	Must(w.C.UpdateProject(bg, "One", wire.ProjectChange{ByHand: &yes}))
	kept := w.wait(w.task("One", "kept", plays(steps{write("kept.txt", "x")})))
	Must(w.C.UpdateProject(bg, "One", wire.ProjectChange{ByHand: &no}))
	w.chatsWith(plays(steps{{call("take_tasks", in{"tasks": []string{sent.ID, kept.ID}})},
		{call("start_task", in{"project": "One", "title": "part", "brief": "x"}), call("message_task", in{"task": sent.ID, "text": "go on"}), call("merge_task", in{"task": kept.ID})}}))
	id = w.makes(wire.Automation{Name: "Chat", After: "One", Wait: 1})
	s := w.work("One", "for a chat")
	list := Must(w.C.Tasks(bg, w.ended(id, 1).Chat))
	for _, t := range list { // those that it did not start can end after the run
		w.in(t.ID)
	}
	if len(list) != 3 || Must(w.C.Session(bg, sent.ID)).Merged == sent.Merged {
		Wrong("the run's chat did not do what this checks: %+v", list)
	}
	w.ran(id, 1, s)
	Must(0, w.C.DeleteAutomation(bg, id))

	// Two that watch each other: both run once for work in either project.
	w.runsWith(plays(steps{fresh}))
	a := w.makes(wire.Automation{Name: "There", Chat: c, After: "One", Project: "Two", Wait: 1})
	b := w.makes(wire.Automation{Name: "Back", Chat: c, After: "Two", Project: "One", Wait: 1})
	for i, from := range []string{"One", "Two"} {
		x, y := a, b
		if from == "Two" {
			x, y = b, a
		}
		s := w.work(from, "each other")
		w.ended(x, i+1)
		w.ended(y, i+1)
		w.ran(x, i+1, s)
		if runs := Must(w.C.Runs(bg, x)); len(runs) > 0 {
			w.ran(y, i+1, runs[0])
			done("each other", append(runs, Must(w.C.Runs(bg, y))...)...)
		}
	}
	Must(0, w.C.DeleteAutomation(bg, a))
	Must(0, w.C.DeleteAutomation(bg, b))

	// In a chat that goes on, what began the turn decides. The next run waits for the
	// tasks of the last one.
	open := filepath.Join(w.home, "open")
	w.runsWith(plays(steps{until(open), fresh}))
	starts := func(title string) steps {
		return steps{{call("start_task", in{"project": "One", "title": title, "brief": "x"})}}
	}
	here := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "here", Model: plays(starts("of the run"), nil, nil, starts("of the person"))})).ID
	id = w.makes(wire.Automation{Name: "Here", Chat: here, After: "One", Wait: 1})
	s = w.work("One", "begins")
	w.waits(id, 1, 0, "")
	for end := time.Now().Add(time.Minute); len(Must(w.C.Tasks(bg, here))) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	w.wait(here)
	if list := w.told(w.automation(id)); len(list) != 1 || !strings.Contains(list[0], s.Merged) {
		Wrong("the chat was told %q", list)
	}
	s = w.work("One", "meanwhile")
	w.waits(id, 1, 1, "not finished")
	put(open, "")
	w.ran(id, 2, s)
	w.wait(here)
	done("in a chat that goes on", Must(w.C.Tasks(bg, here))...)
	Must(w.C.Send(bg, here, "", "one of mine"))
	w.wait(here)
	list = Must(w.C.Tasks(bg, here))
	i := slices.IndexFunc(list, func(s wire.Session) bool { return s.Title == "of the person" })
	if i < 0 {
		Wrong("the chat did not start the task of the person: %+v", list)
		return
	}
	w.ran(id, 3, w.in(list[i].ID))
}

// lost kills Swarm again and again while work goes in. Each piece is told to one run of
// every automation, except of one that led to it.
func lost() {
	const kills, each = 12, 2
	fmt.Printf("lost: %d pieces of work go in while Swarm is killed %d times\n", kills*each, kills)
	w := newWorld("one")
	defer w.end()
	w.project("One", "one")
	c := w.chat("home")
	w.runsWith(plays(steps{fresh}))
	w.chatsWith(plays())
	ids := []string{ // Runs gives 50, and none of them can have more
		w.makes(wire.Automation{Name: "Task", Chat: c, After: "One", Project: "One", Wait: 20, Most: 1000}),
		w.makes(wire.Automation{Name: "Chat", After: "One", Wait: 20, Most: 1000}),
		w.makes(wire.Automation{Name: "Here", Chat: w.chat("here"), After: "One", Wait: 20, Most: 1000}),
	}
	for i := range kills {
		for j := range each {
			title := fmt.Sprint("piece ", i, " ", j)
			// A call that a kill cuts off is not made again, so the script makes it more often.
			do := write(title+".txt", "x")
			w.task("One", title, plays(steps{do, do, do}))
		}
		time.Sleep(time.Duration(40+i*67%300) * time.Millisecond)
		w.End(syscall.SIGKILL)
		w.Start()
	}
	quiet := 0
	for end := time.Now().Add(3 * time.Minute); quiet < 5 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		busy := Must(w.C.Status(bg)).Running > 0
		for _, a := range Must(w.C.Automations(bg)) {
			busy = busy || a.New > 0 || a.At > 0
		}
		if quiet++; busy {
			quiet = 0
		}
	}
	if quiet < 5 {
		Wrong("work still waits for a run: %+v", Must(w.C.Automations(bg)))
	}
	pieces, all := 0, Must(w.C.Tasks(bg, ""))
	for _, id := range ids {
		a := w.automation(id)
		told := strings.Join(w.told(a), "\n")
		n := 0
		for _, s := range all {
			if s.Merged == "" {
				continue
			}
			want := 1
			if s.Automation == id {
				want = 0
			}
			n += want
			if got := strings.Count(told, "commit "+s.Merged+" "); got != want {
				Wrong("%q was told %d times to %s, not %d", s.Title, got, a.Name, want)
			}
		}
		if got := strings.Count(told, "(task "); got != n {
			Wrong("%s was told of %d pieces of work, and %d went in", a.Name, got, n)
		}
		if pieces = max(pieces, n); a.Failed != 0 || a.Paused {
			Wrong("after the kills it is %+v", a)
		}
		// One run at a time, also over a kill.
		if runs := Must(w.C.Runs(bg, id)); a.Project != "" {
			for i := range len(runs) - 1 {
				if runs[i].Created < runs[i+1].Since {
					Wrong("two runs of %s worked at once", a.Name)
				}
			}
		}
	}
	if pieces < kills*each {
		Wrong("only %d pieces of work went in, so this checks too little", pieces)
	}
}
