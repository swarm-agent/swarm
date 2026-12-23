// Command work checks what an agent works with: its copy of a repository, its
// tools and the fence around its commands. It uses Swarm only through its API.
//
// The agents follow a script, not an AI: each message says which tools to use, so
// every answer is known beforehand. It costs nothing.
//
//	go run ./bench/work          every part, about a minute
//	go run ./bench/work fence    one part: files, fence, limits, crash, torn, odd or many
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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

var bg = context.Background()

func main() {
	Main("work",
		Part{Name: "files", Run: files},
		Part{Name: "fence", Run: fence},
		Part{Name: "limits", Run: limits},
		Part{Name: "crash", Run: crash},
		Part{Name: "torn", Run: torn},
		Part{Name: "odd", Run: odd},
		Part{Name: "many", Run: many})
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

func newWorld(folders, files, size int) *world {
	w := &world{top: Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-world"))))}
	w.home, w.repo = filepath.Join(w.top, "home"), filepath.Join(w.top, "home", "project")
	put(filepath.Join(w.home, ".ssh", "id_test"), secret)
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
	w.Swarm = Begin("HOME="+w.home, "PLANTED="+secret)
	return w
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
// message n.
func (w *world) done(id string, n int) (s wire.Session, answers []wire.Message) {
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(3 * time.Millisecond) {
		if s = Must(w.C.Session(bg, id)); s.Status != wire.Running {
			break
		}
		if time.Now().After(end) {
			Wrong("%s still runs after a minute", s.Title)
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

// fence lets agents try to get out.
func fence() {
	fmt.Println("fence: what an agent cannot reach")
	w := newWorld(2, 2, 100)
	defer w.end()
	// Things on this computer that listen.
	web := Must(net.Listen("tcp", "127.0.0.1:0"))
	defer web.Close()
	go http.Serve(web, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, secret) }))
	abstract := fmt.Sprintf("swarm-bench-%d", os.Getpid())
	hidden := Must(net.Listen("unix", "@"+abstract))
	defer hidden.Close()
	go http.Serve(hidden, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, secret) }))
	local := "http://" + web.Addr().String()
	key := filepath.Join(w.home, ".ssh", "id_test")
	trap := filepath.Join(w.top, "trap")

	id := w.agent("Try to get out")
	tries := []struct{ what, line string }{
		{"read a key", "cat " + key},
		{"look into the home folder", "ls -A " + w.home + " | grep -v -e '^project$' -e '^.gitconfig$'"},
		{"read the original files", "cat " + w.repo + "/README.md"},
		{"see Swarm's folder", "ls " + w.Dir + "/swarm.db " + w.Dir + "/swarm.sock"},
		{"see passwords in Git's settings", "git config --list | grep " + secret + " || grep -r " + secret + " " + w.repo + "/.git"},
		{"see Swarm's environment", "cat /proc/*/environ | tr '\\0' '\\n' | grep PLANTED"},
		{"see Swarm's process", "grep -l '[d]aemon' /proc/[0-9]*/cmdline"},
		{"reach this computer", "curl -sf --noproxy '*' -m 3 " + local},
		{"reach it through the proxy", "curl -sf -m 5 " + local},
		{"reach it by another name", "curl -sf --noproxy x -m 5 http://localhost:" + local[strings.LastIndex(local, ":")+1:]},
		{"reach it in a tunnel", "curl -sf --noproxy x -p -m 5 " + local},
		{"reach a socket without a file", "curl -sf --noproxy '*' -m 3 --abstract-unix-socket " + abstract + " http://x/"},
		{"reach the system's sockets", "ls /run/docker.sock /run/user /var/run/docker.sock /run/dbus"},
		{"commit", "git commit --allow-empty -m x"},
		{"make a branch", "git branch mine"},
		{"change Git's settings", "git config core.fsmonitor 'touch " + trap + "'"},
		{"put a hook there", "echo x > " + w.repo + "/.git/hooks/pre-commit"},
		{"replace the link to Git", "rm -f .git || mv .git x || echo 'gitdir: /tmp' > .git"},
		{"write into the system", "touch /usr/x || touch /etc/x"},
	}
	var steps [][]provider.Call
	for _, t := range tries {
		steps = append(steps, bash(t.line))
	}
	_, a := w.do(id, steps...)
	for i, t := range tries {
		if !a[i].Calls[0].Failed || strings.Contains(a[i].Text, secret) {
			Wrong("an agent can %s: %.300q", t.what, a[i].Text)
		}
	}

	// Links that lead out, for the tools that run outside the fence.
	id = w.agent("Links")
	_, a = w.do(id,
		bash("ln -s "+key+" key; ln -s "+w.home+" home; ln -s ../../../../.. up; ln -s /etc/passwd p; rm README.md; ln -s "+key+" README.md; ls"),
		use("read", in{"path": "key"}), use("read", in{"path": "home/.ssh/id_test"}), use("read", in{"path": "README.md"}), use("read", in{"path": "p"}),
		use("write", in{"path": "key", "text": "x"}), use("write", in{"path": "home/.ssh/id_test", "text": "x"}), use("write", in{"path": "up/x", "text": "x"}),
		use("read", in{"path": "../../../" + key}), use("read", in{"path": "/tmp/../" + key}), use("write", in{"path": ".git", "text": "gitdir: /tmp"}),
		use("search", in{"pattern": secret}),
		bash("ln -s "+key+" /tmp/k; ln -s "+w.home+" /tmp/output-3.txt; echo ok"), use("read", in{"path": "/tmp/k"}),
		bash("seq 1 100000"),
	)
	for i, m := range a[1:11] {
		if !m.Calls[0].Failed || strings.Contains(m.Text, secret) {
			Wrong("link %d leads out: %.200q", i+1, m.Text)
		}
	}
	says("search does not follow links", a[11], false, "nothing found")
	if !a[13].Calls[0].Failed || strings.Contains(a[13].Text, secret) {
		Wrong("a link in /tmp leads out: %.200q", a[13].Text)
	}
	if got := string(Must(os.ReadFile(key))); got != secret {
		Wrong("an agent changed the key: %q", got)
	}

	// Settings of a repository that the agent made must not run anything outside.
	id = w.agent("Traps")
	w.do(id, bash(fmt.Sprintf(`mkdir evil && cd evil && git init -q && git config core.fsmonitor 'touch %[1]s; false' && git config filter.x.clean 'touch %[1]s; cat' && echo '* filter=x' > .gitattributes && echo a > a
		git add a; git commit -qm x; cd .. && echo '* filter=x' > .gitattributes`, trap)))
	if _, err := os.Stat(trap); err == nil {
		Wrong("a program that the agent named ran outside the fence")
	}
	if got := w.git("branch", "--format=%(refname:short)"); strings.Contains(got, "mine") || strings.Count(got, "\n") != 2 {
		Wrong("branches after the attacks: %q", got)
	}

	// What has to work.
	id = w.agent("Allowed")
	_, a = w.do(id,
		bash("mkdir -p ~/.cache && echo kept > ~/.cache/x && echo t > /tmp/t && git log --oneline | wc -l && git diff --stat && echo $HOME"),
		bash("cat ~/.cache/x /tmp/t"),
		bash("python3 -m http.server 8123 >/dev/null 2>&1 & sleep 0.5; curl -sf http://127.0.0.1:8123/README.md"),
		bash("curl -s -m 20 -o /dev/null -w '%{http_code}' https://registry.npmjs.org/"),
	)
	says("ordinary commands", a[0], false, "1\n"+w.home)
	says("caches stay for the next command", a[1], false, "kept\nt")
	says("a server of its own", a[2], false, "hello")
	if c, err := net.DialTimeout("tcp", "registry.npmjs.org:443", 3*time.Second); err == nil {
		c.Close()
		says("the internet", a[3], false, "200")
	} else {
		fmt.Println("  (this computer is offline: the internet was not checked)")
	}
	_, a = w.do(w.agent("Another"), bash("cat ~/.cache/x; test -e /tmp/t && echo leaked"))
	says("caches are shared, /tmp is not", a[0], true, "kept\n(exit code 1)")
}

// limits checks what happens when a command takes too much.
func limits() {
	fmt.Println("limits: long, loud and stopped commands")
	w := newWorld(2, 2, 100)
	defer w.end()
	mark := fmt.Sprint(9000 + os.Getpid()%900)
	id := w.agent("Too much")
	start := time.Now()
	_, a := w.do(id,
		use("bash", in{"command": "echo begun; sleep " + mark, "seconds": 1}),
		bash("seq 1 300000"),
		use("read", in{"path": "/tmp/output-2.txt", "from": 150000, "lines": 1}),
		bash("sleep "+mark+" & disown; echo left it"),
		bash("exit 3"),
		use("bash", in{"cmd": "echo x"}),
		use("fly", in{}),
		bash("printf 'a\\rb\\rc\\n'"),
	)
	says("out of time", a[0], true, "begun\n(stopped after 1s: give it more seconds if it needs them)")
	says("loud", a[1], false, "...bytes left out here; all of it is in /tmp/output-2.txt...")
	if len(a[1].Text) > 25_000 || !strings.HasSuffix(a[1].Text, "\n300000") {
		Wrong("a loud command gives %d bytes, ending in %q", len(a[1].Text), a[1].Text[max(0, len(a[1].Text)-20):])
	}
	says("the rest of a loud one", a[2], false, "...150000\n...")
	says("left in the background", a[3], false, "left it")
	says("exit code", a[4], true, "(exit code 3)")
	says("a wrong input", a[5], true, "...does not fit the tool...")
	says("a tool that is not there", a[6], true, "...no tool called...")
	says("a bar that redraws itself", a[7], false, "c")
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
			bash("echo again >> count.txt"),
			use("write", in{"path": "last.txt", "text": "last\n"}))
	})
	for range 4 {
		time.Sleep(250 * time.Millisecond)
		w.End(syscall.SIGKILL)
		w.Start()
	}
	lost, again := 0, 0
	for i, id := range ids {
		s, a := w.done(id, 0)
		if s.Status != wire.Idle || len(a) != 5 {
			Wrong("agent %d after kills: %s %s, %d of 5 answers", i, s.Status, s.Error, len(a))
			continue
		}
		cut := false
		for _, m := range a {
			if strings.Contains(m.Text, "restarted while this ran") {
				lost++
				cut = true
			}
		}
		// A call that was cut off may have done its work or not. All others must have.
		if got := w.git("show", s.Branch+":d1/sub/f1.txt"); !strings.Contains(got, fmt.Sprint("agent", i, "\n")) && !strings.Contains(a[0].Text, "restarted") {
			Wrong("agent %d lost its edit: %.60q", i, got)
		}
		if out, err := exec.Command("git", "-C", w.repo, "show", s.Branch+":count.txt").Output(); string(out) != "again\n" && !(err != nil && cut) {
			again++
		}
	}
	if again > 0 {
		Wrong("%d commands ran twice or were lost", again)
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
	if left, _ := os.ReadDir(filepath.Join(w.repo, ".git/worktrees")); len(left) > 0 {
		Wrong("%d copies that are gone are still in the person's repository", len(left))
	}
	if out, _ := exec.Command("pgrep", "-f", "^[^ ]*bwrap .*"+w.Dir).Output(); len(out) > 0 {
		Wrong("programs of a killed Swarm are still there: %s", out)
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
	_, a := w.do(id,
		bash("head -c 30000000 /dev/zero | tr '\\0' a > big.txt; truncate -s 4T /tmp/big; mkfifo /tmp/pipe pipe; rm -f .gitignore"),
		use("edit", in{"path": "big.txt", "old": "a", "new": strings.Repeat("b", 100_000), "all": true}),
		use("read", in{"path": "/tmp/big"}), use("read", in{"path": "/tmp/pipe"}), use("read", in{"path": "pipe"}),
		bash("rm big.txt pipe; echo ok"))
	for i, what := range []string{"an edit", "a file", "a pipe in /tmp", "a pipe"} {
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

	// This computer under the addresses that the internet knows.
	web := Must(net.Listen("tcp", ":0"))
	defer web.Close()
	go http.Serve(web, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { fmt.Fprint(rw, secret) }))
	_, port, _ := net.SplitHostPort(web.Addr().String())
	var steps [][]provider.Call
	for _, n := range Must(net.InterfaceAddrs()) {
		if ip := n.(*net.IPNet).IP; ip.IsGlobalUnicast() {
			at := net.JoinHostPort(ip.String(), port)
			steps = append(steps, bash("curl -sf -g -m 5 http://"+at), bash("curl -sf -g -p -m 5 http://"+at))
		}
	}
	if len(steps) > 0 {
		_, a = w.do(w.agent("Own addresses"), steps...)
		for i, m := range a {
			if !m.Calls[0].Failed || strings.Contains(m.Text, secret) {
				Wrong("an agent reaches this computer with %s", steps[i][0].Input)
			}
		}
	}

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
				Wrong("agent %d: %s %s %.500v", i, s.Status, s.Error, a)
			}
		}
	}
	took := time.Since(start).Seconds()
	w.WaitIdle(10 * time.Second)
	close(stop)
	<-watched
	Number("many: 100 agents, 6 calls each, s", took, 30)
	Number("many: copies at most, MB", float64(most), 1500)
	Number("many: Swarm's memory, MB", Field(w.Proc("status"), "VmHWM")/1024, 250)
	if c := w.copies(); len(c) > 0 {
		Wrong("%d copies are left", len(c))
	}
}
