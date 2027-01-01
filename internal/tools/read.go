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

// Pictures is what a model is told of read and pictures.
const Pictures = " If you can look at pictures, it shows you a PNG, JPEG, WebP or GIF, such as a screenshot. A side over 2000 pixels is made smaller, so for small details cut out that part first."

var Read = Shows("read", "Read a file, or list a folder. A long file comes in parts: the end says how to go on."+Pictures,
	`{"type":"object","properties":{
		"path":{"type":"string"},
		"from":{"type":"integer","description":"first line to read, from 1"},
		"lines":{"type":"integer","description":"how many lines, at most 2000"}},
	"required":["path"],"additionalProperties":false}`,
	func(ctx context.Context, at Reader, in struct {
		Path        string
		From, Lines int
	}) (a Answer, err error) {
		if at.IsDir(ctx, in.Path) {
			names, err := at.List(ctx, in.Path)
			if err != nil {
				return a, err
			}
			if len(names) == 0 {
				return Answer{Text: "(empty folder)"}, nil
			}
			more := ""
			if n := len(names) - readLines; n > 0 {
				names, more = names[:readLines], fmt.Sprintf("\n(and %d more)", n)
			}
			return Answer{Text: strings.Join(names, "\n") + more}, nil
		}
		text, err := at.Read(ctx, in.Path)
		if err != nil {
			return a, err
		}
		if isPicture(text) {
			return Picture(text)
		}
		if strings.ContainsRune(text[:min(len(text), 8000)], 0) || !utf8.ValidString(text) {
			return a, errors.New("this is neither text nor a PNG, JPEG, WebP or GIF")
		}
		if text == "" {
			return Answer{Text: "(empty file)"}, nil
		}
		a.Text, err = part(text, max(in.From, 1), in.Lines)
		return a, err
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
