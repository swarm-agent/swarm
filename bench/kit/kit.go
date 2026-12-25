// Package kit is what every benchmark needs: a Swarm of its own, a list of what
// went wrong, numbers with limits, and a place for the results.
package kit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/client"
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
	Bin   string // the program that is tested
)

func Wrong(f string, a ...any) {
	resMu.Lock()
	defer resMu.Unlock()
	if len(res.Wrong) < 30 {
		res.Wrong = append(res.Wrong, fmt.Sprintf(f, a...))
	}
}

// Number notes a result. With a limit, being over it fails the benchmark.
func Number(name string, v, limit float64) {
	v = float64(int(v*100+.5)) / 100
	resMu.Lock()
	res.Numbers[name] = v
	resMu.Unlock()
	mark := ""
	if limit > 0 {
		if !measured {
			Wrong("%s has a limit, so its part has to call Quiet before it measures", name)
		}
		mark = fmt.Sprintf("  (limit %g)", limit)
		if v > limit {
			Wrong("%s is %g, over the limit of %g", name, v, limit)
		}
	}
	fmt.Printf("  %-34s %10g%s\n", name, v, mark)
}

var daemons sync.Map // every one that was started, so none outlives the benchmark

// Must ends the benchmark when something fails that it needs itself.
func Must[T any](v T, err error) T {
	if err != nil {
		daemons.Range(func(d, _ any) bool { d.(*os.Process).Kill(); return true })
		fmt.Fprintln(os.Stderr, "benchmark could not run:", err)
		os.Exit(2)
	}
	return v
}

// Swarm is one running daemon in its own folder.
type Swarm struct {
	Dir       string
	Env, Args []string // besides the benchmark's own
	Cmd       *exec.Cmd
	C         *client.Client
}

func Begin(env ...string) *Swarm {
	s := &Swarm{Dir: Must(os.MkdirTemp("", "swarm-bench")), Env: env}
	s.Start()
	// A script checks the commands too, so no benchmark uses the person's plan for it.
	Must(0, s.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"}))
	return s
}

func (s *Swarm) Start() {
	s.Cmd = exec.Command(Bin, append([]string{"daemon", "--dir", s.Dir, "--script-model"}, s.Args...)...)
	s.Cmd.Env = append(os.Environ(), s.Env...)
	log := Must(os.OpenFile(filepath.Join(s.Dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600))
	defer log.Close()
	s.Cmd.Stderr = log
	Must(0, s.Cmd.Start())
	daemons.Store(s.Cmd.Process, nil)
	s.C = client.New(s.Dir)
	for end := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Millisecond) {
		if _, err := s.C.Status(bg); err == nil {
			return
		} else if time.Now().After(end) {
			Must(0, fmt.Errorf("Swarm did not start: %w\n%s", err, s.Log()))
		}
	}
}

func (s *Swarm) End(sig syscall.Signal) { s.Cmd.Process.Signal(sig); s.Cmd.Wait() }

// Finish stops Swarm and lets it check its own database.
func (s *Swarm) Finish() {
	s.End(syscall.SIGTERM)
	if out, err := exec.Command(Bin, "check", "--dir", s.Dir).CombinedOutput(); err != nil {
		Wrong("swarm check: %s", strings.TrimSpace(string(out)))
	}
	if log := s.Log(); strings.Contains(log, "constraint") || strings.Contains(log, "panic") {
		Wrong("Swarm's log has errors: %.300s", log)
	}
	os.RemoveAll(s.Dir)
}

func (s *Swarm) Log() string {
	log, _ := os.ReadFile(filepath.Join(s.Dir, "log"))
	return string(log)
}

func (s *Swarm) Proc(file string) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/%s", s.Cmd.Process.Pid, file))
	return string(b)
}

func (s *Swarm) CPU() float64 {
	st := s.Proc("stat")
	f := strings.Fields(st[strings.LastIndex(st, ")")+1:])
	u, _ := strconv.Atoi(f[11])
	k, _ := strconv.Atoi(f[12])
	return float64(u+k) / 100
}

// WaitIdle waits until no agent works.
func (s *Swarm) WaitIdle(limit time.Duration) {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if st, err := s.C.Status(bg); err == nil && st.Running == 0 {
			return
		}
	}
	Wrong("agents were still running after %v", limit)
}

func Field(text, name string) float64 {
	_, rest, _ := strings.Cut(text, name+":")
	v, _ := strconv.ParseFloat(strings.Fields(rest + " 0")[0], 64)
	return v
}

func P99(d []float64) float64 {
	if len(d) == 0 {
		return 1e9
	}
	slices.Sort(d)
	return d[len(d)*99/100]
}

func MS(t time.Time) float64 { return float64(time.Since(t).Microseconds()) / 1000 }

// Each does something n times, up to 32 at once.
func Each(n int, f func(i int)) {
	var wg sync.WaitGroup
	lanes := make(chan struct{}, 32)
	for i := range n {
		lanes <- struct{}{}
		wg.Go(func() { f(i); <-lanes })
	}
	wg.Wait()
}

// Part is one part of a benchmark, which can also run alone.
type Part struct {
	Name string
	Run  func()
}

// cmd/check runs the parts of all benchmarks as programs of their own, many at the same
// time. These tell each of them what to do; without them a benchmark does all by itself.
const (
	Lists   = "SWARM_BENCH_LIST"   // only print the names of the parts
	Tests   = "SWARM_BENCH_SWARM"  // the program to test, which is already built
	Results = "SWARM_BENCH_RESULT" // the file for the result
	Gate    = "SWARM_BENCH_GATE"   // the socket that says when nothing else runs
)

var (
	measured bool // Quiet was called in this part
	gate     net.Conn
)

// Quiet waits until no other part does anything, and keeps it so until done is called. All
// that has a limit is measured in between. What only prepares it or looks at it afterwards
// belongs outside, where other parts can run at the same time.
func Quiet() (done func()) {
	measured = true
	name := os.Getenv(Gate)
	if name == "" {
		return func() {}
	}
	if gate == nil {
		gate = Must(net.Dial("unix", name))
	}
	ask := func(what byte) {
		Must(gate.Write([]byte{what}))
		Must(io.ReadFull(gate, make([]byte, 1)))
	}
	ask('q')
	return func() { ask('d') }
}

// Alone is a part of which all is measured.
func Alone(run func()) func() {
	return func() {
		defer Quiet()()
		run()
	}
}

// Build makes Bin from the code as it is, and says which code that is.
func Build() (version string, clean func()) {
	clean = func() {}
	if Bin = os.Getenv(Tests); Bin == "" {
		tmp := Must(os.MkdirTemp("", "swarm-bin"))
		clean = func() { os.RemoveAll(tmp) }
		Bin = filepath.Join(tmp, "swarm")
		if out, err := exec.Command("go", "build", "-trimpath", "-o", Bin, "./cmd/swarm").CombinedOutput(); err != nil {
			Must(0, fmt.Errorf("build: %s", out))
		}
	}
	rev, _ := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	version = strings.TrimSpace(string(rev))
	if out, _ := exec.Command("git", "status", "--porcelain", "--", ".", ":!bench/results").Output(); len(out) > 0 {
		version += "+changes"
	}
	return version, clean
}

// Main builds Swarm, runs the parts and says whether all is well. A full run is
// kept in bench/results.
func Main(name string, parts ...Part) {
	if os.Getenv(Lists) != "" {
		for _, p := range parts {
			fmt.Println(p.Name)
		}
		return
	}
	only := ""
	if len(os.Args) > 1 {
		only = os.Args[1]
	}
	version, clean := Build()
	defer clean()
	res.Version = version
	res.Time, res.CPUs = time.Now().Format(time.RFC3339), runtime.NumCPU()
	for _, p := range parts {
		if only == "" || only == p.Name {
			measured = false
			p.Run()
		}
	}
	res.Pass = len(res.Wrong) == 0
	for _, w := range res.Wrong {
		fmt.Println("WRONG:", w)
	}
	to := os.Getenv(Results)
	if to == "" && only == "" {
		to = "bench/results/" + name + ".jsonl"
	}
	if to != "" {
		f := Must(os.OpenFile(to, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644))
		json.NewEncoder(f).Encode(res)
		f.Close()
	}
	if !res.Pass {
		fmt.Println("FAIL")
		os.Exit(1)
	}
	fmt.Println("PASS")
}
