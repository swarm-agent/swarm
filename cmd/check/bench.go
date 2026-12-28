package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"swarm/bench/kit"
)

type benchmark struct {
	name  string
	kit   bool // it leaves its result in a file
	parts bool // it has parts that can run by themselves
}

// benches use no plan. Those with long parts come first, so that nothing has to wait for them.
var benches = []benchmark{{"merge", true, true}, {"work", true, true}, {"core", true, true}, {"chat", true, true}, {"usage", true, true}, {"permit", true, true}, {"services", true, true}, {"voice", true, true},
	{"finished", true, true}, {"app", true, false}, {"claudecode", false, false}}

// others in the folder bench: two are no benchmarks, and three use the plan of the person.
var others = []string{"kit", "results", "orchestrator", "agents", "provider"}

// known makes sure that no benchmark is left out without a word.
func (c *check) known() error {
	list, err := os.ReadDir(filepath.Join(c.src, "bench"))
	if err != nil {
		return fmt.Errorf("the commit has no benchmarks: %w", err)
	}
	there := map[string]bool{}
	for _, d := range list {
		there[d.Name()] = true
		if d.IsDir() && !slices.Contains(others, d.Name()) && !slices.ContainsFunc(benches, func(b benchmark) bool { return b.name == d.Name() }) {
			return fmt.Errorf("cmd/check does not know bench/%s: add it to one of the lists in cmd/check/bench.go", d.Name())
		}
	}
	for _, b := range benches {
		if !there[b.name] {
			return fmt.Errorf("the commit has no bench/%s", b.name)
		}
	}
	return nil
}

// job is a part of a benchmark, or all of one that has no parts.
type job struct {
	benchmark
	part string
	n    int
}

func (j job) String() string { return strings.TrimSpace("bench/" + j.name + " " + j.part) }

// jobs asks the benchmarks which parts they have, so that no part can be left out.
func (c *check) jobs(ctx context.Context, env []string) (list []job, err error) {
	for _, b := range benches {
		parts := []string{""}
		if b.parts {
			cmd := exec.CommandContext(ctx, c.bin(b))
			cmd.Dir, cmd.Env = c.src, append(slices.Clone(env), kit.Lists+"=1", "TMPDIR="+c.dir)
			out, err := cmd.Output()
			if parts = strings.Fields(string(out)); err != nil || len(parts) == 0 {
				return nil, fmt.Errorf("bench/%s does not say which parts it has: %v", b.name, err)
			}
		}
		for _, p := range parts {
			list = append(list, job{b, p, len(list)})
		}
	}
	return list, nil
}

func (c *check) bin(b benchmark) string { return filepath.Join(c.out, "bin", b.name) }

// late is a job that failed only on time or processor use.
type late struct {
	job
	why string
}

// bench runs a job, and gives it back if it was only too slow or used too much of the processors.
func (c *check) bench(ctx context.Context, t *turn, j job, env []string) *late {
	wrong, slow := c.once(ctx, t, j, j.String(), env)
	if ctx.Err() != nil {
		return nil
	}
	if len(wrong) == 0 {
		c.good(j.String())
		return nil
	}
	if !slow {
		c.wrong("%s: %s", j, short(wrong))
		return nil
	}
	return &late{j, short(wrong)}
}

// repeat runs one that was late once more, when all the others have ended.
func (c *check) repeat(ctx context.Context, l late, env []string) {
	busy := othersBusy()
	say("%s failed only on time or processor use, so it runs once more; other programs keep %d%% of the processors busy", l.job, busy)
	wrong, slow := c.once(ctx, newGate(1, 1).begin(), l.job, l.String()+", again", env)
	switch {
	case ctx.Err() != nil:
	case len(wrong) == 0:
		c.good(l.String())
		c.note("%s failed once only on time or processor use, and was good when it was repeated: %s", l.job, l.why)
	case slow:
		c.wrong("%s fails only on time or processor use, twice: %s; and again: %s (other programs kept %d%% of the processors busy just before)", l.job, l.why, short(wrong), busy)
	default:
		c.wrong("%s: %s; before that it failed only on time or processor use: %s", l.job, short(wrong), l.why)
	}
}

// once runs a job, and gives what was wrong and whether that was only time or processor use.
func (c *check) once(ctx context.Context, t *turn, j job, title string, env []string) (wrong []string, late bool) {
	defer t.end()
	if ctx.Err() != nil {
		return nil, false
	}
	// Its own folder and home, so that what it leaves running can be told from the others.
	dir := filepath.Join(c.dir, fmt.Sprint("b", j.n))
	defer os.RemoveAll(dir)
	defer sweep(dir)
	if err := errors.Join(os.Mkdir(dir, 0o700), os.Mkdir(filepath.Join(dir, "home"), 0o700)); err != nil {
		return []string{err.Error()}, false
	}
	file, socket := filepath.Join(dir, "result"), filepath.Join(dir, "gate")
	env = append(slices.Clone(env), "TMPDIR="+dir, "HOME="+filepath.Join(dir, "home"), kit.Tests+"="+c.swarm(), kit.Results+"="+file, kit.Gate+"="+socket)
	args := []string{c.bin(j.benchmark)}
	if j.part != "" && j.name != "permit" { // which has only one that is free, and takes the name of a model
		args = append(args, j.part)
	}
	stop, err := t.listen(socket)
	if err != nil {
		return []string{err.Error()}, false
	}
	defer stop()
	r := c.run(ctx, title, t.over(8*time.Minute), env, c.src, args...)
	if ctx.Err() != nil {
		return nil, false
	}
	t.end()
	if t.alone > 0 {
		c.measured += t.alone
		say("%-26s %6.1f s  of its time it was alone", title, t.alone.Seconds())
	}
	for l := range strings.Lines(r.text) {
		if strings.Contains(l, "(not checked: ") {
			c.note("%s: %s", j, strings.TrimSpace(l))
		}
	}
	if r.failed != "" || r.code > 1 {
		return []string{r.why(lastLines)}, false
	}
	if !j.kit {
		return spoken(r)
	}
	line, _ := os.ReadFile(file)
	var res result
	if json.Unmarshal(line, &res) != nil {
		return []string{"it left no result: " + r.why(lastLines)}, false
	}
	if res.Version == "" || !strings.HasPrefix(c.commit, res.Version) {
		return []string{fmt.Sprintf("it tested %q, not this commit", res.Version)}, false
	}
	if res.Pass != (r.code == 0) || res.Pass != (len(res.Wrong) == 0) {
		return []string{fmt.Sprintf("its result does not fit its exit code %d: %s", r.code, line)}, false
	}
	return res.Wrong, res.late()
}

// result is what bench/kit writes.
type result struct {
	Version string
	Pass    bool
	Numbers map[string]float64
	Wrong   []string
}

var (
	over = regexp.MustCompile(`^(.+) is ([0-9.e+]+), over the limit of [0-9.e+]+$`)
	// A number says its unit at the end of its name. Text that a crash lost is given in ms too,
	// but it is lost, not late.
	unit = regexp.MustCompile(`(, m?s| p99 ms| ms| cpu cores)$`)
	lost = regexp.MustCompile(`^text lost `)
	slow = regexp.MustCompile(`^[a-z]+: only [0-9]+ of [0-9]+ tokens a second arrived$`)
)

// most is how many mistakes bench/kit writes down. There can be others then.
const most = 30

// late says whether nothing but time or processor use was wrong. What is not known for sure is
// something else.
func (r result) late() bool {
	return len(r.Wrong) > 0 && len(r.Wrong) < most && !slices.ContainsFunc(r.Wrong, func(w string) bool {
		if slow.MatchString(w) {
			return false
		}
		m := over.FindStringSubmatch(w)
		if m == nil || !unit.MatchString(m[1]) || lost.MatchString(m[1]) {
			return true
		}
		v, err := strconv.ParseFloat(m[2], 64)
		n, ok := r.Numbers[m[1]]
		return err != nil || !ok || n != v || v >= 1e9 // which is what kit.P99 gives when nothing was measured
	})
}

var closed = regexp.MustCompile(`^WRONG closed +ended in [0-9]{4,} ms after 1 request$`)

// spoken reads the result of a benchmark that only prints it, which is bench/claudecode.
func spoken(r ran) (wrong []string, late bool) {
	good := 0
	late = true
	for l := range strings.Lines(r.text) {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "WRONG ") {
			wrong = append(wrong, l)
			late = late && closed.MatchString(l)
		} else if strings.HasPrefix(l, "ok ") {
			good++
		}
	}
	if (r.code == 0) != (len(wrong) == 0) || good == 0 {
		return []string{"its result is not clear: " + r.why(lastLines)}, false
	}
	return wrong, late && len(wrong) > 0
}

// short is a list for the result: the first few, each in one line.
func short(list []string) string {
	var s []string
	for i, w := range list {
		if i == 4 {
			s = append(s, fmt.Sprintf("and %d more", len(list)-i))
			break
		}
		if !strings.HasPrefix(w, "\n") {
			w = strings.Join(strings.Fields(w), " ")
			if len(w) > 400 {
				w = strings.ToValidUTF8(w[:400], "") + "…"
			}
		}
		s = append(s, w)
	}
	return strings.Join(s, "; ")
}

// othersBusy is how much of the processors is in use while this program does nothing, in percent.
func othersBusy() int {
	idle0, all0 := processors()
	time.Sleep(time.Second)
	idle, all := processors()
	return int(100 - 100*(idle-idle0)/max(1, all-all0))
}

func processors() (idle, all float64) {
	b, _ := os.ReadFile("/proc/stat")
	line, _, _ := strings.Cut(string(b), "\n")
	for i, f := range strings.Fields(line) {
		n, _ := strconv.ParseFloat(f, 64)
		if i > 0 && i < 9 { // what follows is counted before already
			all += n
		}
		if i == 4 || i == 5 {
			idle += n
		}
	}
	return
}
