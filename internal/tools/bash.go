package tools

import (
	"context"
	"errors"
	"strings"
	"time"

	"swarm/internal/provider"
)

const (
	bashTime = 2 * time.Minute
	bashMost = 30 * time.Minute
)

type bashInput struct {
	Command string
	Seconds int
}

func (in bashInput) limit() time.Duration {
	if in.Seconds > 0 {
		return min(time.Duration(in.Seconds)*time.Second, bashMost)
	}
	return bashTime
}

// Line gives the line of shell that a call would run, if it would run one, and how long it may take.
func Line(call provider.Call) (line string, limit time.Duration, ok bool) {
	var in bashInput
	if call.Name != bash.Name || decode(call.Input, &in) != nil || strings.TrimSpace(in.Command) == "" {
		return "", 0, false
	}
	return in.Command, in.limit(), true
}

var bash = New("bash", "Run a shell command at the top of the repository, such as a build or a test. Each one starts fresh: cd, variables and programs left in the background end with it, and the answer names them. It is over when its shell ends. So a program that stays open must not hold the shell: start it with & and its output in a file, not inside a pipe or $(...), and do not call the shell's own wait for it. One that takes over a minute, or that waits for something that can take long, goes on by itself: you are told its number and what it waits for, and can do something else. What it wrote comes with a later answer. Commands that only look or edit always run at once; the others run one after another.",
	`{"type":"object","properties":{
		"command":{"type":"string"},
		"seconds":{"type":"integer","description":"how long it may take once it has begun; 120 if left out, at most 1800"}},
	"required":["command"],"additionalProperties":false}`,
	func(ctx context.Context, at Place, in bashInput) (string, error) {
		if strings.TrimSpace(in.Command) == "" {
			return "", errors.New("the command is empty")
		}
		out, err := at.Command(ctx, in.Command, in.limit())
		if out == "" && err == nil {
			out = "(no output)"
		}
		return out, err
	})
