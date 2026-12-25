// Package dev is dev mode: it keeps a Swarm at the newest commit of the branch dev of its own
// repository. See docs/dev.md.
//
// source.go finds the newest commit, build.go makes and tries it, plan.go says how the new
// Swarm takes over and how the old one comes back, and watch.go looks at that from outside.
package dev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/run"
	"swarm/wire"
)

const (
	lookEvery = time.Minute
	askEvery  = time.Second // whether agents still work, while something waits for that
)

// commit is put in when dev mode builds Swarm.
var commit string

// Commit is what this program was built from, if it knows, and whether there was more in it.
func Commit() (id string, changed bool) {
	if commit != "" {
		return commit, false
	}
	info, _ := debug.ReadBuildInfo()
	if info == nil {
		return "", false
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			id = s.Value
		case "vcs.modified":
			changed = s.Value == "true"
		}
	}
	return id, changed
}

// Updater is dev mode in one Swarm.
type Updater struct {
	// Ready is closed when a newer Swarm can take over. The daemon ends everything then, and calls HandOver.
	Ready chan struct{}

	home    home
	program string // the place of the program
	core    *core.Core
	turn    func(context.Context) (done func(), err error) // for a build, as for any other heavy command
	tell    func(title, text string)
	nudge   chan struct{}
	runner  *run.Runner
	plan    plan

	mu     sync.Mutex
	now    wire.Dev
	logged string
}

func New(dir string, c *core.Core, turn func(context.Context) (func(), error), tell func(title, text string)) *Updater {
	return &Updater{Ready: make(chan struct{}), home: home(abs(dir)), core: c, turn: turn, tell: tell, nudge: make(chan struct{}, 1)}
}

// Status says how it is.
func (u *Updater) Status() wire.Dev {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.now
}

func (u *Updater) say(state, newer, why string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if why != "" && state != wire.DevWaits && why != u.logged { // who works changes all the time
		log.Printf("dev mode: %s", why)
		u.logged = why
	}
	u.now.On, u.now.State, u.now.Newer, u.now.Why = true, state, newer, why
}

// Look is for after the setting was changed: it counts at once.
func (u *Updater) Look() {
	select {
	case u.nudge <- struct{}{}:
	default:
	}
}

func (u *Updater) setting(ctx context.Context) (v wire.DevSetting, err error) {
	list, err := u.core.Settings(ctx)
	for _, s := range list {
		if s.Key == wire.DevMode {
			err = json.Unmarshal(s.Value, &v)
		}
	}
	return v, err
}

// Run works until ctx ends or a newer Swarm is ready. A Swarm that is being tried begins with
// it once it is trusted.
func (u *Updater) Run(ctx context.Context, try *Try) {
	if try != nil {
		id, _ := Commit()
		u.say(wire.DevRestarts, id, "")
		<-try.trusted
		log.Printf("dev mode: commit %.9s runs now", id)
		u.core.Release()
	}
	for ctx.Err() == nil {
		set, err := u.setting(ctx)
		if err == nil && set.On {
			if u.work(ctx, set) {
				close(u.Ready)
				return
			}
			continue
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("dev mode: read the setting: %v", err)
		}
		u.mu.Lock()
		u.now = wire.Dev{}
		u.mu.Unlock()
		if err == nil && u.home.has("state.json") { // who turns it on again wants another try
			if err := os.Remove(u.home.file("state.json")); err != nil {
				log.Printf("dev mode: %v", err)
			}
		}
		if u.program != "" {
			os.Remove(next(u.program))
			os.Remove(next(app(u.program)))
		}
		select {
		case <-u.nudge:
		case <-ctx.Done():
		}
	}
}

// work is what happens while the setting stays as it is. It says whether a newer Swarm is ready.
func (u *Updater) work(ctx context.Context, set wire.DevSetting) (ready bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	changed := make(chan struct{})
	go func() { // also in the middle of a build
		defer close(changed)
		for {
			select {
			case <-u.nudge:
				if now, err := u.setting(ctx); err == nil && now == set {
					select {
					case changed <- struct{}{}: // somebody only wants it to look now
					case <-time.After(time.Second):
					case <-ctx.Done():
					}
					continue
				}
				cancel()
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	u.say(wire.DevLooks, "", "")
	runs, _ := Commit()
	var b *built
	var src source
	target, note := "", ""
	looked := time.Time{}
	for ctx.Err() == nil {
		if b != nil && u.core.Hold() {
			err := u.prepare(*b)
			if err == nil {
				u.say(wire.DevRestarts, b.Commit, "")
				return true
			}
			u.core.Release()
			b, target, looked = nil, "", time.Now()
			u.say(wire.DevStuck, "", err.Error())
		}
		if time.Since(looked) >= lookEvery {
			var why string
			var err error
			target, why, note, err = u.find(ctx, &src, set, runs)
			looked = time.Now()
			if ctx.Err() != nil {
				break
			}
			if err != nil {
				why = err.Error()
			}
			failed := u.failed()
			switch {
			case why != "":
				target = ""
				u.say(wire.DevStuck, "", why)
			case target == "":
				u.say(wire.DevNewest, "", note)
			default:
				if f, ok := u.home.state().Failed[target]; ok {
					failed, target = &f, ""
					u.say(wire.DevFailed, f.Commit, note)
				}
			}
			u.mu.Lock()
			u.now.Looked, u.now.Failed = looked.UnixMilli(), failed
			u.mu.Unlock()
			if b != nil && b.Commit != target {
				b = nil
			}
		}
		wait := time.Until(looked.Add(lookEvery))
		if target != "" {
			if agents, others := u.core.Working(); len(agents) > 0 {
				u.say(wire.DevWaits, target, u.who(ctx, agents))
				wait = min(wait, askEvery)
			} else if len(others) > 0 {
				u.say(wire.DevWaits, target, strings.Join(others, ", ")+" goes on")
				wait = min(wait, askEvery)
			} else if b == nil {
				if b = u.make(ctx, src, target); b == nil {
					target = ""
				}
				continue
			} else {
				wait = min(wait, askEvery/10)
			}
		}
		select {
		case <-time.After(wait):
		case <-changed:
			looked = time.Time{}
		case <-ctx.Done():
		}
	}
	return false
}

// failed is the last commit that was not taken. The person hears of each once.
func (u *Updater) failed() *wire.NotTaken {
	s := u.home.state()
	f, ok := s.Failed[s.Last]
	if !ok {
		return nil
	}
	if !s.Told {
		s.Told = true
		if err := u.home.write("state.json", s); err != nil {
			log.Printf("dev mode: %v", err)
		}
		first, _, _ := strings.Cut(f.Why, "\n")
		go u.tell("Swarm stays at the version before", fmt.Sprintf("Commit %.9s was not taken: %s", f.Commit, first))
	}
	return &f
}

// find looks for a newer commit, if this Swarm could go over to one at all.
func (u *Updater) find(ctx context.Context, src *source, set wire.DevSetting, runs string) (target, why, note string, err error) {
	if _, err := restarts(); err != nil {
		return "", "", "", err
	}
	if u.program, err = programFile(); err != nil {
		return "", "", "", err
	}
	if runs == "" {
		return "", "this Swarm does not know which commit it was built from. Build it once with \"go build\" in its repository, and start that", "", nil
	}
	if err := os.MkdirAll(u.home.file("old"), 0o700); err != nil {
		return "", "", "", err
	}
	if src.dir == "" {
		s, err := open(ctx, u.home, set, u.program)
		if err != nil {
			return "", "", "", err
		}
		*src = s
	}
	return src.look(ctx, runs)
}

// make builds a commit. Nothing comes back if it failed, or if something is in the way.
func (u *Updater) make(ctx context.Context, src source, target string) *built {
	u.say(wire.DevBuilds, target, "")
	log.Printf("dev mode: builds commit %.9s", target)
	done, err := u.turn(ctx)
	if err != nil {
		return nil
	}
	b, err := u.build(ctx, src, target)
	done()
	if err == nil {
		return &b
	}
	os.Remove(next(u.program))
	os.Remove(next(app(u.program)))
	if ctx.Err() != nil {
		return nil
	}
	var its blame
	if !errors.As(err, &its) {
		u.say(wire.DevStuck, target, err.Error())
		return nil
	}
	if err := u.home.fail(target, err.Error()); err != nil {
		log.Printf("dev mode: %v", err)
	}
	u.say(wire.DevFailed, target, "")
	f := u.failed()
	log.Printf("dev mode: commit %.9s is not taken: %v", target, err)
	u.mu.Lock()
	u.now.Failed = f
	u.mu.Unlock()
	return nil
}

// who says which agents work.
func (u *Updater) who(ctx context.Context, ids []string) string {
	var names []string
	for _, id := range ids[:min(len(ids), 3)] {
		if s, err := u.core.Session(ctx, id); err == nil && s.Title != "" {
			names = append(names, "\u201c"+s.Title+"\u201d")
		}
	}
	switch more := len(ids) - len(names); {
	case len(names) == 0 && more == 1:
		return "an agent works"
	case len(names) == 0:
		return fmt.Sprintf("%d agents work", more)
	case more > 0:
		return fmt.Sprintf("%s and %d more work", strings.Join(names, ", "), more)
	case len(names) == 1:
		return names[0] + " works"
	}
	return strings.Join(names, ", ") + " work"
}

// prepare writes the plan, and starts who watches. No agent works and none can begin.
func (u *Updater) prepare(b built) error {
	service, err := restarts()
	if err != nil {
		return err
	}
	runs, err := sum("/proc/self/exe")
	if err != nil {
		return err
	}
	if got, err := sum(next(u.program)); err != nil || got != b.Swarm {
		return errors.Join(err, fmt.Errorf("%s is not what was built", next(u.program)))
	}
	// What runs is the way back, also if somebody has built another one in its place.
	if now, err := sum(u.program); err != nil || now != runs {
		if _, err := place("/proc/self/exe", u.program); err != nil {
			return err
		}
	}
	if _, err := place("/proc/self/exe", u.home.file("old", "swarm")); err != nil {
		return err
	}
	pid := os.Getpid()
	u.plan = plan{built: b, Program: u.program, Runs: runs, Args: os.Args, Umask: run.Umask(), Pid: pid, Started: started(pid), Boot: boot(), Service: service}
	for _, f := range []string{whyFile, endFile} {
		os.Remove(u.home.file(f))
	}
	if err := u.home.save(u.plan, stopping); err != nil {
		return err
	}
	if err := u.home.watch(u.program, u.plan.Umask, os.Stderr); err != nil {
		u.home.tidy(u.program)
		return err
	}
	return nil
}

// HandOver makes this process the newer Swarm, once everything else in it has ended. If that
// fails it becomes the one that it was.
func (u *Updater) HandOver(lock *os.File) error {
	log.Printf("dev mode: goes over to commit %.9s", u.plan.Commit)
	err := u.home.handOver(u.plan, lock)
	if e := u.home.fail(u.plan.Commit, "the new Swarm could not be started: "+err.Error()); e != nil {
		log.Printf("dev mode: %v", e)
	}
	u.home.tidy(u.program)
	os.Remove(u.home.file("old", "swarm.db"))
	lock.Close()
	return become(u.program, u.plan.Umask)
}
