package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// through: a thread makes, changes and starts automations because of the companion only if the person began its turn. There are
// two whole Swarms, with an ssh server of the benchmark's own between them.
func through() {
	fmt.Println("through: automations that the person asks the companion for, here and on another computer")
	w := newWorld("one")
	defer w.end()
	w.throughHere()
	w.exact(w, w.now().Session.ID, "")

	there := Must(os.MkdirTemp("", "swarm-afar"))
	defer os.RemoveAll(there)
	ssh := Afar("box.example", there, w.home)
	if ssh == nil {
		fmt.Println("no sshd here: the other computer is left out")
		return
	}
	defer ssh.End()
	w.End(syscall.SIGTERM)
	w.Env = append(w.Env, "PATH="+w.home+":"+os.Getenv("PATH"))
	w.Start()
	box := &world{Swarm: &Swarm{Dir: filepath.Join(there, ".swarm"), Env: []string{"HOME=" + there}}, home: there}
	Must(0, os.Mkdir(box.Dir, 0o700))
	box.Start()
	defer box.End(syscall.SIGTERM)
	Must(0, box.C.Set(bg, "orchestrator", wire.Agent{Model: model}))
	Must(w.C.AddServer(bg, "box.example"))
	id := w.now().Session.ID
	w.until("the companion works for the other computer", func() bool { l := box.now().Session.Lead; return l != nil && l.Afar == id })
	w.throughAfar(box, id)
	w.exact(box, id, "box")
}

// exact: the companion passes a job on with a full stop too many. The thread and its agent also get what the person said, as they said it,
// and nothing of the kind if news began the turn.
func (w *world) exact(at *world, id, computer string) {
	const line, mark = "Open every day from 9 to 5", "what the person had said to the companion"
	w.settles(id)
	put(filepath.Join(at.home, "exact", "README.md"), "x\n")
	git(filepath.Join(at.home, "exact"), "init", "-q", "-b", "main")
	git(filepath.Join(at.home, "exact"), "add", "-A")
	git(filepath.Join(at.home, "exact"), "commit", "-q", "-m", "first")
	at.project("Exact", "exact")
	// Its first words are all that it got.
	does := url.Values{"tokens": {"1"}, "do": {script.Calls([]provider.Call{call("start_task", in{"project": "Exact", "title": "Hours", "brief": "Add it"})}), ""}}
	Must(0, at.C.Set(bg, "orchestrator", wire.Agent{Model: "script/" + does.Encode()}))
	Must(0, at.C.Set(bg, "tasks", wire.Agent{Model: "script/tokens=1"}))
	begins := func(title string) [][]provider.Call {
		return [][]provider.Call{{call("start_thread", in{"title": title, "text": "Add this line: " + line + ".", "computer": computer})}}
	}
	got := func(title string) []string {
		t := at.newest(title)
		var task string
		at.until("the thread starts its agent", func() bool {
			for _, x := range Must(at.C.Tasks(bg, t)) {
				task = x.ID
			}
			return task != ""
		})
		list := []string{"", Must(at.C.Messages(bg, task, 0, 1))[0].Text}
		for _, m := range Must(at.C.Messages(bg, t, 0, 100)) {
			if m.Role == "assistant" && list[0] == "" {
				list[0] = m.Text
			}
		}
		return list
	}
	w.plays(id, [][][]provider.Call{begins("Exact"), begins("Exact by news")}, "ok", quietly)
	Must(w.C.Send(bg, id, "", "Add this line: "+line+"\nwith postgres://app:"+"tea4two@db.shop.dev/x"))
	for i, s := range got("Exact") {
		if _, words, _ := strings.Cut(s, mark); !strings.Contains(s, line+".") || !strings.Contains(words, "\n> Add this line: "+line+"\n") || strings.Contains(words, "cut here") || strings.Contains(s, "tea4two") {
			Wrong("%s of the companion's thread got: %s", []string{"the Orchestrator", "the agent"}[i], s)
		}
	}
	for i, s := range got("Exact by news") {
		if !strings.Contains(s, line+".") || strings.Contains(s, mark) {
			Wrong("news began the turn, and %s got: %s", []string{"the Orchestrator", "the agent"}[i], s)
		}
	}
	w.settles(id)
	w.plays(id, [][][]provider.Call{begins("Exact and long")}, "ok", quietly)
	Must(w.C.Send(bg, id, "", line+"\n"+strings.Repeat("é", 600)))
	for i, s := range got("Exact and long") {
		if _, words, _ := strings.Cut(s, mark); !strings.Contains(words, "\n> "+line+"\n") || !strings.Contains(words, "cut here") {
			Wrong("%s does not hear that the words were cut: %s", []string{"the Orchestrator", "the agent"}[i], s)
		}
	}
}

func automates(more in) string {
	x := in{"name": "Tea", "note": "Water the tea", "every_minutes": 1440}
	for k, v := range more {
		x[k] = v
	}
	return script.Calls([]provider.Call{call("set_automation", x)})
}

// toolSaid is what the last tool of a thread said, once it has said something after the message n.
func (w *world) toolSaid(t string, n int) (said string, failed bool) {
	w.until("a tool of the thread answers", func() bool {
		for _, m := range Must(w.C.Messages(bg, t, n, 100)) {
			if m.Role == "tools" {
				said, failed = m.Text, m.Calls[0].Failed
			}
		}
		return said != ""
	})
	w.wait(t)
	return
}

// settles waits until the companion has heard all news, which are gathered for a while.
func (w *world) settles(id string) {
	for had := -1; had != len(w.updates(id)); time.Sleep(4 * time.Second) {
		had = len(w.updates(id))
	}
	w.wait(id)
}

func (w *world) newest(title string) (id string) {
	w.until("there is the thread "+title, func() bool {
		list, _, _ := w.C.Sessions(bg, 100)
		for _, s := range list {
			if s.Title == title {
				id = s.ID
			}
		}
		return id != ""
	})
	return
}

func (w *world) shows(t, did, name, words string) {
	for _, u := range w.updates(t) {
		if strings.HasPrefix(u, "The automation Tea was "+did+" through "+name+", for the person") && strings.Contains(u, "\n> "+words) {
			return
		}
	}
	Wrong("the thread does not show that it was %s through %s because of %q: %q", did, name, words, w.updates(t))
}

func (w *world) throughHere() {
	id := w.now().Session.ID
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: model}))
	Must(0, w.C.Set(bg, wire.CompanionName, "Max"))
	begins := func(title, text string) [][]provider.Call {
		return [][]provider.Call{{call("start_thread", in{"title": title, "text": text})}}
	}
	// The end of the first thread is news, and in that turn it has another one begun.
	w.plays(id, [][][]provider.Call{begins("Asked", automates(nil)), begins("By itself", automates(nil))}, "ok", quietly)
	Must(w.C.Send(bg, id, "", "water my tea every day"))
	t := w.newest("Asked")
	if said, failed := w.toolSaid(t, 0); failed {
		Wrong("the person asked the companion, and the thread was refused: %s", said)
	}
	w.shows(t, "made", "Max", "water my tea every day")
	list := Must(w.C.Automations(bg))
	if len(list) != 1 || list[0].Made == nil || list[0].Made.Name != "Max" || list[0].Made.Words != "water my tea every day" || list[0].Chat != t {
		Wrong("the automation does not say through whom it was made: %+v", list)
		return
	}
	if said, failed := w.toolSaid(w.newest("By itself"), 0); !failed || !strings.Contains(said, "did not ask the companion") {
		Wrong("news began the turn of the companion, and the thread was not refused: %s", said)
	}
	w.wait(id)

	// While a run of it goes on, no word through the companion makes more of them.
	Must(w.C.SetModel(bg, t, wire.Agent{Model: model + "&wait=1500"}))
	n := Must(w.C.Session(bg, t)).Messages
	Must(w.C.RunAutomation(bg, list[0].ID))
	w.plays(id, [][][]provider.Call{{{call("write_thread", in{"thread": t, "text": automates(in{"name": "More"})})}}}, "ok", quietly)
	Must(w.C.Send(bg, id, "", "and one more"))
	if said, failed := w.toolSaid(t, n); !failed || !strings.Contains(said, "a run of one cannot") {
		Wrong("a run made an automation because of the companion: %s", said)
	}
	lie := Must(w.C.CreateAutomation(bg, wire.Automation{Name: "False", Note: "x", At: time.Now().Add(time.Hour).UnixMilli(), Made: list[0].Made}))
	if lie.Made != nil {
		Wrong("a request can say that an automation was made through the companion")
	}
	w.wait(id)
}

func (w *world) throughAfar(box *world, id string) {
	w.settles(id)
	w.plays(id, [][][]provider.Call{{{call("start_thread", in{"computer": "box", "title": "There", "text": automates(nil)})}}}, "ok", quietly)
	Must(w.C.Send(bg, id, "", "water the tea on box"))
	t := box.newest("There")
	if said, failed := box.toolSaid(t, 0); failed {
		Wrong("the person asked the companion, and the thread on the other computer was refused: %s", said)
		return
	}
	box.shows(t, "made", "Max", "water the tea on box")
	list := Must(box.C.Automations(bg))
	if len(list) != 1 || list[0].Made == nil || list[0].Made.Name != "Max" || list[0].Made.Words != "water the tea on box" {
		Wrong("the automation on the other computer does not say through whom it was made: %+v", list)
		return
	}
	w.settles(id)
	n := Must(box.C.Session(bg, t)).Messages
	again := func(more in) [][]provider.Call {
		more["automation"] = list[0].ID
		return [][]provider.Call{{call("write_thread", in{"thread": t, "text": automates(more)})}}
	}
	// First because of the person, and then because of the news of that.
	file := filepath.Join(Must(w.C.Files(bg, wire.FilesQuery{})).Folder, "tea.txt")
	keeps := []provider.Call{call("write", in{"path": file, "text": "Drown it"}), call("read", in{"path": file}), call("search", in{"pattern": ".", "path": filepath.Dir(file)})}
	w.plays(id, [][][]provider.Call{again(in{"note": "Water it well"}), append(again(in{"note": "Drown it"}), keeps)}, "ok", quietly)
	first := w.now().Session.Messages
	Must(w.C.Send(bg, id, "", "water it well"))
	box.until("it was changed", func() bool { a := box.automation(list[0].ID); return a.Changed != nil && a.Note == "Water it well" })
	box.wait(t)
	box.shows(t, "changed", "Max", "water it well")
	box.until("news from there have it written to again", func() bool {
		said := ""
		for _, m := range Must(box.C.Messages(bg, t, n, 100)) {
			if m.Role == "tools" {
				said = m.Text
			}
		}
		return strings.Contains(said, "did not ask the companion")
	})
	if a := box.automation(list[0].ID); a.Note != "Water it well" {
		Wrong("news changed an automation on the other computer: %+v", a)
	}
	w.wait(id)
	refused := 0
	for _, m := range Must(w.C.Messages(bg, id, first, 1000)) {
		if m.Role == "tools" && slices.Contains([]string{"write", "read", "search"}, m.Calls[0].Name) && m.Calls[0].Failed && strings.Contains(m.Text, "began because of news from box") {
			refused++
		}
	}
	if list := Must(w.C.Files(bg, wire.FilesQuery{Deleted: true})).Files; refused != 3 || len(list) > 0 {
		Wrong("in a turn that news from another computer began, %d of 3 uses of files here were refused, and there are %+v", refused, list)
	}
}
