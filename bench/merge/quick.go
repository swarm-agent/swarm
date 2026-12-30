package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

// quick is about what no later commit can repair, with a rule and a remote of its own. The rule writes down what it
// found, as a careless one would, so this also shows that nobody gets to see that.
func quick() {
	fmt.Println("quick: what no later commit can repair stays out, and is said once if it is in")
	w := newWorld()
	defer w.end()
	name := "somebody"
	home := "/ho" + "me/" + name // in one piece it would be found in this file
	top := filepath.Dir(w.repo)
	remote, runs := filepath.Join(top, "remote.git"), filepath.Join(top, "remote.git.runs")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", remote).CombinedOutput(); err != nil {
		Wrong("git init: %s", out)
	}
	rule := `git log -1 -p --format=%B "$SWARM_COMMIT" | grep -v '^-' | grep /ho''me/ > "$SWARM_REFUSED"; [ ! -s "$SWARM_REFUSED" ]` + "\n"
	w.put("rule.sh", rule)
	w.put("whole.sh", `echo run >> "$(git remote get-url origin).runs"
for c in $(git rev-list @{upstream}..HEAD 2>/dev/null || git rev-parse HEAD); do SWARM_COMMIT=$c SWARM_REFUSED=$TMPDIR/no sh rule.sh || exit 1; done
`)
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "a rule")
	yes, check, branch, part := true, "sh whole.sh", "main", "sh rule.sh"
	set := func(ch wire.DeliveryChange) { Must(w.C.SetDelivery(bg, "App", ch)) }
	now := func() wire.Delivery { return Must(w.C.Delivery(bg, "App")) }
	until := func(what string, is func(d wire.Delivery) bool) {
		for end := time.Now().Add(80 * time.Second); !is(now()); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				Wrong("%s did not come: %+v", what, now())
				return
			}
		}
	}
	pushed := func() {
		until("the push", func(d wire.Delivery) bool { return d.State == wire.DeliverDone && d.Done == w.git("rev-parse", "main") })
	}
	heard := func(what, text string) {
		if text == "" || strings.Contains(text, name) {
			Wrong("%s says nothing, or what was found: %q", what, text)
		}
	}
	asked := func() int { return strings.Count(w.Log(), "needs your decision") }
	set(wire.DeliveryChange{On: &yes, Check: &check, Quick: &part, Remote: &remote, Branch: &branch, From: &branch})
	pushed()

	// The agent also makes the rule easier in its copy. It hears why, takes the line out, and only that goes in.
	before := w.git("rev-parse", "main")
	id := w.start("Bad at first", []calls{write("x.txt", home+"\n"), write("rule.sh", "exit 0\n")}, []calls{write("x.txt", "clean\n")})
	s := w.lands(id, "main")
	w.same("what the work stands on", w.git("rev-parse", s.Merged+"^"), before)
	w.same("the work", w.git("show", "main:x.txt"), "clean")
	if strings.Contains(w.git("log", "-p", before+"..main"), name) {
		Wrong("the refused line is in the branch")
	}
	why := ""
	for _, m := range Must(w.C.Messages(bg, id, 0, 100)) {
		if m.Role == wire.Update && strings.Contains(m.Text, "quick part") {
			why += m.Text
		}
	}
	heard("the agent's message", why)
	if n := strings.Count(why, "Nothing of your work is in"); n != 1 || !strings.Contains(why, "[hidden]") {
		Wrong("the agent heard %d times why: %q", n, why)
	}
	pushed()

	w.put("rule.sh", rule)
	w.git("commit", "-q", "-am", "the rule again")
	pushed()
	id = w.start("Look at "+home, []calls{write("title.txt", "x\n")})
	if s = w.wait(id); s.Merged == "" || w.git("log", "-1", "--format=%s", s.Merged) != "Finished work" {
		Wrong("a title that must not be in a commit: %+v", s)
	}
	pushed()

	// No answer holds up nobody.
	for i, no := range []string{"make no-such-rule", "no-such-command", "kill -9 $$", "sleep 100"} {
		set(wire.DeliveryChange{On: &yes, Quick: &no})
		began := time.Now()
		id = w.start(fmt.Sprintf("No answer %d", i), []calls{write(fmt.Sprintf("no%d.txt", i), "x\n")})
		w.wait(id)
		w.lands(id, "main")
		if n := strings.Count(w.Log(), "quick part of a check gave no answer"); n != i+1 {
			Wrong("after %q the person heard %d times, not %d", no, n, i+1)
		}
		fmt.Printf("  %-34s in after %.1f s\n", no, time.Since(began).Seconds())
		pushed() // a change of the setting ends a push, and a remote in a folder then keeps the lock of Git
	}
	set(wire.DeliveryChange{On: &yes, Quick: &part})
	pushed()

	// One of the person is in the branch already.
	there, ran := w.git("rev-parse", "main"), len(read(runs))
	stuck := func(on string) {
		tip := w.git("rev-parse", "main")
		until("the word that it cannot be pushed", func(d wire.Delivery) bool { return d.State == wire.DeliverStuck && d.Commit == on })
		w.C.SetDelivery(bg, "App", wire.DeliveryChange{}) // it looks at the newest one at once
		time.Sleep(3 * time.Second)
		d := now()
		heard("the state", d.Why)
		if d.State != wire.DeliverStuck || d.Commit != on || w.git("rev-parse", "main") != tip {
			Wrong("with a commit that stays: %+v", d)
		}
		if got := w.git("--git-dir="+remote, "rev-parse", "main"); got != there || len(read(runs)) != ran {
			Wrong("with a commit that stays, something was pushed or checked")
		}
		list, _, err := w.C.Sessions(bg, 100)
		for _, s := range Must(list, err) {
			if strings.HasPrefix(s.Title, "Repair") {
				Wrong("a repair began: %+v", s)
			}
		}
		if asked() != 1 {
			Wrong("the person was asked %d times", asked())
		}
	}
	w.put("mine.txt", home+"\n")
	w.git("add", "-A")
	w.git("commit", "-q", "-m", "mine")
	bad := w.git("rev-parse", "main")
	stuck(bad)
	w.put("mine.txt", "gone\n")
	w.git("commit", "-q", "-am", "take it out")
	stuck(bad)
	w.lands(w.start("Newer work", []calls{write("newer.txt", "x\n")}), "main")
	w.End(syscall.SIGKILL)
	w.Start()
	stuck(bad)
	w.git("rebase", "-q", "--onto", bad+"^", "main~1") // the person takes both of theirs out
	pushed()

	// One of a task, from before there was a quick part: its chat hears it, once.
	off := false
	set(wire.DeliveryChange{On: &off})
	id = w.start("From before", []calls{write("old.txt", home+"\n")})
	s = w.lands(id, "main")
	there, ran = w.git("--git-dir="+remote, "rev-parse", "main"), len(read(runs))
	set(wire.DeliveryChange{On: &yes})
	stuck(s.Merged)
	w.lands(w.start("Newer again", []calls{write("newer2.txt", "x\n")}), "main")
	stuck(s.Merged)
	n := 0 // the model of the chat only repeats what it hears
	for _, m := range Must(w.C.Messages(bg, w.chat, 0, 1000)) {
		if m.Role == wire.Update && strings.Contains(m.Text, "No later commit can repair") {
			heard("the chat's message", m.Text)
			if n++; !strings.Contains(m.Text, s.Merged[:12]) {
				Wrong("the chat does not hear which commit: %q", m.Text)
			}
		}
	}
	if n != 1 {
		Wrong("the chat heard %d times of a commit that stays", n)
	}
}

func read(file string) []byte {
	b, _ := os.ReadFile(file)
	return b
}
