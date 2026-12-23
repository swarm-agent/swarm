package tools

import "context"

var write = tool("write", "Make a new file, or replace a whole one. Folders are made too. To change part of a file, use edit.",
	`{"type":"object","properties":{
		"path":{"type":"string"},
		"text":{"type":"string"}},
	"required":["path","text"],"additionalProperties":false}`,
	func(ctx context.Context, at Place, in struct{ Path, Text string }) (string, error) {
		if err := at.Write(ctx, in.Path, in.Text); err != nil {
			return "", err
		}
		return "done", nil
	})
