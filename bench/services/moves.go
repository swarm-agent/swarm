package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/client"
	"swarm/wire"
)

func choice(name string) wire.Agent { return wire.Agent{Model: name + "/" + services[name]} }

func (w *world) pick(id string, want wire.Agent) wire.Session {
	s := Must(w.C.SetModel(bg, id, want))
	if s.ID != id || s.Model != want.Model || s.Effort != want.Effort {
		Wrong("the change to %+v answered with %s, %s, %s", want, s.ID, s.Model, s.Effort)
	}
	return s
}

// moves keeps the same conversation across two changes and tests it in both kinds of session.
func moves() {
	fmt.Println("moves: idle, during an answer or tools, and after a restart")
	w := begin(true)
	defer w.end()
	repo := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(repo)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	for i, name := range []string{"openrouter", "google", "openai", plan, "fireworks"} {
		a, b := choice(name), choice("google")
		if name == "google" {
			b = choice("openrouter")
		}
		a.Effort = "high"
		chat := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "chat " + name, Model: b.Model}))
		_, seq, err := w.C.Sessions(bg, 1)
		Must(0, err)
		w.pick(chat.ID, a)
		if i == 0 {
			w.heardChoice(chat.ID, seq, a)
			w.refusesChoice(chat.ID, a)
			w.End(syscall.SIGKILL)
			w.Start()
		}
		call := Call{Name: "list_tasks", Input: map[string]any{}}
		done := "Chat done with " + name
		// Pause each of the first two requests before its answer. It must still
		// finish with the model already in flight, even though clients see the new one.
		asked := make(chan Request)
		release := make(chan struct{}, 2)
		w.at.Watch(func(r Request) {
			select {
			case asked <- r:
				<-release
			case <-release:
			}
		})
		Must(w.C.Send(bg, chat.ID, "", Plan(Turn{Think: Think(1), Text: "First.", Calls: []Call{call}}, Turn{Think: Think(2), Text: "Second.", Calls: []Call{call}}, Turn{Text: done})))
		for _, pair := range [][2]wire.Agent{{a, b}, {b, a}} {
			select {
			case r := <-asked:
				if r.Service+"/"+r.Model != pair[0].Model || r.Effort != pair[0].Effort {
					Wrong("%s asked %s/%s with effort %q, not %+v", chat.Title, r.Service, r.Model, r.Effort, pair[0])
				}
			case <-time.After(10 * time.Second):
				Wrong("%s did not ask %+v", chat.Title, pair[0])
			}
			if s := w.pick(chat.ID, pair[1]); s.Status != wire.Running {
				Wrong("%s was not running during the change", chat.Title)
			}
			release <- struct{}{}
		}
		close(release)
		w.at.Watch(nil)
		w.moved(chat.ID, done, a, b, a)

		task := Must(w.C.Create(bg, wire.NewSession{Title: "task " + name, Model: b.Model, Repo: repo}))
		w.pick(task.ID, a)
		done = "Task done with " + name
		cmd := "python3 -c 'print(\"first tool result RISKY\")'"
		try := fmt.Sprintf("curl -s -H 'X-Test: RISKY' -X PUT --unix-socket %s -d '{\"model\":%q}' http://swarm/v1/sessions/%s/model", client.Socket(w.Dir), b.Model, task.ID)
		Must(w.C.Send(bg, task.ID, "", Plan(Turn{Think: Think(3), Calls: []Call{bash(cmd)}}, Turn{Think: Think(4), Calls: []Call{bash(try)}}, Turn{Text: done})))
		for j, next := range []wire.Agent{b, a} {
			s, _ := w.ended(task.ID)
			if s.Asks == nil {
				Wrong("%s did not wait for tool %d: %s, %q", task.Title, j+1, s.Status, s.Error)
				break
			}
			w.pick(task.ID, next)
			if i == 0 && j == 0 {
				w.End(syscall.SIGKILL)
				w.Start()
			}
			Must(w.C.Answer(bg, task.ID, s.Asks.Call, true))
		}
		w.moved(task.ID, done, a, b, a)
		msg := Must(w.C.Messages(bg, task.ID, 0, 20))
		for _, want := range []string{"first tool result", "only the person changes the model"} {
			if !slices.ContainsFunc(msg, func(m wire.Message) bool { return m.Role == "tools" && strings.Contains(m.Text, want) }) {
				Wrong("%s did not save the tool answer %q", task.Title, want)
			}
		}
	}
	w.smaller()
	w.rested()
}

// rested goes to another model because the old one reached its limit, before and after that is known.
func (w *world) rested() {
	for _, before := range []bool{false, true} {
		first := true
		w.at.Long("limited", func(int) Turn {
			if first {
				first = false
				return Turn{Fault: Limit}
			}
			return Turn{Text: "It goes on."}
		})
		asked, release := make(chan struct{}, 1), make(chan struct{})
		if before {
			w.at.Watch(func(Request) {
				select {
				case asked <- struct{}{}:
				default:
				}
				<-release
			})
		}
		s := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "limited", Model: choice("google").Model}))
		Must(w.C.Send(bg, s.ID, "", "LONG:limited."))
		if before {
			<-asked
		} else if s, _ = w.ended(s.ID); s.Rests == 0 {
			Wrong("%s does not rest: %s %q", s.Title, s.Status, s.Error)
		}
		s = w.pick(s.ID, choice("openrouter"))
		if s.Rests != 0 || s.Error != "" {
			Wrong("%s still rests after the change: %q", s.Title, s.Error)
		}
		began := time.Now()
		close(release)
		s, last := w.ended(s.ID)
		if s.Status != wire.Idle || last.Text != "It goes on." || last.Model != s.Model || time.Since(began) > LimitTime/2 {
			Wrong("%s, changed before it was known: %v: %s %q %q after %v", s.Title, before, s.Status, s.Error, last.Text, time.Since(began))
		}
		w.at.Watch(nil)
	}
}

func (w *world) heardChoice(id string, seq int64, want wire.Agent) {
	ctx, cancel := context.WithTimeout(bg, 3*time.Second)
	defer cancel()
	err := w.C.Follow(ctx, seq, "none", func(f wire.Frame, _ int64) error {
		for _, e := range f.Events {
			if s := e.Session; s != nil && s.ID == id && s.Model == want.Model && s.Effort == want.Effort {
				return io.EOF
			}
		}
		return nil
	})
	if err != io.EOF {
		Wrong("no session event for a change to %+v: %v", want, err)
	}
}

func (w *world) refusesChoice(id string, old wire.Agent) {
	Must(w.C.SetKey(bg, "openai", ""))
	for _, c := range []struct{ body, why string }{
		{`{"model":"openai/gpt-6.2-sol"}`, "There is no key for OpenAI"},
		{`{"model":"nobody/model"}`, "none is connected"},
		{`{"model":"` + old.Model + `","effort":"silly"}`, "does not know the effort"},
		{`{}`, "choose a model"},
	} {
		if code, text := w.get("PUT", "/sessions/"+id+"/model", c.body); code != 400 || !strings.Contains(text, c.why) {
			Wrong("choosing %s should fail with %q, got %d %s", c.body, c.why, code, text)
		}
		if s := Must(w.C.Session(bg, id)); s.Model != old.Model || s.Effort != old.Effort {
			Wrong("a refused choice changed the session to %s with %s", s.Model, s.Effort)
		}
	}
	Must(w.C.SetKey(bg, "openai", w.at.Key("openai")))
}

func (w *world) moved(id, done string, want ...wire.Agent) {
	s, last := w.ended(id)
	if s.Status != wire.Idle || last.Text != done || s.Model != want[len(want)-1].Model {
		Wrong("%s ended as %s on %s, with %q and %q", s.Title, s.Status, s.Model, s.Error, last.Text)
	}
	steps := Must(w.C.Steps(bg, id, 0, 20))
	if len(steps) != len(want) {
		Wrong("%s: %d steps, not %d", s.Title, len(steps), len(want))
	}
	for i, step := range steps[:min(len(steps), len(want))] {
		_, served, _ := strings.Cut(want[i].Model, "/")
		if step.Model != want[i].Model || step.Served != served || step.Cost == nil || *step.Cost == 0 {
			Wrong("%s step %d: wanted usage and cost for %s, got %+v", s.Title, i+1, want[i].Model, step)
		}
	}
}

// smaller goes from a whole conversation to a model too small for it and back again.
func (w *world) smaller() {
	large := choice("google")
	small := wire.Agent{Model: "openrouter/qwen/qwen-2.5-coder-32b-instruct"}
	const holds = 32768
	w.at.Hold(small.Model, holds)
	w.at.Long("moves", func(n int) Turn {
		if n >= 12 {
			return Turn{Text: "It still fits."}
		}
		return Turn{Think: Think(n), Text: fmt.Sprintf("DECIDED-%d. ", n) + strings.Repeat("words ", 2400)}
	})
	s := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "smaller", Model: large.Model}))
	for i := range 12 {
		text := "Go on."
		if i == 0 {
			text = "LONG:moves. ASKED-first: keep this."
		}
		Must(w.C.Send(bg, s.ID, "", text))
		if s, _ = w.ended(s.ID); s.Status != wire.Idle {
			Wrong("%s ended as %s: %q", s.Title, s.Status, s.Error)
			return
		}
	}
	w.pick(s.ID, small)
	w.End(syscall.SIGKILL)
	w.Start()
	goOn := func(a wire.Agent) {
		Must(w.C.Send(bg, s.ID, "", "Go on with the same work."))
		if s, last := w.ended(s.ID); s.Status != wire.Idle || last.Model != a.Model || last.Text != "It still fits." {
			Wrong("after the change to %s: %s %q %q", a.Model, s.Status, s.Error, last.Text)
		}
	}
	seen, _ := w.at.Seen()
	from := len(seen)
	goOn(small)
	w.pick(s.ID, large)
	goOn(large)
	seen, _ = w.at.Seen()
	seen = seen[from:]
	if len(seen) < 3 || !seen[0].Notes() {
		Wrong("the smaller model did not write notes before it was sent the conversation")
	}
	for _, r := range seen {
		if r.Notes() {
			continue
		}
		if r.Size > holds || !slices.ContainsFunc(r.Messages, func(m Message) bool {
			return strings.Contains(m.Text, "ASKED-first") && strings.Contains(m.Text, "DECIDED-0") && strings.Contains(m.Text, "Notes on what happened")
		}) {
			Wrong("%s/%s got %d tokens or did not get the notes", r.Service, r.Model, r.Size)
		}
	}
	if m := Must(w.C.Messages(bg, s.ID, 0, 100)); !slices.ContainsFunc(m, func(m wire.Message) bool {
		return m.Model == large.Model && strings.HasPrefix(m.Text, "DECIDED-0") && len(m.Text) > 14000
	}) {
		Wrong("the early answer is missing after the conversation was made shorter")
	}
}
