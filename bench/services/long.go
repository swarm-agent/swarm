package main

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/wire"
)

// long is about conversations that become too long for the model. The stand-in counts four bytes
// as a token and says when it is full, and its notes have in them what a careful model would
// keep. So this shows what Swarm does with notes, and not how good a real model writes them.
func long() {
	fmt.Println("long: a conversation that no longer fits")
	w := begin(true)
	defer w.end()
	repo := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(repo)
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=Person", "-c", "user.email=person@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			Wrong("git %s: %s", args[0], out)
		}
		return string(out)
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "first")

	const turns, answer = 60, 8000
	const known, talks = "openrouter/qwen/qwen-2.5-coder-32b-instruct", "openrouter/mistralai/mistral-saba"
	of := func(r Request) string { return r.Service + "/" + r.Model }
	holds := map[string]int64{known: 32_768, talks: 32_768} // as in the price list
	var early []string                                      // one of each service, which holds a lot less than there
	for name, model := range services {
		early = append(early, name+"/"+model)
		holds[name+"/"+model] = 25_000
	}
	for model, n := range holds {
		w.at.Hold(model, n)
	}
	w.at.Long("task", func(n int) Turn {
		if n >= turns {
			return Turn{Text: "All is done."}
		}
		return Turn{Think: Think(n), Text: fmt.Sprintf("DECIDED-%d it is.", n), Calls: []Call{bash(fmt.Sprintf("echo %d >> log.txt; printf '%%%dd' %d", n, answer, n))}}
	})
	w.at.Long("chat", func(n int) Turn {
		if n%2 == 0 {
			return Turn{Text: fmt.Sprintf("DECIDED-%d it is. ", n), Calls: []Call{{Name: "list_tasks", Input: map[string]any{}}}}
		}
		return Turn{Text: fmt.Sprintf("OPEN-%d is a question. ", n) + strings.Repeat("words ", 700)}
	})

	// Swarm is killed twice: while the first notes are written, and when they are saved and the
	// model is asked with them for the first time.
	hit := make(chan int, 1)
	kills := 0
	w.at.Watch(func(r Request) {
		if of(r) == known && (kills == 0 && r.Notes() || kills == 1 && !r.Notes() && strings.Contains(r.Messages[1].Text, "DONE=")) {
			kills++
			hit <- kills
			time.Sleep(500 * time.Millisecond) // it is dead before there is an answer
		}
	})
	task := func(title, model string) string {
		s := Must(w.C.Create(bg, wire.NewSession{Title: title, Model: model, Repo: repo}))
		Must(w.C.Send(bg, s.ID, "", "LONG:task. ASKED-first: never touch the folder old."))
		return s.ID
	}
	id := task("size known", known)
	for range 2 {
		select {
		case <-hit:
		case <-time.After(time.Minute):
			Wrong("the conversation was not made shorter")
			return
		}
		w.End(syscall.SIGKILL)
		w.Start()
	}
	Must(w.C.Send(bg, id, "", "ASKED-later: and write it in English."))
	others := map[string]string{}
	for _, model := range early {
		others[model] = task("full too early: "+model, model)
	}

	// facts checks a session: all that was said is in what the model got last, and in the database.
	facts := func(id, model string, asked, steps int, want []string, full bool) {
		s, _ := w.ended(id)
		if s.Status != wire.Idle || s.Error != "" || s.Steps != steps {
			Wrong("%s: ended as %s with %q after %d steps, not %d", s.Title, s.Status, s.Error, s.Steps, steps)
		}
		var all []string
		tools := 0
		for after := 0; ; {
			page := Must(w.C.Messages(bg, id, after, 200))
			for _, m := range page {
				after = m.N
				all = append(all, m.Text)
				if m.Role == "tools" {
					tools++
					if model != talks && len(m.Text) < answer {
						Wrong("%s: an answer in the database has only %d bytes", s.Title, len(m.Text))
					}
				}
			}
			if len(page) < 200 {
				break
			}
		}
		seen, _ := w.at.Seen()
		notes, fulls := 0, 0
		var last Request
		for _, r := range seen {
			if of(r) != model {
				continue
			}
			if r.Notes() {
				notes++
				continue
			}
			last = r
			if r.Size > holds[model] {
				fulls++
			}
		}
		got, saved := map[string]bool{}, map[string]bool{}
		for _, m := range last.Messages {
			for _, f := range Facts.FindAllString(m.Text, -1) {
				got[f] = true
			}
		}
		for _, f := range Facts.FindAllString(strings.Join(all, "\n"), -1) {
			saved[f] = true
		}
		for _, f := range want {
			if !got[f] {
				Wrong("%s: the model does not get %s any more", s.Title, f)
			}
			if !saved[f] {
				Wrong("%s: %s is not in the database any more", s.Title, f)
			}
		}
		if tools != asked || notes < 3 || full != (fulls > 0) {
			Wrong("%s: %d answers of tools, %d notes, %d times full", s.Title, tools, notes, fulls)
		}
		counted := int64(0)
		totals, _, err := w.C.Totals(bg, wire.UsageQuery{By: []string{"result"}, Session: id})
		Must(0, err)
		for _, u := range totals {
			if u.Group["result"] == wire.Shorter {
				counted = u.Steps
				if u.Cost == 0 || u.Unpriced > 0 {
					Wrong("%s: the notes have no cost: %+v", s.Title, u)
				}
			}
		}
		if lost := int64(notes) - counted; lost != map[string]int64{known: 1}[model] { // the one that was killed
			Wrong("%s: %d notes were written, and %d are counted", s.Title, notes, counted)
		}
		fmt.Printf("  %s: %d steps, %d notes, %d times full\n", s.Title, s.Steps, notes, fulls)
	}
	want := []string{"ASKED-first"}
	for n := range turns {
		want = append(want, fmt.Sprintf("DECIDED-%d", n))
	}
	facts(id, known, turns, turns+1, append(slices.Clone(want), "ASKED-later"), false)
	ids := []string{id}
	for model, id := range others {
		facts(id, model, turns, turns+1, want, true)
		ids = append(ids, id)
	}
	for _, id := range ids {
		var lines []string
		for n := range turns {
			lines = append(lines, fmt.Sprint(n))
		}
		s := Must(w.C.Session(bg, id))
		if got := strings.Fields(git("show", s.Branch+":log.txt")); !slices.Equal(got, lines) {
			Wrong("%s: the commands did not each run once: %v", s.Title, got)
		}
	}
	// After it was saved, a new start did not ask for the same notes again.
	seen, _ := w.at.Seen()
	first := slices.IndexFunc(seen, func(r Request) bool {
		return of(r) == known && !r.Notes() && strings.Contains(r.Messages[1].Text, "DONE=")
	})
	if first >= 0 && first+1 < len(seen) && seen[first+1].Notes() {
		Wrong("notes that were saved were written again after a restart")
	}

	chat := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "chat", Model: talks}))
	want = nil
	const said = 40
	for n := range said {
		text := fmt.Sprintf("ASKED-%d: keep this in mind. ", n) + strings.Repeat("more ", 300)
		if n == 0 {
			text = "LONG:chat. " + text
		}
		Must(w.C.Send(bg, chat.ID, "", text))
		if s, _ := w.ended(chat.ID); s.Status != wire.Idle {
			Wrong("chat: turn %d ended as %s with %q", n, s.Status, s.Error)
			return
		}
		want = append(want, fmt.Sprintf("ASKED-%d", n), fmt.Sprintf("DECIDED-%d", 2*n), fmt.Sprintf("OPEN-%d", 2*n+1))
	}
	// The last answer is the only thing that no request had yet.
	facts(chat.ID, talks, said, 2*said, want[:len(want)-1], false)

	stopped(w, repo, early[0])
	for _, model := range early {
		hopeless(w, repo, model)
	}
}

// stopped is about a stop while notes are written: it counts at once, and the next message goes on.
func stopped(w *world, repo, model string) {
	s := Must(w.C.Create(bg, wire.NewSession{Title: "stopped at the notes", Model: model, Repo: repo}))
	hit := make(chan struct{}, 1)
	once := false
	w.at.Watch(func(r Request) {
		if r.Notes() && !once {
			once = true
			hit <- struct{}{}
			time.Sleep(2 * time.Second)
		}
	})
	defer w.at.Watch(nil)
	Must(w.C.Send(bg, s.ID, "", "LONG:task."))
	select {
	case <-hit:
	case <-time.After(time.Minute):
		Wrong("%s: there were no notes", s.Title)
		return
	}
	began := time.Now()
	if s = Must(w.C.Stop(bg, s.ID)); s.Status != wire.Stopped || time.Since(began) > time.Second {
		Wrong("%s: it is %s after %v", s.Title, s.Status, time.Since(began))
	}
	Must(w.C.Send(bg, s.ID, "", "Go on."))
	if s, last := w.ended(s.ID); s.Status != wire.Idle || last.Text != "All is done." {
		Wrong("%s: it did not go on: %s, %q", s.Title, s.Status, s.Error)
	}
}

// hopeless is about conversations that cannot get short enough. They end, and say why.
func hopeless(w *world, repo, model string) {
	asked := func() int { seen, _ := w.at.Seen(); return len(seen) }
	s := Must(w.C.Create(bg, wire.NewSession{Title: "too long at once", Model: model}))
	before := asked()
	Must(w.C.Send(bg, s.ID, "", strings.Repeat("words ", 20_000)))
	if s, _ = w.ended(s.ID); s.Status != wire.Failed || !strings.Contains(s.Error, "cannot make it shorter") || asked()-before != 1 {
		Wrong("%s: ended as %s with %q after %d requests", s.Title, s.Status, s.Error, asked()-before)
	}
	s = Must(w.C.Create(bg, wire.NewSession{Title: "always full", Model: model, Repo: repo}))
	before = asked()
	big := fmt.Sprintf("printf '%%%dd' 1", 8000)
	Must(w.C.Send(bg, s.ID, "", Plan(Turn{Calls: []Call{bash(big)}}, Turn{Calls: []Call{bash(big)}}, Turn{Calls: []Call{bash(big)}}, Turn{Fault: Full}, Turn{Text: "It goes on."})))
	s, _ = w.ended(s.ID)
	if n := asked() - before; s.Status != wire.Failed || !strings.Contains(s.Error, "cannot make it shorter") || n > 12 {
		Wrong("%s: ended as %s with %q after %d requests", s.Title, s.Status, s.Error, n)
	}
	Must(w.C.Send(bg, s.ID, "", Plan(Turn{Text: "Here I am again."})))
	if s, last := w.ended(s.ID); s.Status != wire.Idle || last.Text != "Here I am again." {
		Wrong("%s: it did not go on: %s, %q", s.Title, s.Status, s.Error)
	}
}
