package permit

import (
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// dashed finds a name in a word that a program could take for an option.
	dashed = regexp.MustCompile(`^@|[/=][-@]`)
	// gives are the options of go and tsc whose next word names what they write, also if it looks like an option.
	gives = regexp.MustCompile(`^--?(o|[a-z]+profile|trace|outputdir|outDir)$`)
)

// catches says that a wildcard in one of the parts could fit a name that a program would take for an option.
func catches(parts []part) bool {
	return slices.ContainsFunc(parts, func(p part) bool {
		return slices.ContainsFunc(p.wild, func(w string) bool {
			name, _, _ := strings.Cut(w, "/")
			at := strings.IndexAny(name, "*?[")
			return w != "[" && at >= 0 && (at == 0 || name[0] == '-' || name[0] == '@')
		})
	})
}

// makes says that a part could make a name that a program would take for an option. What the project's own code makes
// when it runs is not known.
func (g *ground) makes(p part) bool {
	if slices.ContainsFunc(p.files, func(f string) bool { return f[0] == '-' || dashed.MatchString(f) }) {
		return true
	}
	if len(p.words) == 0 || slices.Contains(readers, p.words[0]) {
		return false
	}
	name, args := p.words[0], p.words[1:]
	switch name {
	case "rm", "rmdir", "chmod":
		return false
	}
	if slices.ContainsFunc(args, dashed.MatchString) {
		return true
	}
	switch name {
	case "mkdir", "touch", "tee", "uniq", "cp", "mv":
		names := false // some programs take no options behind the first name
		for _, a := range args {
			if names && strings.HasPrefix(a, "-") {
				return true
			}
			names = names || a == "--" || !strings.HasPrefix(a, "-")
		}
		if name != "cp" && name != "mv" {
			return false
		}
		from := operands(args)
		if n := len(from); n > 0 && !slices.Contains(g.wild, from[n-1]) {
			from = from[:n-1]
		}
		return slices.ContainsFunc(from, func(a string) bool {
			places, ok := g.find(a)
			return !ok || slices.ContainsFunc(places, holds)
		})
	}
	for i, a := range args {
		if i > 0 && strings.HasPrefix(a, "-") && gives.MatchString(args[i-1]) {
			return true
		}
	}
	return slices.ContainsFunc(g.projects(), holds) // what is built is named after what is there
}

// holds says that a place is or has such a name, or that there is too much to look at.
func holds(place string) bool {
	looked := 0
	return filepath.WalkDir(place, func(p string, d fs.DirEntry, err error) error {
		if looked++; looked > mostWhole || err != nil && !missing(err) {
			return fs.ErrInvalid
		}
		name, dir := path.Base(p), d != nil && d.IsDir()
		if name[0] == '-' || name[0] == '@' && !dir { // a folder is no list of options
			return fs.ErrExist
		}
		if dir && name == ".git" {
			return fs.SkipDir
		}
		return nil
	}) != nil
}
