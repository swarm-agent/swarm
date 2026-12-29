package kit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// Lived is what somebody has in a Swarm that they have used for a while, besides projects and their work: a pinned and an
// archived thread, files with versions, one of them put aside, an automation, something remembered, and a companion with a name and a conversation.
// Any test that changes the program under a Swarm can use it: Live before, and Now before and after, which has to be the same.
type Lived struct {
	Plan string // the file with two versions, as a path on the disk

	c          *client.Client
	dir        string
	sessions   []string
	plan, list string // the IDs of files
	n          int
}

const (
	oldPlan, newPlan = "Sell tea\n", "Sell tea and cake\n"
	planPath         = "plans/shop.md"
	listPath         = "plans/list.md"
)

// Live makes all of it through a Swarm that runs in this folder with --script-model and has this project.
func Live(c *client.Client, dir, project string) (*Lived, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	l := &Lived{c: c, dir: dir, Plan: filepath.Join(dir, "files", planPath)}
	type in = map[string]any
	plan, err := l.thread("Plan the shop")
	if err != nil {
		return nil, err
	}
	daily, err := l.thread("Look after the tea")
	if err != nil {
		return nil, err
	}
	old, err := l.thread("An old idea")
	if err != nil {
		return nil, err
	}
	o, err := c.Companion(bg)
	if err != nil {
		return nil, err
	}
	l.sessions = append(l.sessions, o.Session.ID)
	for _, t := range []struct {
		session, text, says string
		tool                string
		input               any
	}{
		{plan, "Write a plan", "The plan is there.", "write", in{"path": l.Plan, "text": oldPlan}},
		{plan, "Give it tags", "It has two.", "write", in{"path": l.Plan + ".tags", "text": "shop plan"}},
		{plan, "We sell cake too", "It is in the plan.", "write", in{"path": l.Plan, "text": newPlan}},
		{daily, "Water the tea every day", "I look after it.", "set_automation", in{"name": "Water the tea", "note": "Water the tea.", "project": project, "every_minutes": 1440}},
		{plan, "I never drink coffee", "I keep that in mind.", "remember", in{"add": []string{"Never drinks coffee"}}},
		{old, "Shall we sell coffee?", "Better not.", "", nil},
		{o.Session.ID, "How are things?", "All is quiet.", "", nil},
	} {
		if err := l.turn(t.session, t.text, t.says, t.tool, t.input); err != nil {
			return nil, err
		}
	}
	if _, err := c.SetModel(bg, o.Session.ID, wire.Agent{}); err != nil { // that of the setting again
		return nil, err
	}
	for key, value := range map[string]any{wire.Pinned + plan: true, wire.Archived + old: true, wire.CompanionName: "Max"} {
		if err := c.Set(bg, key, value); err != nil {
			return nil, err
		}
	}
	// Two commands of an agent in one turn: nobody knows for certain whose the first state is, so it is put aside.
	add := func(what string) []provider.Call {
		b, _ := json.Marshal(in{"command": "echo " + what + " >> $SWARM_FILES/" + listPath + "; sleep 1"})
		return []provider.Call{{Name: "bash", Input: b}}
	}
	task, err := c.StartTask(bg, wire.NewTask{Project: project, Title: "Write a list", Brief: "Write a list",
		Model: plays(0, "It is written.", add("tea"), add("cake")).Model})
	if err != nil {
		return nil, err
	}
	l.sessions = append(l.sessions, task.ID)
	if err := l.until(task.ID, "It is written."); err != nil {
		return nil, err
	}
	all, err := c.Files(bg, wire.FilesQuery{Limit: 100})
	if err != nil {
		return nil, err
	}
	for _, f := range all.Files {
		switch {
		case f.Path == planPath && f.N == 2 && len(f.Tags) == 2:
			l.plan = f.ID
		case f.Path == listPath && f.Aside == 1:
			l.list = f.ID
		}
	}
	if l.plan == "" || l.list == "" {
		return nil, fmt.Errorf("the files are not as they should be: %+v", all.Files)
	}
	now, err := l.Now()
	if err != nil {
		return nil, err
	}
	for _, want := range []string{oldPlan, newPlan, "Water the tea", "Never drinks coffee", `"Max"`, "All is quiet.", "Better not."} {
		if b, _ := json.Marshal(want); !strings.Contains(now, want) && !strings.Contains(now, strings.Trim(string(b), `"`)) {
			return nil, fmt.Errorf("%q is not there: %s", want, now)
		}
	}
	return l, nil
}

// plays is a script that says and does this in answer to the message after so many.
func plays(after int, says string, steps ...[]provider.Call) wire.Agent {
	v := url.Values{}
	for range after {
		v.Add("do", "")
		v.Add("say", "")
	}
	v.Add("do", script.Calls(steps...))
	v.Add("do", "")
	v.Add("say", says)
	return wire.Agent{Model: "script/" + v.Encode()}
}

func (l *Lived) thread(title string) (string, error) {
	s, err := l.c.Create(bg, wire.NewSession{Key: "lived " + title, Kind: wire.Chat, Title: title})
	l.sessions = append(l.sessions, s.ID)
	return s.ID, err
}

// turn is one message of the person, and an answer that uses at most one tool.
func (l *Lived) turn(session, text, says, tool string, input any) error {
	had, err := l.c.Messages(bg, session, 0, 1000)
	if err != nil {
		return err
	}
	asked := 0
	for _, m := range had {
		if m.Role == "user" || m.Role == wire.Update {
			asked++
		}
	}
	var steps [][]provider.Call
	if tool != "" {
		b, err := json.Marshal(input)
		if err != nil {
			return err
		}
		steps = [][]provider.Call{{{Name: tool, Input: b}}}
	}
	if _, err := l.c.SetModel(bg, session, plays(asked, says, steps...)); err != nil {
		return err
	}
	l.n++
	if _, err := l.c.Send(bg, session, fmt.Sprint("lived-", l.n), text); err != nil {
		return err
	}
	if err := l.until(session, says); err != nil {
		return err
	}
	return nil
}

func (l *Lived) until(session, says string) error {
	for end := time.Now().Add(time.Minute); ; time.Sleep(30 * time.Millisecond) {
		s, err := l.c.Session(bg, session)
		if err != nil {
			return err
		}
		all, err := l.c.Messages(bg, session, 0, 1000)
		if err != nil {
			return err
		}
		if len(all) > 0 && s.Status == wire.Idle && all[len(all)-1].Text == says {
			return nil
		}
		if s.Status == wire.Failed || time.Now().After(end) {
			return fmt.Errorf("%s did not say %q: it is %s, %s, and has %+v", s.Title, says, s.Status, s.Error, all)
		}
	}
}

// Now is all of it as Swarm gives it now, as text. Of a content that is not there it has the reason.
func (l *Lived) Now() (string, error) {
	var lines []string
	add := func(what string, v any, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		b, err := json.Marshal(v)
		lines = append(lines, what+": "+string(b))
		return err
	}
	for _, id := range l.sessions {
		s, err := l.c.Session(bg, id)
		if err := add("thread", []string{s.ID, s.Kind, s.Title, s.Status}, err); err != nil {
			return "", err
		}
		all, err := l.c.Messages(bg, id, 0, 1000)
		if err := add("its messages", all, err); err != nil {
			return "", err
		}
	}
	list, err := l.c.Automations(bg)
	if err := add("automations", list, err); err != nil {
		return "", err
	}
	o, err := l.c.Companion(bg)
	if err := add("companion", []string{o.Session.ID, o.Name}, err); err != nil {
		return "", err
	}
	var settings []wire.Setting
	if err := l.c.Settings(bg, &settings); err != nil {
		return "", err
	}
	for _, s := range settings {
		if is, _ := s.Mark(); is || s.Key == "remembered" {
			lines = append(lines, s.Key+": "+string(s.Value))
		}
	}
	for _, id := range []string{l.plan, l.list} {
		f, err := l.c.FileVersions(bg, id, 0)
		if err := add("file", f, err); err != nil {
			return "", err
		}
		b, err := os.ReadFile(filepath.Join(l.dir, "files", f.File.Path))
		if err := add("on the disk", string(b), err); err != nil {
			return "", err
		}
		for _, v := range f.Versions {
			lines = append(lines, fmt.Sprintf("version %d: %s", v.N, content(l.c.FileContent(bg, id, v.N))))
			for i := range v.Aside {
				lines = append(lines, fmt.Sprintf("put aside %d: %s", i+1, content(l.c.FileAside(bg, id, v.N, i+1))))
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

func content(r io.ReadCloser, err error) string {
	if err != nil {
		return "missing: " + err.Error()
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		return "broken: " + err.Error()
	}
	return string(b)
}

// Lose deletes the content of the old version of the plan, as somebody else than Swarm could. back puts it there again.
func (l *Lived) Lose() (back func() error, err error) {
	f, err := l.c.FileVersions(bg, l.plan, 0)
	if err != nil {
		return nil, err
	}
	hash := f.Versions[len(f.Versions)-1].Hash
	at := filepath.Join(l.dir, "versions", hash[:2], hash)
	if err := os.Rename(at, at+".lost"); err != nil {
		return nil, err
	}
	now, err := l.Now()
	if err == nil && (!strings.Contains(now, "version 1: missing: ") || !strings.Contains(now, "version 2: "+newPlan)) {
		err = fmt.Errorf("only the old version should be missing: %s", now)
	}
	return func() error { return os.Rename(at+".lost", at) }, err
}
