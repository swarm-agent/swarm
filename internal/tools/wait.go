package tools

import "context"

var wait = New("wait", "Wait for a command of yours that goes on by itself, and get what it wrote. Only call it when there is nothing else to do. It can also stop one.",
	`{"type":"object","properties":{
		"command":{"type":"integer","description":"its number; if left out, the first that ends"},
		"stop":{"type":"boolean","description":"end it now, or all of them without a number"}},
	"additionalProperties":false}`,
	func(ctx context.Context, at Place, in struct {
		Command int
		Stop    bool
	}) (string, error) {
		return at.Wait(ctx, in.Command, in.Stop)
	})
