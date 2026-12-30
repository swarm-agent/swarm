// Package script is a provider without an AI. It writes a known text at a
// known speed, so a benchmark can check every byte. It is only there when Swarm
// is started with --script-model.
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

type Provider struct{}

// Plan is what a model's name asks for, such as
// script/tokens=20&think=5&rate=17&steps=3&fail=2
type Plan struct {
	Tokens, Think int   // words in each step
	Rate          int   // words a second
	Steps         int   // steps in answer to a message
	Fail          int   // the step that fails halfway
	Redo          int   // the step that starts again halfway
	Wait          int   // milliseconds before each step
	Calls         int   // 1: the message says which tools to use; see Calls
	Full          int64 // the plan is used up until this time, in milliseconds
	Busy          int64 // the service has no room until this time
	// One for each message, and the last one for all after it: calls like those that
	// Calls makes, and the text to end with.
	Do, Say []string
	Hold    int    // milliseconds that it waits at each \f in what it says, which it leaves out
	Judge   string // a word that is risky: it answers like a check of commands, see package permit
	// As is a seller and one of its models, such as anthropic/claude-haiku-5-5. Each
	// step then says it used Used, so what Swarm makes of it can be checked.
	As, Paid string
	Used     provider.Usage
	Pace     int // milliseconds between the words of Say
	Most     int // bytes of a conversation that it holds, 0: any
}

func Parse(model string) (Plan, error) {
	v, err := url.ParseQuery(strings.TrimPrefix(model, "script/"))
	if err != nil {
		return Plan{}, err
	}
	num := func(k string, def int) int {
		if n, err := strconv.Atoi(v.Get(k)); err == nil && n >= 0 {
			return n
		}
		return def
	}
	p := Plan{num("tokens", 20), num("think", 0), num("rate", 50), num("steps", 1), num("fail", 0), num("redo", 0), num("wait", 0), num("calls", 0), int64(num("full", 0)), int64(num("busy", 0)), v["do"], v["say"], num("hold", 0), v.Get("judge"), v.Get("as"), v.Get("paid"),
		provider.Usage{Input: int64(num("in", 0)), CacheRead: int64(num("cached", 0)), CacheWrite: int64(num("stored", 0)), CacheWriteLong: int64(num("long", 0)), Output: int64(num("out", 0))}, num("pace", 0), num("most", 0)}
	if p.Rate == 0 {
		return p, errors.New("the script's rate must be above 0")
	}
	return p, nil
}

// Calls makes a message for a script with calls=1. Each step asks for its calls;
// the step after the last one only writes.
func Calls(steps ...[]provider.Call) string {
	b, _ := json.Marshal(steps)
	return string(b)
}

// Token is word i of the given step in answer to a message.
func Token(answerTo string, step, i int, think bool) string {
	kind := "t"
	if think {
		kind = "é" // two bytes, so byte offsets are tested too
	}
	return fmt.Sprintf("%s:%s%d.%d ", answerTo, kind, step, i)
}

// Text is everything the script writes in one step.
func Text(answerTo string, step, n int, think bool) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(Token(answerTo, step, i, think))
	}
	return b.String()
}

func (Provider) Status(context.Context) provider.Status {
	return provider.Status{Connect: wire.Page, Connected: true, Name: "Script", About: "Plays a script, for benchmarks.", Ready: true, Models: []provider.Model{{ID: "tokens=20", Name: "Scripted text, not an AI"}},
		Hears: []provider.VoiceModel{{ID: "words=hello+there", Name: "Scripted words"}}, Speaks: []provider.VoiceModel{{ID: "sound", Name: "Scripted sound"}}}
}

// SignIn is there to try the way of an answer from the browser: there is nothing to sign in to.
func (Provider) SignIn(_ context.Context, port int) (wire.SignIn, error) {
	back := fmt.Sprintf("http://127.0.0.1:%d/signed-in", port)
	return wire.SignIn{Link: back + "?code=good", Back: back}, nil
}

func (Provider) Answer(_ context.Context, address string) error {
	if address != "/signed-in?code=good" {
		return errors.New("this is no answer to the last sign-in")
	}
	return nil
}

func (Provider) SignOut(context.Context) error { return nil }

func (Provider) Open(_ context.Context, s provider.Setup) (provider.Chat, error) {
	p, err := Parse(s.Model)
	if err != nil {
		return nil, err
	}
	c := &chat{plan: p}
	c.hear(s.History)
	return c, nil
}

type chat struct {
	plan  Plan
	to    string // the message it answers
	step  int    // steps done in answer to it
	heard int
	bytes int // of what it heard
	asked int // messages it got
	calls [][]provider.Call
}

func (c *chat) hear(news []provider.Message) {
	for _, m := range news {
		c.heard++
		c.bytes += len(m.Text)
		switch m.Role {
		case provider.User:
			if strings.HasSuffix(m.Text, provider.StateEnds) {
				continue
			}
			c.asked++
			if c.plan.Calls == 0 {
				c.to, c.step, c.calls = m.Text, 0, nil
				if n := len(c.plan.Do); n > 0 {
					json.Unmarshal([]byte(c.plan.Do[min(c.asked, n)-1]), &c.calls)
				}
				continue
			}
			// A chat puts the time above the message, and a brief has words below it.
			// News that asks for nothing does not cut off what the script is doing.
			c.to = "done"
			for _, l := range strings.Split(m.Text, "\n") {
				var calls [][]provider.Call
				if strings.HasPrefix(l, "[[") && json.Unmarshal([]byte(l), &calls) == nil {
					c.step, c.calls = 0, calls
					break
				}
			}
		case provider.Assistant:
			c.step++
		}
	}
}

func (c *chat) Step(ctx context.Context, news []provider.Message, out provider.Out) (provider.Reply, error) {
	if now := time.Now(); now.UnixMilli() < c.plan.Full {
		return provider.Reply{}, &provider.Error{Kind: provider.Limit, Text: "the script's plan is used up", Until: time.UnixMilli(c.plan.Full)}
	} else if now.UnixMilli() < c.plan.Busy {
		return provider.Reply{}, &provider.Error{Kind: provider.Busy, Text: "the script is too busy"}
	}
	c.hear(news)
	if c.plan.Most > 0 && c.bytes > c.plan.Most {
		return provider.Reply{}, &provider.Error{Kind: provider.Full, Text: "the script holds no more"}
	}
	c.step++
	p, step, start := c.plan, c.step, time.Now().Add(time.Duration(c.plan.Wait)*time.Millisecond)
	if len(p.Say) > 0 || p.Judge != "" {
		p.Tokens, p.Think = 0, 0
	}
	total := p.Think + p.Tokens
	write := func(from, to int) error {
		for i := from; i < to; i++ {
			due := start.Add(time.Duration(i+1) * time.Second / time.Duration(p.Rate))
			if d := time.Until(due); d > 0 {
				select {
				case <-time.After(d):
				case <-ctx.Done():
				}
			}
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if i < p.Think {
				out.Think(Token(c.to, step, i, true))
			} else {
				out.Text(Token(c.to, step, i-p.Think, false))
			}
		}
		return nil
	}
	if p.Fail == step || p.Redo == step {
		if err := write(0, total/2); err != nil {
			return provider.Reply{}, err
		}
		if p.Fail == step {
			return provider.Reply{}, &provider.Error{Kind: provider.Bad, Text: "the script was told to fail here"}
		}
		out.Restart()
		start = time.Now()
	}
	if err := write(0, total); err != nil {
		return provider.Reply{}, err
	}
	says := len(p.Say) > 0 && step > len(c.calls)
	if says || p.Judge != "" {
		select {
		case <-time.After(time.Until(start)):
		case <-ctx.Done():
			return provider.Reply{}, context.Cause(ctx)
		}
	}
	if says {
		for i, part := range strings.Split(p.Say[min(max(c.asked, 1), len(p.Say))-1], "\f") {
			if i > 0 {
				select {
				case <-time.After(time.Duration(p.Hold) * time.Millisecond):
				case <-ctx.Done():
					return provider.Reply{}, context.Cause(ctx)
				}
			}
			for p.Pace > 0 {
				word, rest, more := strings.Cut(part, " ")
				if !more {
					break
				}
				out.Text(word + " ")
				part = rest
				select {
				case <-time.After(time.Duration(p.Pace) * time.Millisecond):
				case <-ctx.Done():
					return provider.Reply{}, context.Cause(ctx)
				}
			}
			out.Text(part)
		}
	}
	if p.Judge != "" {
		if _, line, _ := strings.Cut(c.to, "The command:\n"); strings.Contains(line, p.Judge) {
			out.Text("high: it has the word " + p.Judge)
			if about, _, _ := strings.Cut(c.to, "The command:\n"); strings.Contains(about, " leads to ") { // what Swarm says of links
				_, about, _ = strings.Cut(about, "\n- ")
				about, _, _ = strings.Cut(about, "\n")
				out.Text(", and " + about)
			}
		} else {
			out.Text("low")
		}
	}
	r := provider.Reply{Model: "script", More: step < p.Steps, Usage: provider.Usage{Input: int64(c.heard), Output: int64(total)}}
	if p.As != "" {
		r.Seller, r.Model, _ = strings.Cut(p.As, "/")
		r.Paid, r.Usage = p.Paid, p.Used
		if p.Redo == step { // it was asked twice
			r.Requests = []provider.Request{{Model: r.Model, Usage: p.Used}, {Model: r.Model, Usage: p.Used}}
			r.Usage = provider.Usage{Input: 2 * p.Used.Input, CacheRead: 2 * p.Used.CacheRead, CacheWrite: 2 * p.Used.CacheWrite, CacheWriteLong: 2 * p.Used.CacheWriteLong, Output: 2 * p.Used.Output}
		}
	}
	if step <= len(c.calls) {
		for i, k := range c.calls[step-1] {
			k.ID = fmt.Sprintf("call-%d-%d-%d", c.heard, step, i)
			r.Calls = append(r.Calls, k)
		}
	}
	return r, nil
}

func (c *chat) Close() {}
