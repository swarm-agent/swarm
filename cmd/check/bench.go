package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type benchmark struct {
	name string
	kit  bool // it leaves its result in bench/results
}

// benches use no plan. Each runs alone: all but bench/app have limits on time, and the window
// of that one comes up late on a busy computer.
var benches = []benchmark{{"permit", true}, {"claudecode", false}, {"app", true}, {"usage", true}, {"chat", true}, {"merge", true}, {"core", true}, {"work", true}}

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

// bench runs a benchmark, and once more if it was only too slow or used too much of the processors.
func (c *check) bench(ctx context.Context, b benchmark, env []string) {
	busy := othersBusy()
	wrong, late := c.once(ctx, b, b.name, env)
	if ctx.Err() != nil || len(wrong) == 0 {
		return
	}
	first := fmt.Sprintf("%s (other programs kept %d%% of the processors busy just before)", short(wrong), busy)
	if !late {
		c.wrong("bench/%s: %s", b.name, short(wrong))
		return
	}
	say("bench/%s failed only on time or processor use, so it runs once more", b.name)
	busy = othersBusy()
	wrong, late = c.once(ctx, b, b.name+", again", env)
	switch {
	case ctx.Err() != nil:
	case len(wrong) == 0:
		c.note("bench/%s failed once only on time or processor use, and was good when it was repeated: %s", b.name, first)
	case late:
		c.wrong("bench/%s fails only on time or processor use, twice: %s; and again: %s (%d%% busy)", b.name, first, short(wrong), busy)
	default:
		c.wrong("bench/%s: %s; before that it failed only on time or processor use: %s", b.name, short(wrong), first)
	}
}

// once runs a benchmark, and gives what was wrong and whether that was only time or processor use.
func (c *check) once(ctx context.Context, b benchmark, title string, env []string) (wrong []string, late bool) {
	file := filepath.Join(c.src, "bench", "results", b.name+".jsonl")
	before, _ := os.ReadFile(file)
	r := c.run(ctx, "bench/"+title, 8*time.Minute, env, c.src, filepath.Join(c.dir, "bin", b.name))
	defer sweep(c.dir)
	if ctx.Err() != nil {
		return nil, false
	}
	for l := range strings.Lines(r.text) {
		if strings.Contains(l, "(not checked: ") {
			c.note("bench/%s: %s", b.name, strings.TrimSpace(l))
		}
	}
	if r.failed != "" || r.code > 1 {
		return []string{r.why(lastLines)}, false
	}
	if !b.kit {
		return spoken(r)
	}
	after, _ := os.ReadFile(file)
	line, ok := bytes.CutPrefix(after, before)
	var res result
	if !ok || json.Unmarshal(line, &res) != nil {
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
