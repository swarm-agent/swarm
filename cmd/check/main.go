// Command check says whether one commit of Swarm is good:
//
//	go run ./cmd/check [-keep FOLDER] [COMMIT]
//	go run ./cmd/check -part changed
//
// It looks for keys, tokens and home folders in the new lines. Then it builds the daemon and
// the app from that commit in a folder of its own, runs go vet and every benchmark that uses no
// plan, prints one short result and exits 0 or 1. Nothing but the commit counts: changes that
// are in no commit are never tested, and it says so. With -part it is the other way round: it
// looks at the folder as it is, but only at some of it, and never says that a commit is good.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// check is one run.
type check struct {
	part     string   // which parts of the benchmarks, if not all
	files    []string // with -part: what differs from the state that the work began with
	repo     string   // the folder it was started in
	commit   string
	subject  string
	dir      string // everything it makes is in here, and gone at the end
	src      string // the commit, and nothing else
	out      string // where the built programs are
	again    again
	measured time.Duration
	keep     string // the person's folder for what the steps wrote; can be empty
	began    time.Time

	mu    sync.Mutex
	bad   []string // why the commit is not good
	notes []string // what else to know
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == keeps {
		keep(os.Args[2])
		return
	}
	folder := flag.String("keep", "", "a `folder` for all that the steps write, and for the pictures of bench/app when it fails")
	part := flag.String("part", "", "only look quickly at the folder as it is: `changed` for the parts of the benchmarks that look at what you changed,\nor their names, such as work/auto,chat. It never says that a commit is good")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/check [-keep FOLDER] [COMMIT]\n       go run ./cmd/check -part changed\nWithout a commit it is the last one of this folder, which then must have no other changes.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 1 || flag.NArg() == 1 && *part != "" {
		flag.Usage()
		os.Exit(1)
	}
	ctx, stop := interrupted()
	defer stop()
	c := &check{began: time.Now(), part: *part}
	err := c.find(ctx, flag.Arg(0), *folder)
	if err == nil {
		err = c.all(ctx)
	}
	if ctx.Err() != nil {
		err = errors.New("it was interrupted")
	}
	os.Exit(c.result(err))
}

// result prints how it went. With an error, nothing is known about the commit.
func (c *check) result(err error) int {
	word, code := "GOOD", 0
	if err != nil {
		word, code = "NOT CHECKED", 1
		// go run makes 1 of every code, so whoever has to tell this from BAD gives a file.
		if to := os.Getenv("SWARM_NOT_CHECKED"); to != "" {
			if e := os.WriteFile(to, []byte(err.Error()+"\n"), 0o600); e != nil {
				c.note("%v", e)
			}
		}
	} else if len(c.bad) > 0 {
		word, code = "BAD", 1
	}
	if c.part != "" && err == nil { // the word for a whole commit is not for this
		word = map[int]string{0: "ONLY A PART, and that is fine", 1: "BAD, in a part"}[code]
		c.subject = "the folder as it is"
	}
	fmt.Println()
	if c.commit == "" {
		fmt.Println(word)
	} else {
		fmt.Printf("%s: commit %.12s, %q, after %v\n", word, c.commit, c.subject, time.Since(c.began).Round(time.Second))
	}
	if err != nil {
		fmt.Println("- " + err.Error())
	}
	for _, l := range slices.Concat(c.bad, c.notes) {
		fmt.Println("- " + l)
	}
	return code
}

func (c *check) wrong(f string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bad = append(c.bad, fmt.Sprintf(f, a...))
}

func (c *check) note(f string, a ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notes = append(c.notes, fmt.Sprintf(f, a...))
}

func say(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
}

// find settles which commit it is, and what in the folder is not in it.
func (c *check) find(ctx context.Context, name, folder string) (err error) {
	if c.repo, err = git(ctx, ".", "rev-parse", "--show-toplevel"); err != nil {
		return err
	}
	rev := name
	if rev == "" {
		rev = "HEAD"
	}
	if c.commit, err = git(ctx, c.repo, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}"); err != nil {
		return fmt.Errorf("there is no commit %q here", rev)
	}
	if c.subject, err = git(ctx, c.repo, "log", "-1", "--format=%s", c.commit); err != nil {
		return err
	}
	_, c.subject = hide(c.subject)
	if folder != "" {
		if c.keep, err = filepath.Abs(folder); err != nil {
			return err
		}
		if err := os.MkdirAll(c.keep, 0o755); err != nil {
			return err
		}
	}
	if c.part != "" {
		return nil
	}
	changes, err := git(ctx, c.repo, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	own, err := git(ctx, c.repo, "status", "--porcelain", "--untracked-files=all", "--", "cmd/check")
	if err != nil {
		return err
	}
	switch {
	case own != "":
		return fmt.Errorf("cmd/check itself has changes that are in no commit, so its word counts for nothing: %s", files(own))
	case changes != "" && name == "":
		return fmt.Errorf("this folder has changes that are in no commit, and only a commit can be tested: %s. Commit them, or name the commit to test it without them: go run ./cmd/check HEAD", files(changes))
	case changes != "":
		c.note("NOT TESTED are the changes in this folder that are in no commit: %s", files(changes))
	}
	return nil
}

// files is a short list from what git status says.
func files(status string) string {
	list := strings.Split(status, "\n")
	for i, l := range list {
		_, list[i], _ = strings.Cut(strings.TrimSpace(l), " ")
		list[i] = strings.TrimSpace(list[i])
	}
	if n := len(list); n > 5 {
		return fmt.Sprintf("%s and %d more", strings.Join(list[:5], ", "), n-5)
	}
	return strings.Join(list, ", ")
}

// git runs Git without the settings of the person, which could change what is in a file, and
// without writing to the folder, not even what it remembers of its files.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "LC_ALL=C")
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(said.String()))
	}
	return strings.TrimRight(string(out), "\n"), err
}

// all does everything, in a folder that is gone afterwards.
func (c *check) all(ctx context.Context) error {
	if err := needs(); err != nil {
		return err
	}
	say("commit %.12s, %q", c.commit, c.subject)
	// This comes first: what a step writes could show a value.
	if c.part == "" {
		if ok, err := c.lines(ctx); err != nil || !ok {
			return err
		}
	}
	end, err := c.begin(ctx)
	if err != nil {
		return err
	}
	err = c.steps(ctx)
	return errors.Join(err, end())
}

// needs looks for the programs first, so that nobody hears of a missing one after minutes.
func needs() error {
	var gone []string
	for _, p := range []string{"go", "cargo", "bash", "Xvfb", "i3", "xdotool"} {
		if _, err := exec.LookPath(p); err != nil {
			gone = append(gone, p)
		}
	}
	if _, err := exec.LookPath("claude"); err != nil {
		gone = append(gone, "claude (Claude Code, for bench/claudecode; it needs no login)")
	}
	if len(gone) > 0 {
		return fmt.Errorf("not all can be checked on this computer. These programs are missing: %s", strings.Join(gone, ", "))
	}
	return nil
}

func (c *check) steps(ctx context.Context) error {
	// A clone has what is in the commit. It takes the rest of the history from the folder.
	if err := c.recall(ctx); err != nil {
		return err
	}
	if c.again.was == nil {
		if _, err := git(ctx, c.dir, "clone", "--quiet", "--shared", "--no-checkout", "--template=", c.repo, c.src); err != nil {
			return err
		}
		if _, err := git(ctx, c.src, "checkout", "--quiet", "--detach", c.commit); err != nil {
			return err
		}
		c.good(c.commit)
	}
	if c.part != "" {
		if err := c.snapshot(ctx); err != nil {
			return err
		}
		if _, err := git(ctx, c.src, "checkout", "--quiet", "--force", "HEAD"); err != nil {
			return err
		}
		if _, err := git(ctx, c.src, "clean", "--quiet", "--force", "-d"); err != nil { // what the folder no longer has
			return err
		}
		c.repo = c.src
		if ok, err := c.lines(ctx); err != nil || !ok {
			return err
		}
	}
	if err := c.known(); err != nil {
		return err
	}
	building, testing, err := c.environments(ctx)
	if err != nil {
		return err
	}
	return c.test(ctx, building, testing)
}

func (c *check) swarm() string { return filepath.Join(c.out, "swarm") }

// test builds everything and runs every part of every benchmark. What is built first is tested
// while the app is still being built, but nothing is measured before that has ended.
func (c *check) test(ctx context.Context, building, testing []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	began := time.Now()
	soon := func() bool { return time.Since(began) > 20*time.Minute }
	try := func(name, what, dir string, args ...string) bool {
		if c.again.was[name] {
			return true
		}
		r := c.run(ctx, name, soon, building, dir, args...)
		if r.bad() && ctx.Err() == nil {
			c.wrong("%s: %s", what, r.why(errorLines))
			c.note("not every benchmark was run, because of that")
			cancel()
		} else if !r.bad() {
			c.good(name)
		}
		return !r.bad()
	}
	tests := []string{"go", "build", "-o", filepath.Join(c.out, "bin") + "/"}
	for _, b := range benches {
		tests = append(tests, "./bench/"+b.name)
	}
	dir, app := filepath.Join(c.src, "app"), make(chan bool, 1)
	withApp := c.part == "" || strings.Contains(c.part, "app") || slices.ContainsFunc(c.files, func(f string) bool {
		return strings.HasPrefix(f, "app/") || strings.HasPrefix(f, "wire/") || strings.HasPrefix(f, "internal/api/") || strings.HasPrefix(f, "bench/app/")
	})
	var wg sync.WaitGroup
	wg.Go(func() { // for a moment it leaves a folder in the commit's, which the benchmarks would see
		if !withApp {
			return
		}
		try("libraries of the app", "the libraries of the app do not build (if they were cut off, the next check goes on from there)", dir, "bash", "libs.sh")
	})
	wg.Go(func() {
		try("build of the daemon", "the daemon does not build", c.src, "go", "build", "-o", c.swarm(), "./cmd/swarm")
	})
	wg.Go(func() { try("go vet", "go vet complains", c.src, "go", "vet", "./...") })
	wg.Go(func() { try("build of the benchmarks", "the benchmarks do not build", c.src, tests...) })
	wg.Wait()
	if ctx.Err() != nil {
		return nil
	}
	go func() {
		app <- withApp && try("build of the app", "the app does not build", dir, "cargo", "build", "--release", "--locked", "--quiet", "--bins", "--example", "designs") // bench/app needs both
	}()
	jobs, err := c.jobs(ctx, testing)
	if err == nil && c.part != "" {
		jobs, err = c.choose(jobs)
	}
	jobs = c.left(jobs)
	if err != nil {
		cancel()
		<-app
		return err
	}
	g := newGate(runtime.NumCPU(), len(jobs))
	again := make([]*late, len(jobs))
	for i, j := range jobs {
		if j.name == "app" {
			wg.Go(func() {
				if there := <-app; there {
					again[i] = c.bench(ctx, g.begin(), j, testing)
				} else {
					g.begin().end()
				}
			})
			continue
		}
		t := g.begin() // here, so that they begin in this order
		wg.Go(func() { again[i] = c.bench(ctx, t, j, testing) })
	}
	wg.Wait()
	for _, l := range again {
		if l != nil && ctx.Err() == nil {
			c.repeat(ctx, *l, testing)
		}
	}
	return nil
}

// environments gives what the building and the benchmarks find in their environment: only
// what they need, so that no setting of the person or of an agent changes the result.
func (c *check) environments(ctx context.Context) (building, testing []string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	var both []string
	for _, k := range []string{"PATH", "USER", "LOGNAME", "LANG", "LC_ALL", "TZ", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "VK_ICD_FILENAMES", "PKG_CONFIG_PATH",
		"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy", "GOPROXY", "GOSUMDB",
		"SWARM_COMMANDS", "SWARM_COMMAND"} { // the last two are how a Swarm finds what its agent started
		if v, ok := os.LookupEnv(k); ok {
			both = append(both, k+"="+v)
		}
	}
	// The variable for debug builds is that of app/README.md: with another one the libraries
	// would be built and kept once more.
	both = append(both, "TMPDIR="+c.dir, "GOFLAGS=-trimpath", "GOWORK=off", "CARGO_PROFILE_DEV_DEBUG=line-tables-only", "CARGO_TERM_COLOR=never")
	for k, folder := range map[string]string{"CARGO_HOME": ".cargo", "RUSTUP_HOME": ".rustup"} {
		v := os.Getenv(k)
		if v == "" {
			v = filepath.Join(home, folder)
		}
		both = append(both, k+"="+v)
	}
	for _, k := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		out, err := exec.CommandContext(ctx, "go", "env", k).Output()
		if err != nil {
			return nil, nil, fmt.Errorf("go env: %w", err)
		}
		both = append(both, k+"="+strings.TrimSpace(string(out)))
	}
	building = append(slices.Clone(both), "HOME="+home)
	if v := os.Getenv("XDG_CACHE_HOME"); v != "" {
		building = append(building, "XDG_CACHE_HOME="+v) // where the libraries of the app are kept
	}
	// Each benchmark gets an empty home later: no Git settings of the person, and no login.
	return building, both, nil
}
