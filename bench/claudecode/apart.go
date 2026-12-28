package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/wire"
)

// apart shows that what the companion read of another computer is missing in a turn that news began, although Claude Code keeps
// the conversation itself. There are two whole Swarms, with an ssh server of the benchmark's own between them.
func apart(real string) {
	const read, told = "WHAT-IT-READ-THERE", "WHAT-HAPPENED-THERE"
	c := &companion{}
	home := kit.Must(os.MkdirTemp("", "swarm-claudecode"))
	defer os.RemoveAll(home)
	defer inFront(real, home, c).Close()
	_, clean := kit.Build()
	defer clean()
	there := kit.Must(os.MkdirTemp("", "swarm-afar"))
	ssh := kit.Afar("box.example", there, home)
	if ssh == nil {
		fmt.Println("no sshd here: whether it forgets other computers is left out")
		return
	}
	defer ssh.End()
	env := func(home, path string) []string { return []string{"HOME=" + home, "PATH=" + path + os.Getenv("PATH")} }
	box := &kit.Swarm{Dir: filepath.Join(there, ".swarm"), Args: []string{"--script-model"}, Env: env(there, "")}
	c.Swarm = &kit.Swarm{Dir: kit.Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--script-model"}, Env: env(home, home+":")}
	kit.Must(0, os.Mkdir(box.Dir, 0o700))
	for _, s := range []*kit.Swarm{box, c.Swarm} {
		s.Start()
		defer os.RemoveAll(s.Dir)
		defer s.End(syscall.SIGTERM)
		kit.Must(0, s.C.Set(bg, "orchestrator", wire.Agent{Model: "script/tokens=1"}))
	}
	defer os.RemoveAll(there)
	c.id = kit.Must(c.C.Companion(bg)).Session.ID
	kit.Must(c.C.SetModel(bg, c.id, wire.Agent{Model: "claude/haiku"}))
	kit.Must(box.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: read, Model: "script/tokens=1"}))
	kit.Must(c.C.AddServer(bg, "box.example"))
	until := func(what string, is func() bool) {
		for end := time.Now().Add(30 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				say(false, "apart", "not in time: %s", what)
				return
			}
		}
	}
	until("joined", func() bool { l := kit.Must(box.C.Companion(bg)).Session.Lead; return l != nil && l.Afar == c.id })
	asked := func() []string {
		c.mu.Lock()
		defer c.mu.Unlock()
		return slices.Clone(c.asked)
	}
	// news has something happen, and gives what the model got in that turn.
	news := func(begin func()) string {
		n := len(asked())
		begin()
		until("a turn because of news", func() bool { return len(asked()) > n && kit.Must(c.C.Session(bg, c.id)).Status != wire.Running })
		return strings.Join(asked()[min(n, len(asked())):], "\n")
	}
	here := func(title string) func() {
		return func() {
			kit.Must(client.AsCompanion{C: c.C}.Start(bg, wire.NewThread{Title: title, Text: "x"}))
		}
	}
	look := standin.Turn{Text: "I look", Calls: []standin.Call{{Name: "read_computer", Input: object{"computer": "box"}}, {Name: "list_threads", Input: object{"computer": "box"}}}}
	start := standin.Turn{Text: "I start", Calls: []standin.Call{{Name: "start_thread", Input: object{"computer": "box", "title": told, "text": "x"}}}}

	c.says(look, standin.Turn{Text: "seen"})
	all := asked()
	say(strings.Contains(all[len(all)-1], read), "apart", "in a turn of the person it reads what is there")
	got := news(here("One here"))
	say(strings.Contains(got, "One here") && !strings.Contains(got, read), "apart", "news from here: what it read there is missing")

	n := len(asked())
	c.says(look, start, standin.Turn{Text: "started"})
	until("news from there", func() bool { return strings.Contains(strings.Join(asked()[n:], "\n"), "in your threads on box") })
	until("the end of that turn", func() bool { return kit.Must(c.C.Session(bg, c.id)).Status != wire.Running })
	got = news(here("Two here"))
	say(strings.Contains(got, "Two here") && !strings.Contains(got, read) && !strings.Contains(got, "in your threads on box"), "apart", "news from here after some from there: both are missing")
}
