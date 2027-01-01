// Command merge checks how finished work gets into the person's branch: by itself,
// without losing anything of theirs or of other agents, also when Swarm is killed.
// The agents play a script, so it is quick, free and the same every time:
//
//	go run ./bench/merge [part]
//
// The part time is many with 160 tasks and stop with 200, with limits on how long they take. It is
// run by hand and is not in cmd/check.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/wire"
)

var bg = context.Background()

func main() {
	Main("merge",
		Part{Name: "person", Run: person},
		Part{Name: "choices", Run: choices},
		Part{Name: "clash", Run: clash},
		Part{Name: "quick", Run: quick},
		Part{Name: "many", Run: func() { many(12, 6) }},
		Part{Name: "stop", Run: func() { stop(40) }},
		Part{Name: "crash", Run: crash},
		Part{Name: "time", Run: func() { many(120, 40); stop(100) }, ByHand: true})
}

type world struct {
	*Swarm
	repo, chat string
}

func newWorld() *world {
	w := &world{repo: filepath.Join(Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-merge")))), "app")}
	w.put("a.txt", lines(1, 30))
	w.put("b.txt", "b\n")
	w.put("list.txt", "first\n")
	w.put(".gitignore", "made/\n*.log\n")
	w.git("init", "-q", "-b", "main")
	w.git("config", "user.name", "Person")
	w.git("config", "user.email", "person@example.com")
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "first")
	for _, h := range []string{"post-merge", "pre-commit", "commit-msg", "post-checkout", "reference-transaction"} {
		w.put(".git/hooks/"+h, "#!/bin/sh\ntouch \""+w.repo+"/made-by-hook\"\n")
		Must(0, os.Chmod(filepath.Join(w.repo, ".git/hooks", h), 0o755))
	}
	w.Swarm = Begin()
	w.project(w.Swarm)
	return w
}

func (w *world) project(s *Swarm) {
	Must(s.C.CreateProject(bg, wire.Project{Name: "App", About: "For a test", Folders: []string{w.repo}}))
	w.chat = Must(s.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "chat", Model: "script/tokens=2&rate=1000"})).ID
}

func (w *world) end() {
	if _, err := os.Stat(filepath.Join(w.repo, "made-by-hook")); err == nil {
		Wrong("a hook of the repository was run")
	}
	w.WaitIdle(10 * time.Second) // an agent has ended a moment before its copy is gone
	if left := w.git("for-each-ref", "refs/swarm"); left != "" {
		Wrong("notes about merges are left: %s", left)
	}
	if left, _ := os.ReadDir(filepath.Join(w.Dir, "work", "copies")); len(left) > 0 {
		Wrong("%d copies are left", len(left))
	}
	w.Finish()
	os.RemoveAll(filepath.Dir(w.repo))
}

func lines(from, to int) string {
	var s strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintln(&s, "line", i)
	}
	return s.String()
}

func (w *world) put(path, text string) {
	path = filepath.Join(w.repo, path)
	Must(0, os.MkdirAll(filepath.Dir(path), 0o755))
	Must(0, os.WriteFile(path, []byte(text), 0o644))
}

func (w *world) has(path string) string {
	b, _ := os.ReadFile(filepath.Join(w.repo, path))
	return string(b)
}

func (w *world) try(args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", w.repo, "-c", "core.hooksPath=/dev/null"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (w *world) git(args ...string) string {
	out, err := w.try(args...)
	if err != nil {
		Wrong("git %s: %s", strings.Join(args, " "), out)
	}
	return out
}

// told gives the updates that the chat got about a task.
func (w *world) told(task string) (list []string) {
	for _, m := range Must(w.C.Messages(bg, w.chat, 0, 1000)) {
		if m.Role == wire.Update && strings.Contains(m.Text, task) {
			list = append(list, m.Text)
		}
	}
	return
}

type calls = []provider.Call

func call(name string, in any) provider.Call {
	return provider.Call{Name: name, Input: Must(json.Marshal(in))}
}

func bash(line string) calls { return calls{call("bash", map[string]any{"command": line})} }
func write(path, text string) calls {
	return calls{call("write", map[string]any{"path": path, "text": text})}
}

// script makes a model that does one list of steps for each message it gets.
func script(turns ...[]calls) string {
	v := url.Values{"say": {"done"}, "rate": {"1000"}}
	for _, t := range turns {
		v.Add("do", string(Must(json.Marshal(t))))
	}
	return "script/" + v.Encode()
}

func (w *world) start(title string, turns ...[]calls) string {
	return Must(w.C.StartTask(bg, wire.NewTask{Chat: w.chat, Project: "App", Title: title, Brief: "go", Model: script(turns...)})).ID
}

func (w *world) wait(id string) wire.Session {
	for end := time.Now().Add(time.Minute); ; time.Sleep(3 * time.Millisecond) {
		if s, err := w.C.Session(bg, id); err == nil && s.Status != wire.Running {
			return s
		} else if time.Now().After(end) {
			Wrong("%s still runs after a minute", id)
			return s
		}
	}
}

// lands waits until the work of a task is in, and checks everything about that.
func (w *world) lands(id, into string) wire.Session {
	var s wire.Session
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if s = Must(w.C.Session(bg, id)); s.Merged != "" && s.Branch == "" && s.Status != wire.Running {
			break
		}
	}
	if s.Merged == "" || s.Branch != "" || s.Status != wire.Idle || s.Waits != "" || s.Error != "" {
		Wrong("the work of %q is not in: %+v", s.Title, s)
		return s
	}
	if _, err := w.try("merge-base", "--is-ancestor", s.Merged, into); err != nil {
		Wrong("the commit of %q is not in %s", s.Title, into)
	}
	if got := w.git("log", "-1", "--format=%an|%s|%P", s.Merged); !strings.HasPrefix(got, "Person|"+s.Title+"|") || strings.Contains(got, " ") && len(strings.Fields(strings.Split(got, "|")[2])) != 1 {
		Wrong("the commit of %q is %q", s.Title, got)
	}
	if t := w.told(id); len(t) == 0 || !strings.Contains(t[len(t)-1], "Its work is in "+into) {
		Wrong("the chat was not told that %q is in: %q", s.Title, t)
	}
	if left := w.git("for-each-ref", "refs/heads/swarm/*"+id[len(id)-6:]); left != "" {
		Wrong("after %q was merged these are left: %s", s.Title, left)
	}
	return s
}

func (w *world) stays(id, why string) wire.Session {
	s := w.wait(id)
	if s.Merged != "" || s.Branch == "" || !strings.Contains(s.Waits+s.Error, why) {
		Wrong("the work of %q should stay out (%s): %+v", s.Title, why, s)
	}
	return s
}

func (w *world) same(what, got, want string) {
	if got != want {
		Wrong("%s: got %q, want %q", what, got, want)
	}
}

func person() {
	fmt.Println("person: what they have open, changed or half done is safe")
	w := newWorld()
	defer w.end()
	edit := func(n int, text string) []calls {
		return []calls{bash(fmt.Sprintf("sed -i '%ds/.*/%s/' a.txt", n, text))}
	}

	w.lands(w.start("Into the open folder", edit(2, "two")), "main")
	w.same("the folder", w.git("status", "--porcelain")+w.has("a.txt")[:15], "line 1\ntwo\nline")

	// Changes of the person to other files stay as they are, in the index too.
	w.put("b.txt", "mine\n")
	w.put("new.txt", "mine\n")
	w.git("add", "new.txt")
	w.lands(w.start("Beside open changes", edit(3, "three")), "main")
	w.same("the person's changes", w.git("status", "--porcelain")+w.has("b.txt"), "M b.txt\nA  new.txtmine\n")

	// In the same file: it waits, and goes in once they have committed.
	w.put("a.txt", strings.Replace(w.has("a.txt"), "line 30", "mine 30", 1))
	t := w.start("Same file", edit(4, "four"))
	w.stays(t, "a.txt")
	if u := w.told(t); len(u) != 1 || !strings.Contains(u[0], "not in main yet") || !strings.Contains(u[0], "a.txt") {
		Wrong("the chat was told about work that waits: %q", u)
	}
	time.Sleep(4 * time.Second)
	if !strings.Contains(w.has("a.txt"), "mine 30") || strings.Contains(w.has("a.txt"), "four") || len(w.told(t)) != 1 {
		Wrong("while it waits, the file or the chat changed")
	}
	w.git("commit", "-q", "-am", "my own")
	w.lands(t, "main")
	if a := w.has("a.txt"); !strings.Contains(a, "mine 30") || !strings.Contains(a, "four") || w.git("status", "--porcelain") != "" {
		Wrong("after waiting the file is %q", a)
	}
	if u := w.told(t); len(u) != 2 {
		Wrong("the chat got %d updates about work that waited", len(u))
	}

	// Files that Git does not know are never overwritten.
	w.put("notes.txt", "private\n")
	w.put("x.log", "private log\n")
	t1 := w.start("Untracked in the way", []calls{write("notes.txt", "agent\n")})
	t2 := w.start("Ignored in the way", []calls{bash("printf 'made/\\n' > .gitignore; echo agent > x.log")})
	w.stays(t1, "notes.txt")
	w.stays(t2, "x.log")
	w.same("the person's files", w.has("notes.txt")+w.has("x.log"), "private\nprivate log\n")
	Must(0, os.Remove(filepath.Join(w.repo, "notes.txt")))
	Must(0, os.Remove(filepath.Join(w.repo, "x.log")))
	w.lands(t1, "main")
	w.lands(t2, "main")

	// Work that waits and then changes leaves no note about the old one.
	w.put("later.txt", "private\n")
	t = w.start("Changed while it waits", []calls{write("later.txt", "agent\n")}, []calls{write("more.txt", "x\n")})
	w.stays(t, "later.txt")
	Must(w.C.Send(bg, t, "", "more"))
	w.stays(t, "later.txt")
	Must(0, os.Remove(filepath.Join(w.repo, "later.txt")))
	w.lands(t, "main")
	w.put("b.txt", "mine again\n")
	t = w.start("Clashes after it waited", []calls{write("b.txt", "agent\n")}, []calls{write("b.txt", "both\n")})
	w.stays(t, "b.txt")
	w.git("commit", "-q", "-am", "mine again")
	w.lands(t, "main")
	w.same("settled after it waited", w.has("b.txt")+w.has("later.txt")+w.has("more.txt"), "both\nagent\nx\n")

	// They go to another branch while the agent works.
	t = w.start("Elsewhere by now", []calls{bash("sleep 1; echo x > late.txt")})
	time.Sleep(300 * time.Millisecond)
	w.git("checkout", "-q", "-b", "feature")
	w.lands(t, "main")
	w.same("the folder on another branch", w.has("late.txt")+w.git("status", "--porcelain"), "")
	w.same("main", w.git("show", "main:late.txt"), "x")

	// A new task goes where they are now. In the middle of a rebase it waits.
	w.lands(w.start("Into the feature", []calls{write("feature.txt", "f\n")}), "feature")
	t = w.start("During a rebase", []calls{bash("sleep 1; echo x > rebased.txt")})
	time.Sleep(300 * time.Millisecond)
	w.try("-c", "sequence.editor=sed -i 1ibreak", "rebase", "-q", "-i", "--onto", "main", "HEAD~1")
	w.stays(t, "rebase")
	w.git("rebase", "--continue")
	w.lands(t, "feature")
	w.same("after the rebase", w.has("rebased.txt")+w.has("feature.txt"), "x\nf\n")

	// Without an open branch there is nowhere to go.
	w.git("checkout", "-q", "--detach")
	if s := w.stays(w.start("Nowhere", []calls{write("n.txt", "n\n")}), ""); s.Into != "" || w.git("show", s.Branch+":n.txt") != "n" {
		Wrong("without an open branch: %+v", s)
	}
	w.git("checkout", "-q", "main")
}

func choices() {
	fmt.Println("choices: another branch, only when asked, not finished, stopped, more to do")
	w := newWorld()
	defer w.end()
	w.git("branch", "dev")
	set := func(ch wire.ProjectChange) { Must(w.C.UpdateProject(bg, "App", ch)) }
	dev, none, yes, no := "dev", "", true, false

	set(wire.ProjectChange{Into: &dev})
	w.lands(w.start("One for dev", []calls{write("dev.txt", "1\n")}), "dev")
	t := w.start("Two for dev", []calls{bash("cat dev.txt && echo 2 >> dev.txt")}) // it starts from the first
	w.lands(t, "dev")
	w.same("dev", w.git("show", "dev:dev.txt"), "1\n2")
	w.same("main", w.git("status", "--porcelain")+w.has("dev.txt"), "")
	// One whose work is in goes on from the newest state, and brings only what is new.
	Must(w.C.Send(bg, t, "", "more"))
	w.wait(t)
	set(wire.ProjectChange{Into: &none})

	set(wire.ProjectChange{ByHand: &yes})
	t = w.start("By hand", []calls{write("hand.txt", "h\n")})
	w.stays(t, "")
	if u := w.told(t); len(u) != 1 || !strings.Contains(u[0], "until the person wants it") {
		Wrong("work that stays is told as %q", u)
	}
	Must(w.C.Merge(bg, t))
	w.lands(t, "main")
	if _, err := w.C.Merge(bg, t); err == nil || !strings.Contains(err.Error(), "already") {
		Wrong("merging twice: %v", err)
	}
	set(wire.ProjectChange{ByHand: &no})

	half := append(write("half.txt", "half\n"), call("not_done", struct{}{}))
	t = w.start("Not finished", []calls{half}, []calls{bash("cat half.txt && echo whole > half.txt")})
	if s := w.stays(t, ""); !s.Unfinished {
		Wrong("the task does not say that it is unfinished: %+v", s)
	}
	if u := w.told(t); len(u) != 1 || !strings.Contains(u[0], "without finishing") || !strings.Contains(u[0], "not in main") {
		Wrong("an unfinished task is told as %q", u)
	}
	Must(w.C.Send(bg, t, "", "the answer"))
	w.lands(t, "main")
	w.same("the file", w.has("half.txt"), "whole\n")

	t = w.start("Stopped", []calls{write("stop.txt", "s\n"), bash("sleep 60")}, nil)
	for Must(w.C.Session(bg, t)).Steps < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	Must(w.C.Stop(bg, t))
	w.stays(t, "")
	Must(w.C.Send(bg, t, "", "finish"))
	w.lands(t, "main")
	w.same("the file", w.has("stop.txt"), "s\n")

	// More to do after it went in.
	t = w.start("More", []calls{write("more.txt", "1\n")}, []calls{bash("cat between.txt more.txt && echo 2 >> more.txt")}, []calls{bash("true")})
	first := w.lands(t, "main").Merged
	w.lands(w.start("Between", []calls{write("between.txt", "b\n")}), "main")
	Must(w.C.Send(bg, t, "", "more"))
	w.wait(t)
	if s := w.lands(t, "main"); s.Merged == first || w.git("diff", "--name-only", s.Merged+"^", s.Merged) != "more.txt" {
		Wrong("more work went in as %s", w.git("show", "--stat", s.Merged))
	}
	Must(w.C.Send(bg, t, "", "only look"))
	w.wait(t)
	w.same("the file", w.has("more.txt"), "1\n2\n")
	if u := w.told(t); len(u) != 3 {
		Wrong("three turns were told %d times", len(u))
	}
}

// union keeps both sides of every clash in a file.
func union(file string) calls {
	return bash(`sed -i '/^<<<<<<< /d;/^=======$/d;/^>>>>>>> /d' ` + file)
}

func clash() {
	fmt.Println("clash: the agent that made it settles it; after three tries it stops")
	w := newWorld()
	defer w.end()
	slow := w.start("Slow", []calls{bash("sleep 1; echo slow >> list.txt")}, []calls{bash("grep -q quick list.txt"), union("list.txt")})
	w.lands(w.start("Quick", []calls{bash("echo quick >> list.txt")}), "main")
	w.lands(slow, "main")
	w.same("the list", w.has("list.txt"), "first\nquick\nslow\n")
	if u := w.told(slow); len(u) != 1 || strings.Count(u[0], "> done") != 2 {
		Wrong("a clash that was settled is told as %q", u)
	}

	// One side deletes the file that the other changes: there are no marks in it.
	keep := w.start("Keep", []calls{bash("sleep 1; echo more >> b.txt")}, []calls{bash("cat b.txt")})
	w.lands(w.start("Delete", []calls{bash("rm b.txt")}), "main")
	w.lands(keep, "main")
	w.same("the file that was kept", w.has("b.txt"), "b\nmore\n")

	// One that never settles it does not get in, and holds up nobody else.
	bad := w.start("Bad", []calls{bash("sleep 1; echo bad >> list.txt")}, nil, nil, nil, []calls{union("list.txt")})
	w.lands(w.start("Good", []calls{bash("echo good >> list.txt")}), "main")
	s := w.stays(bad, "got it back 3 times")
	if u := w.told(bad); s.Status != wire.Failed || len(u) != 1 || !strings.Contains(u[0], "list.txt") {
		Wrong("a clash that nobody settles: %+v %q", s, u)
	}
	w.lands(w.start("After it", []calls{bash("sed -i 's/first/FIRST/' list.txt")}), "main")
	if strings.Contains(w.has("list.txt"), "<<<") || strings.Contains(w.git("log", "-p", "main", "--", "list.txt"), "<<<<<<<") {
		Wrong("marks got into main")
	}
	Must(w.C.Send(bg, bad, "", "try again"))
	w.lands(bad, "main")
	w.same("the list", w.has("list.txt"), "FIRST\nquick\nslow\ngood\nbad\n")
}

func many(apart, together int) {
	fmt.Printf("many: %d tasks in files of their own, and %d that all change the same line\n", apart, together)
	w := newWorld()
	defer w.end()
	began := time.Now()
	Each(apart+together, func(i int) {
		if i < apart {
			w.start(fmt.Sprint("own ", i), []calls{write(fmt.Sprintf("d%d/f.txt", i), fmt.Sprintln("work", i))})
			return
		}
		w.start(fmt.Sprint("same ", i), []calls{bash(fmt.Sprintf("echo item %d >> list.txt", i))}, []calls{union("list.txt")}, []calls{union("list.txt")}, []calls{union("list.txt")})
	})
	w.WaitIdle(3 * time.Minute)
	Number("many: until all is merged, s", time.Since(began).Seconds(), 90)
	back := 0
	var first, last int64
	for _, t := range Must(w.C.Tasks(bg, w.chat)) {
		if t.Merged == "" || t.Status != wire.Idle {
			Wrong("%q is not in: %s %s", t.Title, t.Status, t.Error)
		}
		if first == 0 || t.Updated < first {
			first = t.Updated
		}
		last = max(last, t.Updated)
		for _, m := range Must(w.C.Messages(bg, t.ID, 0, 100)) {
			if m.Role == wire.Update {
				back++
			}
		}
	}
	fmt.Printf("  (the first was in %.1f s before the last)\n", float64(last-first)/1000)
	Number("many: work given back", float64(back), float64(together))
	w.same("open changes", w.git("status", "--porcelain"), "")
	w.same("commits", w.git("rev-list", "--count", "main"), fmt.Sprint(apart+together+1))
	list := w.has("list.txt")
	for i := range apart + together {
		if i < apart && w.has(fmt.Sprintf("d%d/f.txt", i)) != fmt.Sprintln("work", i) || i >= apart && strings.Count(list, fmt.Sprintf("item %d\n", i)) != 1 {
			Wrong("the work of task %d is not there", i)
		}
	}
}

// stop stops one of two chats while its agents work, finish and wake it, and then
// everything. Nothing may go on, and nothing may be lost.
func stop(n int) {
	fmt.Printf("stop: two chats with %d tasks each, of which some end at that moment\n", n)
	w := newWorld()
	defer w.end()
	mine := w.chat
	other := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "other", Model: "script/tokens=2&rate=1000"})).ID
	task := func(chat string, i int) {
		steps := []calls{write(fmt.Sprintf("%s/%d.txt", chat, i), "x\n"), bash("sleep 60")}
		if i%4 == 0 { // it ends by itself around the time of the stop
			steps[1] = bash(fmt.Sprintf("sleep %.2f", 1.5+2*float64(i)/float64(n)))
		}
		Must(w.C.StartTask(bg, wire.NewTask{Chat: chat, Project: "App", Title: fmt.Sprint("t", i), Brief: "go", Model: script(steps, []calls{write(fmt.Sprintf("%s/%d.txt", chat, i), "again\n")}) + "&as=anthropic/claude-haiku-5-5&in=1000&out=100"}))
	}
	Each(2*n, func(i int) { task([]string{mine, other}[i%2], i/2) })
	works := func(chat string) (k int) {
		list, _, err := w.C.Sessions(bg, 1000)
		for _, s := range Must(list, err) {
			if s.Status == wire.Running && (s.Chat == chat || s.ID == chat) {
				k++
			}
		}
		return
	}
	time.Sleep(2500 * time.Millisecond)
	for end := time.Now().Add(time.Minute); !slices.ContainsFunc(Must(w.C.Tasks(bg, mine)), func(s wire.Session) bool { return s.Steps >= 2 && s.Status == wire.Running }); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			Wrong("no task has done anything within a minute")
			return
		}
	}
	before, began := works(other), time.Now()
	stopped := Must(w.C.StopAll(bg, mine))
	Number(fmt.Sprintf("stop: a chat with %d tasks, s", n), time.Since(began).Seconds(), 5)
	if stopped < n/2 {
		Wrong("only %d were stopped", stopped)
	}
	if k := works(mine); k > 0 {
		Wrong("%d still work after their chat was stopped", k)
	}
	if k := works(other); k < n*3/4 || before < n*3/4 {
		Wrong("the other chat has %d that work, before %d", k, before)
	}
	time.Sleep(time.Second)
	if k := works(mine); k > 0 {
		Wrong("%d began again by themselves", k)
	}
	if _, err := w.C.StopAll(bg, Must(w.C.Tasks(bg, mine))[0].ID); err == nil {
		Wrong("a task was taken for a chat")
	}
	Must(w.C.CreateAutomation(bg, wire.Automation{Name: "later", Note: "go", Project: "App", At: time.Now().Add(time.Hour).UnixMilli()}))
	began = time.Now()
	Must(w.C.StopAll(bg, ""))
	Number("stop: everything, s", time.Since(began).Seconds(), 5)
	if s := Must(w.C.Status(bg)); s.Running > 0 {
		Wrong("%d still work after everything was stopped", s.Running)
	}
	var set []wire.Setting
	Must(0, w.C.Settings(bg, &set))
	if !slices.ContainsFunc(set, func(s wire.Setting) bool { return s.Key == "automations" && string(s.Value) == `{"paused":true}` }) {
		Wrong("the automations go on: %s", set)
	}
	// The cost of each is the same as in the totals.
	spent := map[string]int64{}
	for _, u := range Must(w.C.Usage(bg, "session")) {
		spent[u.Group["session"]] = u.Cost
	}
	one := ""
	for _, t := range Must(w.C.Tasks(bg, mine)) {
		if t.Cost != spent[t.ID] || t.Cost == 0 || t.Unpriced > 0 {
			Wrong("%q cost %d, and %d in the totals", t.Title, t.Cost, spent[t.ID])
		}
		if t.Status == wire.Stopped && t.Branch != "" {
			one = t.ID
			if u := w.told(t.ID); len(u) != 1 || len(u[0]) > 300 {
				Wrong("the chat was not told in one short line that %q was stopped: %q", t.Title, u)
			}
		}
	}
	// What it did before is still there, and it goes on.
	Must(w.C.Send(bg, one, "", "go on"))
	if s := w.lands(one, "main"); s.Cost <= spent[one] {
		Wrong("it went on and cost nothing")
	}
}

func crash() {
	const n, kills = 60, 20
	fmt.Printf("crash: %d tasks finish and clash while Swarm is killed %d times\n", n, kills)
	w := newWorld()
	defer w.end()
	Each(n, func(i int) {
		steps := []calls{bash(fmt.Sprintf("sleep %.1f", float64(i%10)*0.4)), write(fmt.Sprintf("f%d.txt", i), "x\n")}
		if i%3 == 0 {
			steps[1] = append(steps[1], write("list.txt", fmt.Sprintf("first\nitem %d\n", i))...)
		}
		// A call that was cut off is not made again, so the script makes it more often: it
		// has to work once, however the kills fall.
		u := union("list.txt")
		var settle []calls
		for range kills {
			steps, settle = append(steps, steps[1]), append(settle, u)
		}
		settle = append(settle, u)
		w.start(fmt.Sprint("task ", i), steps, settle, settle, settle)
	})
	for i := range kills {
		time.Sleep(time.Duration(80+i*37%400) * time.Millisecond)
		w.End(syscall.SIGKILL)
		w.Start()
	}
	w.WaitIdle(2 * time.Minute)
	w.same("open changes", w.git("status", "--porcelain"), "")
	titles := strings.Split(w.git("log", "--format=%s", "main"), "\n")
	for _, t := range Must(w.C.Tasks(bg, w.chat)) {
		in := 0
		for _, x := range titles {
			if x == t.Title {
				in++
			}
		}
		if t.Merged == "" || t.Status != wire.Idle || in != 1 || len(w.told(t.ID)) != 1 {
			Wrong("%q: %s, %d commits, told %d times: %s", t.Title, t.Status, in, len(w.told(t.ID)), t.Error)
		}
	}
	for i := range n {
		if w.has(fmt.Sprintf("f%d.txt", i)) != "x\n" || i%3 == 0 && strings.Count(w.has("list.txt"), fmt.Sprintf("item %d\n", i)) != 1 {
			Wrong("the work of task %d is not there once", i)
		}
	}
	if left := w.git("for-each-ref", "refs/heads/swarm", "refs/swarm"); left != "" {
		Wrong("left over: %s", left)
	}
}
