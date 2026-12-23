package model

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Script is not an AI. It writes a known text at a known speed, so a benchmark
// can check every byte. It is only there when Swarm is started with
// --script-model.
//
// Name: script/tokens=20&think=5&rate=17&steps=3&fail=2&wait=500 (milliseconds before each step)
type Script struct{}

type ScriptPlan struct{ Tokens, Think, Rate, Steps, Fail, Wait int }

func ParseScript(name string) (ScriptPlan, error) {
	_, q, _ := strings.Cut(name, "/")
	v, err := url.ParseQuery(q)
	if err != nil {
		return ScriptPlan{}, err
	}
	num := func(k string, def int) int {
		if n, err := strconv.Atoi(v.Get(k)); err == nil && n >= 0 {
			return n
		}
		return def
	}
	p := ScriptPlan{num("tokens", 20), num("think", 0), num("rate", 50), num("steps", 1), num("fail", 0), num("wait", 0)}
	if p.Rate == 0 {
		return p, errors.New("the script's rate must be above 0")
	}
	return p, nil
}

// Token is word i of the given step in answer to a message.
func Token(answerTo string, step, i int, think bool) string {
	kind := "t"
	if think {
		kind = "é" // two bytes, so byte offsets are tested too
	}
	return fmt.Sprintf("%s:%s%d.%d ", answerTo, kind, step, i)
}

// ScriptText is everything Script writes in one step.
func ScriptText(answerTo string, step, n int, think bool) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(Token(answerTo, step, i, think))
	}
	return b.String()
}

func (Script) Stream(ctx context.Context, r Request, emit Emit) (Reply, error) {
	p, err := ParseScript(r.Model)
	if err != nil {
		return Reply{}, err
	}
	step, to := 1, ""
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if r.Messages[i].Role == "user" {
			to = r.Messages[i].Text
			break
		}
		step++
	}
	total, start := p.Think+p.Tokens, time.Now().Add(time.Duration(p.Wait)*time.Millisecond)
	for i := range total {
		due := start.Add(time.Duration(i+1) * time.Second / time.Duration(p.Rate))
		if d := time.Until(due); d > 0 {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return Reply{}, context.Cause(ctx)
			}
		} else if ctx.Err() != nil {
			return Reply{}, context.Cause(ctx)
		}
		if p.Fail == step && i == total/2 {
			return Reply{}, errors.New("the script was told to fail here")
		}
		if i < p.Think {
			emit(true, Token(to, step, i, true))
		} else {
			emit(false, Token(to, step, i-p.Think, false))
		}
	}
	return Reply{Input: int64(len(r.Messages)), Output: int64(total), More: step < p.Steps}, nil
}
