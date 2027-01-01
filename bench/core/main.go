// Command core checks the storage and streaming core: is every byte right, and
// how fast is it. It uses Swarm only through its API, like any client.
//
// The agents run on a scripted model, not on an AI: it writes a known text at a
// known speed, so nothing here says anything about real models.
//
// Two limits go by how fast the computer is at that moment: "speed setting p99 ms", which is
// 50, and "fast cpu cores", which is 0.8. A fixed piece of work is timed before and after the
// part. Where it takes longer than on a quiet AMD EPYC 7B12, both rise half as much, and never
// by more than a quarter: 62.5 and 1. The number of processors says less: a quiet computer
// with 8 needs less for the same than one with 12. Every other limit is always the same.
//
// Everything that measures time is run by hand and is not in cmd/check: speed, fast, one, and
// time, which is the other parts once more, with their limits.
//
//	go run ./bench/core          every part, some minutes
//	go run ./bench/core crash    one part: full, rules, restarts, stopping, crash,
//	                             speed, fast, one or time
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	scripted "swarm/internal/provider/script"
	"swarm/wire"
)

var bg = context.Background()

// swarm is one running daemon in its own folder.
type swarm struct{ *Swarm }

func begin() *swarm { return &swarm{Begin()} }

func (s *swarm) sessions(n int, name, script string) []string {
	ids := make([]string, n)
	Each(n, func(i int) {
		ids[i] = Must(s.C.Create(bg, wire.NewSession{Key: fmt.Sprint(name, i), Title: fmt.Sprint(name, " ", i), Model: script})).ID
	})
	return ids
}

const quiet = 9 // the most that sorting gives on a quiet AMD EPYC 7B12, where the limits were tried

// sorting is how many ms of a processor a fixed piece of work takes now. It uses nothing of
// Swarm, so a slower core does not change it. It is more when others use the other half of the
// same processor, which the core also feels, but less: about half as much.
func sorting() float64 {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const thread = 1 // RUSAGE_THREAD, a name that only Linux has
	used := func() float64 {
		var u syscall.Rusage
		Must(0, syscall.Getrusage(thread, &u))
		return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e6
	}
	r := rand.New(rand.NewPCG(1, 2))
	words := make([]string, 50000)
	for i := range words {
		words[i] = fmt.Sprintf("session-%08x", r.Uint32())
	}
	list, took := make([]string, len(words)), make([]float64, 25)
	for i := range took {
		copy(list, words)
		c := used()
		slices.Sort(list)
		took[i] = used() - c
	}
	slices.Sort(took)
	return took[len(took)/2]
}

// Which of the limits of load goes by the computer.
const (
	none    = -1
	cores   = 0
	setting = 4
)

// load runs agents at a speed, with one client watching everything, while a
// setting changes and a list of 500 sessions loads 20 times a second.
func load(name string, agents, rate, secs int, limits [6]float64, fits int) {
	fmt.Printf("%s: %d agents, %d tokens a second\n", name, agents, agents*rate)
	s := begin()
	defer s.Finish()
	if agents > 1 {
		s.sessions(500-agents, "old", "script/tokens=20")
	}
	var before float64
	if fits != none {
		before = sorting()
	}
	const steps = 4
	script := fmt.Sprintf("script/tokens=%d&think=%d&rate=%d&steps=%d", rate*secs/steps*3/4, rate*secs/steps/4, rate, steps)
	ids := s.sessions(agents, "agent", script)
	ctx, stop := context.WithCancel(bg)
	var wg sync.WaitGroup
	var delay, set, list []float64
	var got atomic.Int64
	wg.Go(func() {
		err := s.C.Follow(ctx, -1, "all", func(f wire.Frame, _ int64) error {
			if f.At > 0 {
				delay = append(delay, float64(time.Now().UnixMicro()-f.At)/1000)
			}
			for _, d := range f.Text {
				got.Add(int64(strings.Count(d.Text, " ")))
			}
			return nil
		})
		if ctx.Err() == nil {
			Wrong("%s: the watching client lost its connection: %v", name, err)
		}
	})
	Each(agents, func(i int) { Must(s.C.Send(bg, ids[i], "go", fmt.Sprint("a", i))) })
	probe := func(into *[]float64, f func(i int) error) {
		wg.Go(func() {
			for i := 0; ctx.Err() == nil; i++ {
				t := time.Now()
				if err := f(i); err != nil {
					Wrong("%s: %v", name, err)
				}
				*into = append(*into, MS(t))
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
	probe(&set, func(i int) error { return s.C.Set(bg, "theme", i) })
	probe(&list, func(int) error { _, _, err := s.C.Sessions(bg, 500); return err })
	c0, w0, t0, g0 := s.CPU(), Field(s.Proc("io"), "write_bytes"), time.Now(), got.Load()
	time.Sleep(time.Duration(secs)*time.Second - 700*time.Millisecond)
	took := time.Since(t0).Seconds()
	cpu, wrote, rate2 := (s.CPU()-c0)/took, (Field(s.Proc("io"), "write_bytes")-w0)/took/1e6, float64(got.Load()-g0)/took
	mem := Field(s.Proc("status"), "RssAnon") / 1000
	s.WaitIdle(5 * time.Second)
	time.Sleep(50 * time.Millisecond)
	stop()
	wg.Wait()
	if fits != none {
		work := max(before, sorting())
		limits[fits] = math.Round(limits[fits]*(1+min(max(work/quiet-1, 0), .5)/2)*100) / 100
		// Both are kept in the result, as they are not the same everywhere.
		Number(name+" fixed work, ms", work, 0)
		Number(name+" limit for "+map[int]string{cores: "cpu cores", setting: "setting p99 ms"}[fits], limits[fits], 0)
	}
	Number(name+" tokens/s seen", rate2, 0)
	if rate2 < float64(agents*rate)*.95 {
		Wrong("%s: only %.0f of %d tokens a second arrived", name, rate2, agents*rate)
	}
	Number(name+" cpu cores", cpu, limits[0])
	Number(name+" memory MB", mem, limits[1])
	Number(name+" disk MB/s", wrote, limits[2])
	Number(name+" text to client p99 ms", P99(delay), limits[3])
	Number(name+" setting p99 ms", P99(set), limits[4])
	Number(name+" list of 500 p99 ms", P99(list), limits[5])
	Each(agents, func(i int) { verify(s, ids[i], script, []string{fmt.Sprint("a", i)}) })
	u := Must(s.C.Usage(bg, ""))
	if want := int64(agents * steps); len(u) != 1 || u[0].Steps != want || u[0].Output != int64(agents*(rate*secs/steps*3/4+rate*secs/steps/4)*steps) {
		Wrong("%s: usage does not add up: %+v", name, u)
	}
}

type text struct{ text, think string }

// verify replays a session from what the script must have written: every
// message once, in order, right to the last byte.
func verify(s *swarm, id, script string, sent []string) map[int]text {
	p := Must(scripted.Parse(script))
	ses := Must(s.C.Session(bg, id))
	var all []wire.Message
	for {
		page := Must(s.C.Messages(bg, id, len(all), 1000))
		all = append(all, page...)
		if len(page) < 1000 {
			break
		}
	}
	if ses.Status != wire.Idle || ses.Messages != len(all) {
		Wrong("session %s is %s with %d messages, has %d", id, ses.Status, ses.Messages, len(all))
	}
	out := map[int]text{}
	for i, m := range all {
		if m.N != i+1 {
			Wrong("session %s: message %d has number %d", id, i+1, m.N)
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
				Wrong("session %s: message %q is there twice or was never sent", id, m.Text)
				continue
			}
			left, to, k = slices.Delete(left, i, i+1), m.Text, 0
			continue
		}
		k++
		done++
		if m.Step != done || m.Cut || m.Text != scripted.Text(to, k, p.Tokens, false) || m.Think != scripted.Text(to, k, p.Think, true) {
			Wrong("session %s step %d (try %d) is not what the script wrote", id, m.Step, m.Try)
		}
	}
	if len(left) > 0 {
		Wrong("session %s lost %d messages", id, len(left))
	}
	if len(sent) > 0 && k != p.Steps || ses.Steps != done {
		Wrong("session %s ended at step %d of %d", id, k, p.Steps)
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
	works  atomic.Int64 // how many work, by the last change that says so
	freeze atomic.Bool
}

func at(step, try int) string { return fmt.Sprint(step, ".", try) }

func (w *watcher) apply(c *client.Client, f wire.Frame) error {
	if w.freeze.CompareAndSwap(true, false) {
		time.Sleep(6 * time.Second)
	}
	if f.Reset {
		Wrong("client that %s was told to start over", w.kind)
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
			Wrong("client that %s got text with a hole in it", w.kind)
			return errors.New("hole")
		}
		*p = (*p)[:d.Off] + d.Text
	}
	for _, e := range f.Events {
		if e.Seq != w.last+1 {
			Wrong("client that %s got change %d after %d", w.kind, e.Seq, w.last)
		}
		switch {
		case e.Session != nil:
			w.status[e.Session.ID] = e.Session.Status
		case e.Setting != nil:
			w.theme = string(e.Setting.Value)
		case e.Counts != nil:
			w.works.Store(int64(e.Counts.Working))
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
			_, err := s.C.Send(bg, id, words, words)
			var no *client.Refused
			if err == nil {
				break
			} else if errors.As(err, &no) {
				Wrong("send: %v", err)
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
		own := client.New(s.Dir) // like another program
		following.Go(func() { time.Sleep(late); w.follow(ctx, own, cut) })
	}
	Each(agents, func(i int) { send(ids[i], fmt.Sprint("a", i)) })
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
			if s.C.Set(bg, "theme", i) == nil {
				theme = fmt.Sprint(i)
			}
			time.Sleep(30 * time.Millisecond)
		}
		for s.C.Set(bg, "theme", "last") != nil {
			time.Sleep(10 * time.Millisecond)
		}
		theme = `"last"`
	})
	var down []float64
	for _, sig := range []syscall.Signal{syscall.SIGKILL, syscall.SIGKILL, syscall.SIGTERM, syscall.SIGKILL, syscall.SIGKILL} {
		time.Sleep(time.Duration(700+rand.IntN(600)) * time.Millisecond)
		s.End(sig)
		t := time.Now()
		again := exec.Command(Bin, "daemon", "--dir", s.Dir, "--script-model")
		log := Must(os.OpenFile(filepath.Join(s.Dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600))
		again.Stderr = log
		Must(0, again.Start())
		log.Close()
		s.Cmd = again
		for {
			if _, err := s.C.Status(bg); err == nil {
				break
			}
			if time.Since(t) > time.Minute {
				Must(0, errors.New("Swarm did not come back"))
			}
			time.Sleep(2 * time.Millisecond)
		}
		down = append(down, MS(t))
	}
	sending.Wait()
	s.WaitIdle(2 * time.Minute)
	// How many work is told a moment after the last agent has ended. It is the last change of all, and
	// after it no client may get one more. The last client stays from the beginning to the end.
	for end := time.Now().Add(time.Minute); ws[clients-1].works.Load() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			Wrong("no agent works, but clients were told that %d do", ws[clients-1].works.Load())
			break
		}
	}
	head := Must(s.C.Status(bg)).Seq
	still := time.Now()
	for behind := true; behind && MS(still) < 60000; time.Sleep(20 * time.Millisecond) {
		behind = false
		for _, w := range ws {
			behind = behind || w.seen.Load() < head
		}
	}
	caughtUp := MS(still)
	time.Sleep(200 * time.Millisecond) // one change too many would come now
	stop()
	following.Wait()

	truth := make([]map[int]text, agents)
	Each(agents, func(i int) { truth[i] = verify(s, ids[i], script, sent[ids[i]]) })
	joins, messages := 0, 0
	for i := range truth {
		messages += len(truth[i])
	}
	for _, w := range ws {
		joins += w.joins
		if w.last != head || w.theme != theme {
			Wrong("client that %s ended at change %d of %d, setting %s not %s", w.kind, w.last, head, w.theme, theme)
		}
		if n := w.works.Load(); n != 0 {
			Wrong("client that %s ended with %d agents that work", w.kind, n)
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
			Wrong("client that %s has %d of %d sessions wrong", w.kind, bad, agents)
		}
	}
	Number("crash messages checked", float64(messages), 0)
	Number("crash changes checked", float64(head), 0)
	Number("crash client connections", float64(joins), 0)
	Number("crash slowest start ms", slices.Max(down), 1000)
	Number("crash last client caught up ms", caughtUp, 5000)
	s.Finish()
}

// rules checks what must happen when things go differently.
func rules() {
	fmt.Println("rules: stop, failure, a full disk, messages while busy, repeats, clients that are lost")
	s := begin()
	defer s.Finish()
	wait := func(id string, want string) wire.Session {
		for end := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
			if ses := Must(s.C.Session(bg, id)); ses.Status == want || time.Now().After(end) {
				if ses.Status != want {
					Wrong("rules: session is %s, not %s", ses.Status, want)
				}
				return ses
			}
		}
	}
	// Stopping keeps the text so far, and the next message carries on.
	const slow = "script/tokens=200&rate=100&steps=1"
	id := s.sessions(1, "stop", slow)[0]
	Must(s.C.Send(bg, id, "", "x"))
	s.said(50, id)
	if ses := Must(s.C.Stop(bg, id)); ses.Status != wire.Stopped {
		Wrong("rules: stopped session is %s", ses.Status)
	}
	m := Must(s.C.Messages(bg, id, 0, 10))
	if full := scripted.Text("x", 1, 200, false); len(m) != 2 || !m[1].Cut || len(m[1].Text) < 50 || !strings.HasPrefix(full, m[1].Text) || m[1].Text == full {
		Wrong("rules: stopping did not keep the text so far")
	}
	Must(s.C.Send(bg, id, "", "y"))
	wait(id, wire.Idle)
	if m = Must(s.C.Messages(bg, id, 3, 10)); len(m) != 1 || m[0].Text != scripted.Text("y", 1, 200, false) {
		Wrong("rules: the session did not carry on after a stop")
	}
	// A failure is kept with its reason, and the next message tries again.
	id = s.sessions(1, "fail", "script/tokens=20&rate=200&steps=2&fail=2")[0]
	Must(s.C.Send(bg, id, "", "x"))
	if ses := wait(id, wire.Failed); ses.Error == "" || ses.Steps != 2 {
		Wrong("rules: a failure was not recorded: %+v", ses)
	}
	// A message to a busy agent waits for its next step.
	id = s.sessions(1, "busy", "script/tokens=20&rate=100&steps=1")[0]
	Must(s.C.Send(bg, id, "", "x"))
	time.Sleep(60 * time.Millisecond)
	Must(s.C.Send(bg, id, "", "y"))
	wait(id, wire.Idle)
	verify(s, id, "script/tokens=20&rate=100&steps=1", []string{"x", "y"})
	// The same key twice is one session and one message.
	a, b := Must(s.C.Create(bg, wire.NewSession{Key: "same", Model: slow})), Must(s.C.Create(bg, wire.NewSession{Key: "same", Model: slow}))
	if a.ID != b.ID {
		Wrong("rules: one key made two sessions")
	}
	// What Swarm refuses.
	var no *client.Refused
	if _, err := s.C.Create(bg, wire.NewSession{Model: "nobody/x"}); !errors.As(err, &no) || no.Code != 400 {
		Wrong("rules: an unknown model was not refused: %v", err)
	}
	if _, err := s.C.Send(bg, "nobody", "", "x"); !errors.As(err, &no) || no.Code != 404 {
		Wrong("rules: an unknown session was not refused: %v", err)
	}
	if err := s.C.Set(bg, "tasks", wire.Agent{Model: "script/tokens=20", Effort: "silly"}); !errors.As(err, &no) || no.Code != 400 {
		Wrong("rules: an effort that the model does not know was not refused: %v", err)
	}
	// A disk that refuses writes for a while loses nothing.
	const script = "script/tokens=30&rate=60&steps=3"
	disk := s.sessions(20, "disk", script)
	Each(20, func(i int) { Must(s.C.Send(bg, disk[i], "", "d")) })
	limit := func(to string) {
		if out, err := exec.Command("prlimit", "--pid", fmt.Sprint(s.Cmd.Process.Pid), "--fsize="+to+":").CombinedOutput(); err != nil {
			Wrong("rules: prlimit: %s", out)
		}
	}
	time.Sleep(200 * time.Millisecond)
	limit("0")
	time.Sleep(1200 * time.Millisecond)
	if s.C.Set(bg, "full", true) == nil {
		Wrong("rules: Swarm said a change was saved while the disk refused it")
	}
	limit("unlimited")
	for _, id := range disk {
		wait(id, wire.Idle)
		verify(s, id, script, []string{"d"})
	}
	// A client from another database is told to start over.
	ctx, stop := context.WithTimeout(bg, time.Minute)
	defer stop()
	reset := false
	s.C.Follow(ctx, 1<<40, "all", func(f wire.Frame, id int64) error {
		reset = f.Reset && id == Must(s.C.Status(bg)).Seq
		return errors.New("seen")
	})
	if !reset {
		Wrong("rules: a client with an unknown number was not told to start over")
	}
	// Two Swarms never share a folder.
	if out, err := exec.Command(Bin, "daemon", "--dir", s.Dir).CombinedOutput(); err == nil || !strings.Contains(string(out), "already") {
		Wrong("rules: a second Swarm started in the same folder")
	}
	if fi := Must(os.Stat(client.Socket(s.Dir))); fi.Mode().Perm()&0o077 != 0 {
		Wrong("rules: other users can open the socket")
	}
}

// restarts checks half-written text and shutdown, where a clean finish cannot
// hide a mistake.
func restarts() {
	fmt.Println("restarts: half-written text through a crash and a shutdown")
	s := begin()
	defer s.Finish()
	// One long answer beside many agents whose steps end all the time.
	const long = "script/tokens=100000&rate=200&wait=1000"
	token := len(scripted.Token("x", 1, 1000, false))
	churn := s.sessions(200, "churn", "script/tokens=5&rate=20&steps=100000")
	slow := s.sessions(100, "slow", long)
	ids := slices.Concat(churn, slow)
	Each(len(ids), func(i int) { Must(s.C.Send(bg, ids[i], "", "x")) })
	var seen atomic.Int64
	ctx, stop := context.WithCancel(bg)
	go s.C.Follow(ctx, -1, slow[0], func(f wire.Frame, _ int64) error {
		for _, d := range f.Text {
			seen.Store(int64(d.Off + len(d.Text)))
		}
		return nil
	})
	for _, sig := range []syscall.Signal{syscall.SIGKILL, syscall.SIGTERM} {
		time.Sleep(time.Second)
		s.said(300*token, slow...) // for longer than it takes until text is saved
		before := seen.Load()
		s.End(sig)
		have := s.saved(slow[0])
		if have == 0 || sig == syscall.SIGTERM && have < before {
			Wrong("restarts: after %v %d bytes of the text are left, and a client had seen %d", sig, have, before)
		}
		Number(fmt.Sprintf("text lost by %v, ms", sig), max(0, float64(before-have)/float64(token)/200*1000), 500)
		s.Start()
		// A client that is there from the first moment sees all the old text.
		got := map[string]bool{}
		one, end := context.WithTimeout(bg, time.Minute)
		s.C.Follow(one, -1, strings.Join(slow, ","), func(f wire.Frame, _ int64) error {
			for _, d := range f.Text {
				if d.Off == 0 && len(d.Text) > 100 {
					got[d.Session] = true
				}
			}
			return errors.New("first update seen")
		})
		end()
		if len(got) < len(slow) {
			Wrong("restarts: a client that joined at once saw the text of %d of %d agents", len(got), len(slow))
		}
		seen.Store(0)
		go s.C.Follow(ctx, -1, slow[0], func(f wire.Frame, _ int64) error {
			for _, d := range f.Text {
				seen.Store(int64(d.Off + len(d.Text)))
			}
			return nil
		})
	}
	stop()
	Each(len(ids), func(i int) { Must(s.C.Stop(bg, ids[i])) })
}

// stopping is the other half of restarts, with a Swarm of its own.
func stopping() {
	fmt.Println("stopping: a stop right after a restart, a message while a step fails, and shutdown with a full disk")
	s := begin()
	defer s.Finish()
	const late = "script/tokens=300&rate=100&wait=3000"

	// Stopping before the new try has a word keeps the old text.
	id := s.sessions(1, "late", late)[0]
	Must(s.C.Send(bg, id, "", "x"))
	s.said(1, id)
	s.End(syscall.SIGTERM)
	s.Start()
	Must(s.C.Stop(bg, id))
	if m := Must(s.C.Messages(bg, id, 1, 10)); len(m) != 1 || !m[0].Cut || m[0].Text == "" || !strings.HasPrefix(scripted.Text("x", 1, 300, false), m[0].Text) {
		Wrong("stopping: stopping right after a restart lost the text: %+v", m)
	}
	// A message sent while a step fails is still answered.
	id = s.sessions(1, "fails", "script/tokens=20&rate=100&fail=1")[0]
	Must(s.C.Send(bg, id, "", "x"))
	time.Sleep(30 * time.Millisecond)
	Must(s.C.Send(bg, id, "", "y"))
	ses := Must(s.C.Session(bg, id))
	for end := time.Now().Add(time.Minute); (ses.Status != wire.Failed || ses.Steps != 2) && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		ses = Must(s.C.Session(bg, id))
	}
	if ses.Status != wire.Failed || ses.Steps != 2 {
		Wrong("stopping: a message sent while a step failed was not tried: %+v", ses)
	}
	// Swarm can be stopped while the disk refuses writes, and carries on after.
	const script = "script/tokens=30&rate=60&steps=2"
	disk := s.sessions(20, "disk", script)
	Each(20, func(i int) { Must(s.C.Send(bg, disk[i], "", "d")) })
	time.Sleep(200 * time.Millisecond)
	exec.Command("prlimit", "--pid", fmt.Sprint(s.Cmd.Process.Pid), "--fsize=0:").Run()
	time.Sleep(500 * time.Millisecond)
	kill := time.AfterFunc(time.Minute, func() { s.Cmd.Process.Kill() })
	t := time.Now()
	s.End(syscall.SIGTERM)
	if !kill.Stop() {
		Wrong("stopping: with a full disk Swarm did not end")
	}
	Number("stop with a full disk, ms", MS(t), 4000)
	s.Start()
	s.WaitIdle(time.Minute)
	for _, id := range disk {
		verify(s, id, script, []string{"d"})
	}
}

// said waits until a client has got so many bytes of the text that each of some sessions writes.
func (s *swarm) said(bytes int, ids ...string) {
	ctx, stop := context.WithTimeout(bg, time.Minute)
	defer stop()
	missing := map[string]bool{}
	for _, id := range ids {
		missing[id] = true
	}
	all := errors.New("all said so much")
	err := s.C.Follow(ctx, -1, strings.Join(ids, ","), func(f wire.Frame, _ int64) error {
		for _, d := range f.Text {
			if int(d.Off)+len(d.Text) >= bytes {
				delete(missing, d.Session)
			}
		}
		if len(missing) == 0 {
			return all
		}
		return nil
	})
	if len(missing) > 0 {
		Wrong("%d of %d sessions did not write %d bytes: %v", len(missing), len(ids), bytes, err)
	}
}

// saved is how much of a session's half-written text a new start would find.
func (s *swarm) saved(id string) (n int64) {
	s.Start()
	defer func() { s.End(syscall.SIGKILL) }()
	ctx, stop := context.WithTimeout(bg, time.Minute)
	defer stop()
	s.C.Follow(ctx, -1, id, func(f wire.Frame, _ int64) error {
		for _, d := range f.Text {
			n = max(n, int64(d.Off+len(d.Text)))
		}
		return errors.New("seen")
	})
	return n
}

// full is a plan that is used up while many agents work. None of them may fail: they wait,
// also through a crash, and then carry on by themselves.
func full() {
	const agents = 200
	fmt.Printf("full: the plan is used up while %d agents work, and Swarm is killed meanwhile\n", agents)
	s := begin()
	end := time.Now().Add(8 * time.Second)
	script := fmt.Sprintf("script/tokens=20&rate=200&steps=2&full=%d", end.UnixMilli())
	ids := s.sessions(agents, "full", script)
	busy := s.sessions(1, "busy", fmt.Sprintf("script/tokens=20&rate=200&busy=%d", end.UnixMilli()))[0]
	stopped := s.sessions(1, "stopped", script)[0]
	Each(agents, func(i int) { Must(s.C.Send(bg, ids[i], "", "x")) })
	Must(s.C.Send(bg, busy, "", "x"))
	Must(s.C.Send(bg, stopped, "", "x"))
	count := func() (n int) {
		for _, id := range ids {
			if x := Must(s.C.Session(bg, id)); x.Status == wire.Running && x.Rests >= end.UnixMilli() && x.Error != "" {
				n++
			}
		}
		return
	}
	waiting := func() (n int) { // all of them, unless the plan is there again before that
		for n = count(); n < agents && time.Now().Before(end); n = count() {
			time.Sleep(20 * time.Millisecond)
		}
		return
	}
	if n := waiting(); n != agents {
		Wrong("full: %d of %d agents say that they wait", n, agents)
	}
	if x := Must(s.C.Stop(bg, stopped)); x.Status != wire.Stopped || x.Rests != 0 {
		Wrong("full: a waiting agent was stopped and is %+v", x)
	}
	Must(s.C.Send(bg, ids[0], "", "y")) // it hears this too, later
	s.End(syscall.SIGKILL)
	s.Start()
	if n := waiting(); n != agents {
		Wrong("full: after a crash %d of %d agents wait", n, agents)
	}
	s.WaitIdle(time.Minute)
	Number("full: until all were done, s", time.Since(end).Seconds(), 10)
	for i, id := range append(ids, busy) {
		x := Must(s.C.Session(bg, id))
		if x.Status != wire.Idle || x.Rests != 0 || x.Error != "" {
			Wrong("full: an agent did not carry on: %+v", x)
			continue
		}
		sent := []string{"x"}
		if i == 0 {
			sent = append(sent, "y")
		}
		verify(s, id, x.Model, sent)
	}
	s.Finish()
}

func main() {
	Main("core",
		Part{Name: "full", Run: full},
		Part{Name: "rules", Run: rules},
		Part{Name: "restarts", Run: restarts},
		Part{Name: "stopping", Run: stopping},
		Part{Name: "crash", Run: crash},
		// limits: cpu cores, memory MB, disk MB/s, text ms, setting ms, list ms
		Part{Name: "speed", Run: func() { load("speed", 300, 17, 8, [6]float64{0.5, 100, 5, 25, 50, 50}, setting) }, ByHand: true},
		Part{Name: "fast", Run: func() { load("fast", 300, 100, 6, [6]float64{0.8, 100, 15, 40, 100, 50}, cores) }, ByHand: true},
		Part{Name: "one", Run: func() { load("one", 1, 5000, 5, [6]float64{0.3, 60, 5, 25, 50, 50}, none) }, ByHand: true},
		Part{Name: "time", Run: func() { full(); restarts(); stopping(); crash() }, ByHand: true})
}
