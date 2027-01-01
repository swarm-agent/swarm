package main

import (
	"context"
	"errors"
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"swarm/internal/keys"
)

// private searches all that is in the archive for what must not be published. It says what and where, never the
// value. What only looks like a value because of how a program is packed is shown too.
func (t *try) private(ctx context.Context) error {
	src, err := sources(ctx)
	if err != nil {
		return unknown("the source of the programs cannot be read: %w", err)
	}
	type kind struct{ what, part, looks string }
	count, first := map[kind]int{}, map[kind]int{}
	var order []kind
	var failed error
	pub := &published{of: map[string]map[string]string{}}
	for _, p := range t.parts {
		texts(p.data, func(text string, at int) {
			for _, f := range keys.InProgram(text) {
				k := kind{f.What, p.name, src.explain(text, f)}
				if k.looks == "" && p.name == licenses && f.What == mail && failed == nil {
					k.looks, failed = pub.explain(ctx, p.data, at+f.From)
				}
				if count[k]++; count[k] == 1 {
					order, first[k] = append(order, k), at+f.From
				}
			}
		})
	}
	var bad []error
	for _, k := range order {
		line := fmt.Sprintf("%s in %s, %d times, first at byte %d", k.what, k.part, count[k], first[k])
		if k.looks == "" {
			bad = append(bad, errors.New(line))
		} else {
			fmt.Fprintf(&t.out, "  no find: what looks like %s, %s\n", line, k.looks)
		}
	}
	if failed != nil { // then nobody showed that the addresses may be there, so they are finds
		bad = append(bad, errors.New(failed.Error()))
	}
	return errors.Join(bad...)
}

// texts are the parts of a file that can be read. No kind of value is shorter than 8 with what makes it one.
func texts(b []byte, do func(text string, at int)) {
	from := 0
	for i := 0; i <= len(b); {
		c, n := utf8.DecodeRune(b[i:])
		if c == utf8.RuneError && n < 2 || c < ' ' && c != '\n' && c != '\t' && c != '\r' || c == 0x7f {
			if i-from >= 8 {
				do(string(b[from:i]), from)
			}
			from = i + 1
			n = 1
		}
		i += n
	}
}

// source is what the programs are made of, and who reads the code can see anyway.
type source struct {
	texts map[string]bool // every text in the Go code of swarm and its libraries
	files []string        // those of the app that are in a folder with the name home
}

func sources(ctx context.Context) (*source, error) {
	s := &source{texts: map[string]bool{}}
	list, err := exec.CommandContext(ctx, "git", "ls-files", "-z", "--", "app/**/home/**").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	for f := range strings.SplitSeq(strings.TrimRight(string(list), "\x00"), "\x00") {
		s.files = append(s.files, strings.TrimPrefix(f, "app/")) // as the compiler of the app names them
	}
	list, err = exec.CommandContext(ctx, "go", "list", "-deps", "-f", `{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}`, "./cmd/swarm").Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	for f := range strings.Lines(string(list)) {
		b, err := os.ReadFile(filepath.Clean(strings.TrimSpace(f)))
		if err != nil {
			return nil, err
		}
		var in scanner.Scanner
		files := token.NewFileSet()
		in.Init(files.AddFile(f, -1, len(b)), b, nil, 0)
		for _, t, text := in.Scan(); t != token.EOF; _, t, text = in.Scan() {
			if t == token.STRING {
				if text, err := strconv.Unquote(text); err == nil {
					s.texts[text] = true
				}
			}
		}
	}
	return s, nil
}

// explain says why a place is surely no value, or nothing if it is one or nobody can tell.
func (s *source) explain(text string, f keys.Place) string {
	const home = "/home/"
	for _, name := range s.files {
		if before, _, ok := strings.Cut(name, home); ok {
			if from := f.From - len(before+home); from >= 0 && strings.HasPrefix(text[from:], name) {
				return "is the name of a file in the source"
			}
		}
	}
	// Go puts the texts of a program side by side, sorted by length. So the beginning of a key, which the program
	// looks for, can have other words behind it. Then all around the place is cut into whole texts of one length that
	// are in the source, and none of them is a value itself. A key that was made by chance never fits that.
	for long := 6; long <= f.To-f.From; long++ {
		for off := range long {
			from := f.From - 1 - off // the text in front of the value, or the one it begins in
			if from >= 0 && s.side(text[from:], long, f.To-from) {
				return "is several texts of the source side by side"
			}
		}
	}
	return ""
}

// side says whether a text begins with texts of the source that are all so long, until one is past the end.
func (s *source) side(text string, long, end int) bool {
	for at := 0; at <= end; at += long {
		if at+long > len(text) || !s.texts[text[at:at+long]] || len(keys.InProgram(text[at:at+long])) > 0 {
			return false
		}
	}
	return true
}
