package dev

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// How the new Swarm takes over.
//
// The process stays the same one: it ends all that it does, and then becomes the new program. So
// for systemd, for the app and in a terminal it is still the Swarm that was started there. The
// new program runs from beside the old one, and gets its place only once it has answered for a
// while. Until then, whoever starts Swarm in the normal way starts the old one, which finds the
// plan of the update and puts everything back. So it does not matter when something is killed.
//
// A second process watches from outside, see watch.go. It ends a new Swarm that does not
// answer, gives one that does its place, and starts the old one if nobody else would.

// plan is all of this on the disk. Only the Swarm that has the lock of the folder writes it, and
// once the new one is tried, only who watches.
type plan struct {
	built
	Phase   string
	At      time.Time // when the phase began
	Program string    // the place of the program
	Runs    string    // the sum of the old one, which is there
	Args    []string
	Umask   int
	Pid     int
	Started string // of the process, or its number could be that of another one
	Boot    string // which start of the computer
	Service bool   // systemd starts Swarm again
	Kept    bool   // the database from before is in old
}

const (
	stopping = "stopping" // the old Swarm ends what it does. Nothing has changed yet
	trying   = "trying"   // the new one runs
	works    = "works"    // it has answered. Now it gets its place, and there is no way back
)

// Files beside the plan.
const (
	planFile = "plan.json"
	whyFile  = "why"     // who watches has ended the new Swarm, for this reason
	endFile  = "ended"   // somebody has ended Swarm on purpose, so nobody starts it again
	saidFile = "try.log" // what the new Swarm said while it was tried
)

func (h home) plan() (p plan, there bool, err error) {
	err = h.read(planFile, &p)
	if errors.Is(err, os.ErrNotExist) {
		return p, false, nil
	}
	return p, true, err
}

func (h home) save(p plan, phase string) error {
	p.Phase, p.At = phase, time.Now()
	return h.write(planFile, p)
}

// tidy removes what an update leaves. The plan goes first: without it nothing else counts.
func (h home) tidy(program string) {
	all := []string{h.file(planFile), h.file(whyFile), h.file(endFile), h.file(saidFile), next(program), next(app(program))}
	for _, path := range licenses(program) {
		all = append(all, next(path))
	}
	for _, path := range all {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("dev mode: %v", err)
		}
	}
}

// settle gives the new programs their place. It can be done again if it was cut off.
func (h home) settle(p plan) error {
	if p.Phase != works {
		if err := h.save(p, works); err != nil {
			return err
		}
	}
	give := func(path, want string) error {
		if got, err := sum(next(path)); want == "" || err != nil || got != want {
			return nil // it is there already
		}
		now := time.Now()
		os.Chtimes(next(path), now, now) // the app that runs goes by the time to tell which is newer
		return move(next(path), path)
	}
	if p.App != "" && exists(next(app(p.Program))) {
		if _, err := place(app(p.Program), h.file("old", "swarm-app")); err != nil {
			return err
		}
	}
	if err := errors.Join(give(p.Program, p.Swarm), give(app(p.Program), p.App)); err != nil {
		return err
	}
	for _, path := range licenses(p.Program) {
		if exists(next(path)) {
			if err := move(next(path), path); err != nil {
				return err
			}
		}
	}
	if !p.Kept { // the old program can use the database of now
		os.Remove(h.file("old", "swarm.db"))
	}
	s := h.state()
	if s.Last != "" {
		s.Last = ""
		if err := h.write("state.json", s); err != nil {
			return err
		}
	}
	h.tidy(p.Program)
	return nil
}

// recover puts right what an update left that did not come to its end. The caller has the lock
// of the folder, so no other Swarm runs in it.
func (h home) recover(l *os.File) error {
	if w, err := flock(h.file(watchFile), 10*time.Second); err == nil {
		defer w.Close() // who watches is done with what it was doing
	}
	p, there, err := h.plan()
	if err != nil {
		return fmt.Errorf("the plan of an update cannot be read: %w", err)
	}
	program, err := Program()
	if err != nil {
		return err
	}
	if !there {
		h.tidy(program)
		return nil
	}
	switch p.Phase {
	case works:
		if err := h.settle(p); err != nil {
			return err
		}
		if mine, err := sum("/proc/self/exe"); err == nil && mine != p.Swarm {
			if now, err := sum(p.Program); err == nil && now == p.Swarm {
				l.Close()
				return become(p.Program, p.Umask)
			}
		}
		return nil
	case trying:
		note := ""
		if p.Kept {
			if note, err = h.returnDatabase(p.From); err != nil {
				return fmt.Errorf("the database cannot go back to how it was before the update to %s, which is in %s: %w", called(p.Commit), h.file("old", "swarm.db"), err)
			}
		}
		if h.has(endFile) || p.Boot != boot() {
			log.Printf("dev mode: Swarm ended while %s was being tried, so that is done again. %s", called(p.Commit), note)
			break
		}
		why := "the new Swarm ended before it had answered for long enough"
		if b, err := os.ReadFile(h.file(whyFile)); err == nil {
			why = string(b)
		}
		if b, err := os.ReadFile(h.file(saidFile)); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			why += ". It said:\n" + tail(string(b), 1500)
		}
		if note != "" {
			why += "\n" + note
		}
		if err := h.fail(p.Commit, why); err != nil {
			return err
		}
		log.Printf("dev mode: went back from %s: %s", called(p.Commit), why)
	}
	h.tidy(p.Program)
	os.Remove(h.file("old", "swarm.db")) // it is in use again, or was never needed
	return nil
}

// Program is the place of the program that runs, also if another one is there by now. Whoever writes down where Swarm
// is takes it from here: a new Swarm that is being tried runs from beside its place, under a name that is soon gone.
func Program() (string, error) {
	path, err := os.Readlink("/proc/self/exe")
	if err != nil { // not on Linux, where there are no updates
		return os.Executable()
	}
	path = strings.TrimSuffix(path, " (deleted)")
	if own, is := strings.CutSuffix(path, next("")); is && exists(own) { // the old one is there until the new one is
		path = own
	}
	return path, nil
}

// become makes this process another program, with the same arguments.
func become(program string, umask int, env ...string) error {
	was := syscall.Umask(umask) // the new one takes it for the person's
	err := syscall.Exec(program, os.Args, append(os.Environ(), env...))
	syscall.Umask(was)
	return fmt.Errorf("start %s: %w", program, err)
}

// watch starts the process that watches. It gets a parent that ends at once, so that it
// belongs to nobody.
func (h home) watch(program string, umask int, said *os.File) error {
	cmd := exec.Command(program, "dev-watch", "apart", string(h))
	cmd.SysProcAttr, cmd.Stderr = &syscall.SysProcAttr{Setsid: true}, said
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("start the process that watches the update: %w", err)
	}
	for end := time.Now().Add(5 * time.Second); !h.watched(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			return errors.New("the process that watches the update did not start")
		}
	}
	return nil
}

// watched says whether that process is there: it has a lock.
func (h home) watched() bool {
	f, err := flock(h.file(watchFile), 0)
	if err == nil {
		f.Close()
	}
	return err != nil
}

// End says that Swarm was ended on purpose. An update that is being tried is then neither good
// nor bad, and nobody starts Swarm again.
func End(dir string) {
	h := home(dir)
	if !h.has(planFile) {
		return
	}
	if err := os.WriteFile(h.file(endFile), nil, 0o600); err != nil {
		log.Printf("dev mode: %v", err)
	}
}

func abs(dir string) string {
	if full, err := filepath.Abs(dir); err == nil {
		return full
	}
	return dir
}
