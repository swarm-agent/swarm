package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/wire"
)

var bg = context.Background()

// companion shows what the companion still has after its conversation was made shorter: by Claude Code, and by Swarm
// itself for a service with a plain API. Each does it between two turns and in the middle of one. All of Swarm runs,
// and every request to the model after that is looked at. The model is played, and its notes hold nothing: so what a
// request has in it, Swarm gave.
type companion struct {
	*kit.Swarm
	id    string
	thing wire.Goal

	mu    sync.Mutex
	turns []standin.Turn // what the model does next
	asked []string       // the requests of Claude Code, as text; empty for one that wants notes
}

const (
	service = "openrouter"
	little  = "qwen/qwen-2.5-coder-32b-instruct" // holds 32,768 tokens
	empty   = "NOTHING IS KNOWN"                 // the notes for Claude Code
	fills   = 990_000                            // tokens that the played model says it has read, of a million
)

// next is the turn that is due.
func (c *companion) next() standin.Turn {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.turns) == 0 {
		return standin.Turn{Text: "fine"}
	}
	t := c.turns[0]
	c.turns = c.turns[1:]
	return t
}

// ServeHTTP plays Anthropic. Claude Code knows how full the model is from the tokens that this says.
func (c *companion) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var in struct {
		System   json.RawMessage
		Messages []struct{ Content json.RawMessage }
	}
	if r.URL.Path != "/v1/messages" || json.Unmarshal(b, &in) != nil || len(in.Messages) == 0 {
		w.WriteHeader(404)
		return
	}
	all := texts(in.System)
	last := ""
	for _, m := range in.Messages {
		last = texts(m.Content)
		all += last
	}
	t, tokens := standin.Turn{Text: "<summary>" + empty + "</summary>"}, 1000
	notes := strings.Contains(last, "a <summary> block")
	if notes {
		all = ""
	} else if t = c.next(); strings.Contains(t.Text, "FULL") {
		tokens = fills
	}
	c.mu.Lock()
	c.asked = append(c.asked, all)
	c.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	out := &stream{w: w}
	out.event("message_start", object{"message": object{"id": fmt.Sprint("msg_", time.Now().UnixNano()), "type": "message", "role": "assistant", "model": "claude-haiku-5-5", "content": []any{},
		"usage": object{"input_tokens": tokens, "output_tokens": 1}}})
	out.text(t.Text)
	why := "end_turn"
	for _, k := range t.Calls {
		why = "tool_use"
		out.block(object{"type": "tool_use", "id": fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), out.n), "name": "mcp__swarm__" + k.Name, "input": object{}},
			object{"type": "input_json_delta", "partial_json": string(kit.Must(json.Marshal(k.Input)))})
	}
	out.end(why)
}

// texts are all texts in a piece of a request.
func texts(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s + "\n"
	}
	var list []struct {
		Text    string
		Content json.RawMessage
	}
	json.Unmarshal(raw, &list)
	for _, x := range list {
		s += x.Text + "\n"
		if x.Content != nil {
			s += texts(x.Content)
		}
	}
	return s
}

func compacts(real string) {
	c := &companion{}
	at := standin.Start(map[string]string{service: "made-up"})
	defer at.Close()
	at.Hold(service+"/"+little, 32_768)
	at.Long("companion", func(int) standin.Turn { return c.next() })
	home := kit.Must(os.MkdirTemp("", "swarm-claudecode"))
	defer os.RemoveAll(home)
	defer inFront(real, home, c).Close()
	_, clean := kit.Build()
	defer clean()
	c.Swarm = &kit.Swarm{Dir: kit.Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--stand-in", at.URL}, Env: []string{"HOME=" + home, "PATH=" + home + ":" + os.Getenv("PATH")}}
	c.Start()
	defer func() {
		c.End(syscall.SIGTERM)
		if out, err := exec.Command(kit.Bin, "check", "--dir", c.Dir).CombinedOutput(); err != nil {
			say(false, "keeps", "swarm check: %s", out)
		}
		os.RemoveAll(c.Dir)
	}()
	kit.Must(0, c.C.Set(bg, "automations", object{"paused": true})) // nothing but this wakes it
	kit.Must(c.C.SetKey(bg, service, "made-up"))
	c.id = kit.Must(c.C.Companion(bg)).Session.ID
	c.prepare()

	c.goesOn("Claude Code", "claude/haiku", empty, func() []string {
		c.mu.Lock()
		defer c.mu.Unlock()
		return slices.Clone(c.asked)
	})
	c.goesOn("Swarm", service+"/"+little, "this conversation became too long for the model", func() (list []string) {
		seen, wrong := at.Seen()
		if len(wrong) > 0 {
			say(false, "keeps", "%q", wrong)
		}
		for _, r := range seen {
			all := ""
			for _, m := range r.Messages {
				all += m.Text + "\n"
			}
			if r.Notes() {
				all = ""
			}
			list = append(list, all)
		}
		return
	})
}

// prepare makes all that the companion has to know. It is long, as it can be with many goals.
func (c *companion) prepare() {
	const echo = "script/tokens=1"
	me := client.AsCompanion{C: c.C}
	kit.Must(0, c.C.Set(bg, "remembered", []string{"Is allergic to nuts"}))
	for i := range 14 {
		kit.Must(c.C.AddGoal(bg, wire.NewGoal{Want: fmt.Sprintf("room %d %s", i, strings.Repeat("with ä door ", 60)), DoneWhen: fmt.Sprintf("room %d has a door", i)}))
	}
	began := func(in wire.NewThread) string { return kit.Must(me.Start(bg, in)).ID }
	own := kit.Must(c.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Their goal", Model: echo})).ID
	c.thing = kit.Must(c.C.AddGoal(bg, wire.NewGoal{Want: "a shop for my tea", DoneWhen: "somebody can buy", Stands: "It has no till", Waits: "choose a bank", Threads: []string{own}}))
	began(wire.NewThread{Title: "Mine goal", Text: "x", Goal: c.thing.ID, Model: echo})
	began(wire.NewThread{Title: "Mine alone", Text: "x", Model: echo})
	taken := began(wire.NewThread{Title: "Taken", Text: "x", Model: echo})
	c.WaitIdle(time.Minute)
	kit.Must(c.C.Send(bg, taken, "", "I do it"))
	c.WaitIdle(time.Minute)
	busy := kit.Must(c.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Their alone", Model: "script/tokens=100000&rate=1"})).ID
	kit.Must(c.C.Send(bg, busy, "", "slowly"))
}

// says lets the person write, and the model do these turns.
func (c *companion) says(turns ...standin.Turn) {
	c.mu.Lock()
	c.turns = turns
	c.mu.Unlock()
	kit.Must(c.C.Send(bg, c.id, "", "LONG:companion. go on"))
	for end := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		s := kit.Must(c.C.Session(bg, c.id))
		if s.Status == wire.Running && time.Now().Before(end) {
			continue
		}
		if s.Status != wire.Idle {
			say(false, "keeps", "the companion is %s: %s", s.Status, s.Error)
		}
		return
	}
}

// goesOn makes the conversation shorter in both ways. look gives all requests until now, empty for one that wants notes, and
// mark is what the model reads in place of the older part.
func (c *companion) goesOn(who, model, mark string, look func() []string) {
	kit.Must(c.C.SetModel(bg, c.id, wire.Agent{Model: model}))
	call := func(name string, in object) []standin.Call { return []standin.Call{{Name: name, Input: in}} }
	filler := "FULL " + strings.Repeat("small talk ", 700)
	had := len(look())
	short := func() int { return slices.Index(look()[had:], "") }
	check := func(when, stands string, facts ...string) {
		var after []string
		if i := short(); i >= 0 {
			after = slices.DeleteFunc(look()[had+i:], func(r string) bool { return r == "" })
		}
		wants := []string{c.thing.ID + ` "a shop for my tea"`, `It counts as done when: "somebody can buy"`, fmt.Sprintf("Where it stands: %q", stands), `Waits on the person: "choose a bank"`,
			`"Their goal": ended; the person's own`, `"Mine goal": ended`, "no open goal:\n", `"Mine alone": ended`, `"Taken": ended; the person took it over`,
			"The person's own threads on no open goal in which something works:\n", `"Their alone": working`, "\n" + provider.StateEnds}
		for i := range 14 {
			wants = append(wants, fmt.Sprintf("room %d has a door", i))
		}
		var lost []string
		for i, r := range after {
			for _, want := range append(append(wants, mark), facts...) {
				if !strings.Contains(r, want) {
					lost = append(lost, fmt.Sprintf("request %d: %s", i+1, want))
				}
			}
			// So much is too long for one answer to Claude Code, and between two turns it can also come as a message.
			one, two := strings.Index(r, "(piece 1 of "), strings.Index(r, "(piece 2 of ")
			if mark == empty && (one < 0 || two < one) {
				lost = append(lost, fmt.Sprintf("request %d: the pieces in their order", i+1))
			}
		}
		more := ""
		if len(lost) > 3 {
			lost, more = lost[:3], fmt.Sprintf(" and %d more", len(lost)-3)
		}
		if len(lost) > 0 {
			say(false, "keeps", "%s, %s: of %d requests after it these lost something: %q%s", who, when, len(after), lost, more)
		} else {
			say(len(after) > 0, "keeps", "%s, %s: %d requests after it have the goals, the facts and the threads", who, when, len(after))
		}
		had = len(look())
	}

	for range 12 { // each turn ends full; Swarm needs several until it is too much
		c.says(standin.Turn{Text: filler})
		if short() >= 0 {
			break
		}
	}
	c.says()
	stands := kit.Must(c.goal()).Stands
	facts := slices.Clone(c.facts())
	check("between two turns", stands, facts...)

	// In this turn it also learns something, and changes the goal, before it gets too long.
	fact, now := "Plays the "+strings.ToLower(strings.Fields(who)[0])+" flute", "The till came with "+who
	turns := []standin.Turn{{Text: "I note it", Calls: append(call("remember", object{"add": []string{fact}}), call("change_goal", object{"goal": c.thing.ID, "stands": now})...)}}
	for range 12 {
		turns = append(turns, standin.Turn{Text: filler, Calls: call("list_tasks", object{})})
		if who == "Claude Code" {
			break
		}
	}
	turns = append(turns, standin.Turn{Text: "one more", Calls: call("list_tasks", object{})}, standin.Turn{Text: "done"})
	c.says(turns...)
	if g := kit.Must(c.goal()); g.Stands != now || !slices.Contains(c.facts(), fact) {
		say(false, "keeps", "%s: the goal is %+v, and it knows %q", who, g, c.facts())
	}
	check("in the middle of one", now, append(facts, fact)...)
}

func (c *companion) goal() (wire.Goal, error) {
	list, _, err := c.C.Goals(bg)
	for _, g := range list {
		if g.ID == c.thing.ID {
			return g, err
		}
	}
	return wire.Goal{}, err
}

func (c *companion) facts() []string {
	var all []wire.Setting
	kit.Must(0, c.C.Settings(bg, &all))
	for _, s := range all {
		if s.Key == "remembered" {
			var list []string
			json.Unmarshal(s.Value, &list)
			return list
		}
	}
	return nil
}
