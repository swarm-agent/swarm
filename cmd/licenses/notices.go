package main

import (
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	marks  = regexp.MustCompile(`(?m)^[ \t]*(//+|/?\*+/?)|\*+/`)
	speaks = regexp.MustCompile(`(?i)licen[sc]e|copyright|copyleft|\bL?GPL|public domain|warrant(y|ies)\b`)
	// its is the usual line that leads to a license of the module, which is taken anyway.
	its = regexp.MustCompile(`(Copyright (\(c\) )?[\w -]+\. All rights reserved\. )?Use of this source code is governed by an? [\w-]+ license that can be found (in|src) the (LICENSE[\w-]*) file`)
	// names are licenses that a notice only names. Each has to be in named.
	names = regexp.MustCompile(`(?i)GNU (\w+ ){0,3}License|\b[AL]?GPL\b|Runtime Library Exception|Apache License|(Mozilla|Eclipse) Public License|\bMPL\b|Creative Commons|\bCC-BY|SPDX-License-Identifier: \S+`)
	// terms say that the notice is all of the license, or that the comment below it is.
	terms = regexp.MustCompile(`(?i)redistribution and use in source|permission to use, copy, modify|permission is (hereby )?granted|may be used freely|reproduced below in full`)
	free  = regexp.MustCompile(`(?i)public domain|disclaims copyright`)
)

// describes is the comment of a function in github.com/hajimehoshi/go-mp3 that reads a bit of an MP3. It is no notice.
const describes = "Copyright returns whether or not this recording is copywritten - stored in position 3"

// notices takes the comments of a compiled Go or assembly file that carry another license than its module does,
// whose folder is top and whose licenses are own. In files of Swarm the words alone are none yet.
func (l *list) notices(name, path, top string, own []string, ours bool) error {
	all, err := comments(path)
	if err != nil {
		return err
	}
	p := part{name: name}
	var ids []string
	for _, c := range all {
		t := strings.Join(strings.Fields(marks.ReplaceAllString(c, "")), " ")
		t = its.ReplaceAllStringFunc(t, func(s string) string {
			if _, err := os.Stat(filepath.Join(top, its.FindStringSubmatch(s)[4])); err != nil {
				return s
			}
			return ""
		})
		if t == describes || !speaks.MatchString(t) {
			continue
		}
		called := names.FindAllString(t, -1)
		switch {
		case len(called) > 0 || terms.MatchString(t):
		case free.MatchString(t):
			if slices.ContainsFunc(own, free.MatchString) { // the module says so too, such as for SQLite
				continue
			}
		case ours:
			continue
		default:
			l.miss("%s, which is compiled in, has a notice without a license that is known: %.200q", path, t)
			continue
		}
		p.texts = append(p.texts, c)
		for _, n := range called {
			i := slices.IndexFunc(named, func(k naming) bool { return strings.EqualFold(k.name, n) && strings.Contains(t, k.version) })
			if i < 0 {
				l.miss("%s, which is compiled in, names a license without a text here: %s", path, n)
				continue
			}
			if slices.Contains(ids, named[i].id) {
				continue
			}
			ids = append(ids, named[i].id)
			text, err := read("cmd/licenses/kept/" + named[i].file)
			if err != nil || !whole([]string{text}) {
				l.miss("%s, which is compiled in, names %s, and its text is not in cmd/licenses/kept/%s", path, n, named[i].file)
			}
			p.texts = append(p.texts, text)
		}
	}
	p.license = strings.Join(ids, ", ")
	if len(p.texts) > 0 {
		l.parts = append(l.parts, p)
	}
	return nil
}

// comments gives those of a file, with lines that follow each other as one.
func comments(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := token.NewFileSet().AddFile(path, -1, len(b))
	var s scanner.Scanner
	s.Init(f, b, nil, scanner.ScanComments) // assembly has the same comments, and its other errors do not matter
	var all []string
	next := 0 // the line below the last comment, if nothing else came
	for {
		pos, tok, text := s.Scan()
		switch {
		case tok == token.EOF:
			return all, nil
		case tok == token.SEMICOLON && text == "\n":
		case tok != token.COMMENT:
			next = 0
		default:
			line := f.Line(pos)
			if line == next {
				all[len(all)-1] += "\n" + text
			} else {
				all = append(all, text)
			}
			next = line + strings.Count(text, "\n") + 1
		}
	}
}
