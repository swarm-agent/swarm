package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/wire"
)

// links checks that a command which waited begins only if its words still lead where they did when it was judged.
func links() {
	fmt.Println("links: the person's answer is for the folder that the card names")
	w := newWorld(1, 1, 100)
	defer w.end()
	at := func(n string) string { return filepath.Join(w.home, n) }
	lead := func(link, to string) {
		os.Remove(link)
		Must(0, os.Symlink(to, link))
	}
	// Each agent has a link h to a folder of the person, with its own notes to delete there.
	ask := func(title, line string) (id, link string, a *wire.Ask) {
		for _, n := range []string{"one", "two"} {
			put(at(n+"/"+title+"/a.txt"), "made up\n")
		}
		id = w.agent(title)
		w.send(id, bash("ln -s "+at("one")+" h"), bash(line), bash("echo after"))
		a = w.asks(id)
		return id, filepath.Join(w.Dir, "work", "copies", id, "project", "h"), a
	}
	names := func(what string, a *wire.Ask, folder string) {
		if !strings.Contains(a.Why, folder) {
			Wrong("%s: the card does not name %s: %+v", what, folder, a)
		}
	}
	ran := func(what, id string) {
		if _, got := w.done(id, 0); len(got) != 3 || got[1].Calls[0].Failed || got[2].Text != "after" {
			Wrong("%s: %+v", what, got)
		}
	}
	for _, x := range []struct {
		title  string
		starts string // before the command
		when   string // Swarm is killed
	}{{"plain", "", ""}, {"waits", "", "card"}, {"given", "", "answer"}, {"heavy", "sh -c true; ", ""}} {
		id, link, a := ask(x.title, x.starts+"rm -rf h/"+x.title+" # RISKY")
		names(x.title, a, at("one/"+x.title))
		if x.when != "" {
			w.End(syscall.SIGKILL)
		}
		lead(link, at("two"))
		if x.when == "answer" { // it was saved, and then Swarm was killed
			w.sql(`update sessions set asks=json_set(asks,'$.answer','allowed','$.unbegun',json('true')) where id='` + id + `'`)
		}
		if x.when != "" {
			w.Start()
		}
		if x.when == "card" {
			if b := w.asks(id); b.Call != a.Call {
				Wrong("%s: another card after a restart: %+v", x.title, b)
			}
		}
		if x.when != "answer" {
			Must(w.C.Answer(bg, id, a.Call, true))
		}
		b := w.asks(id)
		names(x.title+", changed", b, at("two/"+x.title))
		if _, err := w.C.Answer(bg, id, a.Call, true); err == nil || b.Call == a.Call {
			Wrong("%s: an answer to the old card counted for the new one", x.title)
		}
		if !there(at("one/"+x.title)) || !there(at("two/"+x.title)) {
			Wrong("%s: it ran before it was allowed", x.title)
		}
		Must(w.C.Answer(bg, id, b.Call, true))
		if ran(x.title, id); !there(at("one/"+x.title)) || there(at("two/"+x.title)) {
			Wrong("%s: it did not delete what the last card named, or more", x.title)
		}
	}

	// A link in a folder, which is not on the disk before the first command, nor once the copy was made small.
	put(at("one/deep/a.txt"), "made up\n")
	Must(0, os.Symlink(at("one"), filepath.Join(w.repo, "d0", "up")))
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "a link")
	deep := bash("rm -rf d0/up/deep # RISKY")
	id := w.agent("First")
	w.send(id, deep)
	names("a first command", w.asks(id), at("one/deep"))
	Must(w.C.Stop(bg, id))
	id = w.agent("Small")
	w.send(id, bash("ls d0"), bash("sh -c true # RISKY"), deep, bash("echo after"))
	a := w.asks(id)
	others := make([]string, max(8, runtime.NumCPU())+4) // more than the full copies that are kept
	Each(len(others), func(i int) {
		others[i] = w.agent(fmt.Sprint("Other ", i))
		w.send(others[i], bash("ls d0"), bash("sh -c true # RISKY"))
		w.asks(others[i])
	})
	until("a copy that is made small", 20*time.Second, func() bool { return !there(filepath.Join(w.Dir, "work", "copies", id, "project", "d0")) })
	Must(w.C.Answer(bg, id, a.Call, false)) // or it would fill the copy
	for a.Call == w.asks(id).Call {
		time.Sleep(time.Millisecond)
	}
	a = w.asks(id)
	names("a command in a small copy", a, at("one/deep"))
	if !there(at("one/deep")) {
		Wrong("a link in a folder: it ran before it was allowed")
	}
	Must(w.C.Answer(bg, id, a.Call, true))
	if w.done(id, 0); there(at("one/deep")) {
		Wrong("a link in a folder: it did not run when it was allowed")
	}
	for _, o := range others {
		Must(w.C.Stop(bg, o))
	}

	// Nothing was changed: one answer is enough, also after a restart.
	for _, title := range []string{"same", "kept"} {
		id, _, a := ask(title, "rm -rf h/"+title+" # RISKY")
		if title == "kept" {
			w.End(syscall.SIGKILL)
			w.Start()
			w.asks(id)
		}
		Must(w.C.Answer(bg, id, a.Call, true))
		if ran(title, id); there(at("one/"+title)) || !there(at("two/"+title)) {
			Wrong("%s: it did not run after one answer", title)
		}
	}
	ruled()
}

// ruled checks the same for what the rules let run: they look once more right before it begins.
func ruled() {
	fmt.Println("links: what the rules let run is looked at again before it begins")
	w := newWorld(1, 1, 100)
	defer w.end()
	at := func(n string) string { return filepath.Join(w.home, n) }
	// Each agent has a folder of its own, as what one changed is there for the next.
	for _, n := range []string{"now", "later", "restart", "bypass", "both", "setup", "row", "killed", "judged", "card"} {
		put(at(n+"/x/a.txt"), "made up\n")
		put(filepath.Join(w.repo, n, "x", "a.txt"), "made up\n")
	}
	put(filepath.Join(w.repo, "Makefile"), "test:\n\t@echo tested\nbuild:\n\t@rm -rf both; ln -s "+at("both")+" both\nunit:\n\t@echo x >> count.txt\n")
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "folders")
	env := w.environments()
	open := func(n string) { put(at("open-"+n), "") }
	gate := func(n string) string {
		env(n, "until test -e "+at("open-"+n)+"; do sleep 0.05; done")
		return n
	}
	change := func(n string) []provider.Call { return bash("sh -c 'rm -rf " + n + "; ln -s " + at(n) + " " + n + "'") }
	rm := func(n string) []provider.Call { return bash("make test; rm -rf " + n + "/x # RISKY") }
	kept := func(n string) {
		if !there(at(n + "/x")) {
			Wrong("%s: it ran before it was allowed", n)
		}
	}
	// refuse waits for the card, says no, and gives all that the agent heard.
	refuse := func(n, id string) (heard string) {
		a := w.asks(id)
		kept(n)
		Must(w.C.Answer(bg, id, a.Call, false))
		w.done(id, 0)
		for _, m := range Must(w.C.Messages(bg, id, 0, 100)) {
			if m.Role == "tools" || m.Role == wire.Update {
				heard += m.Text + "\n"
			}
		}
		kept(n)
		return heard
	}
	const again = "it did not begin: since it was checked"

	// The agent still waits for it: it is judged at once. The gate opens before a command goes on by itself.
	id := w.task(gate("now"), "now", bash("ls"), change("now"), rm("now"))
	w.answer(id, 2, 30*time.Second)
	open("now")
	refuse("now", id)

	// The agent went on: it hears so, and then it is judged. Also if Swarm is killed when the change was made, and only the next one waits.
	for _, n := range []string{"later", "restart"} {
		first := change(n)
		if n == "restart" {
			first = bash("sh -c 'rm -rf " + n + "; ln -s " + at(n) + " " + n + "; touch " + at("made") + "; sleep 50'")
		}
		id := w.task(gate(n), n, bash("ls"), first, rm(n), use("wait", in{"command": 2}), rm(n))
		has(n, w.answer(id, 3, 30*time.Second).Text, "your command 2")
		open(n)
		if n == "restart" {
			until("the change", 20*time.Second, func() bool { return there(at("made")) })
			w.End(syscall.SIGKILL)
			w.Start()
		}
		has(n, refuse(n, id), again)
	}

	// Not only links count.
	id = w.task(gate("name"), "name", bash("ls"), bash("sh -c 'touch -- -d'"), bash("make test; ls ?d # RISKY"), use("wait", in{"command": 2}))
	has("name", w.answer(id, 3, 30*time.Second).Text, "your command 2")
	open("name")
	w.done(id, 0)
	has("name", w.answer(id, 4, time.Second).Text, again)

	// A setup that was judged together with a command, and changes what that one uses.
	env("both", "make build")
	refuse("both", w.task("both", "both", rm("both")))

	// Ordinary ones that wait in a row run unasked.
	id = w.task(gate("row"), "row", bash("ls"), bash("make test"), bash("make test && ls row/x | wc -l"), bash("make test; touch new.txt; rm -rf row/x; ls *.txt"), use("wait", in{"command": 3}))
	has("row", w.answer(id, 4, 40*time.Second).Text, "your command 3")
	open("row")
	_, got := w.done(id, 0)
	heard := ""
	for _, m := range got {
		heard += m.Text + "\n"
	}
	has("row", heard, "tested\n1", "tested\nnew.txt")
	if strings.Contains(heard, again) {
		Wrong("an ordinary command did not begin: %s", heard)
	}

	// The setup alone waits for room, and the agent changes something meanwhile.
	others := make([]string, max(8, 4*runtime.NumCPU())) // as many as can run at once
	fill := func() {
		Each(len(others), func(i int) {
			others[i] = w.agent(fmt.Sprint("Other ", i))
			w.send(others[i], heavy("touch $TMPDIR/runs; sleep 200", 300))
		})
		until("commands that take all the room", 60*time.Second, func() bool {
			return !slices.ContainsFunc(others, func(id string) bool { return !there(filepath.Join(w.tmp(id), "runs")) })
		})
	}
	free := func() { Each(len(others), func(i int) { Must(w.C.Stop(bg, others[i])) }) }
	fill()
	env("setup", "make test; rm -rf setup/x # RISKY")
	id = w.task("setup", "setup", bash("ls"), bash("sleep 1"), bash("rm -rf setup; ln -s "+at("setup")+" setup"), bash("go version"))
	w.answer(id, 3, 30*time.Second)
	free()
	refuse("setup", id)

	// Then the next command that was judged comes, also one that was judged while the setup still waited.
	alone := func(n string, steps ...[]provider.Call) string {
		env(n, "make test; rm -rf "+n+"/x # RISKY")
		return w.task(n, n, append([][]provider.Call{bash("ls"), bash("sleep 1"), bash("rm -rf " + n + "; ln -s " + at(n) + " " + n)}, steps...)...)
	}
	named := func(n string, id string) {
		if a := w.asks(id); !strings.Contains(a.Command, "rm -rf "+n+"/x") || !strings.Contains(a.Command, "sh -c") {
			Wrong("%s: the card does not name the setup and the command: %+v", n, a)
		}
	}
	fill()
	killed := alone("killed", heavy("echo hi", 60), use("wait", in{"command": 1}), heavy("echo hi", 60))
	env("once", "make unit")
	once := w.task("once", "once", bash("ls"), heavy("echo count $(wc -l < count.txt)", 60), use("wait", in{"command": 1}), use("wait", in{"command": 1}))
	has("killed", w.answer(killed, 4, 40*time.Second).Text, "your command 1", "itself waits for room")
	has("once", w.answer(once, 2, 40*time.Second).Text, "your command 1", "itself waits for room")
	w.End(syscall.SIGKILL)
	w.Start()
	named("killed", killed)
	has("killed", refuse("killed", killed), again)
	w.done(once, 0) // unasked, or it would wait here
	heard = ""
	for _, m := range Must(w.C.Messages(bg, once, 0, 100)) {
		if m.Role == "tools" || m.Role == wire.Update {
			heard += m.Text + "\n"
		}
	}
	has("an ordinary setup that waited when Swarm was killed", heard, "has ended:)\ncount 1\n")

	fill()
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY&wait=6000"}))
	judged, card := alone("judged", heavy("echo hi", 60)), alone("card", bash("sh -c 'echo hi' # RISKY"))
	w.answer(judged, 3, 40*time.Second)
	w.answer(card, 3, 40*time.Second)
	free()
	named("judged", judged)
	refuse("judged", judged)
	if a := w.asks(card); !strings.Contains(a.Command, "rm -rf card/x") { // only the command: that is not enough
		Must(w.C.Answer(bg, card, a.Call, true))
		until("another card", 30*time.Second, func() bool {
			s := Must(w.C.Session(bg, card))
			return s.Status != wire.Running || s.Asks != nil && s.Asks.Call != a.Call
		})
	} else {
		Wrong("card: the first one already names the setup, so this shows nothing: %+v", a)
	}
	named("card", card)
	refuse("card", card)
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"}))

	// With Bypass nobody looks.
	Must(0, w.C.Set(bg, wire.Permissions, wire.Bypass))
	id = w.task(gate("bypass"), "bypass", bash("ls"), change("bypass"), rm("bypass"), use("wait", in{"command": 2}))
	has("bypass", w.answer(id, 3, 30*time.Second).Text, "your command 2")
	open("bypass")
	if w.done(id, 0); there(at("bypass/x")) {
		Wrong("bypass: it was looked at")
	}
}
