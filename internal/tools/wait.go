package tools

import (
	"context"

	"swarm/internal/provider"
)

type waitInput struct {
	Command int
	Stop    bool
}

// Looks says that a call of an agent on a task only looks or waits.
func Looks(call provider.Call) bool {
	var in waitInput
	return call.Name == Read.Name || call.Name == Search.Name || call.Name == wait.Name && decode(call.Input, &in) == nil && !in.Stop
}

var wait = New("wait", "Wait for a command of yours that goes on by itself, and get what it wrote. Only call it when there is nothing else to do. It can also stop one.",
	`{"type":"object","properties":{
		"command":{"type":"integer","description":"its number; if left out, the first that ends"},
		"stop":{"type":"boolean","description":"end it now, or all of them without a number"}},
	"additionalProperties":false}`,
	func(ctx context.Context, at Place, in waitInput) (string, error) {
		return at.Wait(ctx, in.Command, in.Stop)
	})
