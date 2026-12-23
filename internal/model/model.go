// Package model is the one way Swarm talks to an AI model.
package model

import (
	"context"
	"fmt"
	"strings"
)

type Message struct{ Role, Text string }

type Request struct {
	Model    string
	Messages []Message
}

type Reply struct {
	Input, Output int64
	More          bool // the agent has another step to do
}

// Emit hands over new text the moment it arrives. It never blocks on disk or
// on a client.
type Emit func(think bool, text string)

type Model interface {
	Stream(ctx context.Context, r Request, emit Emit) (Reply, error)
}

// Set finds the model for a name such as "script/tokens=20".
type Set map[string]Model

func (s Set) Find(name string) (Model, error) {
	kind, _, _ := strings.Cut(name, "/")
	if m := s[kind]; m != nil {
		return m, nil
	}
	return nil, fmt.Errorf("no model called %q is connected", name)
}
