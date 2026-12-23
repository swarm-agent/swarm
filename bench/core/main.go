// Command core checks the storage and streaming core: is every byte right, and
// how fast is it. It uses Swarm only through its API, like any client.
//
// The agents run on a scripted model, not on an AI: it writes a known text at a
// known speed, so nothing here says anything about real models.
//
//	go run ./bench/core          every part, about a minute
//	go run ./bench/core crash    one part: speed, fast, one, rules, restarts or crash
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"swarm/client"
	scripted "swarm/internal/provider/script"
	"swarm/wire"
)

var bg = context.Background()

type result struct {
	Time    string             `json:"time"`
	Version string             `json:"version"`
	CPUs    int                `json:"cpus"`
	Pass    bool               `json:"pass"`
	Numbers map[string]float64 `json:"numbers"`
	Wrong   []string           `json:"wrong,omitempty"`
}

var (
	res   = result{Numbers: map[string]float64{}}
	resMu sync.Mutex
	bin   string
)

func wrong(f string, a ...any) {
	resMu.Lock()
	defer resMu.Unlock()
	if len(res.Wrong) < 30 {
		res.Wrong = append(res.Wrong, fmt.Sprintf(f, a...))
	}
}

// number notes a result. With a limit, being over it fails the benchmark.
func number(name string, v, limit float64) {
	v = float64(int(v*100+.5)) / 100
	res.Numbers[name] = v
	mark := ""
	if limit > 0 {
		mark = fmt.Sprintf("  (limit %g)", limit)
		if v > limit {
			wrong("%s is %g, over the limit of %g", name, v, limit)
		}
	}
	fmt.Printf("  %-34s %10g%s\n", name, v, mark)
}

var daemons sync.Map // every one that was started, so none outlives the benchmark

func must[T any](v T, err error) T {
	if err != nil {
		daemons.Range(func(d, _ any) bool { d.(*os.Process).Kill(); return true })
		fmt.Fprintln(os.Stderr, "benchmark could not run:", err)
		os.Exit(2)
	}
	return v
}

// swarm is one running daemon in its own folder.
type swarm struct {
	dir string
	cmd *exec.Cmd
	c   *client.Client
}

func begin() *swarm {
	s := &swarm{dir: must(os.MkdirTemp("", "swarm-bench"))}
	s.start()
	return s
}

func (s *swarm) start() {
	s.cmd = exec.Command(bin, "daemon", "--dir", s.dir, "--script-model")
	log := must(os.OpenFile(filepath.Join(s.dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600))
	defer log.Close()
	s.cmd.Stderr = log
	must(0, s.cmd.Start())
	daemons.Store(s.cmd.Process, nil)
	s.c = client.New(s.dir)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if _, err := s.c.Status(bg); err == nil {
			return
		} else if time.Now().After(end) {
			must(0, fmt.Errorf("Swarm did not start: %w", err))
		}
	}
}

func (s *swarm) end(sig syscall.Signal) { s.cmd.Process.Signal(sig); s.cmd.Wait() }

// finish stops Swarm and lets it check its own database.
func (s *swarm) finish() {
	s.end(syscall.SIGTERM)
	if out, err := exec.Command(bin, "check", "--dir", s.dir).CombinedOutput(); err != nil {
		wrong("swarm check: %s", strings.TrimSpace(string(out)))
	}
	if log, _ := os.ReadFile(filepath.Join(s.dir, "log")); strings.Contains(string(log), "constraint") || strings.Contains(string(log), "panic") {
		wrong("Swarm's log has errors: %.300s", log)
	}
	os.RemoveAll(s.dir)
}

func (s *swarm) proc(file string) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/%s", s.cmd.Process.Pid, file))
	return string(b)
}

func (s *swarm) cpu() float64 {
	st := s.proc("stat")
	f := strings.Fields(st[strings.LastIndex(st, ")")+1:])
	u, _ := strconv.Atoi(f[11])
	k, _ := strconv.Atoi(f[12])
	return float64(u+k) / 100
}

func field(text, name string) float64 {
	_, rest, _ := strings.Cut(text, name+":")
	v, _ := strconv.ParseFloat(strings.Fields(rest + " 0")[0], 64)
	return v
}

func p99(d []float64) float64 {
	if len(d) == 0 {
		return 1e9
	}
	slices.Sort(d)
	return d[len(d)*99/100]
}

func ms(t time.Time) float64 { return float64(time.Since(t).Microseconds()) / 1000 }

func each(n int, f func(i int)) {
	var wg sync.WaitGroup
	lanes := make(chan struct{}, 32)
	for i := range n {
		lanes <- struct{}{}
		wg.Go(func() { f(i); <-lanes })
	}
	wg.Wait()
}

func (s *swarm) sessions(n int, name, script string) []string {
	ids := make([]string, n)
	each(n, func(i int) {
		ids[i] = must(s.c.Create(bg, wire.NewSession{Key: fmt.Sprint(name, i), Title: fmt.Sprint(name, " ", i), Model: script})).ID
	})
	return ids
}

func (s *swarm) waitIdle(limit time.Duration) {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if st, err := s.c.Status(bg); err == nil && st.Running == 0 {
			return
		}
	}
	wrong("agents were still running after %v", limit)
}

// load runs agents at a speed, with one client watching everything, while a
// setting changes and a list of 500 sessions loads 20 times a second.
func load(name string, agents, rate, secs int, limits [6]float64) {
	fmt.Printf("%s: %d agents, %d tokens a second\n", name, agents, agents*rate)
	s := begin()
	defer s.finish()
	if agents > 1 {
		s.sessions(500-agents, "old", "script/tokens=20")
	}
	const steps = 4
	script := fmt.Sprintf("script/tokens=%d&think=%d&rate=%d&steps=%d", rate*secs/steps*3/4, rate*secs/steps/4, rate, steps)
	ids := s.sessions(agents, "agent", script)
	ctx, stop := context.WithCancel(bg)
	var wg sync.WaitGroup
	var delay, set, list []float64
	var got atomic.Int64
	wg.Go(func() {
		err := s.c.Follow(ctx, -1, "all", func(f wire.Frame, _ int64) error {
			if f.At > 0 {
				delay = append(delay, float64(time.Now().UnixMicro()-f.At)/1000)
			}
			for _, d := range f.Text {
				got.Add(int64(strings.Count(d.Text, " ")))
			}
			return nil
		})
		if ctx.Err() == nil {
			wrong("%s: the watching client lost its connection: %v", name, err)
		}
	})
	each(agents, func(i int) { must(s.c.Send(bg, ids[i], "go", fmt.Sprint("a", i))) })
	probe := func(into *[]float64, f func(i int) error) {
		wg.Go(func() {
			for i := 0; ctx.Err() == nil; i++ {
				t := time.Now()
				if err := f(i); err != nil {
					wrong("%s: %v", name, err)
				}
				*into = append(*into, ms(t))
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
	probe(&set, func(i int) error { return s.c.Set(bg, "theme", i) })
	probe(&list, func(int) error { _, _, err := s.c.Sessions(bg, 500); return err })
	c0, w0, t0, g0 := s.cpu(), field(s.proc("io"), "write_bytes"), time.Now(), got.Load()
	time.Sleep(time.Duration(secs)*time.Second - 700*time.Millisecond)
	took := time.Since(t0).Seconds()
	cpu, wrote, rate2 := (s.cpu()-c0)/took, (field(s.proc("io"), "write_bytes")-w0)/took/1e6, float64(got.Load()-g0)/took
	mem := field(s.proc("status"), "RssAnon") / 1000
	s.waitIdle(5 * time.Second)
	time.Sleep(50 * time.Millisecond)
	stop()
	wg.Wait()
	number(name+" tokens/s seen", rate2, 0)
	if rate2 < float64(agents*rate)*.95 {
		wrong("%s: only %.0f of %d tokens a second arrived", name, rate2, agents*rate)
	}
	number(name+" cpu cores", cpu, limits[0])
	number(name+" memory MB", mem, limits[1])
	number(name+" disk MB/s", wrote, limits[2])
	number(name+" text to client p99 ms", p99(delay), limits[3])
	number(name+" setting p99 ms", p99(set), limits[4])
	number(name+" list of 500 p99 ms", p99(list), limits[5])
	each(agents, func(i int) { verify(s, ids[i], script, []string{fmt.Sprint("a", i)}) })
	u := must(s.c.Usage(bg, ""))
	if want := int64(agents * steps); len(u) != 1 || u[0].Steps != want || u[0].Output != int64(agents*(rate*secs/steps*3/4+rate*secs/steps/4)*steps) {
		wrong("%s: usage does not add up: %+v", name, u)
	}
}

type text struct{ text, think string }

// verify replays a session from what the script must have written: every
// message once, in order, right to the last byte.
func verify(s *swarm, id, script string, sent []string) map[int]text {
	p := must(scripted.Parse(script))
	ses := must(s.c.Session(bg, id))
	var all []wire.Message
	for {
		page := must(s.c.Messages(bg, id, len(all), 1000))
		all = append(all, page...)
		if len(page) < 1000 {
			break
		}
	}
	if ses.Status != wire.Idle || ses.Messages != len(all) {
		wrong("session %s is %s with %d messages, has %d", id, ses.Status, ses.Messages, len(all))
	}
	out := map[int]text{}
	for i, m := range all {
		if m.N != i+1 {
			wrong("session %s: message %d has number %d", id, i+1, m.N)
		}
		out[m.N] = text{m.Text, m.Think}
	}
	slices.SortFunc(all, func(a, b wire.Message) int {
		if a.Step != b.Step {
			return a.Step - b.Step
		}
		return a.N - b.N
	})
	left, to, k, done := slices.Clone(sent), "", 0, 0
	for _, m := range all {
		if m.Role == "user" {
			i := slices.Index(left, m.Text)
			if i < 0 {
				wrong("session %s: message %q is there twice or was never sent", id, m.Text)
				continue
			}
			left, to, k = slices.Delete(left, i, i+1), m.Text, 0
			continue
		}
		k++
		done++
		if m.Step != done || m.Cut || m.Text != scripted.Text(to, k, p.Tokens, false) || m.Think != scripted.Text(to, k, p.Think, true) {
			wrong("session %s step %d (try %d) is not what the script wrote", id, m.Step, m.Try)
		}
	}
	if len(left) > 0 {
		wrong("session %s lost %d messages", id, len(left))
	}
	if len(sent) > 0 && k != p.Steps || ses.Steps != done {
		wrong("session %s ended at step %d of %d", id, k, p.Steps)
	}
	return out
}

// watcher is a client that keeps its own copy, as an app does.
type watcher struct {
	kind   string
	only   string // sessions whose live text it gets
	last   int64
	seen   atomic.Int64 // last, for the benchmark to look at
	joins  int
	fetch  int
	live   map[string]*[3]string // step and try, text, thinking
	msgs   map[string]map[int]text
	status map[string]string
	theme  string
	freeze atomic.Bool
}

func at(step, try int) string { return fmt.Sprint(step, ".", try) }

func (w *watcher) apply(c *client.Client, f wire.Frame) error {
	if w.freeze.CompareAndSwap(true, false) {
		time.Sleep(6 * time.Second)
	}
	if f.Reset {
		wrong("client that %s was told to start over", w.kind)
	}
	for _, d := range f.Text {
		l := w.live[d.Session]
		if l == nil || l[0] != at(d.Step, d.Try) {
			l = &[3]string{at(d.Step, d.Try)}
			w.live[d.Session] = l
		}
		p := &l[1]
		if d.Think {
			p = &l[2]
		}
		if d.Off > len(*p) {
			wrong("client that %s got text with a hole in it", w.kind)
			return errors.New("hole")
		}
		*p = (*p)[:d.Off] + d.Text
	}
	for _, e := range f.Events {
		if e.Seq != w.last+1 {
			wrong("client that %s got change %d after %d", w.kind, e.Seq, w.last)
		}
		switch {
		case e.Session != nil:
			w.status[e.Session.ID] = e.Session.Status
		case e.Setting != nil:
			w.theme = string(e.Setting.Value)
		case e.Message != nil:
			m := e.Message
			var t text
			if l := w.live[m.Session]; m.Role == "assistant" && l != nil && l[0] == at(m.Step, m.Try) && len(l[1]) == m.TextBytes && len(l[2]) == m.ThinkBytes {
				t = text{l[1], l[2]}
			} else {
				w.fetch++
				got, err := c.Messages(bg, m.Session, m.N-1, 1)
				if err != nil || len(got) != 1 {
					return errors.New("fetch")
				}
				t = text{got[0].Text, got[0].Think}
			}
			if w.msgs[m.Session] == nil {
				w.msgs[m.Session] = map[int]text{}
			}
			w.msgs[m.Session][m.N] = t
		}
		w.last = e.Seq
		w.seen.Store(e.Seq)
	}
	return nil
}

func (w *watcher) follow(ctx context.Context, c *client.Client, cut time.Duration) {
	for ctx.Err() == nil {
		one, stop := context.WithCancel(ctx)
		if cut > 0 {
			time.AfterFunc(cut, stop)
		}
		w.joins++
		c.Follow(one, w.last, w.only, func(f wire.Frame, _ int64) error { return w.apply(c, f) })
		stop()
		time.Sleep(20 * time.Millisecond)
	}
}

// crash runs 300 agents with 20 clients, keeps sending messages, and kills
// Swarm again and again. Afterwards nothing may be missing, wrong or doubled.
func crash() {
	const agents, clients, script = 300, 20, "script/tokens=20&think=6&rate=30&steps=6&redo=3"
	fmt.Printf("crash: %d agents, %d clients, Swarm killed 4 times and restarted once\n", agents, clients)
	s := begin()
	ids := s.sessions(agents, "agent", script)
	var sentMu sync.Mutex
	sent := map[string][]string{}
	send := func(id, words string) {
		// No answer means nobody knows, so send it again with the same key.
		for {
			_, err := s.c.Send(bg, id, words, words)
			var no *client.Refused
			if err == nil {
				break
			} else if errors.As(err, &no) {
				wrong("send: %v", err)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		sentMu.Lock()
		sent[id] = append(sent[id], words)
		sentMu.Unlock()
	}
	ctx, stop := context.WithCancel(bg)
	ws := make([]*watcher, clients)
	var following, sending sync.WaitGroup
	for i := range ws {
		w := &watcher{kind: "stays", only: "all", live: map[string]*[3]string{}, msgs: map[string]map[int]text{}, status: map[string]string{}}
		var cut, late time.Duration
		switch {
		case i < 5:
			w.kind, cut = "drops out", time.Duration(300+170*i)*time.Millisecond
		case i == 5:
			w.kind, late = "joins late", 4*time.Second
		case i == 6:
			w.kind = "freezes"
			time.AfterFunc(time.Second, func() { w.freeze.Store(true) })
		case i == 7:
			w.kind, w.only = "watches no text", "none"
		case i < 10:
			w.kind, w.only = "watches two sessions", ids[i]+","+ids[i*20]
		}
		ws[i] = w
		own := client.New(s.dir) // like another program
		following.Go(func() { time.Sleep(late); w.follow(ctx, own, cut) })
	}
	each(agents, func(i int) { send(ids[i], fmt.Sprint("a", i)) })
	more := time.Now().Add(6 * time.Second)
	for l := range 8 { // people who keep writing, also to agents that are busy
		sending.Go(func() {
			for i := 0; time.Now().Before(more); i++ {
				send(ids[rand.IntN(agents)], fmt.Sprintf("b%d.%d", l, i))
				time.Sleep(15 * time.Millisecond)
			}
		})
	}
	theme := ""
	sending.Go(func() {
		for i := 0; time.Now().Before(more); i++ {
			if s.c.Set(bg, "theme", i) == nil {
				theme = fmt.Sprint(i)
			}
			time.Sleep(30 * time.Millisecond)
		}
		for s.c.Set(bg, "theme", "last") != nil {
			time.Sleep(10 * time.Millisecond)
		}
		theme = `"last"`
	})
	var down []float64
	for _, sig := range []syscall.Signal{syscall.SIGKILL, syscall.SIGKILL, syscall.SIGTERM, syscall.SIGKILL, syscall.SIGKILL} {
		time.Sleep(time.Duration(700+rand.IntN(600)) * time.Millisecond)
		s.end(sig)
		t := time.Now()
		again := exec.Command(bin, "daemon", "--dir", s.dir, "--script-model")
		log := must(os.OpenFile(filepath.Join(s.dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600))
		again.Stderr = log
		must(0, again.Start())
		log.Close()
		s.cmd = again
		for {
			if _, err := s.c.Status(bg); err == nil {
				break
			}
			if time.Since(t) > 10*time.Second {
				must(0, errors.New("Swarm did not come back"))
			}
			time.Sleep(2 * time.Millisecond)
		}
		down = append(down, ms(t))
	}
	sending.Wait()
	s.waitIdle(25 * time.Second)
	head := must(s.c.Status(bg)).Seq
	still := time.Now()
	for behind := true; behind && ms(still) < 20000; time.Sleep(20 * time.Millisecond) {
		behind = false
		for _, w := range ws {
			behind = behind || w.seen.Load() < head
		}
	}
	caughtUp := ms(still)
	stop()
	following.Wait()

	truth := make([]map[int]text, agents)
	each(agents, func(i int) { truth[i] = verify(s, ids[i], script, sent[ids[i]]) })
	joins, messages := 0, 0
	for i := range truth {
		messages += len(truth[i])
	}
	for _, w := range ws {
		joins += w.joins
		if w.last != head || w.theme != theme {
			wrong("client that %s ended at change %d of %d, setting %s not %s", w.kind, w.last, head, w.theme, theme)
		}
		bad := 0
		for i, id := range ids {
			if w.status[id] != wire.Idle || len(w.msgs[id]) != len(truth[i]) {
				bad++
				continue
			}
			for n, t := range truth[i] {
				if w.msgs[id][n] != t {
					bad++
					break
				}
			}
		}
		if bad > 0 {
			wrong("client that %s has %d of %d sessions wrong", w.kind, bad, agents)
		}
	}
	number("crash messages checked", float64(messages), 0)
	number("crash changes checked", float64(head), 0)
	number("crash client connections", float64(joins), 0)
	number("crash slowest start ms", slices.Max(down), 1000)
	number("crash last client caught up ms", caughtUp, 5000)
	s.finish()
}

// rules checks what must happen when things go differently.
func rules() {
	fmt.Println("rules: stop, failure, a full disk, messages while busy, repeats, clients that are lost")
	s := begin()
	defer s.finish()
	wait := func(id string, want string) wire.Session {
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if ses := must(s.c.Session(bg, id)); ses.Status == want || time.Now().After(end) {
				if ses.Status != want {
					wrong("rules: session is %s, not %s", ses.Status, want)
				}
				return ses
			}
		}
	}
	// Stopping keeps the text so far, and the next message carries on.
	const slow = "script/tokens=200&rate=100&steps=1"
	id := s.sessions(1, "stop", slow)[0]
	must(s.c.Send(bg, id, "", "x"))
	time.Sleep(300 * time.Millisecond)
	if ses := must(s.c.Stop(bg, id)); ses.Status != wire.Stopped {
		wrong("rules: stopped session is %s", ses.Status)
	}
	m := must(s.c.Messages(bg, id, 0, 10))
	if full := scripted.Text("x", 1, 200, false); len(m) != 2 || !m[1].Cut || len(m[1].Text) < 50 || !strings.HasPrefix(full, m[1].Text) || m[1].Text == full {
		wrong("rules: stopping did not keep the text so far")
	}
	must(s.c.Send(bg, id, "", "y"))
	wait(id, wire.Idle)
	if m = must(s.c.Messages(bg, id, 3, 10)); len(m) != 1 || m[0].Text != scripted.Text("y", 1, 200, false) {
		wrong("rules: the session did not carry on after a stop")
	}
	// A failure is kept with its reason, and the next message tries again.
	id = s.sessions(1, "fail", "script/tokens=20&rate=200&steps=2&fail=2")[0]
	must(s.c.Send(bg, id, "", "x"))
	if ses := wait(id, wire.Failed); ses.Error == "" || ses.Steps != 2 {
		wrong("rules: a failure was not recorded: %+v", ses)
	}
	// A message to a busy agent waits for its next step.
	id = s.sessions(1, "busy", "script/tokens=20&rate=100&steps=1")[0]
	must(s.c.Send(bg, id, "", "x"))
	time.Sleep(60 * time.Millisecond)
	must(s.c.Send(bg, id, "", "y"))
	wait(id, wire.Idle)
	verify(s, id, "script/tokens=20&rate=100&steps=1", []string{"x", "y"})
	// The same key twice is one session and one message.
	a, b := must(s.c.Create(bg, wire.NewSession{Key: "same", Model: slow})), must(s.c.Create(bg, wire.NewSession{Key: "same", Model: slow}))
	if a.ID != b.ID {
		wrong("rules: one key made two sessions")
	}
	// What Swarm refuses.
	var no *client.Refused
	if _, err := s.c.Create(bg, wire.NewSession{Model: "nobody/x"}); !errors.As(err, &no) || no.Code != 400 {
		wrong("rules: an unknown model was not refused: %v", err)
	}
	if _, err := s.c.Send(bg, "nobody", "", "x"); !errors.As(err, &no) || no.Code != 404 {
		wrong("rules: an unknown session was not refused: %v", err)
	}
	// A disk that refuses writes for a while loses nothing.
	const script = "script/tokens=30&rate=60&steps=3"
	disk := s.sessions(20, "disk", script)
	each(20, func(i int) { must(s.c.Send(bg, disk[i], "", "d")) })
	limit := func(to string) {
		if out, err := exec.Command("prlimit", "--pid", fmt.Sprint(s.cmd.Process.Pid), "--fsize="+to+":").CombinedOutput(); err != nil {
			wrong("rules: prlimit: %s", out)
		}
	}
	time.Sleep(200 * time.Millisecond)
	limit("0")
	time.Sleep(1200 * time.Millisecond)
	if s.c.Set(bg, "full", true) == nil {
		wrong("rules: Swarm said a change was saved while the disk refused it")
	}
	limit("unlimited")
	for _, id := range disk {
		wait(id, wire.Idle)
		verify(s, id, script, []string{"d"})
	}
	// A client from another database is told to start over.
	ctx, stop := context.WithTimeout(bg, 3*time.Second)
	defer stop()
	reset := false
	s.c.Follow(ctx, 1<<40, "all", func(f wire.Frame, id int64) error {
		reset = f.Reset && id == must(s.c.Status(bg)).Seq
		return errors.New("seen")
	})
	if !reset {
		wrong("rules: a client with an unknown number was not told to start over")
	}
	// Two Swarms never share a folder.
	if out, err := exec.Command(bin, "daemon", "--dir", s.dir).CombinedOutput(); err == nil || !strings.Contains(string(out), "already") {
		wrong("rules: a second Swarm started in the same folder")
	}
	if fi := must(os.Stat(client.Socket(s.dir))); fi.Mode().Perm()&0o077 != 0 {
		wrong("rules: other users can open the socket")
	}
}

// restarts checks half-written text and shutdown, where a clean finish cannot
// hide a mistake.
func restarts() {
	fmt.Println("restarts: half-written text through a crash, stop and shutdown while things go wrong")
	s := begin()
	defer s.finish()
	// One long answer beside many agents whose steps end all the time.
	const long, late = "script/tokens=100000&rate=200&wait=1000", "script/tokens=30&rate=100&wait=3000"
	churn := s.sessions(200, "churn", "script/tokens=5&rate=20&steps=100000")
	slow := s.sessions(100, "slow", long)
	ids := slices.Concat(churn, slow)
	each(len(ids), func(i int) { must(s.c.Send(bg, ids[i], "", "x")) })
	var seen atomic.Int64
	ctx, stop := context.WithCancel(bg)
	go s.c.Follow(ctx, -1, slow[0], func(f wire.Frame, _ int64) error {
		for _, d := range f.Text {
			seen.Store(int64(d.Off + len(d.Text)))
		}
		return nil
	})
	for _, sig := range []syscall.Signal{syscall.SIGKILL, syscall.SIGTERM} {
		time.Sleep(2500 * time.Millisecond)
		before := seen.Load()
		s.end(sig)
		have := s.saved(slow[0])
		number(fmt.Sprintf("text lost by %v, ms", sig), max(0, float64(before-have)/float64(len(scripted.Token("x", 1, 1000, false)))/200*1000), 500)
		s.start()
		// A client that is there from the first moment sees all the old text.
		got := map[string]bool{}
		one, end := context.WithTimeout(bg, 2*time.Second)
		s.c.Follow(one, -1, strings.Join(slow, ","), func(f wire.Frame, _ int64) error {
			for _, d := range f.Text {
				if d.Off == 0 && len(d.Text) > 100 {
					got[d.Session] = true
				}
			}
			return errors.New("first update seen")
		})
		end()
		if len(got) < len(slow) {
			wrong("restarts: a client that joined at once saw the text of %d of %d agents", len(got), len(slow))
		}
		seen.Store(0)
		go s.c.Follow(ctx, -1, slow[0], func(f wire.Frame, _ int64) error {
			for _, d := range f.Text {
				seen.Store(int64(d.Off + len(d.Text)))
			}
			return nil
		})
	}
	stop()
	each(len(ids), func(i int) { must(s.c.Stop(bg, ids[i])) })

	// Stopping before the new try has a word keeps the old text.
	id := s.sessions(1, "late", late)[0]
	must(s.c.Send(bg, id, "", "x"))
	time.Sleep(3150 * time.Millisecond)
	s.end(syscall.SIGTERM)
	s.start()
	must(s.c.Stop(bg, id))
	if m := must(s.c.Messages(bg, id, 1, 10)); len(m) != 1 || !m[0].Cut || m[0].Text == "" || !strings.HasPrefix(scripted.Text("x", 1, 30, false), m[0].Text) {
		wrong("restarts: stopping right after a restart lost the text: %+v", m)
	}
	// A message sent while a step fails is still answered.
	id = s.sessions(1, "fails", "script/tokens=20&rate=100&fail=1")[0]
	must(s.c.Send(bg, id, "", "x"))
	time.Sleep(30 * time.Millisecond)
	must(s.c.Send(bg, id, "", "y"))
	time.Sleep(600 * time.Millisecond)
	if ses := must(s.c.Session(bg, id)); ses.Status != wire.Failed || ses.Steps != 2 {
		wrong("restarts: a message sent while a step failed was not tried: %+v", ses)
	}
	// Swarm can be stopped while the disk refuses writes, and carries on after.
	const script = "script/tokens=30&rate=60&steps=2"
	disk := s.sessions(20, "disk", script)
	each(20, func(i int) { must(s.c.Send(bg, disk[i], "", "d")) })
	time.Sleep(200 * time.Millisecond)
	exec.Command("prlimit", "--pid", fmt.Sprint(s.cmd.Process.Pid), "--fsize=0:").Run()
	time.Sleep(500 * time.Millisecond)
	kill := time.AfterFunc(8*time.Second, func() { s.cmd.Process.Kill() })
	t := time.Now()
	s.end(syscall.SIGTERM)
	kill.Stop()
	number("stop with a full disk, ms", ms(t), 4000)
	s.start()
	for _, id := range disk {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && must(s.c.Session(bg, id)).Status != wire.Idle; {
			time.Sleep(10 * time.Millisecond)
		}
		verify(s, id, script, []string{"d"})
	}
}

// saved is how much of a session's half-written text a new start would find.
func (s *swarm) saved(id string) (n int64) {
	s.start()
	defer func() { s.end(syscall.SIGKILL) }()
	ctx, stop := context.WithTimeout(bg, time.Second)
	defer stop()
	s.c.Follow(ctx, -1, id, func(f wire.Frame, _ int64) error {
		for _, d := range f.Text {
			n = max(n, int64(d.Off+len(d.Text)))
		}
		return errors.New("seen")
	})
	return n
}

func main() {
	part := ""
	if len(os.Args) > 1 {
		part = os.Args[1]
	}
	tmp := must(os.MkdirTemp("", "swarm-bin"))
	defer os.RemoveAll(tmp)
	bin = filepath.Join(tmp, "swarm")
	if out, err := exec.Command("go", "build", "-trimpath", "-o", bin, "./cmd/swarm").CombinedOutput(); err != nil {
		must(0, fmt.Errorf("build: %s", out))
	}
	rev, _ := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	res.Version = strings.TrimSpace(string(rev))
	if out, _ := exec.Command("git", "status", "--porcelain", "--", ".", ":!bench/results").Output(); len(out) > 0 {
		res.Version += "+changes"
	}
	res.Time, res.CPUs = time.Now().Format(time.RFC3339), runtime.NumCPU()
	parts := []struct {
		name string
		run  func()
	}{
		// limits: cpu cores, memory MB, disk MB/s, text ms, setting ms, list ms
		{"speed", func() { load("speed", 300, 17, 8, [6]float64{0.5, 100, 5, 25, 50, 50}) }},
		{"fast", func() { load("fast", 300, 100, 6, [6]float64{0.8, 100, 15, 40, 100, 50}) }},
		{"one", func() { load("one", 1, 5000, 5, [6]float64{0.3, 60, 5, 25, 50, 50}) }},
		{"rules", rules},
		{"restarts", restarts},
		{"crash", crash},
	}
	for _, p := range parts {
		if part == "" || part == p.name {
			p.run()
		}
	}
	res.Pass = len(res.Wrong) == 0
	for _, w := range res.Wrong {
		fmt.Println("WRONG:", w)
	}
	if part == "" {
		f := must(os.OpenFile("bench/results/core.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644))
		json.NewEncoder(f).Encode(res)
		f.Close()
	}
	if !res.Pass {
		fmt.Println("FAIL")
		os.Exit(1)
	}
	fmt.Println("PASS")
}
