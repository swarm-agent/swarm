package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/wire"

	_ "github.com/ncruces/go-sqlite3/driver"
)

// inUse is that nothing but the person changes which provider is used.
func inUse() {
	fmt.Println("inuse: only the person changes the provider")
	// A Claude Code that is signed out, so that it does not matter who runs this.
	bin := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(bin)
	Must(0, os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho '{\"loggedIn\": false}'\n"), 0o700))
	path := os.Getenv("PATH")
	Must(0, os.Setenv("PATH", bin+":"+path))
	defer os.Setenv("PATH", path)

	w := begin(false)
	defer w.end()
	set := func(key string) string {
		var list []wire.Setting
		Must(0, w.C.Settings(bg, &list))
		for _, s := range list {
			if s.Key == key {
				return string(s.Value)
			}
		}
		return ""
	}
	// uses says which provider new work goes to, or why it goes to none.
	uses := func(when, name, why string) {
		s, err := w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: when})
		if name != "" && set(wire.InUse) != `"`+name+`"` {
			Wrong("%s: in use is %s, not %s", when, set(wire.InUse), name)
		}
		switch {
		case why != "" && (err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "Use this one")):
			Wrong("%s: a new thread has %q and says %v, not %q", when, s.Model, err, why)
		case why == "" && (err != nil || !strings.HasPrefix(s.Model, name+"/")):
			Wrong("%s: a new thread has %q, not one of %s: %v", when, s.Model, name, err)
		}
	}
	again := func(change ...string) {
		w.End(syscall.SIGKILL)
		db := Must(sql.Open("sqlite3", filepath.Join(w.Dir, "swarm.db")))
		for _, q := range change {
			Must(db.Exec(q))
		}
		Must(0, db.Close())
		w.Start()
	}
	connect := func(name string) { Must(w.C.SetKey(bg, name, w.at.Key(name))) }

	connect("openrouter")
	uses("the first one", "openrouter", "")
	connect("fireworks") // before it in the alphabet
	uses("a second one", "openrouter", "")
	again()
	uses("after a restart", "openrouter", "")

	// It has trouble, and is removed.
	good := w.at.Key("openrouter")
	w.used = append(w.used, secret())
	w.at.Take("openrouter", w.used[len(w.used)-1])
	again()
	uses("with a key that is not good any more", "openrouter", "OpenRouter is in use and cannot work now")
	w.at.Take("openrouter", good)
	Must(w.C.SetKey(bg, "openrouter", ""))
	uses("removed", "openrouter", "There is no key for OpenRouter")
	again()
	uses("removed, after a restart", "openrouter", "There is no key for OpenRouter")

	// The check of a command goes nowhere else either. It waits for the person and says why.
	Must(0, w.C.Set(bg, "checks", map[string]string{}))
	repo := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(repo)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	agent := Must(w.C.Create(bg, wire.NewSession{Title: "a check", Model: "fireworks/" + services["fireworks"], Repo: repo}))
	Must(w.C.Send(bg, agent.ID, "", Plan(Turn{Calls: []Call{bash("python3 -c 'print(1)'")}}, Turn{Text: "Done."})))
	if s, _ := w.ended(agent.ID); s.Asks == nil || !strings.Contains(s.Asks.Why, "OpenRouter is in use and cannot work now") {
		Wrong("the check of a command without the provider in use: %s, %+v", s.Status, s.Asks)
	} else {
		Must(w.C.Answer(bg, s.ID, s.Asks.Call, false))
		w.ended(s.ID)
	}
	connect("openrouter")
	uses("connected again", "openrouter", "")

	// A model that was chosen by hand stays, until the person uses another provider.
	hand := wire.Agent{Model: "openrouter/" + services["openrouter"], Effort: "high"}
	for _, key := range []string{"orchestrator", "tasks", "checks"} {
		Must(0, w.C.Set(bg, key, hand))
	}
	connect("google")
	for _, key := range []string{"orchestrator", "tasks", "checks"} {
		var a wire.Agent
		if json.Unmarshal([]byte(set(key)), &a); a != hand {
			Wrong("the model chosen for %s is %+v after another provider was connected", key, a)
		}
	}
	for name, why := range map[string]string{"openai": "cannot be used now", "nobody": "no provider called", "script": "recommends no model"} {
		if err := w.C.Set(bg, wire.InUse, name); err == nil || !strings.Contains(err.Error(), why) {
			Wrong("%s can be used: %v", name, err)
		}
	}
	Must(0, w.C.Set(bg, wire.InUse, "fireworks"))
	uses("chosen by the person", "fireworks", "")
	for _, key := range []string{"orchestrator", "tasks", "checks"} {
		if set(key) != "{}" {
			Wrong("the model for %s is still %s after another provider is used", key, set(key))
		}
	}

	// Who worked before Swarm kept it goes on with the one of the newest thread, ready or not.
	older := []string{"delete from settings where key='provider'", "delete from sessions where kind='chat'"}
	thread := func(id, model string, at time.Time) string {
		return fmt.Sprintf("insert into sessions(id,title,model,status,kind,created,updated) values('%s','old','%s','idle','chat',%d,%d)", id, model, at.UnixMilli(), at.UnixMilli())
	}
	now := time.Now()
	again(append(older, thread("sold1", "fireworks/x", now.Add(-time.Hour)), thread("sold2", "openrouter/x", now))...)
	uses("with older work", "openrouter", "")
	again(append(older, thread("sold1", "fireworks/x", now.Add(-time.Hour)), thread("sold2", "openai/x", now))...)
	uses("with older work on one that is not connected", "openai", "OpenAI is in use and cannot work now")

	// Without any work nobody can know which of several it is, and the alphabet does not say it.
	again("delete from settings where key='provider'", "delete from sessions")
	uses("several and no work", "", "none is in use yet")
	if got := set(wire.InUse); got != "" {
		Wrong("several and no work: %s was taken", got)
	}
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"}))
}
