// Command agents lets many real agents work at the same time:
//
//	go run ./bench/agents -model claude/claude-opus-5-6 -effort high -task-model claude/claude-opus-5-6 -task-effort medium -n 10
//
// One request to the Orchestrator asks for n functions, each written by an agent of its
// own. Every fifth one also has to add a line to a table that they share. It passes if all
// of them are in the person's branch afterwards and right, which is checked with a version
// of each function that the agents never see. Everything here is real and uses your plan.
//
// It ends by itself before the computer runs out of memory, when the plan is used up, or
// when a step would cost money beyond the plan.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

var (
	bg         = context.Background()
	n          = flag.Int("n", 10, "how many agents at the same time, up to 60")
	model      = flag.String("model", "", "the model of the Orchestrator")
	effort     = flag.String("effort", "", "how hard it thinks; empty leaves it to the provider")
	taskModel  = flag.String("task-model", "", "the model of the agents")
	taskEffort = flag.String("task-effort", "", "how hard they think")
	leave      = flag.Float64("leave", 1.5, "GB of memory that have to stay free, or it stops")
	limit      = flag.Duration("limit", 15*time.Minute, "the longest it may take")
)

const kitGo = `// Package %[1]s has one function on text.
package %[1]s

// Do %[2]s
%[3]sfunc Do(s string) string { panic("not written yet") }
`

const mainGo = `// Command textkit runs its functions on standard input.
package main

import (
	"fmt"
	"io"
	"os"
)

// commands are the functions that can be run by name.
var commands = map[string]func(string) string{
}

func main() {
	if len(os.Args) != 2 || commands[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: textkit COMMAND < text")
		os.Exit(2)
	}
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(commands[os.Args[1]](string(in)))
}
`

func write(path, text string) {
	Must(0, os.MkdirAll(filepath.Dir(path), 0o755))
	Must(0, os.WriteFile(path, []byte(text), 0o644))
}

func run(dir, name string, args ...string) string {
	c := exec.Command(name, args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		Must(0, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), out))
	}
	return string(out)
}

func shared(i int) bool { return i%5 == 0 }

func project(list []job) string {
	home := Must(filepath.EvalSymlinks(Must(os.MkdirTemp("", "swarm-home"))))
	dir := filepath.Join(home, "code/textkit")
	write(filepath.Join(dir, "go.mod"), "module textkit\n\ngo 1.23\n")
	write(filepath.Join(dir, "main.go"), mainGo)
	write(filepath.Join(dir, "README.md"), "# textkit\n\nSmall functions on text, each in a package of its own.\n")
	for i, j := range list {
		also := ""
		if shared(i) {
			also = "//\n// It can also be run by name: commands in main.go has it as \"" + j.name + "\".\n"
		}
		write(filepath.Join(dir, j.name, j.name+".go"), fmt.Sprintf(kitGo, j.name, j.about, also))
	}
	run(dir, "git", "init", "-q", "-b", "main")
	run(dir, "git", "config", "user.name", "Person")
	run(dir, "git", "config", "user.email", "person@example.com")
	run(dir, "git", "add", "-A")
	run(dir, "git", "commit", "-q", "-m", "First version")
	return home
}

// check tries every function in a copy of the project.
func check(home string, list []job) (right int) {
	dir := filepath.Join(home, "code/textkit")
	if s := run(dir, "git", "status", "--porcelain"); s != "" {
		Wrong("the person's folder is not clean: %.200s", s)
	}
	at := filepath.Join(home, "check")
	run(home, "cp", "-a", dir, at)
	var imports, tries strings.Builder
	for i, j := range list {
		fmt.Fprintf(&imports, "\t%q\n", "textkit/"+j.name)
		for _, in := range j.tries {
			fmt.Fprintf(&tries, "\ttry(%q, %s.Do, %q, %q)\n", j.name, j.name, in, j.right(in))
			if shared(i) {
				fmt.Fprintf(&tries, "\ttry(%q, commands[%q], %q, %q)\n", j.name, j.name, in, j.right(in))
			}
		}
	}
	write(filepath.Join(at, "hidden_test.go"), "package main\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n"+imports.String()+`)

func try(name string, f func(string) string, in, want string) {
	defer func() {
		if e := recover(); e != nil {
			fmt.Printf("BAD %s %q: %v\n", name, in, e)
		}
	}()
	if got := f(in); got != want {
		fmt.Printf("BAD %s %q gives %q and not %q\n", name, in, got, want)
	}
}

func TestHidden(t *testing.T) {
`+tries.String()+"\tfmt.Println(\"TRIED\")\n}\n")
	c := exec.Command("go", "test", "-count=1", "-run", "TestHidden", ".")
	c.Args = append(c.Args[:2], append([]string{"-v"}, c.Args[2:]...)...)
	c.Dir = at
	out, _ := c.CombinedOutput()
	if !strings.Contains(string(out), "TRIED") {
		Wrong("the project cannot be built: %.600s", out)
		return 0
	}
	bad := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		if l, ok := strings.CutPrefix(l, "BAD "); ok {
			name, _, _ := strings.Cut(l, " ")
			if !bad[name] {
				Wrong("%s", l)
			}
			bad[name] = true
		}
	}
	os.Remove(filepath.Join(at, "hidden_test.go"))
	c = exec.Command("go", "test", "./...")
	c.Dir = at
	if out, err := c.CombinedOutput(); err != nil {
		Wrong("the agents' own tests fail together: %.600s", out)
	}
	return len(list) - len(bad)
}

// peak is what was seen at most, or at least, while agents worked.
type peak struct {
	agents, claudes          int
	claudeMB, swarmMB, load  float64
	free, swap0, swap, stall float64
	each                     []float64 // MB of one Claude Code, with everybody at work
}

func memory(name string) float64 { // MB
	b, _ := os.ReadFile("/proc/meminfo")
	return Field(string(b), name) / 1024
}

// look measures Swarm and all programs it started.
func (p *peak) look(pid int) {
	parent := map[int]int{}
	dirs, _ := os.ReadDir("/proc")
	for _, d := range dirs {
		id, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("/proc", d.Name(), "stat"))
		end := strings.LastIndex(string(b), ")")
		if end < 0 {
			continue
		}
		parent[id], _ = strconv.Atoi(strings.Fields(string(b[end+1:]))[1])
	}
	count, mb := 0, 0.0
	for id, up := range parent {
		if up != pid {
			continue
		}
		if b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", id)); strings.Contains(string(b), "--include-partial-messages") {
			b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", id))
			count++
			mb += (Field(string(b), "Pss") + Field(string(b), "SwapPss")) / 1024
		}
	}
	if count > p.claudes {
		p.claudes = count
	}
	if mb > p.claudeMB {
		p.claudeMB, p.each = mb, []float64{mb / float64(count)}
	}
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	p.swarmMB = max(p.swarmMB, Field(string(b), "VmRSS")/1024)
	p.free = min(p.free, memory("MemAvailable"))
	p.swap = max(p.swap, memory("SwapTotal")-memory("SwapFree"))
	b, _ = os.ReadFile("/proc/loadavg")
	l, _ := strconv.ParseFloat(strings.Fields(string(b) + " 0")[0], 64)
	p.load = max(p.load, l)
	b, _ = os.ReadFile("/proc/pressure/memory")
	if _, full, ok := strings.Cut(string(b), "full avg10="); ok {
		v, _ := strconv.ParseFloat(strings.Fields(full)[0], 64)
		p.stall = max(p.stall, v)
	}
}

func main() {
	flag.Parse()
	os.Args = os.Args[:1]
	if *model == "" || *taskModel == "" || *n < 1 || *n > len(jobs) {
		fmt.Fprintf(os.Stderr, "name the models with -model and -task-model, and up to %d agents with -n\n", len(jobs))
		os.Exit(2)
	}
	Main(fmt.Sprintf("agents-%d", *n), Part{Name: "agents", Run: agents})
}

func agents() {
	list := jobs[:*n]
	home := project(list)
	s := &Swarm{Dir: Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--home", home}}
	s.Start()
	Must(s.C.CreateProject(bg, wire.Project{Name: "textkit", About: "Small functions on text, in Go", Folders: []string{filepath.Join(home, "code/textkit")}}))
	Must(0, s.C.Set(bg, "tasks", wire.Agent{Model: *taskModel, Effort: *taskEffort}))
	chat := Must(s.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Many", Model: *model, Effort: *effort})).ID
	fmt.Printf("%d agents; everything is in %s and %s\n", *n, home, s.Dir)

	p := &peak{free: math.Inf(1), swap0: memory("SwapTotal") - memory("SwapFree")}
	began := time.Now()
	Must(s.C.Send(bg, chat, "", fmt.Sprintf("In textkit, %d packages have a function that is not written yet. The comment above each says what it does. Write all of them, with tests: one task for each package, all at the same time.", *n)))
	why := ""
	quiet := 0
	var halted atomic.Bool
	said := time.Now()
	for quiet < 4 {
		time.Sleep(500 * time.Millisecond)
		p.look(s.Cmd.Process.Pid)
		all, _, err := s.C.Sessions(bg, 500)
		if err != nil {
			why = "Swarm does not answer: " + err.Error()
			break
		}
		busy, tasks, in := 0, 0, 0
		for _, x := range all {
			if x.Status == wire.Running {
				busy++
				if x.Kind == wire.Task {
					tasks++
				}
			}
			if x.Merged != "" {
				in++
			}
		}
		p.agents = max(p.agents, tasks)
		if quiet++; busy > 0 {
			quiet = 0
		}
		if time.Since(said) > 10*time.Second {
			said = time.Now()
			fmt.Printf("  %4.0f s: %2d agents work, %2d are in main, %4.1f GB of memory free, load %.0f\n", time.Since(began).Seconds(), tasks, in, memory("MemAvailable")/1024, p.load)
		}
		switch {
		case memory("MemAvailable") < *leave*1024:
			why = "the memory of this computer is nearly used up"
		case time.Since(began) > *limit:
			why = "it takes too long"
		default:
			for _, u := range Must(s.C.Usage(bg, "paid")) {
				if u.Group["paid"] == wire.Money {
					why = "steps cost money beyond the plan"
				}
			}
		}
		if why != "" {
			halted.Store(true)
			break
		}
	}
	if halted.Load() {
		Wrong("stopped, because %s", why)
	}
	took := time.Since(began)
	report(s, chat, p, took)
	s.End(syscall.SIGTERM)
	Number("right", float64(check(home, list)), 0)
	fmt.Println("kept:", home, s.Dir)
}

func report(s *Swarm, chat string, p *peak, took time.Duration) {
	all := Must(s.C.Tasks(bg, chat))
	var first, last []float64
	in, clashed, steps := 0, 0, 0
	var start int64 = math.MaxInt64
	for _, t := range all {
		start = min(start, t.Created)
	}
	for _, t := range all {
		if t.Merged != "" {
			in++
		} else {
			Wrong("%s is not in main: %s %s %s", t.Title, t.Status, t.Error, t.Waits)
		}
		last = append(last, float64(t.Updated-t.Created)/1000)
		steps += t.Steps
		did := Must(s.C.Steps(bg, t.ID, 0, 1000))
		if len(did) > 0 {
			first = append(first, float64(did[0].Ended-t.Created)/1000)
		}
		for _, m := range Must(s.C.Messages(bg, t.ID, 1, 1000)) {
			if m.Role == wire.Update {
				clashed++
			}
		}
	}
	if len(all) != *n {
		Wrong("the Orchestrator started %d tasks", len(all))
	}
	var cost, chatCost int64
	for _, u := range Must(s.C.Usage(bg, "kind")) {
		cost += u.Cost
		if u.Group["kind"] == wire.Chat {
			chatCost += u.Cost
		}
	}
	c := Must(s.C.Session(bg, chat))
	slices.Sort(first)
	slices.Sort(last)
	at := func(l []float64, part int) float64 {
		if len(l) == 0 {
			return 0
		}
		return l[(len(l)-1)*part/100]
	}
	Number("agents at once", float64(p.agents), 0)
	Number("in main", float64(in), 0)
	Number("all of it, s", took.Seconds(), 0)
	Number("an agent, middle, s", at(last, 50), 0)
	Number("an agent, longest, s", at(last, 100), 0)
	Number("first answer, middle, s", at(first, 50), 0)
	Number("first answer, longest, s", at(first, 100), 0)
	Number("work given back", float64(clashed), 0)
	Number("steps of an agent", float64(steps)/float64(max(1, len(all))), 0)
	Number("steps of the Orchestrator", float64(c.Steps), 0)
	Number("list price, $", float64(cost)/1e9, 0)
	Number("of it the Orchestrator, $", float64(chatCost)/1e9, 0)
	Number("Claude Codes at once", float64(p.claudes), 0)
	Number("their memory, MB", p.claudeMB, 0)
	Number("memory of one, MB", append(p.each, 0)[0], 0)
	Number("Swarm's memory, MB", p.swarmMB, 0)
	Number("memory free, least, MB", p.free, 0)
	Number("swap added, MB", p.swap-p.swap0, 0)
	Number("time all waited for memory, %", p.stall, 0)
	Number("load, most", p.load, 0)
	b, _ := json.MarshalIndent(all, "", " ")
	os.WriteFile(filepath.Join(s.Dir, "tasks.json"), b, 0o600)
}
