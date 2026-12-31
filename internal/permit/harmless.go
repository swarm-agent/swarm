package permit

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"swarm/internal/keys"
)

// Harmless says that a command only looks at the agent's copy, changes files in it, or
// builds and tests what is there. It knows few commands and little of the shell on
// purpose: what it does not know is not harmful, somebody else has to look at it.
func Harmless(c Command) bool {
	if c.Call != nil {
		return false
	}
	parts, ok := split(c.Line, map[string]string{"SWARM_BASE": c.Base, "TMPDIR": c.Tmp, "SWARM_FILES": c.Files, "?": "/../"})
	if !ok || len(parts) == 0 {
		return false
	}
	g, ok := c.ground()
	if !ok {
		return false
	}
	alone := len(parts) == 1
	catch := !alone && catches(parts)
	for _, p := range parts {
		g.wild = p.wild
		for _, f := range p.files {
			if f != "/dev/null" && !g.stays(f, false) {
				return false
			}
		}
		if catch && g.makes(p) {
			return false
		}
		if len(p.words) == 0 {
			continue
		}
		name, args := p.words[0], p.words[1:]
		know, ok := known[name]
		if !ok || !know(args) {
			return false
		}
		if g.chosen(name, args, alone) {
			return false
		}
		if name == "echo" || name == "printf" || name == "exit" {
			continue // its words are no paths
		}
		for _, a := range args {
			if !g.stays(a, true) {
				return false
			}
		}
		if !g.does(name, args, alone) {
			return false
		}
	}
	return !g.dash
}

// own says whether a path names something in the agent's copy, its scratch folder or the folder for files. What is changed or
// deleted in that one stays there as a version. Where links lead is not looked at here: see ground.
func (c Command) own(p string) bool {
	names := strings.Split(p, "/")
	if p == "" || strings.HasPrefix(p, "~") || slices.Contains(names, "..") || slices.Contains(names, ".git") {
		return false
	}
	if !path.IsAbs(p) {
		return true
	}
	p = path.Clean(p)
	return p == c.Copy || strings.HasPrefix(p, c.Copy+"/") || strings.HasPrefix(p, c.Tmp+"/") || c.Files != "" && (p == c.Files || strings.HasPrefix(p, c.Files+"/"))
}

// stays says whether a word leads only to the agent's own folders. With option it can also be something else than a path.
func (g *ground) stays(word string, option bool) bool {
	if option && word == "" {
		return true
	}
	if option && strings.HasPrefix(word, "-") {
		name, value, ok := strings.Cut(word, "=")
		if strings.Contains(name, "/") || ok && !g.stays(value, true) {
			return false
		}
		for i := range word { // a path can be joined to letters, and after -- the whole word can be one
			for _, at := range g.at {
				if to, ok := g.lead(at + "/" + word[i:]); !ok || !g.inside(to) {
					return false
				}
			}
			if strings.HasPrefix(word, "--") {
				break
			}
		}
	} else if !g.c.own(word) {
		return false
	}
	_, ok := g.find(word)
	return ok
}

// chosen says that a wildcard puts the name of some file where a program is told what to do. Only a part that is alone in
// its line can have one there, if it fits nothing.
func (g *ground) chosen(name string, args []string, alone bool) bool {
	wild := func(a string) bool { return slices.Contains(g.wild, a) }
	switch name {
	case "test", "[", "npm", "pnpm", "yarn", "bun":
		return !alone && slices.ContainsFunc(args, wild)
	case "printf", "jq":
		for i, a := range args {
			if !strings.HasPrefix(a, "-") {
				g.hit = false
				_, ok := g.find(a)
				return wild(a) && (!alone || !ok || g.hit)
			}
			if name == "jq" && !alone && !plainJq.MatchString(a) { // the next word can be its value
				return slices.ContainsFunc(args[i:], wild)
			}
		}
	}
	return false
}

// plainJq are options of jq that take no value.
var plainJq = regexp.MustCompile(`^-[acCejMnrsS]+$`)

var word = regexp.MustCompile(`[A-Za-z0-9_.-]+`)

// keys says that a line names the folder of Swarm, outside the agent's own part of it and the folder for files, and
// the keys in there. No model has to be asked about that. A line can hide it: then the
// model has to see it, as with everything else.
func (c Command) keys(home string) bool {
	line := strings.NewReplacer("'", "", `"`, "", `\`, "", "${SWARM_FILES}", "$SWARM_FILES").Replace(c.Line)
	if c.Files != "" {
		line = strings.NewReplacer("$SWARM_FILES/..", " .swarm ", c.Files+"/..", " .swarm ", "$SWARM_FILES", "", c.Files, "").Replace(line)
	}
	line = strings.NewReplacer(c.Copy, "", c.Tmp, "").Replace(line)
	swarm, secret := false, false
	for _, w := range word.FindAllString(line, -1) {
		swarm = swarm || w == path.Base(home) || w == ".swarm"
		secret = secret || w == keys.Name
	}
	return swarm && secret
}

func always([]string) bool { return true }

// without refuses options, also when they are written together or with a value.
func without(options ...string) func([]string) bool {
	return func(args []string) bool {
		for _, a := range args {
			for _, o := range options {
				if strings.HasPrefix(o, "--") {
					if name, _, _ := strings.Cut(a, "="); len(name) > 2 && strings.HasPrefix(o, name) { // they can be cut short
						return false
					}
				} else if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, o[1:]) {
					return false
				}
			}
		}
		return true
	}
}

// first wants one of these as the first word that is no option.
func first(words ...string) func([]string) bool {
	return func(args []string) bool {
		return len(args) > 0 && slices.Contains(words, args[0])
	}
}

func both(a, b func([]string) bool) func([]string) bool {
	return func(args []string) bool { return a(args) && b(args) }
}

// noFollow has to come first, where it cannot be the value of another option.
const noFollow = "--no-dereference"

// number is what makes printf write into a variable.
var number = regexp.MustCompile(`%[^%A-Za-z]*[hjlLqtz]*n`)

// module is what makes jq read a file that its program names.
var module = regexp.MustCompile(`\b(import|include)\b`)

// test refuses what looks up a variable: the shell also runs what is written in its name.
func test(args []string) bool {
	return !slices.Contains(args, "-v") && !slices.Contains(args, "-R")
}

// scripts are names of what a project does with itself only.
var scripts = []string{"build", "test", "tests", "lint", "check", "typecheck", "type-check", "format", "fmt", "vet", "unit"}

// tidy are those of them that go through the project's files to look at them or to change them.
var tidy = []string{"lint", "check", "typecheck", "type-check", "format", "fmt", "vet"}

var known = map[string]func([]string) bool{
	// These only look, or write what they find.
	"ls": without("-L", "--dereference"), "cat": always, "head": always, "tail": always, "wc": without("--files0-from"),
	"grep": without("-R", "--dereference-recursive"), "egrep": without("-R", "--dereference-recursive"), "fgrep": without("-R", "--dereference-recursive"),
	"rg": without("--pre", "--hostname-bin", "-L", "--follow"), "echo": always,
	"printf": func(args []string) bool { // it can also write into a variable that later programs go by
		return len(args) > 0 && !strings.HasPrefix(args[0], "-v") && !number.MatchString(strings.ReplaceAll(strings.Join(args, " "), "%%", ""))
	},
	"pwd": always, "cut": always, "tr": always, "nl": always, "uniq": always,
	"sort": without("-o", "--output", "--compress-program", "--files0-from"),
	"diff": func(args []string) bool {
		return len(args) > 0 && (args[0] == noFollow || without("-r", "--recursive")(args))
	},
	"cmp": always, "comm": always, "stat": always, "du": without("-L", "--dereference", "--files0-from"), "df": always,
	"file": without("-C", "--compile", "-f", "--files-from", "-m", "--magic-file"), "basename": always, "dirname": always, "realpath": always, "which": always, "sleep": always, "seq": always,
	"true": always, "false": always, "test": test, "[": test, "exit": always, "date": without("-s", "--set"), "sha256sum": without("-c", "--check"), "md5sum": without("-c", "--check"),
	"nproc": always, "column": always, "tac": always, "rev": always, "paste": always,
	"find": func(args []string) bool {
		for _, a := range args {
			if strings.HasPrefix(a, "-exec") || strings.HasPrefix(a, "-ok") || strings.HasPrefix(a, "-fprint") || strings.HasPrefix(a, "-fls") || strings.HasPrefix(a, "-files0") || strings.HasPrefix(a, "-L") || a == "-follow" {
				return false
			}
		}
		return true
	},
	"sed": func(args []string) bool { // only to print lines, such as: sed -n 1,20p
		if len(args) < 2 || args[0] != "-n" {
			return false
		}
		return strings.HasSuffix(args[1], "p") && strings.Trim(args[1], "0123456789,$p") == "" && without("-i", "-f", "-e", "-s", "--in-place", "--file", "--expression")(args[2:])
	},
	"jq": func(args []string) bool { // what is in the environment can be secret
		all := strings.Join(args, " ")
		return !strings.Contains(strings.ToLower(all), "env") && !module.MatchString(all) && without("-f", "--from-file")(args)
	},
	"git": func(args []string) bool {
		if len(args) > 0 && args[0] == "--no-pager" {
			args = args[1:]
		}
		return both(first("status", "diff", "log", "show", "blame", "ls-files", "ls-tree", "rev-parse", "rev-list", "cat-file", "grep", "describe", "shortlog", "merge-base"),
			without("--output", "--ext-diff", "-O", "--open-files-in-pager", "--textconv", "--no-index"))(args)
	},
	// These change files. Harmless makes sure that it is in the agent's own folders.
	"cd":    func(args []string) bool { return len(args) == 1 && args[0] != "" && args[0][0] != '-' }, // without a folder it leads home
	"mkdir": always, "touch": always, "rm": always, "rmdir": always, "mv": without("-t", "--target-directory", "--exchange"),
	"cp":    without("-t", "--target-directory", "-T", "--no-target-directory", "-L", "--dereference", "-S", "--suffix", "--parents"),
	"chmod": without("--reference", "-L", "--dereference"), "tee": always,
	// These build and test the project. What they run is the project's own.
	"go":    goes,
	"gofmt": only(`--?[lwdser]`, nil),
	"cargo": cargo,
	"npm":   ownScript(npmItself), "pnpm": ownScript(toScript), "yarn": ownScript(toScript), "bun": ownScript(toScript),
	"tsc": tsc, "eslint": eslint, "prettier": prettier, "pytest": pytest, "ruff": ruff, "mypy": mypy, "jest": jest,
	"vitest": func(args []string) bool { return !first("init")(args) && vitest(args) }, // that one installs
	"make": func(args []string) bool {
		for _, a := range args {
			if !slices.Contains(scripts, a) && strings.TrimRight(a, "0123456789") != "-j" {
				return false
			}
		}
		return true
	},
}
