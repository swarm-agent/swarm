package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// maxFile is the most that an edit makes of a file.
const maxFile = 32 << 20

var edit = tool("edit", "Replace text in a file. `old` has to be in the file exactly once, with the same spaces; add lines around it until it is.",
	`{"type":"object","properties":{
		"path":{"type":"string"},
		"old":{"type":"string"},
		"new":{"type":"string"},
		"all":{"type":"boolean","description":"replace every place it is in"}},
	"required":["path","old","new"],"additionalProperties":false}`,
	func(ctx context.Context, at Place, in struct {
		Path, Old, New string
		All            bool
	}) (string, error) {
		if in.Old == "" {
			return "", errors.New("`old` is empty: use write for a new file")
		}
		if in.Old == in.New {
			return "", errors.New("`old` and `new` are the same")
		}
		text, err := at.Read(ctx, in.Path)
		if err != nil {
			return "", err
		}
		n := strings.Count(text, in.Old)
		if n == 0 && strings.Contains(text, "\r\n") && !strings.Contains(in.Old, "\r") {
			// The model does not see that the lines end the Windows way.
			in.Old, in.New = strings.ReplaceAll(in.Old, "\n", "\r\n"), strings.ReplaceAll(in.New, "\n", "\r\n")
			n = strings.Count(text, in.Old)
		}
		switch {
		case n == 0:
			return "", errors.New("`old` is not in the file. Read the file again and copy the text exactly")
		case n > 1 && !in.All:
			return "", fmt.Errorf("`old` is in the file %d times: add lines around it, or set all", n)
		}
		if size := len(text) + n*(len(in.New)-len(in.Old)); size > maxFile {
			return "", fmt.Errorf("the file would grow to %d MB, and %d is the most", size>>20, maxFile>>20)
		}
		if err := at.Write(ctx, in.Path, strings.ReplaceAll(text, in.Old, in.New)); err != nil {
			return "", err
		}
		if n > 1 {
			return fmt.Sprintf("replaced in %d places", n), nil
		}
		return "done", nil
	})
