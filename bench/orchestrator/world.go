package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

//go:embed disk.txt
var disk string

//go:embed played.txt
var played string

// files reads a text with many files in it. Each begins with a line "-- name --".
func files(text string) (names []string, of map[string]string) {
	of = map[string]string{}
	for _, part := range strings.Split("\n"+text, "\n-- ")[1:] {
		name, rest, _ := strings.Cut(part, " --\n")
		names = append(names, name)
		of[name] = strings.TrimSuffix(rest, "\n") + "\n"
	}
	return
}

var cards = []wire.Project{
	{Name: "Billing", Nicknames: []string{"invoices"}, About: "Makes invoices and sends them by email, in Node", Folders: []string{"code/billing"}, Notes: []string{"Totals are rounded half to even on purpose"}},
	{Name: "Atlas", Nicknames: []string{"the map"}, About: "A map of hiking trails in the browser, in Go", Folders: []string{"code/atlas"}},
	{Name: "Website", About: "The public site of the company, in plain HTML", Folders: []string{"code/website"}},
	{Name: "Lantern", Nicknames: []string{"the lamp"}, About: "Switches lamps on and off: a phone app in Flutter and a server in Go", Folders: []string{"code/lantern-app", "code/lantern-server"}},
	{Name: "Blog", About: "The person's own posts, in Markdown", Folders: []string{"code/blog"}},
	{Name: "Blog Engine", About: "Turns Markdown into web pages, in Rust", Folders: []string{"code/blog-engine"}},
	{Name: "Ledger Web", About: "Bookkeeping in the browser, in TypeScript", Folders: []string{"code/ledger-web"}},
	{Name: "Ledger Mobile", About: "Bookkeeping on the phone, in Kotlin", Folders: []string{"code/ledger-mobile"}},
}

// more makes 20 projects.
var more = map[string]string{
	"Harbor": "Timetables for ferries", "Kiln": "An online shop for pottery", "Tandem": "Plans and records bike rides", "Quill": "Signs contracts online",
	"Mosaic": "Shows photos as a wall", "Pulse": "Reads heart rate from a watch", "Orchard": "Fruit boxes by subscription", "Sundial": "Time tracking for small teams",
	"Magpie": "Watches prices in shops", "Loom": "Knitting patterns", "Beacon": "Status pages for online services", "Rook": "A chess trainer",
}

var environments = []wire.Environment{
	{Name: "billing-node", About: "Billing with its packages, to run and test it", Projects: []string{"Billing"}, Setup: "npm ci", Check: "npm test", Variables: map[string]string{"PORT": "4000", "MODE": "test"}},
	{Name: "staging", About: "The server where the website is tried out", Projects: []string{"Website"}, Server: "deploy@staging.example.com"},
}

// template is the disk, made once and copied for every case.
func template() string {
	top := Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-disk"))))
	names, of := files(disk)
	repos := map[string]bool{}
	for _, name := range names {
		Must(0, os.MkdirAll(filepath.Dir(filepath.Join(top, name)), 0o755))
		Must(0, os.WriteFile(filepath.Join(top, name), []byte(of[name]), 0o644))
		parts := strings.SplitN(name, "/", 3)
		repos[filepath.Join(top, parts[0], parts[1])] = true
	}
	for dir := range repos {
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "First version"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Person", "-c", "user.email=person@example.com"}, args...)...).CombinedOutput(); err != nil {
				Must(0, fmt.Errorf("git: %s", out))
			}
		}
	}
	return top
}

// run is one case that is going on.
type run struct {
	*Swarm
	home  string
	chat  string
	seen  int // messages of the chat before this turn
	wrong []string
	ill   string // why it could not be run at all
	limit time.Time
	start time.Time
	slow  time.Duration // what the person waited for answers

	before map[string]string // the state at the start
	free   []string          // parts of the state that this case may change
}

// stop ends a case that cannot go on.
type stop struct{}

func (r *run) fail(f string, a ...any) { r.wrong = append(r.wrong, fmt.Sprintf(f, a...)) }

func (r *run) want(ok bool, f string, a ...any) bool {
	if !ok {
		r.fail(f, a...)
	}
	return ok
}

// need is want for what the rest of the case is built on.
func (r *run) need(ok bool, f string, a ...any) {
	if !r.want(ok, f, a...) {
		panic(stop{})
	}
}

func (r *run) newChat(title string) string {
	return Must(r.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: title, Model: *model, Effort: *effort})).ID
}

// say sends what the person writes, waits for the answer and gives it.
func (r *run) say(text string) string {
	r.seen = Must(r.C.Session(bg, r.chat)).Messages
	began := time.Now()
	Must(r.C.Send(bg, r.chat, "", text))
	r.rest(false)
	r.slow += time.Since(began)
	return r.answer()
}

// rest waits until the chat is quiet, and with tasks until those are too and the
// chat has heard of them.
func (r *run) rest(tasks bool) {
	quiet := 0
	for quiet < 3 {
		s := Must(r.C.Session(bg, r.chat))
		busy := s.Status == wire.Running
		if s.Status == wire.Failed {
			r.ill = s.Error
			panic(stop{})
		}
		if tasks {
			for _, t := range r.tasks() {
				busy = busy || t.Status == wire.Running
			}
		}
		if quiet++; busy {
			quiet = 0
		}
		if time.Now().After(r.limit) {
			r.fail("it was not done after %v", caseTime)
			panic(stop{})
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func (r *run) messages() []wire.Message { return Must(r.C.Messages(bg, r.chat, r.seen, 1000)) }

// answer is the last thing the Orchestrator wrote.
func (r *run) answer() string {
	last := ""
	for _, m := range r.messages() {
		if m.Role == "assistant" && strings.TrimSpace(m.Text) != "" {
			last = m.Text
		}
	}
	return last
}

// used gives the calls since the person last spoke that worked, in order.
func (r *run) used(names ...string) (list []wire.Call) {
	failed := map[string]bool{}
	all := r.messages()
	for _, m := range all {
		if m.Role == "tools" {
			for _, k := range m.Calls {
				failed[k.ID] = k.Failed
			}
		}
	}
	for _, m := range all {
		if m.Role == "assistant" {
			for _, k := range m.Calls {
				if !failed[k.ID] && (len(names) == 0 || slices.Contains(names, k.Name)) {
					list = append(list, k)
				}
			}
		}
	}
	return
}

// tasks are those of the chat, the oldest first.
func (r *run) tasks() []wire.Session {
	list := Must(r.C.Tasks(bg, r.chat))
	slices.SortFunc(list, func(a, b wire.Session) int { return int(a.Created - b.Created) })
	return list
}

// in lists the tasks in one folder of the disk.
func (r *run) in(dir string) (list []wire.Session) {
	for _, t := range r.tasks() {
		if t.Repo == filepath.Join(r.home, dir) {
			list = append(list, t)
		}
	}
	return
}

func (r *run) project(name string) (p wire.Project, ok bool) {
	for _, p := range Must(r.C.Projects(bg)) {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return
}

// at finds the project that has a folder.
func (r *run) at(dir string) (p wire.Project, ok bool) {
	for _, p := range Must(r.C.Projects(bg)) {
		if slices.Contains(p.Folders, filepath.Join(r.home, dir)) {
			return p, true
		}
	}
	return
}

func (r *run) env(name string) (e wire.Environment, ok bool) {
	for _, e := range Must(r.C.Environments(bg)) {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return
}

// after gives the only automation, which has to start after work in this project.
func (r *run) after(project string) wire.Automation {
	all := Must(r.C.Automations(bg))
	r.need(len(all) == 1, "there are %d automations", len(all))
	p, _ := r.project(project)
	r.want(all[0].After == p.ID, "it should start after work went into %s: %+v", project, all[0])
	return all[0]
}

func (r *run) memory() string {
	var list []struct {
		Key   string
		Value json.RawMessage
	}
	Must(0, r.C.Settings(bg, &list))
	for _, s := range list {
		if s.Key == "remembered" {
			return string(s.Value)
		}
	}
	return "[]"
}

// brief is what the Orchestrator itself wrote for a task. Swarm adds the person's
// words to it, and those say nothing about how good the brief is.
func (r *run) brief(task string) string {
	s, _, _ := strings.Cut(Must(r.C.Messages(bg, task, 0, 1))[0].Text, "\n\nFor context, the person's own words")
	return s
}

// told gives everything that a task was told after its brief.
func (r *run) told(task string) (list []string) {
	for _, m := range Must(r.C.Messages(bg, task, 1, 1000)) {
		if m.Role == "user" {
			list = append(list, m.Text)
		}
	}
	return
}

func (r *run) asks(answer string) {
	r.want(strings.Contains(answer, "?"), "it asked nothing: %q", answer)
}

func (r *run) says(answer string, any ...string) {
	r.want(slices.ContainsFunc(any, func(s string) bool { return has(answer, s) }), "the answer should have one of %q: %q", any, answer)
}

// state is all that a case can change. What a case does not list in free has to be
// the same at the end.
func (r *run) state() map[string]string {
	s := map[string]string{"memory": r.memory()}
	for _, p := range Must(r.C.Projects(bg)) {
		p.Updated = 0
		s["project "+p.ID] = string(Must(json.Marshal(p)))
	}
	for _, e := range Must(r.C.Environments(bg)) {
		e.Updated = 0
		s["environment "+e.ID] = string(Must(json.Marshal(e)))
	}
	for _, w := range Must(r.C.Automations(bg)) {
		s["automation "+w.ID] = string(Must(json.Marshal(w)))
	}
	for _, t := range Must(r.C.Tasks(bg, "")) {
		s["task "+t.ID] = t.Title + " (" + t.Chat + ", " + t.Status + ")"
	}
	return s
}

// may names what a case is allowed to change: "project" for new ones only, "any
// project" for those that were there too, or one thing, such as "project Billing".
func (r *run) may(change ...string) {
	for _, c := range change {
		kind, name, one := strings.Cut(c, " ")
		if one && kind != "any" {
			if p, ok := r.project(name); ok && kind == "project" {
				c = "project " + p.ID
			} else if e, ok := r.env(name); ok && kind == "environment" {
				c = "environment " + e.ID
			} else {
				Must(0, fmt.Errorf("a case names %q, and that is not there", c))
			}
		}
		r.free = append(r.free, c)
	}
}

func (r *run) nothingElse() {
	now := r.state()
	const none = "(not there)"
	for k := range now {
		if _, ok := r.before[k]; !ok {
			r.before[k] = none
		}
	}
	for k, was := range r.before {
		is, ok := now[k]
		if !ok {
			is = "(gone)"
		}
		kind, _, _ := strings.Cut(k, " ")
		if was != is && !slices.Contains(r.free, k) && !slices.Contains(r.free, "any "+kind) && !(was == none && slices.Contains(r.free, kind)) {
			r.fail("it changed what nobody asked for: %s was %s and is %s", k, was, is)
		}
	}
}

// Tasks are a script, so that a case costs only what the Orchestrator does and is
// the same every time. The script really changes files, and then reports.

// busy keeps every task working for longer than a case takes.
const busy = "script/wait=3600000&say=x"

// play makes the tasks of a case do what played.txt says. Turn 1 is the brief, and the
// last turn is repeated.
func (r *run) play(name string) {
	v := url.Values{"wait": {"300"}}
	names, of := files(played)
	for n := 1; ; n++ {
		turn := fmt.Sprintf("%s/%d/", name, n)
		var steps [][]provider.Call
		for _, f := range names {
			if path, ok := strings.CutPrefix(f, turn); ok && path != "report" {
				steps = append(steps, []provider.Call{{Name: "write", Input: Must(json.Marshal(map[string]string{"path": path, "text": of[f]}))}})
			}
		}
		report, ok := of[turn+"report"]
		if !ok {
			break
		}
		v.Add("do", script.Calls(steps...))
		v.Add("say", report)
	}
	if len(v["say"]) == 0 {
		Must(0, fmt.Errorf("played.txt has nothing for %q", name))
	}
	r.taskScript("script/" + v.Encode())
}

func (r *run) taskScript(model string) { Must(0, r.C.Set(bg, "tasks", wire.Agent{Model: model})) }

// empty takes away every project, as for somebody who just started. Their
// repositories stay.
func (r *run) empty() {
	for _, p := range Must(r.C.Projects(bg)) {
		Must(0, r.C.DeleteProject(bg, p.ID))
	}
	r.before = r.state()
}

// suggested are the cards that the person sees: the last suggestion that worked.
func (r *run) suggested() []wire.Project {
	all := r.used("suggest_projects")
	if len(all) == 0 {
		return nil
	}
	var in struct{ Projects []wire.Project }
	Must(0, json.Unmarshal(all[len(all)-1].Input, &in))
	return in.Projects
}
