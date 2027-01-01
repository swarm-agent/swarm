package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/wire"
)

// names is that one model with two names is one, whichever of them Claude Code lists.
func names() {
	fmt.Println("names: a model of Claude Code by its short and its full name")
	bin := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(bin)
	path := os.Getenv("PATH")
	Must(0, os.Setenv("PATH", bin+":"+path))
	defer os.Setenv("PATH", path)
	const short, full, other = "claude/opus", "claude/claude-opus-5-6", "claude/haiku"
	for list, listed := range map[string]string{"short": short, "full": full, "older": full} {
		Must(0, os.WriteFile(filepath.Join(bin, "hello"), []byte(ClaudeHello(ClaudeLists[list])), 0o600))
		Must(0, os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n[ \"$*\" = \"auth status\" ] && echo '{\"loggedIn\": true}' && exit\nread -r hello && cat '"+bin+"/hello' && exec cat >/dev/null\n"), 0o700))
		one(list, listed, short, full, other)
	}
}

func one(list, listed, short, full, other string) {
	w := begin(false)
	defer w.end()
	repo := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(repo)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", About: "A shop.", Folders: []string{repo}}))
	p := Must(w.C.Providers(bg))["claude"]
	lead, work := p.Recommended["orchestrator"], p.Recommended["tasks"]
	if !p.Ready || lead.Model != listed || work.Model != listed || lead.Effort == work.Effort {
		Wrong("%s: Claude is ready: %v, %q, and recommends %+v", list, p.Ready, p.Problem, p.Recommended)
	}
	i := slices.IndexFunc(p.Models, func(m wire.Model) bool { return m.ID == listed })
	if i < 0 || p.Models[i].Name != "Opus 5.6" || p.Models[i].Price != "anthropic/claude-opus-5-6" || len(p.Models[i].Efforts) != 3 {
		Wrong("%s: the models are %+v", list, p.Models)
		return
	}
	same := []string{short, full}
	if list == "older" { // there the short name is another model
		same = []string{full}
	}
	for _, name := range []string{short, full, other} {
		is := slices.Contains(same, name)
		if name != listed && slices.Contains(p.Models[i].Also, name) != is {
			Wrong("%s: %s also has the names %q", list, listed, p.Models[i].Also)
		}
		want := wire.Agent{Model: name, Effort: lead.Effort}
		if is {
			want = work
		}
		// A thread that has this name, and one that gets it from the setting.
		a := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "a", Model: name, Effort: lead.Effort}))
		Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: name, Effort: lead.Effort}))
		Must(0, w.C.Set(bg, "tasks", wire.Agent{})) // that choice for threads kept what agents had
		b := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "b"}))
		for _, chat := range []wire.Session{a, b} {
			t := Must(w.C.StartTask(bg, wire.NewTask{Chat: chat.ID, Project: "Shop", Title: "t", Brief: "x"}))
			if t.Model != want.Model || t.Effort != want.Effort {
				Wrong("%s: an agent of a thread with %s, %s got %s, %s and not %+v", list, chat.Model, chat.Effort, t.Model, t.Effort, want)
			}
			Must(w.C.Stop(bg, t.ID))
		}
		if err := w.C.Set(bg, "tasks", wire.Agent{Model: name, Effort: "silly"}); err == nil {
			Wrong("%s: %s takes any thinking level", list, name)
		}
	}
}
