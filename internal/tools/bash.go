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

// Line gives the line of shell that a call would run, if it would run one.
func Line(call provider.Call) (string, bool) {
	var in bashInput
	if call.Name != bash.Name || decode(call.Input, &in) != nil || strings.TrimSpace(in.Command) == "" {
		return "", false
	}
	return in.Command, true
}

var bash = New("bash", "Run a shell command at the top of the repository, such as a build or a test. Each one starts fresh: cd, variables and programs left in the background end with it.",
	`{"type":"object","properties":{
		"command":{"type":"string"},
		"seconds":{"type":"integer","description":"how long it may take; 120 if left out, at most 1800"}},
	"required":["command"],"additionalProperties":false}`,
	func(ctx context.Context, at Place, in bashInput) (string, error) {
		if strings.TrimSpace(in.Command) == "" {
			return "", errors.New("the command is empty")
		}
		limit := bashTime
		if in.Seconds > 0 {
			limit = min(time.Duration(in.Seconds)*time.Second, bashMost)
		}
		out, err := at.Command(ctx, in.Command, limit)
		if out == "" && err == nil {
			out = "(no output)"
		}
		return out, err
	})
