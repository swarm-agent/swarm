package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	readLines = 2000
	readBytes = 60_000
)

var Read = New("read", "Read a file, or list a folder. A long file comes in parts: the end says how to go on.",
	`{"type":"object","properties":{
		"path":{"type":"string"},
		"from":{"type":"integer","description":"first line to read, from 1"},
		"lines":{"type":"integer","description":"how many lines, at most 2000"}},
	"required":["path"],"additionalProperties":false}`,
	func(ctx context.Context, at Reader, in struct {
		Path        string
		From, Lines int
	}) (string, error) {
		if at.IsDir(ctx, in.Path) {
			names, err := at.List(ctx, in.Path)
			if err != nil {
				return "", err
			}
			if len(names) == 0 {
				return "(empty folder)", nil
			}
			more := ""
			if n := len(names) - readLines; n > 0 {
				names, more = names[:readLines], fmt.Sprintf("\n(and %d more)", n)
			}
			return strings.Join(names, "\n") + more, nil
		}
		text, err := at.Read(ctx, in.Path)
		if err != nil {
			return "", err
		}
		if strings.ContainsRune(text[:min(len(text), 8000)], 0) || !utf8.ValidString(text) {
			return "", errors.New("this is not a text file")
		}
		if text == "" {
			return "(empty file)", nil
		}
		return part(text, max(in.From, 1), in.Lines)
	})

// part cuts out lines, and says so if there is more.
func part(text string, from, lines int) (string, error) {
	if lines <= 0 || lines > readLines {
		lines = readLines
	}
	all := strings.SplitAfter(text, "\n")
	if all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	if from > len(all) {
		return "", fmt.Errorf("the file has only %d lines", len(all))
	}
	var b strings.Builder
	n := from - 1
	for ; n < len(all) && n < from-1+lines; n++ {
		if b.Len()+len(all[n]) > readBytes {
			if b.Len() == 0 { // one endless line
				b.WriteString(strings.ToValidUTF8(all[n][:readBytes], ""))
				fmt.Fprintf(&b, "\n(line %d is cut here: it has %d bytes)\n", n+1, len(all[n]))
				n++
			}
			break
		}
		b.WriteString(all[n])
	}
	if n < len(all) {
		fmt.Fprintf(&b, "\n(lines %d to %d of %d; go on with from=%d)", from, n, len(all), n+1)
	}
	return b.String(), nil
}
