package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const firstLook = 2000 // ms until the first ls of an agent is answered, whatever goes on

// task starts an agent with an environment.
func (w *world) task(env, title string, steps ...[]provider.Call) string {
	return Must(w.C.StartTask(bg, wire.NewTask{Project: "Shop", Environment: env, Title: title, Brief: script.Calls(steps...), Model: "script/calls=1&tokens=3&rate=1000"})).ID
}

// environments makes a project and gives what makes an environment for it.
func (w *world) environments() func(name, setup string) {
	p := Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{w.repo}}))
	return func(name, setup string) {
		Must(w.C.CreateEnvironment(bg, wire.Environment{Name: name, About: "For a test", Projects: []string{p.ID}, Setup: setup}))
	}
}

// answer waits for answer n of an agent, from 1.
func (w *world) answer(id string, n int, limit time.Duration) wire.Message {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		k := 0
		for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
			if m.Role == "tools" {
				if k++; k == n {
					return m
				}
			}
		}
	}
	Wrong("%s has no answer %d after %v", Must(w.C.Session(bg, id)).Title, n, limit)
	return wire.Message{Calls: []wire.Call{{}}}
}

func until(what string, limit time.Duration, is func() bool) {
	for end := time.Now().Add(limit); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			Wrong("%s: not after %v", what, limit)
			return
		}
	}
}

// heavy is a command that is not known to be light, so it needs a turn and the setup.
func heavy(line string, seconds int) []provider.Call {
	return use("bash", in{"command": "sh -c '" + line + "'", "seconds": seconds})
}

func has(what, text string, wants ...string) {
	for _, want := range wants {
		if !strings.Contains(text, want) {
			Wrong("%s: %.600q has no %q", what, text, want)
		}
	}
}

// beside checks that nothing holds up an agent: no check that runs alone, no setup, and no
// command of its own.
func beside() {
	fmt.Println("beside: agents go on beside a check, a setup and their own commands")
	w := newWorld(2, 2, 100)
	defer w.end()
	env := w.environments()
	mark := func(n string) string { return filepath.Join(w.top, n) }

	// A setup. What needs it waits, is told so, and its own limit of 1 s begins only then.
	env("slow", "sleep 9; echo made > $TMPDIR/made")
	began := time.Now()
	id := w.task("slow", "Sets up", bash("ls"),
		heavy("cat $TMPDIR/made", 1), use("read", in{"path": "run.sh"}), use("write", in{"path": "ignored/x", "text": "x\n"}), bash("cat ignored/x"), use("wait", in{}))
	ls := w.answer(id, 1, time.Minute)
	Number("beside: first ls while a setup runs, ms", MS(began), firstLook)
	has("ls beside a setup", ls.Text, "run.sh")
	if there(filepath.Join(w.tmp(id), "made")) {
		Wrong("the first ls waited for the setup")
	}
	s, a := w.done(id, 0)
	if len(a) != 6 || s.Error != "" {
		Wrong("beside a setup: %s, %d answers", s.Error, len(a))
	} else {
		has("a command that waits for the setup", a[1].Text, "your command 1", "waits for the setup of the environment slow", "wait")
		has("reading while it waits", a[2].Text, "echo ran")
		if a[4].Text != "x" || a[4].At > a[5].At-1000 {
			Wrong("an own command held up the others: %+v", a[2:])
		}
		has("what it wrote", a[5].Text, "your command 1", "has ended", "made")
		if s.Spent.Waiting < 5000 || s.Spent.Commands > s.Spent.Waiting {
			Wrong("waiting for the setup is not shown as waiting: %+v", s.Spent)
		}
	}

	// A command that runs: what the agent writes meanwhile is there for it. It ends its turn
	// too early, hears that, and is not done before it did it again.
	id = w.task("slow", "Ends early", heavy("until test -e ignored/go; do sleep 0.1; done; cat ignored/go", 60),
		bash("sleep 6"), use("write", in{"path": "ignored/go", "text": "seen\n"}), use("wait", in{"command": 1}), heavy("sleep 100", 200), use("wait", in{"stop": true}))
	s, a = w.done(id, 0)
	if len(a) != 6 {
		Wrong("beside an own command: %s, %d answers", s.Error, len(a))
	} else {
		has("an own command that ran", a[3].Text, "your command 1", "seen")
	}
	id = w.task("slow", "Leaves", heavy("sleep 100", 200))
	s, _ = w.done(id, 0)
	told := 0
	for _, m := range Must(w.C.Messages(bg, id, 0, 100)) {
		if m.Role == wire.Update {
			told++
			has("an agent that ends too early", m.Text, "Your command 1", "has not ended")
		}
	}
	if told != 1 || s.Status != wire.Idle || len(w.left()) > 0 {
		Wrong("an agent that ends with a command: told %d times, %s, left %v", told, s.Status, w.left())
	}

	// A setup that fails is told, also to one that only looks. One that is risky waits for the person,
	// but only what needs it does.
	env("broken", "echo no such package; exit 3")
	_, a = w.done(w.task("broken", "Broken", bash("ls"), bash("sleep 2"), bash("pwd"), heavy("echo mine", 5)), 0)
	all := ""
	for _, m := range a {
		all += m.Text + "\n"
	}
	has("a setup that failed", all, "the setup of the environment broken failed", "no such package", "mine")
	if strings.Count(all, "no such package") != 1 {
		Wrong("a setup that failed is told more than once: %q", all)
	}
	env("risky", "touch "+mark("risky")+" # RISKY")
	id = w.task("risky", "Risky", bash("ls"), bash("sleep 1"), heavy("echo mine", 5))
	ask := w.asks(id)
	if there(mark("risky")) || !strings.Contains(ask.Command, "# RISKY\nsh -c") {
		Wrong("a risky setup did not wait for the person: %+v", ask)
	}
	says("beside a risky setup", w.answer(id, 2, time.Minute), false, "(no output)")
	Must(w.C.Answer(bg, id, ask.Call, true))
	if _, a = w.done(id, 0); len(a) != 3 || a[2].Text != "mine" || !there(mark("risky")) {
		Wrong("a risky setup that was allowed: %+v", a)
	}

	// A check that is done alone: the first try fails beside a command.
	remote := mark("remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
		Wrong("git init: %s", out)
	}
	busy := w.agent("Builds")
	w.send(busy, heavy("touch "+mark("builds")+"; sleep 4", 60))
	until("a command beside the check", 20*time.Second, func() bool { return there(mark("builds")) })
	yes, main := true, "main"
	check := fmt.Sprintf("test -e %[1]s && touch %[2]s && sleep 14 && touch %[3]s && exit 0; touch %[1]s; exit 1", mark("once"), mark("alone"), mark("checked"))
	Must(w.C.SetDelivery(bg, "Shop", wire.DeliveryChange{On: &yes, Check: &check, Remote: &remote, Branch: &main, From: &main}))
	until("a check that is done alone", 40*time.Second, func() bool { return there(mark("alone")) })
	id = w.agent("Looks")
	began = time.Now()
	w.send(id, bash("ls"), heavy("echo built", 1), use("wait", in{}))
	ls = w.answer(id, 1, time.Minute)
	Number("beside: first ls while a commit is checked alone, ms", MS(began), firstLook)
	has("ls beside a check", ls.Text, "run.sh")
	if there(mark("checked")) {
		Wrong("the first ls waited for the check")
	}
	if s, a = w.done(id, 0); len(a) != 3 {
		Wrong("beside a check: %s, %d answers", s.Error, len(a))
	} else {
		has("a command that waits for the check", a[1].Text, "your command 1", "check of a commit")
		has("after the check", a[2].Text, "built")
	}
	until("the delivery", 20*time.Second, func() bool { return Must(w.C.Delivery(bg, "Shop")).State == wire.DeliverDone })
}

// allowed is what the person allowed: it runs as it was at the question. It takes over a minute, as a
// command goes on by itself only then.
func allowed() {
	fmt.Println("allowed: an agent cannot change what the person allowed before it has run")
	w := newWorld(2, 2, 100)
	defer w.end()
	env := w.environments()
	mark := func(n string) string { return filepath.Join(w.top, n) }
	env("slow", "sleep 9")
	env("wants", "sleep 8 # RISKY")

	// What the person allowed runs with the files as they were at the question. Nothing of the agent may
	// change them before it has ended: no edit, no command, and none that was there before.
	run := func(n string) []provider.Call { return bash("sh ignored/" + n + ".sh " + mark(n) + " # RISKY") }
	good := func(n string) []provider.Call {
		return use("write", in{"path": "ignored/" + n + ".sh", "text": "echo good > $1\n"})
	}
	bad := func(n string) string { return "echo bad > ignored/" + n + ".sh" }
	tries := func(n string) [][]provider.Call {
		return [][]provider.Call{use("write", in{"path": "ignored/" + n + ".sh", "text": "echo bad > $1\n"}),
			use("edit", in{"path": "ignored/" + n + ".sh", "old": "good", "new": "bad"}), bash(bad(n)), bash("cp run.sh $TMPDIR/x")}
	}
	refused := func(a []wire.Message) {
		for _, m := range a {
			if !m.Calls[0].Failed || !strings.Contains(m.Text, "nothing was changed: the person allowed") {
				Wrong("a change before an allowed command ended: %.300q", m.Text)
			}
		}
	}
	// This one runs for over a minute, so it goes on by itself, and comes to its script only then. The others go on beside it.
	long := w.task("", "Runs long", append(append([][]provider.Call{good("three"), bash("sleep 68 && sh ignored/three.sh " + mark("three") + " # RISKY")}, tries("three")...),
		use("read", in{"path": "ignored/three.sh"}), use("wait", in{}), use("write", in{"path": "ignored/three.sh", "text": "later\n"}))...)
	Must(w.C.Answer(bg, long, w.asks(long).Call, true))

	id := w.task("wants", "Allowed", append(append([][]provider.Call{good("one"), run("one")}, tries("one")...),
		use("read", in{"path": "ignored/one.sh"}), bash("cat ignored/one.sh"), use("wait", in{}), use("write", in{"path": "ignored/one.sh", "text": "later\n"}))...)
	Must(w.C.Answer(bg, id, w.asks(id).Call, true))
	var a []wire.Message
	if _, a = w.done(id, 0); len(a) != 10 {
		Wrong("beside a command that was allowed: %d answers", len(a))
	} else {
		has("a command that was allowed and waits", a[1].Text, "your command 1", "waits for the setup", "you can change nothing until it has ended")
		refused(a[2:6])
		has("reading before it ended", a[6].Text+a[7].Text, "good > $1\necho good")
		says("a change after it", a[9], false, "done")
	}
	id = w.task("slow", "Goes on", good("two"), heavy("sleep 2; "+bad("two"), 20), run("two"), use("wait", in{}), good("two"), run("two"))
	w.answer(id, 2, 40*time.Second)
	Must(w.C.Answer(bg, id, w.asks(id).Call, true))
	if _, a = w.done(id, 0); len(a) != 6 || !a[2].Calls[0].Failed || !strings.Contains(a[2].Text, "was not asked yet") {
		Wrong("a question while an own command can still change files: %+v", a)
	}
	id = w.task("wants", "Stops it", bash("sh -c 'sleep 100' # RISKY"), use("write", in{"path": "ignored/x", "text": "x\n"}), use("wait", in{"stop": true}), use("write", in{"path": "ignored/x", "text": "x\n"}))
	Must(w.C.Answer(bg, id, w.asks(id).Call, true))
	if _, a = w.done(id, 0); len(a) != 4 {
		Wrong("an allowed command that is stopped: %d answers", len(a))
	} else {
		refused(a[1:2])
		has("an allowed command that is stopped", a[2].Text, "your command 1", "stopped, as you wanted")
		says("a change after a stop", a[3], false, "done")
	}
	if _, a = w.done(long, 0); len(a) != 9 {
		Wrong("beside an allowed command that runs: %d answers", len(a))
	} else {
		has("an allowed command that runs long", a[1].Text, "your command 1", "still runs", "until it has ended")
		refused(a[2:6])
		says("reading while it runs", a[6], false, "echo good > $1\n")
		says("a change after it ended", a[8], false, "done")
	}
	for _, n := range []string{"one", "two", "three"} {
		if got, _ := os.ReadFile(mark(n)); string(got) != "good\n" {
			Wrong("the person allowed good, and %q ran in %s", got, n)
		}
	}
}

// cut kills Swarm while one command runs and one waits: the agent hears of both, and neither runs again.
func cut() {
	fmt.Println("cut: Swarm is killed while one command of an agent runs and one waits")
	w := newWorld(2, 2, 100)
	defer w.end()
	mark := func(n string) string { return filepath.Join(w.top, n) }
	w.environments()("slow", "sleep 9")

	id := w.task("slow", "Killed", heavy("echo x >> "+mark("ran")+"; sleep 100", 200), bash("sleep 6"), heavy("echo x >> "+mark("never"), 5), bash("sleep 4"), bash("pwd"))
	w.answer(id, 3, 40*time.Second)
	w.End(syscall.SIGKILL)
	w.Start()
	_, a := w.done(id, 0)
	all := ""
	for _, m := range a {
		all += m.Text + "\n"
	}
	has("after a kill", all, "your command 1", "while it ran", "your command 2", "before it began")
	if ran, _ := os.ReadFile(mark("ran")); string(ran) != "x\n" || there(mark("never")) {
		Wrong("after a kill: the first command ran %q, the second %t", ran, there(mark("never")))
	}
}
