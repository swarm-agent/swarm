// Command orchestrator measures how well a model follows what a person asks of the
// Orchestrator:
//
//	go run ./bench/orchestrator -model claude/claude-sonnet-5-6 -runs 3
//
// The Orchestrator is real: Swarm as it is, with real calls to the model. Each case
// is a request in a fresh Swarm with the same made-up projects, and it passes if
// afterwards everything is as asked and nothing else has changed. That is read from
// Swarm's own data; only for questions does the answer's text count.
//
// Tasks are played by a script, so this says nothing about how well agents write
// code. With -model script/tokens=5, which does nothing, it shows how many cases
// pass by doing nothing.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

var (
	bg     = context.Background()
	model  = flag.String("model", "", "the model of the Orchestrator, such as claude/claude-sonnet-5-6")
	effort = flag.String("effort", "", "how hard it thinks; empty leaves it to the provider")
	runs   = flag.Int("runs", 1, "how often each case runs")
	only   = flag.String("only", "", "only cases with this in their group or name")
	atOnce = flag.Int("at-once", 6, "cases at the same time")
	keep   = flag.String("keep", "", "a folder for the whole conversations; a new one in TMPDIR if empty")
)

const caseTime = 5 * time.Minute

type outcome struct {
	Group, Case string
	Run         int
	Wrong       []string `json:",omitempty"`
	Ill         string   `json:",omitempty"` // it could not be run
	chat        []wire.Message
	session     string
	usage       []wire.Usage
	calls       int
	seconds     float64
}

type score struct {
	Passed int `json:"passed"`
	Of     int `json:"of"`
}

func main() {
	flag.Parse()
	if *model == "" {
		fmt.Fprintln(os.Stderr, "name the model with -model")
		os.Exit(2)
	}
	version, clean := Build()
	defer clean()
	from := template()
	defer os.RemoveAll(from)
	if *keep == "" {
		*keep = Must(os.MkdirTemp("", "orchestrator-"))
	}
	Must(0, os.MkdirAll(*keep, 0o755))

	began := time.Now()
	var all []outcome
	var mu sync.Mutex
	var wg sync.WaitGroup
	lanes := make(chan struct{}, *atOnce)
	ill, planned := 0, 0
	for n := range *runs {
		for _, c := range cases {
			if !strings.Contains(c.group+": "+c.name, *only) {
				continue
			}
			planned++
			lanes <- struct{}{}
			mu.Lock()
			enough := ill >= 3 // the model cannot be reached, or the plan is used up
			mu.Unlock()
			if enough {
				<-lanes
				continue
			}
			wg.Go(func() {
				defer func() { <-lanes }()
				o := play(c, n+1, from)
				mu.Lock()
				defer mu.Unlock()
				all = append(all, o)
				mark := "ok   "
				if o.Ill != "" {
					ill++
					mark = "ILL  "
				} else if len(o.Wrong) > 0 {
					mark = "WRONG"
				}
				fmt.Printf("%s %s: %s (%.0f s, %d calls)\n", mark, o.Group, o.Case, o.seconds, o.calls)
				for _, w := range append(o.Wrong, o.Ill) {
					if w != "" {
						fmt.Printf("      %.600s\n", w)
					}
				}
			})
		}
	}
	wg.Wait()
	report(all, planned, version, time.Since(began))
}

func play(c one, n int, from string) (o outcome) {
	o = outcome{Group: c.group, Case: c.name, Run: n}
	home := Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-home"))))
	defer os.RemoveAll(home)
	if out, err := exec.Command("cp", "-a", from+"/.", home).CombinedOutput(); err != nil {
		Must(0, fmt.Errorf("%s", out))
	}
	s := &Swarm{Dir: Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--home", home}}
	defer os.RemoveAll(s.Dir)
	s.Start()
	defer s.Cmd.Wait()
	defer s.Cmd.Process.Kill()
	r := &run{Swarm: s, home: home, limit: time.Now().Add(caseTime)}
	list := slices.Clone(cards)
	if c.many {
		for name, about := range more {
			list = append(list, wire.Project{Name: name, About: about, Folders: []string{"work/" + strings.ToLower(name)}})
		}
	}
	for _, p := range list {
		p.Folders = slices.Clone(p.Folders)
		for i, f := range p.Folders {
			p.Folders[i] = filepath.Join(home, f)
		}
		Must(s.C.CreateProject(bg, p))
	}
	for _, e := range environments {
		Must(s.C.CreateEnvironment(bg, e))
	}
	r.taskScript(busy)
	r.chat = r.newChat("Today")
	r.before = r.state()
	func() {
		defer func() {
			switch e := recover().(type) {
			case nil, stop:
			default:
				o.Ill = fmt.Sprintf("the benchmark itself failed: %v\n%s", e, debug.Stack())
			}
		}()
		c.do(r)
		r.nothingElse()
	}()
	if r.ill != "" {
		o.Ill = r.ill
	}
	o.Wrong, o.seconds, o.session = r.wrong, r.slow.Seconds(), r.chat
	r.seen = 0
	o.chat = r.messages()
	for _, m := range o.chat {
		if m.Role == "assistant" {
			o.calls += len(m.Calls)
		}
	}
	o.usage = Must(s.C.Usage(bg, "served,model"))
	o.save(r)
	return o
}

// save writes down the whole conversation, so that every result can be checked.
func (o outcome) save(r *run) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s, run %d\nsession %s\nwrong: %s\n%s\n", o.Group, o.Case, o.Run, o.session, strings.Join(o.Wrong, "\n       "), o.Ill)
	show := func(list []wire.Message) {
		for _, m := range list {
			fmt.Fprintf(&b, "\n[%s]\n%s\n", m.Role, m.Text)
			for _, k := range m.Calls {
				fmt.Fprintf(&b, "  %s %s failed=%t\n", k.Name, k.Input, k.Failed)
			}
		}
	}
	show(o.chat)
	for _, t := range r.tasks() {
		fmt.Fprintf(&b, "\n--- task %s in %s, %s\n", t.Title, r.short(t.Repo), t.Status)
		show(Must(r.C.Messages(bg, t.ID, 0, 1000)))
	}
	name := strings.NewReplacer(" ", "-", "/", "-", "'", "").Replace(fmt.Sprintf("%s--%s--%d.txt", o.Group, o.Case, o.Run))
	Must(0, os.WriteFile(filepath.Join(*keep, name), []byte(b.String()), 0o644))
}

func report(all []outcome, planned int, version string, took time.Duration) {
	groups := map[string]*score{}
	total := score{}
	var waits []float64
	served := map[string]int64{}
	var used wire.Usage
	type miss struct {
		Case string   `json:"case"`
		Run  int      `json:"run"`
		Why  []string `json:"why"`
	}
	var missed []miss
	calls := 0
	for _, o := range all {
		for _, u := range o.usage {
			if u.Group["model"] != *model {
				continue // the script that plays the tasks
			}
			served[u.Group["served"]] += u.Steps
			used.Steps += u.Steps
			used.Input += u.Input
			used.CacheRead += u.CacheRead
			used.CacheWrite += u.CacheWrite
			used.Output += u.Output
		}
		if o.Ill != "" {
			continue
		}
		if groups[o.Group] == nil {
			groups[o.Group] = &score{}
		}
		groups[o.Group].Of++
		total.Of++
		waits = append(waits, o.seconds)
		calls += o.calls
		if len(o.Wrong) == 0 {
			groups[o.Group].Passed++
			total.Passed++
		} else {
			missed = append(missed, miss{o.Group + ": " + o.Case, o.Run, o.Wrong})
		}
	}
	fmt.Println()
	var shown []string
	for _, c := range cases { // in their order
		if g := groups[c.group]; g != nil && !slices.Contains(shown, c.group) {
			fmt.Printf("  %-14s %3d of %3d\n", c.group, g.Passed, g.Of)
			shown = append(shown, c.group)
		}
	}
	slices.Sort(waits)
	at := func(p int) float64 {
		if len(waits) == 0 {
			return 0
		}
		return float64(int(waits[(len(waits)-1)*p/100]*10)) / 10
	}
	fmt.Printf("  %-14s %3d of %3d passed; %d could not be run\n", "all", total.Passed, total.Of, planned-total.Of)
	fmt.Printf("answered by %v\n", served)
	fmt.Printf("per case: %.1f s in the middle, %.1f s for the slowest twentieth\n", at(50), at(95))
	fmt.Printf("in all: %d steps, %d calls, %d tokens read (%d from the cache), %d written, %.0f s\n", used.Steps, calls, used.Input, used.CacheRead, used.Output, took.Seconds())
	fmt.Println("conversations:", *keep)
	if *only != "" || total.Of == 0 || strings.HasPrefix(*model, "script/") {
		return
	}
	if total.Of < planned {
		fmt.Println("This is not saved as a result, because not every case could be run.")
		return
	}
	f := Must(os.OpenFile("bench/results/orchestrator.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644))
	defer f.Close()
	json.NewEncoder(f).Encode(map[string]any{"time": time.Now().Format(time.RFC3339), "version": version, "model": *model, "effort": *effort, "served": served,
		"runs": *runs, "passed": total.Passed, "of": total.Of, "groups": groups, "seconds_p50": at(50), "seconds_p95": at(95), "calls": calls, "usage": used, "missed": missed})
}
