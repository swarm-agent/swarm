package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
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
}
