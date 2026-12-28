package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

// again checks what the check of a commit costs the agents: nobody waits until it can have the
// computer, its second try finds what the first one left, and newer work takes the place of that.
func again() {
	fmt.Println("again: a check that wants the computer, beside a command that sleeps")
	w := newWorld(1, 1, 100)
	defer w.end()
	Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{w.repo}}))
	mark := func(n string) string { return filepath.Join(w.top, n) }
	remote := mark("remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
		Wrong("git init: %s", out)
	}
	commit := func(what string) string {
		w.git("commit", "-q", "--allow-empty", "-m", what)
		return w.git("rev-parse", "HEAD")
	}
	w.git("stash", "-q")

	// The first try always fails. The second is good, unless the commit has the file bad.
	put(mark("check.sh"), `try=first; test -e "$SWARM_AGAIN/x" && try=second
echo $(git rev-parse HEAD) $try >> `+mark("log")+`
touch "$SWARM_AGAIN/x"
until test -e `+mark("go")+`; do sleep 0.1; done
test $try = second && ! test -e bad
`)
	tries := func() string {
		b, _ := os.ReadFile(mark("log"))
		return strings.TrimSpace(string(b))
	}
	state := func() wire.Delivery { return Must(w.C.Delivery(bg, "Shop")) }

	// One command sleeps for longer than all of this takes, so the check finds no moment for itself.
	put(mark("go"), "")
	done := Quiet() // before anything that the short commands are measured beside
	sleeps := w.agent("Sleeps")
	w.send(sleeps, heavy("touch "+mark("sleeps")+"; sleep 200", 300))
	until("a command that sleeps", 20*time.Second, func() bool { return there(mark("sleeps")) })
	first := w.git("rev-parse", "HEAD")
	yes, main, check := true, "main", "sh "+mark("check.sh")
	Must(w.C.SetDelivery(bg, "Shop", wire.DeliveryChange{On: &yes, Check: &check, Remote: &remote, Branch: &main, From: &main}))
	until("a check that wants the computer", 20*time.Second, func() bool { d := state(); return d.State == wire.DeliverWaits && strings.Contains(d.Why, "again") })
	began := time.Now()
	var ids []string
	for n := range 3 {
		id := w.agent(fmt.Sprint("Is short ", n))
		w.send(id, heavy("echo built", 5), use("wait", in{}), heavy("echo built", 5), use("wait", in{}))
		ids = append(ids, id)
	}
	for _, id := range ids {
		s, a := w.done(id, 0)
		all := ""
		for _, m := range a {
			all += m.Text + "\n"
		}
		if strings.Count(all, "built") < 2 || strings.Contains(all, "check of a commit") {
			Wrong("%s stood behind the check: %q", s.Title, all)
		}
	}
	// Two turns are always there, and a third comes after 3 s of full processors.
	Number("again: short commands of three agents while a check wants the computer, s", time.Since(began).Seconds(), 25)
	done()
	until("the answer of a check beside a command that sleeps", 40*time.Second, func() bool { return state().State == wire.DeliverDone })
	if got, want := tries(), first+" first\n"+first+" second"; got != want {
		Wrong("the tries were\n%s\nand not\n%s", got, want)
	}
	if Must(w.C.Session(bg, sleeps)).Status != wire.Running {
		Wrong("the command that sleeps ended before the check, so this shows nothing")
	}
	Must(w.C.Stop(bg, sleeps))

	// A bad commit, and newer work on it while its first try runs: the newer one is checked, and both
	// are named.
	Must(0, os.Remove(mark("go")))
	Must(0, os.Remove(mark("log")))
	put(filepath.Join(w.repo, "bad"), "x\n")
	w.git("add", "bad")
	bad := commit("is bad")
	Must(w.C.SetDelivery(bg, "Shop", wire.DeliveryChange{On: &yes})) // so that it looks now
	until("the check of a bad commit", 20*time.Second, func() bool { return tries() != "" })
	newer := commit("has it too")
	put(mark("go"), "")
	until("a bad commit", time.Minute, func() bool { return state().State == wire.DeliverBad })
	if d := state(); d.Commit != newer || !strings.Contains(d.Why, bad[:9]) {
		Wrong("a bad commit that newer work hid is not named: %.9s, %s; it was %.9s", d.Commit, d.Why, bad)
	}
	if got, want := tries(), bad+" first\n"+newer+" first\n"+newer+" second"; got != want {
		Wrong("the tries were\n%s\nand not\n%s", got, want)
	}
	if out, _ := exec.Command("git", "--git-dir="+remote, "rev-parse", "main").Output(); strings.TrimSpace(string(out)) != first {
		Wrong("a bad commit was pushed: %s", out)
	}
}
