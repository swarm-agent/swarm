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
	parts, ok := split(c.Line, map[string]string{"SWARM_BASE": "HEAD", "TMPDIR": c.Tmp, "SWARM_FILES": c.Files, "?": "0"})
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		for _, f := range p.files {
			if f != "/dev/null" && !c.own(f) {
				return false
			}
		}
		if len(p.words) == 0 {
			continue
		}
		name, args := p.words[0], p.words[1:]
		know, ok := known[name]
		if !ok || !know(args) {
			return false
		}
		if name == "echo" || name == "printf" {
			continue // its words are no paths
		}
		for _, a := range args {
			if !c.stays(a) {
				return false
			}
		}
	}
	return true
}

// own says whether a path is in the agent's copy, its scratch folder or the folder for files. What is changed or deleted in that
// one stays there as a version.
func (c Command) own(p string) bool {
	if p == "" || strings.HasPrefix(p, "~") || slices.Contains(strings.Split(p, "/"), "..") || slices.Contains(strings.Split(p, "/"), ".git") {
		return false
	}
	if !path.IsAbs(p) {
		return true
	}
	p = path.Clean(p)
	return p == c.Copy || strings.HasPrefix(p, c.Copy+"/") || strings.HasPrefix(p, c.Tmp+"/") || c.Files != "" && (p == c.Files || strings.HasPrefix(p, c.Files+"/"))
}

// stays is own for a word that can also be something else, such as an option.
func (c Command) stays(word string) bool {
	if strings.HasPrefix(word, "-") {
		if _, value, ok := strings.Cut(word, "="); ok {
			return c.stays(value)
		}
		return !strings.Contains(word, "/")
	}
	return word == "" || c.own(word)
}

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
					if name, _, _ := strings.Cut(a, "="); len(name) > 3 && strings.HasPrefix(o, name) { // they can be cut short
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

// scripts are names of what a project does with itself only.
var scripts = []string{"build", "test", "tests", "lint", "check", "typecheck", "type-check", "format", "fmt", "vet", "unit"}

func ownScript(args []string) bool {
	if len(args) > 0 && (args[0] == "run" || args[0] == "run-script") {
		args = args[1:]
	}
	return first(scripts...)(args)
}

var known = map[string]func([]string) bool{
	// These only look, or write what they find.
	"ls": always, "cat": always, "head": always, "tail": always, "wc": always, "grep": always, "egrep": always, "fgrep": always,
	"rg": without("--pre", "--hostname-bin"), "echo": always, "printf": always, "pwd": always, "cut": always, "tr": always, "nl": always, "uniq": always,
	"sort": without("-o", "--output", "--compress-program"), "diff": always, "cmp": always, "comm": always, "stat": always, "du": always, "df": always,
	"file": without("-C", "--compile"), "basename": always, "dirname": always, "realpath": always, "which": always, "sleep": always, "seq": always,
	"true": always, "false": always, "test": always, "[": always, "exit": always, "date": without("-s", "--set"), "sha256sum": always, "md5sum": always,
	"nproc": always, "column": always, "tac": always, "rev": always, "paste": always,
	"find": func(args []string) bool {
		for _, a := range args {
			if strings.HasPrefix(a, "-exec") || strings.HasPrefix(a, "-ok") || strings.HasPrefix(a, "-fprint") || strings.HasPrefix(a, "-fls") || strings.HasPrefix(a, "-files0") {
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
		return !strings.Contains(strings.ToLower(strings.Join(args, " ")), "env")
	},
	"git": func(args []string) bool {
		if len(args) > 0 && args[0] == "--no-pager" {
			args = args[1:]
		}
		return both(first("status", "diff", "log", "show", "blame", "ls-files", "ls-tree", "rev-parse", "rev-list", "cat-file", "grep", "describe", "shortlog", "merge-base"),
			without("--output", "--ext-diff", "-O", "--open-files-in-pager", "--textconv", "--no-index"))(args)
	},
	// These change files. Harmless makes sure that it is in the agent's own folders.
	"cd":    func(args []string) bool { return len(args) == 1 && args[0] != "" && args[0] != "-" }, // alone it leads home
	"mkdir": always, "touch": always, "rm": always, "rmdir": always, "cp": without("-t", "--target-directory"), "mv": without("-t", "--target-directory"),
	"chmod": without("--reference"), "tee": always,
	// These build and test the project. What they run is the project's own.
	"go":    both(first("build", "test", "vet", "fmt", "list", "doc", "version"), without("-exec", "-toolexec", "-overlay", "-vettool")),
	"gofmt": always,
	"cargo": first("build", "test", "check", "clippy", "fmt", "tree"),
	"npm":   ownScript, "pnpm": ownScript, "yarn": ownScript, "bun": ownScript,
	"tsc": always, "eslint": always, "prettier": always, "pytest": always, "ruff": always, "mypy": always, "jest": always, "vitest": always,
	"make": func(args []string) bool {
		for _, a := range args {
			if !slices.Contains(scripts, a) && !strings.HasPrefix(a, "-j") {
				return false
			}
		}
		return true
	},
}
