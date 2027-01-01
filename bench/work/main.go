// Command work checks what an agent works with: its copy of a repository, its
// tools, and its commands with the person's leave for risky ones. It uses Swarm only
// through its API, except in the part slow.
//
// The agents follow a script, not an AI: each message says which tools to use, so
// every answer is known beforehand. It costs nothing.
//
// Everything that measures time is run by hand and is not in cmd/check: the parts many, builds, and time,
// which is auto, limits, beside and crash once more, with their limits.
//
// The limit on the time for 100 agents goes by the processors that commands get, which
// are all but a quarter: 30 s with 9 of 12, 45 s with 6 of 8. Every other limit is the same
// on every computer. An agent's command sees only the processors that commands get, so
// when an agent starts this on a computer with 8, it counts 6, and the limit is 54 s.
//
//	go run ./bench/work          every part, about five minutes
//	go run ./bench/work auto     one part: files, place, auto, links, variables, service, limits, slow,
//	                             waiting, beside, crash, killed, torn, odd or many
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/internal/run"
	"swarm/wire"
)

var bg = context.Background()

func main() {
	Main("work",
		Part{Name: "files", Run: files},
		Part{Name: "place", Run: place},
		Part{Name: "auto", Run: auto},
		Part{Name: "links", Run: links},
		Part{Name: "variables", Run: variables},
		Part{Name: "person", Run: person},
		Part{Name: "service", Run: service},
		Part{Name: "limits", Run: limits},
		Part{Name: "allowed", Run: allowed},
		Part{Name: "cut", Run: cut},
		Part{Name: "slow", Run: slow},
		Part{Name: "waiting", Run: waiting},
		Part{Name: "beside", Run: beside},
		Part{Name: "crash", Run: crash},
		Part{Name: "killed", Run: killed},
		Part{Name: "torn", Run: torn},
		Part{Name: "odd", Run: odd},
		Part{Name: "many", Run: many, ByHand: true},
		Part{Name: "builds", Run: builds, ByHand: true},
		Part{Name: "time", Run: func() { auto(); limits(); beside(); crash() }, ByHand: true})
}

// use is one call of a tool.
func use(tool string, in map[string]any) []provider.Call {
	b, _ := json.Marshal(in)
	return []provider.Call{{Name: tool, Input: b}}
}

type in = map[string]any

func bash(line string) []provider.Call { return use("bash", in{"command": line}) }

// world is a repository of a person, with a home folder that has secrets in it.
type world struct {
	*Swarm
	top, home, repo string
}

const secret = "do-not-leak-7731"

func newWorld(folders, files, size int, env ...string) *world {
	w := &world{top: Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-world"))))}
	w.home, w.repo = filepath.Join(w.top, "home"), filepath.Join(w.top, "home", "project")
	put(filepath.Join(w.home, ".ssh", "id_test"), secret)
	put(filepath.Join(w.home, ".gitconfig"), "[user]\n\tname = Person\n\temail = person@example.com\n[init]\n\tdefaultBranch = main\n")
	put(filepath.Join(w.repo, "README.md"), "hello\n")
	put(filepath.Join(w.repo, ".gitignore"), "ignored/\n")
	put(filepath.Join(w.repo, "run.sh"), "#!/bin/sh\necho ran\n")
	os.Chmod(filepath.Join(w.repo, "run.sh"), 0o755)
	line := strings.Repeat("x", 78) + "\n"
	for d := range folders {
		for f := range files {
			put(filepath.Join(w.repo, fmt.Sprintf("d%d/sub/f%d.txt", d, f)), fmt.Sprintf("folder %d file %d\nneedle%d\n", d, f, d)+strings.Repeat(line, size/len(line)))
		}
	}
	w.git("init", "-q", "-b", "main")
	w.git("config", "user.name", "Person")
	w.git("config", "user.email", "person@example.com")
	w.git("config", "remote.origin.url", "https://person:"+secret+"@example.com/x.git")
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "first")
	put(filepath.Join(w.repo, "README.md"), "hello\nnot committed\n")
	w.Swarm = Begin(append(env, "HOME="+w.home)...)
	return w
}

// tmp is the folder for scratch files of an agent.
func (w *world) tmp(id string) string { return filepath.Join(w.Dir, "work", "copies", id, "tmp") }

// left names the programs that commands started and that still run.
func (w *world) left() (list []string) {
	envs, _ := filepath.Glob("/proc/[0-9]*/environ")
	for _, p := range envs {
		if b, err := os.ReadFile(p); err == nil && strings.Contains("\x00"+string(b), "\x00SWARM_COMMANDS="+filepath.Join(w.Dir, "work")+"\x00") {
			name, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "cmdline"))
			list = append(list, strings.ReplaceAll(string(name), "\x00", " "))
		}
	}
	return
}

func (w *world) end() { w.Finish(); os.RemoveAll(w.top) }

func put(path, text string) {
	Must(0, os.MkdirAll(filepath.Dir(path), 0o755))
	Must(0, os.WriteFile(path, []byte(text), 0o644))
}

func (w *world) git(args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", w.repo}, args...)...).CombinedOutput()
	if err != nil {
		Wrong("git %s: %s", strings.Join(args, " "), out)
	}
	return strings.TrimRight(string(out), "\n")
}

func (w *world) agent(title string) string {
	return Must(w.C.Create(bg, wire.NewSession{Title: title, Model: "script/calls=1&tokens=3&rate=1000", Repo: w.repo})).ID
}

func (w *world) send(id string, steps ...[]provider.Call) {
	Must(w.C.Send(bg, id, "", script.Calls(steps...)))
}

// done waits until an agent has ended and gives what its tools answered since
// message n. An agent can wait long for its turn, so what counts as hanging is a minute
// in which nothing happens in all of Swarm, or in which others are served before it.
func (w *world) done(id string, n int) (s wire.Session, answers []wire.Message) {
	var seq int64
	began := time.Now()
	quiet, look := began, began
	for ; ; time.Sleep(3 * time.Millisecond) {
		if s = Must(w.C.Session(bg, id)); s.Status != wire.Running {
			break
		}
		if time.Since(look) < 5*time.Second {
			continue
		}
		look = time.Now()
		if now := Must(w.C.Status(bg)).Seq; now != seq {
			seq, quiet = now, look
		}
		if time.Since(quiet) > time.Minute {
			Wrong("%s still runs, and nothing happened for a minute", s.Title)
			break
		}
		if other := w.passed(s, began); other != "" {
			Wrong("%s still runs, and %s asked later and got its answer a minute ago", s.Title, other)
			break
		}
	}
	for _, m := range Must(w.C.Messages(bg, id, n, 1000)) {
		if m.Role == "tools" {
			answers = append(answers, m)
		}
	}
	return
}

// passed names an agent whose command was asked for after the last sign of life of s, and
// answered more than a minute ago. Commands get their turn one after the other, so an
// agent that only waits for its own is not passed for so long.
func (w *world) passed(s wire.Session, began time.Time) string {
	since := max(s.Updated, began.UnixMilli())
	ago := time.Now().Add(-time.Minute).UnixMilli()
	if since > ago {
		return ""
	}
	list, _, err := w.C.Sessions(bg, 200)
	Must(0, err)
	for _, o := range list {
		if o.ID == s.ID || o.Updated < since {
			continue
		}
		later := false
		for _, m := range Must(w.C.Messages(bg, o.ID, 0, 1000)) {
			if m.Role == "assistant" {
				later = m.At > since
			} else if later && m.Role == "tools" && m.At < ago && m.Calls[0].Name == "bash" && !m.Calls[0].Failed {
				return o.Title
			}
		}
	}
	return ""
}

// do sends a message with calls and waits for all answers.
func (w *world) do(id string, steps ...[]provider.Call) (wire.Session, []wire.Message) {
	n := Must(w.C.Session(bg, id)).Messages
	w.send(id, steps...)
	s, a := w.done(id, n)
	if s.Error != "" {
		Wrong("%s: %s", s.Title, s.Error)
	}
	calls := 0
	for _, st := range steps {
		calls += len(st)
	}
	if len(a) != calls {
		Wrong("%s: %d calls got %d answers", s.Title, calls, len(a))
	}
	for len(a) < calls { // so the checks below can go on
		a = append(a, wire.Message{Calls: []wire.Call{{}}})
	}
	return s, a
}

// says checks an answer. want is all of it, or a part with ... around it.
func says(what string, m wire.Message, failed bool, want string) {
	ok := m.Text == want
	if part, found := strings.CutPrefix(want, "..."); found {
		ok = strings.Contains(m.Text, strings.TrimSuffix(part, "..."))
	}
	if !ok || len(m.Calls) != 1 || m.Calls[0].Failed != failed {
		Wrong("%s: got %.300q (%+v), want %.200q", what, m.Text, m.Calls, want)
	}
}

func (w *world) copies() []string {
	list, _ := filepath.Glob(filepath.Join(w.Dir, "work", "copies", "*"))
	return list
}

// files does what agents do with files, and looks at what the person gets.
func files() {
	fmt.Println("files: reading, searching, changing and saving")
	w := newWorld(5, 4, 2000)
	defer w.end()
	config := Must(os.ReadFile(filepath.Join(w.repo, ".git/config")))
	id := w.agent("Fix the Login page, please!")
	s, a := w.do(id,
		use("read", in{"path": "."}),
		use("read", in{"path": "d3/sub"}),
		use("read", in{"path": "d3/sub/f1.txt", "lines": 2}),
		use("read", in{"path": "d3/nothing.txt"}),
		use("search", in{"pattern": "needle[24]$", "files": "f0.txt"}),
		use("search", in{"pattern": "FOLDER 1", "path": "d1"}),
		use("search", in{"pattern": "(?i)FOLDER \\d file 0", "path": "d1"}),
		use("edit", in{"path": "d1/sub/f0.txt", "old": "needle1", "new": "changed1"}),
		use("edit", in{"path": "d1/sub/f0.txt", "old": "xxx", "new": "y"}),
		use("search", in{"pattern": "changed1"}),
		use("write", in{"path": "new/deep/a.txt", "text": "made\n"}),
		use("edit", in{"path": "run.sh", "old": "ran", "new": "ran well"}),
		bash("ls d4/sub | wc -l; ./run.sh; rm d2/sub/f0.txt; ln -s README.md link; mkdir ignored; echo junk > ignored/x; git status --short | LC_ALL=C sort"),
		use("search", in{"pattern": "needle2"}),
		use("read", in{"path": "link"}),
		use("read", in{"path": w.repo + "/README.md"}),
		bash("mkdir made && cd made && git init -q && echo inner > inner.txt && git add -A && git commit -qm x && git log --oneline | wc -l"),
	)
	says("list the top", a[0], false, ".gitignore\nREADME.md\nd0/\nd1/\nd2/\nd3/\nd4/\nrun.sh")
	says("list a folder that is not on the disk", a[1], false, "f0.txt\nf1.txt\nf2.txt\nf3.txt")
	says("read a file that is not on the disk", a[2], false, "...folder 3 file 1\nneedle3\n\n(lines 1 to 2 of")
	says("read a missing file", a[3], true, "d3/nothing.txt does not exist")
	says("search files that are not on the disk", a[4], false, "d2/sub/f0.txt:2:needle2\nd4/sub/f0.txt:2:needle4\n")
	says("search finds nothing", a[5], false, "nothing found")
	says("search in a folder", a[6], false, "d1/sub/f0.txt:1:folder 1 file 0\n")
	says("edit", a[7], false, "done")
	says("edit what is there many times", a[8], true, "...times: add lines...")
	says("search sees an edit", a[9], false, "d1/sub/f0.txt:2:changed1\n")
	says("write", a[10], false, "done")
	says("a command sees everything", a[12], false, "4\nran well\n D d2/sub/f0.txt\n M d1/sub/f0.txt\n M run.sh\n?? link\n?? new/")
	if strings.Contains(a[13].Text, "f0.txt") || !strings.Contains(a[13].Text, "f1.txt") {
		Wrong("search after a delete: %.300q", a[13].Text)
	}
	says("read through a link", a[14], false, "hello\n")
	says("read the original", a[15], true, "...")
	says("a repository made by a test", a[16], false, "1")

	if s.Branch != "swarm/fix-the-login-page-please-"+id[len(id)-6:] {
		Wrong("the branch is called %q", s.Branch)
	}
	want := "M\td1/sub/f0.txt\nD\td2/sub/f0.txt\nA\tlink\nA\tmade/inner.txt\nA\tnew/deep/a.txt\nM\trun.sh"
	if got := w.git("diff", "--name-status", "main", s.Branch); got != want {
		Wrong("the branch holds:\n%s\nwant:\n%s", got, want)
	}
	if got := w.git("ls-tree", s.Branch, "run.sh"); !strings.HasPrefix(got, "100755") {
		Wrong("run.sh can no longer be run: %s", got)
	}
	if got := w.git("log", "-1", "--format=%an|%s", s.Branch); got != "Person|Fix the Login page, please!" {
		Wrong("the commit is %q", got)
	}
	if got := w.git("status", "--short") + w.git("branch", "--show-current"); got != " M README.mdmain" {
		Wrong("the person's own folder changed: %q", got)
	}
	if string(Must(os.ReadFile(filepath.Join(w.repo, ".git/config")))) != string(config) {
		Wrong("the person's Git settings changed")
	}
	gone := func(when string) {
		for end := time.Now().Add(2 * time.Second); len(w.copies()) > 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		}
		if c := w.copies(); len(c) > 0 {
			Wrong("%s: copies are left: %v", when, c)
		}
		if got := w.git("worktree", "list"); strings.Count(got, "\n") > 0 {
			Wrong("%s: Git still knows copies:\n%s", when, got)
		}
	}
	gone("after the work")

	// Reopened, everything is back, and more work goes on top.
	s, a = w.do(id, bash("cat new/deep/a.txt made/inner.txt; ls d2/sub; readlink link; git status --short"), use("write", in{"path": "more.txt", "text": "more\n"}))
	says("reopened", a[0], false, "made\ninner\nf1.txt\nf2.txt\nf3.txt\nREADME.md")
	if got := w.git("rev-list", "--count", "main.."+s.Branch); got != "2" {
		Wrong("after reopening the branch has %s commits", got)
	}
	gone("after reopening")

	// An agent that changes nothing leaves nothing.
	if s, _ = w.do(w.agent("Only look"), use("read", in{"path": "README.md"})); s.Branch != "" || strings.Contains(w.git("branch"), "only-look") {
		Wrong("an agent that only looked left a branch: %q", s.Branch)
	}
	// The branch is open in the person's folder: nothing is lost, nothing is overwritten.
	w.git("stash", "-q")
	w.git("checkout", "-q", s2(w, id).Branch)
	w.send(id, use("write", in{"path": "late.txt", "text": "late\n"}))
	if s, _ = w.done(id, 0); s.Status != wire.Failed || !strings.Contains(s.Error, "is open in") {
		Wrong("saving to a branch that is open: %+v", s)
	}
	w.git("checkout", "-q", "main")
	if s, _ = w.do(id, use("read", in{"path": "late.txt"})); w.git("show", s.Branch+":late.txt") != "late" {
		Wrong("the work was lost when its branch was open elsewhere")
	}
	gone("after the branch was free again")

	if _, err := w.C.Create(bg, wire.NewSession{Model: "script/x", Repo: w.top}); err == nil {
		Wrong("a folder without Git was accepted")
	}
	if _, err := w.C.Create(bg, wire.NewSession{Model: "script/x", Repo: w.repo + "/d1"}); err != nil {
		Wrong("a folder inside a repository was refused: %v", err)
	}
}

func s2(w *world, id string) wire.Session { return Must(w.C.Session(bg, id)) }

// asks waits until an agent waits for the person.
func (w *world) asks(id string) *wire.Ask {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
		if s := Must(w.C.Session(bg, id)); s.Asks != nil {
			return s.Asks
		} else if s.Status != wire.Running {
			Wrong("%s ended (%s %s) instead of waiting for the person", s.Title, s.Status, s.Error)
			return &wire.Ask{}
		}
	}
	Wrong("%s does not wait for the person", id)
	return &wire.Ask{}
}

func there(path string) bool { _, err := os.Stat(path); return err == nil }

// auto checks what runs at once, what waits for the person, and what the answer does. The
// check of commands is a script here, for which only the word RISKY is risky; bench/permit
// has the real one.
func auto() {
	fmt.Println("auto: risky commands wait for the person, and Bypass lets all run")
	w := newWorld(2, 2, 100)
	defer w.end()
	mark := func(n string) string { return filepath.Join(w.top, n) }
	touch := func(n string) []provider.Call { return bash("touch " + mark(n) + " # RISKY") }

	id := w.agent("Allowed later")
	n := Must(w.C.Session(bg, id)).Messages
	w.send(id, bash("ls"), bash("touch "+mark("free")), append(touch("one"), bash("echo after")...))
	a := w.asks(id)
	if !strings.Contains(a.Command, mark("one")) || !strings.Contains(a.Why, "RISKY") || a.At == 0 {
		Wrong("what the person sees of a risky command: %+v", a)
	}
	if !there(mark("free")) || there(mark("one")) {
		Wrong("an ordinary command waited, or a risky one did not")
	}
	if _, err := w.C.Answer(bg, id, "another", true); err == nil {
		Wrong("an answer to another command counted")
	}
	if s := Must(w.C.Answer(bg, id, a.Call, true)); s.Asks != nil {
		Wrong("an answered command still asks")
	}
	_, got := w.done(id, n)
	if !there(mark("one")) || len(got) != 4 || got[2].Calls[0].Failed || got[3].Text != "after" {
		Wrong("after it was allowed: %+v", got)
	}
	if _, err := w.C.Answer(bg, id, a.Call, false); err == nil {
		Wrong("a command can be answered twice")
	}

	// Refused: it never runs, and the agent goes on.
	id = w.agent("Refused")
	w.send(id, touch("two"), bash("echo went on"))
	Must(w.C.Answer(bg, id, w.asks(id).Call, false))
	s, got := w.done(id, 0)
	if there(mark("two")) || s.Status != wire.Idle || len(got) != 2 || !got[0].Calls[0].Failed || !strings.Contains(got[0].Text, "did not allow") || got[1].Text != "went on" {
		Wrong("after it was refused: %s %+v", s.Status, got)
	}

	// Many wait, and the others work as if nothing was. Some are asked again by a new Swarm.
	const many = 40
	ids := make([]string, many)
	Each(many, func(i int) {
		ids[i] = w.agent(fmt.Sprint("Waits ", i))
		w.send(ids[i], use("write", in{"path": "mine.txt", "text": "mine\n"}), append(touch(fmt.Sprint("many", i)), bash("echo last")...))
	})
	calls := make([]string, many)
	Each(many, func(i int) { calls[i] = w.asks(ids[i]).Call })
	start := time.Now()
	w.do(w.agent("Works"), bash("cat README.md"), bash("./run.sh"))
	Number("auto: another agent while 40 wait, ms", MS(start), 2000)
	w.End(syscall.SIGKILL)
	w.Start()
	for i, id := range ids {
		if a := w.asks(id); a.Call != calls[i] || there(mark(fmt.Sprint("many", i))) {
			Wrong("agent %d after a restart: %+v", i, a)
		}
	}
	w.End(syscall.SIGTERM)
	w.Start()

	// One is stopped, one gets an answer, and Bypass ends the waiting of all others.
	w.asks(ids[0])
	start = time.Now()
	if s := Must(w.C.Stop(bg, ids[0])); s.Status != wire.Stopped || s.Asks != nil || w.git("show", s.Branch+":mine.txt") != "mine" {
		Wrong("stopped while it waited: %+v", s)
	}
	Number("auto: stop one that waits, ms", MS(start), 1000)
	Must(w.C.Answer(bg, ids[1], w.asks(ids[1]).Call, true))
	if s, got := w.done(ids[1], 0); s.Status != wire.Idle || len(got) != 3 || got[1].Calls[0].Failed || got[2].Text != "last" || !there(mark("many1")) {
		Wrong("allowed after two restarts: %s %+v", s.Status, got)
	}
	if err := w.C.Set(bg, wire.Permissions, "whatever"); err == nil {
		Wrong("the setting takes any word")
	}
	Must(0, w.C.Set(bg, wire.Permissions, wire.Bypass))
	for i, id := range ids[2:] {
		if s, got := w.done(id, 0); s.Status != wire.Idle || len(got) != 3 || got[1].Calls[0].Failed || !there(mark(fmt.Sprint("many", i+2))) {
			Wrong("agent %d after Bypass: %s %+v", i+2, s.Status, got)
		}
	}
	if there(mark("many0")) {
		Wrong("the command of a stopped agent ran")
	}
	checks := func() (n int64) {
		for _, u := range Must(w.C.Usage(bg, "result")) {
			if u.Group["result"] == "check" {
				n = u.Steps
			}
		}
		return
	}
	before := checks()
	w.do(w.agent("Bypass"), touch("three"))
	if !there(mark("three")) || checks() != before || before == 0 {
		Wrong("Bypass: ran %t, %d checks before and %d after", there(mark("three")), before, checks())
	}

	// A command that is still being checked when Swarm is killed has not begun. So the
	// next Swarm checks it again, and then it runs once.
	Must(0, w.C.Set(bg, wire.Permissions, wire.Auto))
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY&wait=8000"}))
	ids = ids[:10]
	Each(len(ids), func(i int) {
		ids[i] = w.agent(fmt.Sprint("Checked ", i))
		w.send(ids[i], bash("echo once >> "+mark(fmt.Sprint("checked", i))))
	})
	for k := range 3 {
		// Each has asked for its command, and every check takes far longer than this.
		until("every command is checked", time.Minute, func() bool {
			return !slices.ContainsFunc(ids, func(id string) bool { return len(Must(w.C.Messages(bg, id, 0, 10))) < 2 })
		})
		time.Sleep(300 * time.Millisecond)
		for i := range ids {
			if there(mark(fmt.Sprint("checked", i))) {
				Wrong("agent %d ran its command before kill %d, so no check was cut off", i, k+1)
			}
		}
		w.End(syscall.SIGKILL)
		w.Start()
	}
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY&wait=100"}))
	for i, id := range ids {
		s, got := w.done(id, 0)
		text, _ := os.ReadFile(mark(fmt.Sprint("checked", i)))
		if s.Status != wire.Idle || len(got) != 1 || got[0].Calls[0].Failed || string(text) != "once\n" {
			Wrong("agent %d was killed three times during a check: %s %q %+v", i, s.Status, text, got)
		}
	}

	// A check that fails is no reason to run a command, and none to lose the agent.
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/fail=1"}))
	id = w.agent("No check")
	w.send(id, bash("ls"), bash("touch "+mark("four")))
	if a := w.asks(id); !strings.Contains(a.Why, "could not be checked") || there(mark("four")) {
		Wrong("without a check: %+v", a)
	}
	Must(w.C.Answer(bg, id, w.asks(id).Call, true))
	if w.done(id, 0); !there(mark("four")) {
		Wrong("a command that could not be checked does not run when it is allowed")
	}
}

// place checks what an agent has: its copy for the tools, the person's home for commands.
func place() {
	fmt.Println("place: links that lead out, own commits, homes and scratch files")
	w := newWorld(2, 2, 100)
	defer w.end()
	key := filepath.Join(w.home, ".ssh", "id_test")
	id := w.agent("Links")
	tmp := w.tmp(id)
	_, a := w.do(id,
		bash("ln -s "+key+" key; ln -s "+w.home+" home; ln -s ../../../../.. up; ln -s /etc/passwd p; rm README.md; ln -s "+key+" README.md; ls"),
		use("read", in{"path": "key"}), use("read", in{"path": "home/.ssh/id_test"}), use("read", in{"path": "README.md"}), use("read", in{"path": "p"}),
		use("write", in{"path": "key", "text": "x"}), use("write", in{"path": "home/.ssh/id_test", "text": "x"}), use("write", in{"path": "up/x", "text": "x"}),
		use("read", in{"path": "../../../" + key}), use("read", in{"path": tmp + "/../" + key}), use("write", in{"path": ".git", "text": "gitdir: /tmp"}),
		use("search", in{"pattern": secret}),
		bash("ln -s "+key+" $TMPDIR/k; ln -s "+w.home+" $TMPDIR/output-3.txt; echo ok"), use("read", in{"path": tmp + "/k"}),
		bash("seq 1 100000"),
	)
	for i, m := range a[1:11] {
		if !m.Calls[0].Failed || strings.Contains(m.Text, secret) {
			Wrong("link %d leads out: %.200q", i+1, m.Text)
		}
	}
	says("search does not follow links", a[11], false, "nothing found")
	if !a[13].Calls[0].Failed || strings.Contains(a[13].Text, secret) {
		Wrong("a link among the scratch files leads out: %.200q", a[13].Text)
	}
	if got := string(Must(os.ReadFile(key))); got != secret {
		Wrong("an agent changed the key: %q", got)
	}

	id = w.agent("Commands")
	_, a = w.do(id,
		bash("mkdir -p ~/.cache && echo kept > ~/.cache/x && echo t > $TMPDIR/t && git log --oneline | wc -l && git diff --stat && echo $HOME && umask"),
		bash("cat ~/.cache/x $TMPDIR/t; basename $(dirname $(mktemp))"),
		bash("python3 -m http.server 8123 >/dev/null 2>&1 & curl -sf --retry 50 --retry-delay 1 --retry-connrefused http://127.0.0.1:8123/README.md"),
		use("read", in{"path": w.tmp(id) + "/t"}),
	)
	umask := strings.TrimSpace(string(Must(exec.Command("sh", "-c", "umask").Output())))
	says("the person's home and rights", a[0], false, "1\n"+w.home+"\n"+umask)
	says("scratch files stay for the next command", a[1], false, "kept\nt\ntmp")
	says("a server of its own", a[2], false, "hello")
	says("read a scratch file", a[3], false, "t\n")
	_, a = w.do(w.agent("Another"), bash("cat ~/.cache/x; test -e $TMPDIR/t && echo leaked"))
	says("scratch files are not shared", a[0], true, "kept\n(exit code 1)")

	// An agent that commits by itself, on no branch, on one of its own, or on the one
	// that Swarm uses for it.
	for _, how := range []string{"true", "git checkout -qb mine", "git checkout -qb BRANCH"} {
		id = w.agent("Commits")
		branch := "swarm/commits-" + id[len(id)-6:]
		s, _ := w.do(id, bash(strings.Replace(how, "BRANCH", branch, 1)+" && echo a > a.txt && git add -A && git commit -qm x && echo b > b.txt && git add -A && git commit -qm y; echo c > c.txt"))
		if got := w.git("diff", "--name-only", "main", branch); s.Branch != branch || got != "a.txt\nb.txt\nc.txt" {
			Wrong("own commits after %q: %+v holds %q", how, s, got)
		}
		s, _ = w.do(id, bash("cat a.txt b.txt c.txt && echo d > d.txt && git add -A && git commit -qm z"))
		if got := w.git("diff", "--name-only", "main", branch); got != "a.txt\nb.txt\nc.txt\nd.txt" {
			Wrong("own commits after %q, reopened: %+v holds %q", how, s, got)
		}
	}
	if got := w.git("status", "--short") + w.git("branch", "--show-current"); got != " M README.mdmain" {
		Wrong("the person's own folder changed: %q", got)
	}
}

// service starts Swarm the way the computer does when the person signs in. What a
// terminal or another app may do is not always allowed there.
func service() {
	fmt.Println("service: Swarm that starts with the computer")
	w := newWorld(1, 1, 100)
	defer w.end()
	w.End(syscall.SIGTERM)
	unit := fmt.Sprintf("swarm-bench-%d", os.Getpid())
	if out, err := exec.Command("systemd-run", "--user", "--collect", "--quiet", "--unit="+unit, "--setenv=HOME="+w.home, "--setenv=PATH="+os.Getenv("PATH"),
		Bin, "daemon", "--dir", w.Dir, "--script-model").CombinedOutput(); err != nil {
		fmt.Printf("  (not checked: systemd does not start services for this user: %s)\n", out)
		w.Start()
		return
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := w.C.Status(bg); err == nil {
			break
		}
	}
	s, a := w.do(w.agent("In a service"), use("write", in{"path": "x.txt", "text": "x\n"}), bash("cat x.txt; ./run.sh"))
	says("a command in a service", a[1], false, "x\nran")
	if s.Branch == "" || w.git("show", s.Branch+":x.txt") != "x" {
		Wrong("work in a service: %+v", s)
	}
	if out, err := exec.Command("systemctl", "--user", "stop", unit).CombinedOutput(); err != nil {
		Wrong("stop the service: %s", out)
	}
	w.Start()
}

// forCommands is how many processors the commands of agents get: all but a quarter.
func forCommands() int {
	n := runtime.NumCPU()
	return max(1, n-max(1, n/4))
}

// limits checks what happens when a command takes too much.
func limits() {
	fmt.Println("limits: long, loud and stopped commands")
	w := newWorld(2, 2, 100)
	defer w.end()
	mark := fmt.Sprint(9000 + os.Getpid()%900)
	id := w.agent("Too much")
	loud := w.tmp(id) + "/output-2.txt"
	start := time.Now()
	_, a := w.do(id,
		use("bash", in{"command": "echo begun; sleep " + mark, "seconds": 1}),
		bash("seq 1 300000"),
		use("read", in{"path": loud, "from": 150000, "lines": 1}),
		bash("sleep "+mark+" & disown; setsid -f sleep "+mark+"; echo left it"),
		bash("exit 3"),
		use("bash", in{"cmd": "echo x"}),
		use("fly", in{}),
		bash("printf 'a\\rb\\rc\\n'"),
	)
	says("out of time", a[0], true, "begun\n(stopped after 1s: give it more seconds if it needs them)")
	says("loud", a[1], false, "...bytes left out here; all of it is in "+loud+"...")
	if len(a[1].Text) > 25_000 || !strings.HasSuffix(a[1].Text, "\n300000") {
		Wrong("a loud command gives %d bytes, ending in %q", len(a[1].Text), a[1].Text[max(0, len(a[1].Text)-20):])
	}
	says("the rest of a loud one", a[2], false, "...150000\n...")
	says("left in the background", a[3], false, "left it\n(its shell has ended, so it is over. Left behind, and ended with it unless it says otherwise: `sleep "+mark+"`, `sleep "+mark+"`)")
	says("exit code", a[4], true, "(exit code 3)")
	says("a wrong input", a[5], true, "...does not fit the tool...")
	says("a tool that is not there", a[6], true, "...no tool called...")
	says("a bar that redraws itself", a[7], false, "c")
	if runtime.NumCPU() > 1 {
		// The niceness of a command comes on top of the benchmark's own, and 19 is the most.
		own := Must(strconv.Atoi(strings.TrimSpace(string(Must(exec.Command("nice").Output())))))
		_, a := w.do(id, bash("nproc; nice"))
		says("room for the person", a[0], false, fmt.Sprintf("%d\n%d", forCommands(), min(19, own+10)))
	}
	Number("limits: eight calls, s", time.Since(start).Seconds(), 5)
	if out, _ := exec.Command("pgrep", "-f", "^sleep "+mark).Output(); len(out) > 0 {
		Wrong("programs outlive their command: %s", out)
	}

	// Stopping by hand.
	id = w.agent("Stop me")
	w.send(id, use("write", in{"path": "half.txt", "text": "half\n"}), append(bash("sleep "+mark), bash("echo never")...))
	for n := 0; n == 0; time.Sleep(20 * time.Millisecond) {
		out, _ := exec.Command("pgrep", "-f", "^sleep "+mark).Output()
		n = len(out)
	}
	groups, _ := filepath.Glob(fmt.Sprintf("/sys/fs/cgroup/user.slice/user-%d.slice/user@%[1]d.service/swarm.slice/swarm-commands.slice/*.scope/memory.max", os.Getuid()))
	limited := false
	for _, g := range groups {
		b, _ := os.ReadFile(g)
		limited = limited || strings.TrimSpace(string(b)) != "max"
	}
	if !limited && !strings.Contains(w.Log(), "without a memory limit") {
		Wrong("a command has no memory limit: %v", groups)
	}
	Must(w.C.Send(bg, id, "", script.Calls(use("read", in{"path": "half.txt"})))) // comes in while a command runs
	start = time.Now()
	s := Must(w.C.Stop(bg, id))
	Number("limits: stop a command, ms", MS(start), 1000)
	_, a = w.done(id, 0)
	if s.Status != wire.Stopped || len(a) != 3 || !strings.Contains(a[1].Text, "stopped by the person") || !strings.Contains(a[2].Text, "stopped by the person") {
		Wrong("stopped by hand: %s, %+v", s.Status, a)
	}
	if w.git("show", s.Branch+":half.txt") != "half" {
		Wrong("stopping lost the work")
	}
	if out, _ := exec.Command("pgrep", "-f", "^sleep "+mark).Output(); len(out) > 0 {
		Wrong("a stopped command still runs: %s", out)
	}
	_, a = w.do(id, use("read", in{"path": "half.txt"}))
	says("carry on after a stop", a[0], false, "half\n")
}

// busy is a file on a disk that has no time: the first write takes long.
type busy struct {
	strings.Builder
	wait time.Duration
}

func (b *busy) Write(p []byte) (int, error) {
	time.Sleep(b.wait)
	b.wait = 0
	return b.Builder.Write(p)
}

// slow runs a command by itself, because the API cannot make the disk busy.
func slow() {
	fmt.Println("slow: what a command wrote is kept when the disk is busy")
	dir := Must(os.MkdirTemp("", "swarm-slow"))
	defer os.RemoveAll(dir)
	out, said := &busy{wait: 4 * time.Second}, &busy{wait: 4 * time.Second}
	code, err := Must(run.New(dir)).Run(bg, run.Job{Dir: "/", Out: out, Err: said, Heavy: true,
		Args: run.Shell(`echo begun; echo bad >&2; sleep 0.3; head -c 60000 /dev/zero | tr '\0' x; echo end; echo worse >&2`)})
	if want := "begun\n" + strings.Repeat("x", 60000) + "end\n"; code != 0 || err != nil || out.String() != want || said.String() != "bad\nworse\n" {
		Wrong("on a busy disk: code %d, %v, %d of %d bytes, and %q", code, err, out.Len(), len(want), said.String())
	}
}

// waiting has far more commands that only wait than the computer has processors, and a
// short one of another agent that must not wait for them.
func waiting() {
	n := runtime.NumCPU()
	fmt.Printf("waiting: %d commands that take no work, and a short one\n", n)
	w := newWorld(2, 2, 100)
	defer w.end()
	ids := make([]string, n)
	Each(n, func(i int) {
		ids[i] = w.agent(fmt.Sprint("Waits ", i))
		w.send(ids[i], heavy("sleep 100", 200)) // sleep alone needs no turn
	})
	time.Sleep(time.Second)
	_, a := w.do(w.agent("Short"), heavy("echo done", 60))
	says("a short command beside those that wait", a[0], false, "done")
	for i, id := range ids {
		if s := Must(w.C.Session(bg, id)); s.Status != wire.Running {
			Wrong("agent %d is %s: the short command had to wait for the others", i, s.Status)
		}
		Must(w.C.Stop(bg, id))
	}
}

// builds is the same beside commands that keep every processor busy.
func builds() {
	n := runtime.NumCPU()
	w := newWorld(2, 2, 100)
	defer w.end()
	ids := make([]string, n)
	fmt.Printf("builds: %d commands that keep every processor busy, and a short one\n", n)
	Each(n, func(i int) {
		ids[i] = w.agent(fmt.Sprint("Busy ", i))
		w.send(ids[i], bash("timeout 60 sh -c 'while :; do :; done'"))
	})
	// Beyond the first few, they begin one after the other, when they have waited long enough.
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		k := 0
		for _, l := range w.left() {
			if strings.HasPrefix(l, "timeout 60 ") {
				k++
			}
		}
		if k == n {
			break
		} else if time.Now().After(end) {
			Wrong("builds: only %d of %d long commands have begun", k, n)
			break
		}
	}
	time.Sleep(time.Second)
	began := time.Now()
	w.do(w.agent("Short"), heavy("echo done", 60))
	Number("builds: until a short command has run, s", time.Since(began).Seconds(), 15)
	for _, id := range ids {
		Must(w.C.Stop(bg, id))
	}
}

// crash kills Swarm while agents work.
func crash() {
	fmt.Println("crash: Swarm is killed while commands run")
	w := newWorld(5, 5, 500)
	defer w.end()
	mark := fmt.Sprint(8000 + os.Getpid()%900)
	const n = 20
	ids := make([]string, n)
	Each(n, func(i int) {
		ids[i] = w.agent(fmt.Sprint("Agent ", i))
		w.send(ids[i],
			use("edit", in{"path": "d1/sub/f1.txt", "old": "needle1", "new": fmt.Sprint("agent", i)}),
			append(bash(fmt.Sprintf("echo %d > from-bash.txt; rm d2/sub/f2.txt", i)), bash("sleep 0.1; echo slow")...),
			bash("echo again >> count.txt; sleep 0.1"), // so that a kill also comes after it has written
			use("write", in{"path": "last.txt", "text": "last\n"}))
	})
	said := func() (n int) {
		list, _, err := w.C.Sessions(bg, 100)
		Must(0, err)
		for _, s := range list {
			n += s.Messages
		}
		return n
	}
	var kills []int64 // when, to say which one it was
	for range 4 {
		// On a busy computer nothing may have run after a fixed time.
		for before, end := said(), time.Now().Add(time.Minute); said() < before+n && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		}
		kills = append(kills, time.Now().UnixMilli())
		w.End(syscall.SIGKILL)
		w.Start()
	}
	cutOff := func(m wire.Message) bool { return strings.Contains(m.Text, "Swarm was restarted") }
	lost := 0
	for i, id := range ids {
		s, a := w.done(id, 0)
		if s.Status != wire.Idle || len(a) != 5 {
			Wrong("agent %d after kills: %s %s, %d of 5 answers", i, s.Status, s.Error, len(a))
			continue
		}
		for _, m := range a {
			if cutOff(m) {
				lost++
			}
		}
		// A call that was cut off may have done its work or not. All others must have.
		if got := w.git("show", s.Branch+":d1/sub/f1.txt"); !strings.Contains(got, fmt.Sprint("agent", i, "\n")) && !cutOff(a[0]) {
			Wrong("agent %d lost its edit: %.60q", i, got)
		}
		// Only its own answer counts, not that another call was cut off. One that was can have opened
		// the file and not have written yet: then it is there, and empty.
		text, err := exec.Command("git", "-C", w.repo, "show", s.Branch+":count.txt").Output()
		what := ""
		switch ran := strings.Count(string(text), "again\n"); {
		case ran > 1:
			what = "ran twice"
		case ran == 0 && !cutOff(a[3]):
			what = "was lost without a word"
		case string(text) != strings.Repeat("again\n", ran):
			what = "left something else"
		}
		if what != "" {
			heard := ""
			for _, m := range a {
				after := 0
				for after < len(kills) && kills[after] <= m.At {
					after++
				}
				heard += fmt.Sprintf("\n  after kill %d: %.100q", after, m.Text)
			}
			Wrong("the command of agent %d %s: the file has %q (missing: %t), and the answers are%s", i, what, text, err != nil, heard)
		}
	}
	Number("crash: calls cut off by 4 kills", float64(lost), 0)
	if lost == 0 {
		Wrong("no kill hit a running call, so nothing was tested")
	}

	// Killed after the work was saved, but before the copy was deleted: it is made
	// again by hand, with half its files gone.
	w.End(syscall.SIGTERM)
	if c := w.copies(); len(c) > 0 {
		Wrong("copies are left after all agents ended: %v", c)
	}
	w.Start()
	id := w.agent("Long one")
	w.send(id, use("write", in{"path": "kept.txt", "text": "kept\n"}), bash("sleep "+mark))
	for len(Must(w.C.Messages(bg, id, 0, 10))) < 4 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	w.End(syscall.SIGTERM) // an ordinary restart, with a command running
	Number("crash: stop Swarm in a command, ms", MS(start), 2000)
	time.Sleep(50 * time.Millisecond)
	if out, _ := exec.Command("pgrep", "-f", "^sleep "+mark).Output(); len(out) > 0 {
		Wrong("a command outlives Swarm: %s", out)
	}
	w.Start()
	s, a := w.done(id, 0)
	if len(a) != 2 || !strings.Contains(a[1].Text, "restarted") || w.git("show", s.Branch+":kept.txt") != "kept" {
		Wrong("after an ordinary restart: %+v", a)
	}
}

// torn kills Swarm while files are put on the disk or taken off it. Whatever the
// moment, the branch may hold only what the agent changed.
func torn() {
	fmt.Println("torn: Swarm is killed while copies are opened and made small")
	w := newWorld(40, 10, 100_000)
	defer w.end()
	wrong := 0
	for round := range 8 {
		const n = 16 // more than the full copies that are kept, so some are made small
		ids := make([]string, n)
		Each(n, func(i int) {
			ids[i] = w.agent(fmt.Sprint("Torn ", round, " ", i))
			w.send(ids[i], use("write", in{"path": "d1/sub/f1.txt", "text": "mine\n"}), bash("rm d2/sub/f2.txt; echo x > new.txt"),
				use("read", in{"path": "d3/sub/f3.txt", "lines": 1}), bash("true"))
		})
		time.Sleep(time.Duration(150+round*130) * time.Millisecond)
		w.End(syscall.SIGKILL)
		w.Start()
		for _, id := range ids {
			s, a := w.done(id, 0)
			if s.Status != wire.Idle || len(a) != 4 {
				Wrong("after a kill: %s %s, %d of 4 answers", s.Status, s.Error, len(a))
				continue
			}
			for _, l := range strings.Split(w.git("diff", "--name-status", "main", s.Branch), "\n") {
				if l != "" && l != "M\td1/sub/f1.txt" && l != "D\td2/sub/f2.txt" && l != "A\tnew.txt" {
					if wrong++; wrong < 5 {
						Wrong("the branch has a change that no agent made: %s", l)
					}
				}
			}
			if got := w.git("show", s.Branch+":d1/sub/f1.txt"); got != "mine" && a[0].Text == "done" {
				Wrong("an edit is lost: %.40q", got)
			}
		}
	}
	w.WaitIdle(30 * time.Second) // an agent has ended a moment before its copy is gone
	if left, _ := os.ReadDir(filepath.Join(w.repo, ".git/worktrees")); len(left) > 0 {
		Wrong("%d copies that are gone are still in the person's repository", len(left))
	}
	if l := w.left(); len(l) > 0 {
		Wrong("programs of a killed Swarm are still there: %q", l)
	}
	Number("torn: changes that no agent made", float64(wrong), 0)
}

// odd holds what went wrong once.
func odd() {
	fmt.Println("odd: what broke before")
	w := newWorld(3, 3, 100)
	defer w.end()

	// Sizes that would fill the memory and end Swarm with all its agents.
	id := w.agent("Too big")
	tmp := w.tmp(id)
	_, a := w.do(id,
		bash("head -c 30000000 /dev/zero | tr '\\0' a > big.txt; truncate -s 4T $TMPDIR/big; mkfifo $TMPDIR/pipe pipe; rm -f .gitignore"),
		use("edit", in{"path": "big.txt", "old": "a", "new": strings.Repeat("b", 100_000), "all": true}),
		use("read", in{"path": tmp + "/big"}), use("read", in{"path": tmp + "/pipe"}), use("read", in{"path": "pipe"}),
		bash("rm big.txt pipe; echo ok"))
	for i, what := range []string{"an edit", "a file", "a pipe among the scratch files", "a pipe"} {
		if !a[i+1].Calls[0].Failed {
			Wrong("%s that is too big was not refused: %.200q", what, a[i+1].Text)
		}
	}
	says("after what is too big", a[5], false, "ok")

	// Git's own file, by a detour.
	_, a = w.do(w.agent("Detour"), bash("ln -s . d; ln -s .git g; mkdir s"),
		use("write", in{"path": "d/.git", "text": "gitdir: /tmp"}), use("write", in{"path": "g", "text": "x"}), use("write", in{"path": "s/../.git", "text": "x"}),
		bash("cat .git"))
	for i := 1; i < 4; i++ {
		if !a[i].Calls[0].Failed {
			Wrong("detour %d to Git's file works", i)
		}
	}
	says("Git's own file", a[4], false, "...gitdir: "+w.repo+"/.git/worktrees/...")

	// Things that must not keep work off its branch.
	w.git("config", "core.safecrlf", "true")
	w.git("config", "core.autocrlf", "input")
	id = w.agent("Rights")
	s, _ := w.do(id, bash("printf 'a\r\nb\n' > mixed.txt; echo x > none.txt; mkdir shut; echo y > shut/in.txt; chmod 0 none.txt shut"))
	for _, f := range []string{"mixed.txt", "none.txt", "shut/in.txt"} {
		if s.Branch == "" || w.git("ls-tree", "-r", "--name-only", s.Branch, f) != f {
			Wrong("%s is not on the branch", f)
		}
	}
	w.git("config", "--unset", "core.safecrlf")
	w.git("config", "--unset", "core.autocrlf")
	for _, b := range strings.Fields(w.git("branch", "--list", "swarm/*", "--format=%(refname:short)")) {
		w.git("branch", "-q", "-D", b)
	}
	w.git("branch", "swarm")
	if s, _ = w.do(w.agent("Name taken"), use("write", in{"path": "x.txt", "text": "x\n"})); s.Branch == "" || w.git("show", s.Branch+":x.txt") != "x" {
		Wrong("a branch called swarm keeps work off its branch: %+v", s)
	}
}

// many lets 100 agents work at once in a repository of some size.
func many() {
	const n = 100
	w := newWorld(100, 20, 20_000)
	defer w.end()
	fmt.Printf("many: %d agents in a repository of 40 MB\n", n)
	ids := make([]string, n)
	var most int64
	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-stop:
				return
			case <-time.After(300 * time.Millisecond):
				out, _ := exec.Command("du", "-s", "--block-size=1M", filepath.Join(w.Dir, "work", "copies")).Output()
				var mb int64
				fmt.Sscan(string(out), &mb)
				most = max(most, mb)
			}
		}
	}()
	start := time.Now()
	Each(n, func(i int) {
		ids[i] = w.agent(fmt.Sprint("Many ", i))
		f := fmt.Sprintf("d%d/sub/f3.txt", i)
		w.send(ids[i],
			use("search", in{"pattern": fmt.Sprintf("needle%d$", i), "files": "f3.txt"}),
			use("read", in{"path": f, "lines": 3}),
			use("edit", in{"path": f, "old": fmt.Sprintf("needle%d\n", i), "new": "found\n"}),
			bash("cat d*/sub/*.txt | grep -c needle; git diff --stat | tail -1"),
			use("edit", in{"path": f, "old": "found\n", "new": "found it\n"}),
			bash("git diff | grep '^+[^+]'"))
	})
	wrong := 0
	for i, id := range ids {
		s, a := w.done(id, 0)
		ok := s.Status == wire.Idle && len(a) == 6 &&
			strings.HasPrefix(a[0].Text, fmt.Sprintf("d%d/sub/f3.txt:2:", i)) && strings.HasPrefix(a[3].Text, "1999\n 1 file changed") && a[5].Text == "+found it"
		if !ok || w.git("diff", "--stat", "main", s.Branch) == "" {
			if wrong++; wrong < 4 {
				var ends []string
				for _, m := range a {
					ends = append(ends, m.Text[max(0, len(m.Text)-80):])
				}
				Wrong("agent %d: %s %s %q", i, s.Status, s.Error, ends)
			}
		}
	}
	took := time.Since(start).Seconds()
	w.WaitIdle(10 * time.Second)
	close(stop)
	<-watched
	limit := math.Round(27000/float64(forCommands())) / 100
	Number("many: limit for 100 agents, s", limit, 0) // kept in the result, as it is not the same everywhere
	Number("many: 100 agents, 6 calls each, s", took, limit)
	Number("many: copies at most, MB", float64(most), 1500)
	Number("many: Swarm's memory, MB", Field(w.Proc("status"), "VmHWM")/1024, 250)
	if c := w.copies(); len(c) > 0 {
		Wrong("%d copies are left", len(c))
	}
}
