// Command provider checks that a provider keeps the promises in
// internal/provider, with real calls to a real model:
//
//	go run ./bench/provider claude/haiku
//
// Every provider must pass the same checks, so the rest of Swarm never needs to
// know which one an agent uses. It costs about 15 short answers. A provider with a key needs one
// that is in Swarm already.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/claudecode"
	"swarm/internal/provider/elevenlabs"
	"swarm/internal/provider/fireworks"
	"swarm/internal/provider/google"
	"swarm/internal/provider/openai"
	"swarm/internal/provider/openrouter"
)

var (
	all    provider.Set
	model  string
	bg     = context.Background()
	mu     sync.Mutex
	failed bool
	total  provider.Usage
)

func say(ok bool, name, format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	mark := "ok   "
	if !ok {
		mark, failed = "WRONG", true
	}
	fmt.Printf("%s %-9s %s\n", mark, name, fmt.Sprintf(format, args...))
}

// heard is what a provider wrote in one step.
type heard struct {
	text, think strings.Builder
	pieces      int
	first       time.Duration
	started     time.Time
	each        func(*heard)
}

func (h *heard) got() {
	if h.pieces++; h.pieces == 1 {
		h.first = time.Since(h.started)
	}
	if h.each != nil {
		h.each(h)
	}
}
func (h *heard) Text(s string)  { h.text.WriteString(s); h.got() }
func (h *heard) Think(s string) { h.think.WriteString(s); h.got() }
func (h *heard) Restart()       { h.text.Reset(); h.think.Reset() }

func open(name string, tools []provider.Tool, history []provider.Message) provider.Chat {
	c, err := all.Open(bg, provider.Setup{Model: model, Effort: "low", System: "You are being tested. Do exactly what is asked, in as few words as you can.", Tools: tools, History: history})
	if err != nil {
		say(false, name, "open: %v", err)
		os.Exit(1)
	}
	return c
}

func person(text string) provider.Message { return provider.Message{Role: provider.User, Text: text} }

// step does one step and gives the message that Swarm would save.
func step(name string, c provider.Chat, news ...provider.Message) (provider.Message, provider.Reply, *heard) {
	h := &heard{started: time.Now()}
	ctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	r, err := c.Step(ctx, news, h)
	if err != nil {
		say(false, name, "step: %v", err)
	}
	mu.Lock()
	total.Input += r.Usage.Input
	total.CacheRead += r.Usage.CacheRead
	total.CacheWrite += r.Usage.CacheWrite
	total.CacheWriteLong += r.Usage.CacheWriteLong
	total.Output += r.Usage.Output
	mu.Unlock()
	return provider.Message{Role: provider.Assistant, Text: h.text.String(), Calls: r.Calls, State: r.State}, r, h
}

func has(text, word string) bool { return strings.Contains(strings.ToLower(text), word) }

var tools = []provider.Tool{
	{Name: "stock", Description: "How many of an item are in the store", Schema: json.RawMessage(`{"type":"object","properties":{"item":{"type":"string"}},"required":["item"]}`)},
	{Name: "price", Description: "The price of an item", Schema: json.RawMessage(`{"type":"object","properties":{"item":{"type":"string"}},"required":["item"]}`)},
}

// writes: text arrives in pieces, tokens are counted, and a second message in
// the same conversation works.
func writes() {
	c := open("writes", nil, nil)
	defer c.Close()
	m, r, h := step("writes", c, person("Write the numbers from 1 to 60 in words, with commas."))
	say(has(m.Text, "sixty") && h.pieces > 5 && len(r.Calls) == 0 && !r.More, "writes", "%d pieces, the first after %d ms", h.pieces, h.first.Milliseconds())
	u := r.Usage
	say(u.Output > 50 && u.Input > 0 && u.Input >= u.CacheRead+u.CacheWrite, "writes", "counts tokens: %+v", u)
	m, _, _ = step("writes", c, person("Which number did you write last?"))
	say(has(m.Text, "sixty") || has(m.Text, "60"), "writes", "remembers in one conversation: %q", m.Text)
}

const ask = "Use the tools stock and price for the item lamp, both at the same time. Then tell me both answers."

// uses: several tools in one step, a tool that fails, and a message from the
// person while the tools run.
func uses() {
	c := open("uses", tools, nil)
	defer c.Close()
	_, r, _ := step("uses", c, person(ask))
	var names []string
	ids := map[string]bool{}
	for _, k := range r.Calls {
		names, ids[k.ID] = append(names, k.Name), true
		say(has(string(k.Input), "lamp") && json.Valid(k.Input), "uses", "%s%s", k.Name, k.Input)
	}
	slices.Sort(names)
	say(slices.Equal(names, []string{"price", "stock"}) && len(ids) == 2, "uses", "both tools in one step")
	time.Sleep(time.Second) // tools take time
	m, r, _ := step("uses", c, provider.Message{Role: provider.Tools, Results: answers(r.Calls)}, person("Also end your answer with the word banana."))
	if r.More {
		m, r, _ = step("uses", c)
	}
	say(has(m.Text, "7341") && len(r.Calls) == 0, "uses", "reads the answers, also the failed one: %q", m.Text)
	say(has(m.Text, "banana"), "uses", "hears the person while tools run")
}

func answers(calls []provider.Call) (list []provider.Result) {
	for _, k := range calls {
		r := provider.Result{ID: k.ID, Name: k.Name, Text: "7341"}
		if k.Name == "price" {
			r.Text, r.Failed = "the price list is closed today", true
		}
		list = append(list, r)
	}
	return
}

// remembers: a conversation goes on in a new chat, with the provider's own note,
// without it, and with one that leads nowhere.
func remembers() {
	c := open("remembers", nil, nil)
	q := person("The code word is pelican. Just say ok.")
	a, _, _ := step("remembers", c, q)
	c.Close()
	var wg sync.WaitGroup
	for how, state := range map[string]json.RawMessage{
		"with its note": a.State, "without a note": nil,
		"with a lost note": json.RawMessage(`{"session":"99999999-9999-4999-8999-999999999999","at":"99999999-9999-4999-8999-999999999999"}`),
	} {
		wg.Go(func() {
			a := a
			a.State = state
			c := open("remembers", nil, []provider.Message{q, a})
			defer c.Close()
			m, _, h := step("remembers", c, person("What is the code word?"))
			say(has(m.Text, "pelican"), "remembers", "%s, after %d ms: %q", how, h.first.Milliseconds(), m.Text)
		})
	}
	wg.Wait()
}

// survives: Swarm dies while tools run, and their answers reach a new chat.
func survives() {
	c := open("survives", tools, nil)
	q := person(ask)
	a, r, _ := step("survives", c, q)
	c.Close()
	c = open("survives", tools, []provider.Message{q, a})
	defer c.Close()
	m, r, _ := step("survives", c, provider.Message{Role: provider.Tools, Results: answers(r.Calls)})
	say(has(m.Text, "7341") && len(r.Calls) == 0, "survives", "uses the answers without calling again: %q", m.Text)
}

// stops: a stop in the middle ends at once, and the conversation goes on.
func stops() {
	c := open("stops", nil, nil)
	ctx, cancel := context.WithCancelCause(bg)
	why := errors.New("the person said stop")
	var at time.Time
	h := &heard{each: func(h *heard) {
		if h.text.Len() > 100 && at.IsZero() {
			at = time.Now()
			cancel(why)
		}
	}}
	q := person("Write a story of 600 words about a pelican.")
	_, err := c.Step(ctx, []provider.Message{q}, h)
	c.Close()
	took := time.Since(at)
	say(err == why && took < time.Second, "stops", "stopped in %d ms with %d bytes (%v)", took.Milliseconds(), h.text.Len(), err)
	c = open("stops", nil, []provider.Message{q, {Role: provider.Assistant, Text: h.text.String()}})
	defer c.Close()
	m, _, _ := step("stops", c, person("Which animal was that about? One word."))
	say(has(m.Text, "pelican"), "stops", "goes on after a stop: %q", m.Text)
}

// refuses: a model that does not exist is an error that says so.
func refuses() {
	name, _, _ := strings.Cut(model, "/")
	c, err := all.Open(bg, provider.Setup{Model: name + "/no-such-model"})
	if err == nil {
		defer c.Close()
		h := &heard{}
		_, err = c.Step(bg, []provider.Message{person("hi")}, h)
		say(h.text.Len() == 0, "refuses", "no text is made up: %q", h.text.String())
	}
	var e *provider.Error
	say(errors.As(err, &e) && e.Kind == provider.Bad, "refuses", "a wrong model: %v", err)
}

// dies: when Swarm is killed, nothing goes on writing for nobody. A copy of this
// program is killed in the middle of an answer.
func dies() {
	cmd := exec.Command(os.Args[0], model, "write")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		say(false, "dies", "%v", err)
		return
	}
	if _, err := out.Read(make([]byte, 1)); err != nil {
		say(false, "dies", "the copy wrote nothing: %v", err)
	}
	kids := children(cmd.Process.Pid)
	cmd.Process.Kill()
	cmd.Wait()
	began := time.Now()
	for _, pid := range kids {
		for syscall.Kill(pid, 0) == nil && time.Since(began) < 5*time.Second {
			time.Sleep(5 * time.Millisecond)
		}
	}
	took := time.Since(began)
	say(took < time.Second, "dies", "%d programs of its own ended %d ms after a kill", len(kids), took.Milliseconds())
}

func children(pid int) (kids []int) {
	lists, _ := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
	for _, l := range lists {
		b, _ := os.ReadFile(l)
		for _, f := range strings.Fields(string(b)) {
			if n, err := strconv.Atoi(f); err == nil {
				kids = append(kids, n)
			}
		}
	}
	return
}

// write is the copy: it prints a letter for each piece of a long answer.
func write() {
	c := open("dies", nil, nil)
	c.Step(bg, []provider.Message{person("Write the numbers from 1 to 500 in words.")}, &heard{each: func(*heard) { fmt.Print("x") }})
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: go run ./bench/provider PROVIDER/MODEL")
		os.Exit(2)
	}
	model = os.Args[1]
	dir, err := os.MkdirTemp("", "swarm-provider")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	home, _ := os.UserHomeDir()
	safe := keys.In(filepath.Join(home, ".swarm")) // those that the person has given to Swarm
	all = provider.Set{
		"chatgpt":    openai.NewPlan(safe, ""),
		"claude":     claudecode.New(filepath.Join(dir, "claude")),
		"elevenlabs": elevenlabs.New(safe.Of("elevenlabs"), ""),
		"fireworks":  fireworks.New(safe.Of("fireworks"), ""),
		"google":     google.New(safe.Of("google"), ""),
		"openai":     openai.New(safe.Of("openai"), ""),
		"openrouter": openrouter.New(safe.Of("openrouter"), ""),
	}
	if len(os.Args) == 3 {
		write()
		return
	}

	name, _, _ := strings.Cut(model, "/")
	began := time.Now()
	st := all.Status(bg)[name]
	known := slices.ContainsFunc(st.Models, func(m provider.Model) bool { return m.ID == model })
	say(st.Ready && known, "status", "%d models in %d ms %s", len(st.Models), time.Since(began).Milliseconds(), st.Problem)
	for what, a := range st.Recommended {
		listed := slices.ContainsFunc(st.Models, func(m provider.Model) bool { return m.ID == a.Model && slices.Contains(m.Efforts, a.Effort) })
		say(listed, "recommended", "for %s: %s, %s", what, a.Model, a.Effort)
	}
	if !st.Ready {
		os.Exit(1)
	}
	var wg sync.WaitGroup
	for _, f := range []func(){writes, uses, remembers, survives, stops, refuses, dies} {
		wg.Go(f)
	}
	wg.Wait()
	fmt.Printf("%s took %d s and %+v\n", model, int(time.Since(began).Seconds()), total)
	if failed {
		os.Exit(1)
	}
}
