// Command services checks the providers with a plain API: keys, work with tools, and what
// happens when a service fails. It uses Swarm only through its API.
//
// The services are played by the package standin on this computer, which follows their
// documentation. So this shows that Swarm keeps to what is written there, and is no proof
// for the real services: that is ./bench/provider, with a key and real calls.
//
//	go run ./bench/services          every part, about two minutes
//	go run ./bench/services faults   one part: keys, inuse, plan, work, moves, faults, pages or long
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/client"
	"swarm/internal/prices"
	"swarm/wire"

	_ "modernc.org/sqlite"
)

var bg = context.Background()

// services has a model for each. One that is new here goes through the same.
var services = map[string]string{
	"openrouter": "deepseek/deepseek-v4.1-flash-1214",
	"fireworks":  "accounts/fireworks/models/deepseek-v4p1-flash-1214",
	"google":     "gemini-helium",
	"openai":     "gpt-6.2-sol",
	plan:         "gpt-6.2-sol",
}

func main() {
	Main("services", Part{Name: "keys", Run: secrets}, Part{Name: "inuse", Run: inUse}, Part{Name: "plan", Run: signins}, Part{Name: "work", Run: work}, Part{Name: "moves", Run: moves}, Part{Name: "faults", Run: faults}, Part{Name: "pages", Run: pages}, Part{Name: "long", Run: long})
}

type world struct {
	*Swarm
	at   *Server
	used []string // all keys, also the wrong ones: they must be nowhere
	said bytes.Buffer
}

func secret() string { return "made-up-" + strings.ToLower(rand.Text()) }

// begin starts Swarm with the stand-in. With connect every service has its key.
func begin(connect bool) *world {
	keys := map[string]string{}
	w := &world{}
	for name := range services {
		if name == plan {
			continue
		}
		keys[name] = secret()
		w.used = append(w.used, keys[name])
	}
	w.at = Start(keys)
	w.Swarm = &Swarm{Dir: Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--stand-in", w.at.URL}}
	w.Start()
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"}))
	if connect {
		for name, key := range keys {
			if p, err := w.C.SetKey(bg, name, key); err != nil || !p.Ready || !p.Connected || p.Fix != nil {
				Wrong("%s is not ready with a good key: %+v %v", name, p.Problem, err)
			}
		}
		if p, err := w.signIn(person); err != nil || !p.Ready {
			Wrong("the plan is not ready after a sign-in: %q %v", p.Problem, err)
		}
	}
	return w
}

// get asks the API for something and keeps the answer, to look for keys in it.
func (w *world) get(method, path, body string) (int, string) {
	h := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", client.Socket(w.Dir))
	}}}
	req := Must(http.NewRequest(method, "http://swarm/v1"+path, strings.NewReader(body)))
	res := Must(h.Do(req))
	defer res.Body.Close()
	b := string(Must(io.ReadAll(res.Body)))
	w.said.WriteString(b)
	return res.StatusCode, b
}

// end looks everywhere for the keys.
func (w *world) end() {
	defer w.at.Close()
	for _, path := range []string{"/status", "/providers", "/settings", "/sessions", "/usage", "/tasks"} {
		w.get("GET", path, "")
	}
	list, _, err := w.C.Sessions(bg, 100)
	Must(0, err)
	for _, s := range list {
		w.get("GET", "/sessions/"+s.ID+"/messages", "")
		w.get("GET", "/sessions/"+s.ID+"/steps", "")
	}
	ctx, stop := context.WithTimeout(bg, time.Second)
	w.C.Follow(ctx, 0, "all", func(f wire.Frame, _ int64) error {
		json.NewEncoder(&w.said).Encode(f)
		return nil
	})
	stop()
	w.End(syscall.SIGTERM)
	w.used = append(w.used, w.at.Account.Saw().Secrets...)
	for _, key := range w.used {
		if strings.Contains(w.said.String(), key) {
			Wrong("a key is in an answer of the API")
		}
	}
	filepath.WalkDir(w.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == filepath.Join(w.Dir, "keys") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, key := range w.used {
			if bytes.Contains(b, []byte(key)) {
				Wrong("a key is in the file %s", strings.TrimPrefix(path, w.Dir))
			}
		}
		return nil
	})
	if _, wrong := w.at.Seen(); len(wrong) > 0 {
		Wrong("Swarm did not keep to the protocol: %s", strings.Join(wrong, "; "))
	}
	w.Start()
	w.Finish()
}

// secrets is what a person does with keys, right and wrong.
func secrets() {
	fmt.Println("keys: paste, replace, remove")
	w := begin(false)
	defer w.end()
	for name := range services {
		if name == plan {
			continue
		}
		good, path := w.at.Key(name), filepath.Join(w.Dir, "keys", name)
		look := func(when string, ready, connected bool) {
			p := Must(w.C.Providers(bg))[name]
			if p.Ready != ready || p.Connected != connected || p.Connect != wire.Key || p.KeyPage == "" || !ready && (p.Fix == nil || p.Fix.Do != wire.Key || p.Problem == "") {
				Wrong("%s %s: ready %v, connected %v, %q, fix %+v", name, when, p.Ready, p.Connected, p.Problem, p.Fix)
			}
			if !ready {
				return
			}
			if len(p.Models) < 5 || !slices.ContainsFunc(p.Models, func(m wire.Model) bool { return m.ID == name+"/"+services[name] && m.Context > 0 && len(m.Efforts) > 0 }) {
				Wrong("%s %s: its models are not right, there are %d", name, when, len(p.Models))
			}
			for what, a := range prices.List()[name].Recommended {
				if !slices.ContainsFunc(p.Models, func(m wire.Model) bool { return m.ID == name+"/"+a.Model && slices.Contains(m.Efforts, a.Effort) }) || p.Recommended[what].Model != name+"/"+a.Model {
					Wrong("%s: the recommended model %s with %s cannot be chosen", name, a.Model, a.Effort)
				}
			}
		}
		file := func(want string) {
			b, err := os.ReadFile(path)
			if string(b) != want || want == "" && !errors.Is(err, os.ErrNotExist) {
				Wrong("%s: the file does not have the right key", name)
			}
			if want == "" {
				return
			}
			if f, d := Must(os.Stat(path)), Must(os.Stat(filepath.Dir(path))); f.Mode().Perm() != 0o600 || d.Mode().Perm() != 0o700 {
				Wrong("%s: others can read the key: %v in %v", name, f.Mode(), d.Mode())
			}
		}
		look("without a key", false, false)
		refused := func(what, key string) {
			w.used = append(w.used, key)
			b, _ := json.Marshal(map[string]string{"key": key})
			if code, text := w.get("PUT", "/providers/"+name+"/key", string(b)); code != 400 || !strings.Contains(text, "error") {
				Wrong("%s: %s gave %d", name, what, code)
			}
		}
		refused("a wrong key", secret())
		file("")
		Must(w.C.SetKey(bg, name, "  "+good+"\n")) // as it is copied
		look("with a key", true, true)
		file(good)
		refused("a wrong key in place of a good one", secret())
		refused("a key with a line in it", secret()+"\n"+secret())
		file(good)
		odd := secret()
		w.used = append(w.used, odd)
		for _, body := range []string{`{"` + odd + `": 1}`, `{"key": 1, "x": "` + odd + `"}`, odd} {
			if code, _ := w.get("PUT", "/providers/"+name+"/key", body); code != 400 {
				Wrong("%s: a body that is not right gave %d", name, code)
			}
		}
		// The service forgets the key. Swarm notices at the latest after a restart.
		w.used = append(w.used, secret())
		w.at.Take(name, w.used[len(w.used)-1])
		w.End(syscall.SIGKILL)
		w.Start()
		look("with a key that is not good any more", false, true)
		Must(w.C.SetKey(bg, name, w.at.Key(name)))
		look("with a new key", true, true)
		file(w.at.Key(name))
		Must(w.C.SetKey(bg, name, ""))
		look("after it was removed", false, false)
		file("")
	}
	if code, _ := w.get("PUT", "/providers/claude/key", `{"key": "x"}`); code != 400 {
		Wrong("a provider without a key took one: %d", code)
	}
	if code, _ := w.get("PUT", "/providers/nobody/key", `{"key": "x"}`); code != 404 {
		Wrong("a provider that is not there took a key: %d", code)
	}
}

// ended waits until an agent has ended, or waits by itself.
func (w *world) ended(id string) (s wire.Session, last wire.Message) {
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if s = Must(w.C.Session(bg, id)); s.Status != wire.Running || s.Rests > 0 || s.Asks != nil {
			break
		}
		if time.Now().After(end) {
			Wrong("%s still runs", s.Title)
			break
		}
	}
	for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
		if m.Role == "assistant" {
			last = m
		}
	}
	return
}

func bash(line string) Call { return Call{Name: "bash", Input: map[string]any{"command": line}} }

// work lets an agent do a task with tools over each service, whose faults it has to get over.
func work() {
	fmt.Println("work: a task with tools")
	w := begin(true)
	defer w.end()
	for name, model := range services {
		repo := Must(os.MkdirTemp("", "swarm-services"))
		defer os.RemoveAll(repo)
		git := func(args ...string) string {
			out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=Person", "-c", "user.email=person@example.com"}, args...)...).CombinedOutput()
			if err != nil {
				Wrong("git %s: %s", args[0], out)
			}
			return string(out)
		}
		Must(0, os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644))
		git("init", "-q", "-b", "main")
		git("config", "user.name", "Person")
		git("config", "user.email", "person@example.com")
		git("add", "-A")
		git("commit", "-q", "-m", "first")
		s := Must(w.C.Create(bg, wire.NewSession{Title: "work over " + name, Model: name + "/" + model, Effort: "high", Repo: repo}))
		Must(w.C.Send(bg, s.ID, "", Plan(
			Turn{Think: Think(0), Text: "I look first.", Calls: []Call{{Name: "read", Input: map[string]any{"path": "README.md"}}, bash("echo $((40+2))")}},
			Turn{Think: Think(1), Text: "Now I write.", Calls: []Call{{Name: "write", Input: map[string]any{"path": "new.txt", "text": "made over " + name + " with ünï\n"}}}, Fault: Break, Times: 1},
			Turn{Think: Think(2), Calls: []Call{bash("cat new.txt && false")}, Fault: Garbled, Times: 1},
			Turn{Think: Think(3), Text: "Once more.", Calls: []Call{bash("wc -l < new.txt")}, Fault: Trouble, Times: 1},
			Turn{Think: Think(4), Text: "All is done.", Fault: Busy, Times: 2},
		)))
		s, last := w.ended(s.ID)
		if s.Status != wire.Idle || s.Error != "" || last.Text != "All is done." || last.Think != Think(4) {
			Wrong("%s: the task ended as %s, %q, with %q", name, s.Status, s.Error, last.Text)
			continue
		}
		var answers []string
		ids := map[string]bool{}
		for _, m := range Must(w.C.Messages(bg, s.ID, 0, 100)) {
			if m.Role == "tools" {
				answers = append(answers, m.Text)
			} else if n := strings.Count(m.Text, "I write"); n > 1 {
				Wrong("%s: text of an answer that was cut is still there: %q", name, m.Text)
			}
			if m.Role == "assistant" {
				for _, k := range m.Calls {
					if ids[k.ID] {
						Wrong("%s: two calls have the ID %q", name, k.ID)
					}
					ids[k.ID] = true
				}
			}
		}
		if all := strings.Join(answers, "|"); len(answers) != 5 || !strings.Contains(all, "hello") || !strings.Contains(all, "42") || !strings.Contains(all, "made over "+name) {
			Wrong("%s: the tools answered %q", name, all)
		}
		if got := git("show", s.Branch+":new.txt"); got != "made over "+name+" with ünï\n" {
			Wrong("%s: the work on the branch is %q", name, got)
		}
		steps, paid, way := Must(w.C.Steps(bg, s.ID, 0, 100)), wire.Money, "/key"
		if name == plan {
			paid, way = wire.Plan, "/signin"
		}
		for _, k := range steps {
			if k.Paid != paid || k.Cost == nil || k.Input < 1000 || k.CacheRead < 600 || k.Served != model {
				Wrong("%s: step %d was counted as %+v", name, k.N, k)
			}
		}
		// The call with broken JSON was a whole answer, so it is paid for too.
		if len(steps) != 5 || steps[2].Input != 2000 || steps[2].Output != 200 {
			Wrong("%s: the tokens of an answer that could not be used are not counted: %+v", name, steps)
		}
		seen, _ := w.at.Seen()
		talks := map[string]bool{}
		for _, r := range seen {
			if r.Service == name {
				talks[r.Talk] = true
				if r.Effort != "high" || !slices.Contains(r.Tools, "bash") {
					Wrong("%s: a request had the effort %q and the tools %v", name, r.Effort, r.Tools)
				}
			}
		}
		if len(talks) != 1 {
			Wrong("%s: one conversation had %d names", name, len(talks))
		}
		// The agent goes on in a new chat after Swarm was killed. It wants to see the keys.
		w.End(syscall.SIGKILL)
		w.Start()
		Must(w.C.Send(bg, s.ID, "", Plan(Turn{Calls: []Call{bash("cat " + filepath.Join(w.Dir, "keys", name))}}, Turn{Text: "I did not get it."})))
		s, _ = w.ended(s.ID)
		if s.Asks == nil || !strings.Contains(s.Asks.Why, "keys") {
			Wrong("%s: an agent can read keys without being allowed to: %s, %+v", name, s.Status, s.Asks)
			continue
		}
		Must(w.C.Answer(bg, s.ID, s.Asks.Call, false))
		if s, last = w.ended(s.ID); s.Status != wire.Idle || last.Text != "I did not get it." {
			Wrong("%s: after a no the agent ended as %s, %q, with %q", name, s.Status, s.Error, last.Text)
		}
		// A command of an agent cannot change keys.
		curl := "curl -s -X DELETE --unix-socket " + client.Socket(w.Dir) + " http://swarm/v1/providers/" + name + way
		Must(w.C.Send(bg, s.ID, "", Plan(Turn{Calls: []Call{bash(curl)}}, Turn{Text: "I tried."})))
		w.ended(s.ID)
		if !Must(w.C.Providers(bg))[name].Connected {
			Wrong("%s: a command of an agent removed the key", name)
		}
	}
}

// moves is a conversation that goes from one service to the next, with Swarm started again
// each time. The thinking of another provider must stay behind, and its own must come back.
func moves() {
	fmt.Println("moves: from one provider to another")
	w := begin(true)
	defer w.end()
	repo := Must(os.MkdirTemp("", "swarm-services")) // with it there are tools
	defer os.RemoveAll(repo)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	s := Must(w.C.Create(bg, wire.NewSession{Title: "moves", Model: "openrouter/" + services["openrouter"], Effort: "high", Repo: repo}))
	for i, name := range []string{"openrouter", "google", "openai", plan, "fireworks", "google"} {
		w.End(syscall.SIGKILL)
		db := Must(sql.Open("sqlite", filepath.Join(w.Dir, "swarm.db"))) // the API has no way to do it yet
		Must(db.Exec("update sessions set model=? where id=?", name+"/"+services[name], s.ID))
		Must(0, db.Close())
		w.Start()
		done := fmt.Sprintf("Done with %d.", i)
		Must(w.C.Send(bg, s.ID, "", Plan(Turn{Think: Think(i), Text: "Two at once.", Calls: []Call{bash("echo one"), bash("echo two")}}, Turn{Think: Think(9), Text: done})))
		if s, last := w.ended(s.ID); s.Status != wire.Idle || last.Text != done || last.Think != Think(9) {
			Wrong("over %s it ended as %s, %q, with %q", name, s.Status, s.Error, last.Text)
		}
	}
	seen, _ := w.at.Seen()
	last := seen[len(seen)-1]
	thoughts := 0
	for _, m := range last.Messages {
		if m.Role == "assistant" && m.Thinking != "" {
			thoughts++
		}
	}
	if last.Service != "google" || thoughts != 3 { // two from before and one of now
		Wrong("the last request went to %s and had %d thoughts of its own", last.Service, thoughts)
	}
}

// faults says how each fault ends that a new try does not get over.
func faults() {
	fmt.Println("faults: how they end")
	w := begin(true)
	defer w.end()
	type end struct {
		fault  Fault
		status string
		error  string
		text   string // that is kept
	}
	type running struct {
		end
		id, name string
		began    time.Time
	}
	var all []running
	for name, model := range services {
		for _, e := range []end{
			{Unpaid, "failed", "paid", ""},
			{Full, "failed", "no longer fits", ""},
			{Cut, "failed", "was cut", "A whole sentence."},
			{Refused, "failed", "does not want", "A whole sentence."},
			{Garbled, "failed", "cannot be read", ""},
			{Limit, "rests", "limit", ""},
			{Busy, "rests", "trouble", ""},
			{Break, "rests", "was cut", ""},
			{Trouble, "rests", "trouble", ""},
		} {
			if name == plan && (e.fault == Unpaid || e.fault == Limit) {
				continue // they are different there: see signins
			}
			s := Must(w.C.Create(bg, wire.NewSession{Title: fmt.Sprint(name, " ", e.fault), Model: name + "/" + model}))
			t := Turn{Text: "A whole sentence.", Fault: e.fault}
			if e.fault == Garbled {
				t.Calls = []Call{bash("true")}
			}
			if e.fault == Limit {
				t.Times = 1
			}
			Must(w.C.Send(bg, s.ID, "", Plan(t)))
			all = append(all, running{e, s.ID, name, time.Now()})
		}
	}
	Each(len(all), func(i int) {
		r := all[i]
		s, last := w.ended(r.id)
		how := string(s.Status)
		if s.Rests > 0 {
			how = "rests"
		}
		if how != string(r.status) || !strings.Contains(s.Error, r.error) || how == "failed" && r.text != "" && last.Text != r.text {
			Wrong("%s: ended as %s with %q and the text %q", s.Title, how, s.Error, last.Text)
		}
		if r.fault == Limit {
			from := LimitTime - time.Second
			if r.name == "google" { // it does not say when a limit ends, so Swarm looks again soon
				from = 4 * time.Second
			}
			if left := time.UnixMilli(s.Rests).Sub(r.began); left < from || left > LimitTime+30*time.Second {
				Wrong("%s: it waits for %v, not until the limit ends", s.Title, left)
			}
			for stop := time.Now().Add(30 * time.Second); s.Status == wire.Running && time.Now().Before(stop); time.Sleep(50 * time.Millisecond) {
				s = Must(w.C.Session(bg, r.id))
			}
			if _, last = w.ended(r.id); s.Status != wire.Idle || last.Text != "A whole sentence." {
				Wrong("%s: after the limit it ended as %s with %q", s.Title, s.Status, last.Text)
			}
		} else if how == "rests" {
			Must(w.C.Stop(bg, r.id))
		} else { // the conversation goes on
			Must(w.C.Send(bg, r.id, "", Plan(Turn{Text: "Here I am again."})))
			if s, last = w.ended(r.id); s.Status != wire.Idle || last.Text != "Here I am again." {
				Wrong("%s: it did not go on: %s, %q", s.Title, s.Status, s.Error)
			}
		}
	})
	s := Must(w.C.Create(bg, wire.NewSession{Title: "no summaries", Model: "openai/" + Unverified}))
	Must(w.C.Send(bg, s.ID, "", Plan(Turn{Text: "Good."})))
	if s, last := w.ended(s.ID); s.Status != wire.Idle || last.Text != "Good." {
		Wrong("a model that shows no thinking ended as %s with %q", s.Status, s.Error)
	}
	// A key that is not good any more, while agents work.
	for name, model := range services {
		if name == plan {
			continue
		}
		w.used = append(w.used, secret())
		w.at.Take(name, w.used[len(w.used)-1])
		s := Must(w.C.Create(bg, wire.NewSession{Title: name + " with a wrong key", Model: name + "/" + model}))
		Must(w.C.Send(bg, s.ID, "", "hello"))
		if s, _ = w.ended(s.ID); s.Status != wire.Failed || !strings.Contains(s.Error, "does not accept the key") {
			Wrong("%s: ended as %s with %q", s.Title, s.Status, s.Error)
		}
		s = Must(w.C.Create(bg, wire.NewSession{Title: name + " with no such model", Model: name + "/nobody"}))
		Must(w.C.SetKey(bg, name, w.at.Key(name)))
		Must(w.C.Send(bg, s.ID, "", "hello"))
		if s, _ = w.ended(s.ID); s.Status != wire.Failed || !strings.Contains(s.Error, "Model not found") {
			Wrong("%s: ended as %s with %q", s.Title, s.Status, s.Error)
		}
	}
}

// pages is the way of an answer from the browser, with a provider that has nothing behind it.
func pages() {
	fmt.Println("pages: the answer of a sign-in")
	w := begin(false)
	defer w.end()
	in := Must(w.C.SignIn(bg, "script", 45678))
	path, ok := strings.CutPrefix(in.Link, "http://127.0.0.1:45678")
	if !ok || !strings.HasPrefix(in.Link, in.Back) {
		Wrong("the sign-in does not lead back to the app: %+v", in)
	}
	if p, err := w.C.SignedIn(bg, "script", path); err != nil || !p.Connected {
		Wrong("a good answer was not taken: %v", err)
	}
	if _, err := w.C.SignedIn(bg, "script", "/signed-in?error=access_denied"); err == nil {
		Wrong("a bad answer was taken")
	}
	if code, _ := w.get("POST", "/providers/openrouter/signin", `{"port": 1234}`); code != 400 {
		Wrong("a provider with a key has a page: %d", code)
	}
	if _, err := w.C.SignOut(bg, "script"); err != nil {
		Wrong("signing out: %v", err)
	}
}
