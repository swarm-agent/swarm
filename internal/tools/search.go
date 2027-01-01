package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	searchLines = 200
	searchWidth = 300
)

var Search = New("search", "Search the whole repository for a regular expression, quicker than with bash. Gives file:line:text. Leaves out what Git ignores.",
	`{"type":"object","properties":{
		"pattern":{"type":"string","description":"Perl style; (?i) at the start ignores case"},
		"path":{"type":"string","description":"only this folder or file"},
		"files":{"type":"string","description":"only files with such a name, like *.go"}},
	"required":["pattern"],"additionalProperties":false}`,
	func(ctx context.Context, at Reader, in struct{ Pattern, Path, Files string }) (string, error) {
		if in.Pattern == "" {
			return "", errors.New("the pattern is empty")
		}
		if in.Path == "" {
			in.Path = "."
		}
		found, err := at.Search(ctx, in.Pattern, in.Path, in.Files)
		if err != nil {
			return "", err
		}
		if len(found) == 0 {
			return "nothing found", nil
		}
		var b strings.Builder
		for i, l := range found {
			if i == searchLines {
				fmt.Fprintf(&b, "(and %d more: narrow it down)", len(found)-i)
				break
			}
			if len(l) > searchWidth {
				l = strings.ToValidUTF8(l[:searchWidth], "") + "..."
			}
			b.WriteString(strings.ToValidUTF8(l, "?") + "\n")
		}
		return b.String(), nil
	})
