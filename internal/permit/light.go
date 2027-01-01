package permit

import (
	"slices"
	"strings"
)

// Light says that a line only looks at files or changes some, so it takes next to nothing
// from the computer and needs nothing that is built. Like Harmless it does not know much, and
// what it does not know is not light. It says nothing about harm: that is judged as ever.
func Light(line string) bool {
	parts, ok := split(line, map[string]string{"SWARM_BASE": "HEAD", "TMPDIR": "tmp", "SWARM_FILES": "files", "HOME": "home", "PWD": ".", "?": "0"})
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if len(p.words) == 0 {
			continue
		}
		if fits, ok := light[p.words[0]]; !ok || !fits(p.words[1:]) {
			return false
		}
	}
	return true
}

// Reads says that a line is light and changes no file at all.
func Reads(line string) bool {
	parts, ok := split(line, map[string]string{"SWARM_BASE": "HEAD", "TMPDIR": "tmp", "SWARM_FILES": "files", "HOME": "home", "PWD": ".", "?": "0"})
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		for _, f := range p.files { // it is not known which way it goes
			if f != "/dev/null" {
				return false
			}
		}
		if len(p.words) == 0 {
			continue
		}
		name, args := p.words[0], p.words[1:]
		if !slices.Contains(readers, name) || !known[name](args) || name == "find" && slices.Contains(args, "-delete") {
			return false
		}
	}
	return true
}

// readers are of those that Harmless knows, with the options that it knows. Uniq is not one:
// its second file is written.
var readers = strings.Fields(`ls cat head tail wc grep egrep fgrep rg echo printf pwd cut tr nl sort diff cmp comm stat du df file basename dirname
	realpath which sleep seq true false test [ exit date sha256sum md5sum nproc column tac rev paste find sed jq git cd`)

var light = func() map[string]func([]string) bool {
	m := map[string]func([]string) bool{
		"find": known["find"], "rg": known["rg"], "sort": known["sort"],
		"awk": func(args []string) bool { // it can start programs
			return !strings.ContainsAny(strings.Join(args, " "), "|") && !strings.Contains(strings.Join(args, " "), "system")
		},
		"git": func(args []string) bool {
			for len(args) > 0 && args[0] == "--no-pager" || len(args) > 1 && args[0] == "-C" {
				args = args[map[bool]int{true: 2, false: 1}[args[0] == "-C"]:]
			}
			return len(args) > 0 && slices.Contains([]string{"status", "diff", "log", "show", "blame", "ls-files", "ls-tree", "rev-parse", "rev-list", "cat-file", "grep",
				"describe", "shortlog", "merge-base", "branch", "add", "mv", "rm", "restore"}, args[0])
		},
	}
	for _, name := range strings.Fields(`ls cat head tail wc grep egrep fgrep echo printf pwd cut tr nl uniq diff cmp comm stat du df file basename dirname realpath
		which sleep seq true false test [ exit date sha256sum md5sum nproc column tac rev paste sed jq tree uname whoami id ps pgrep
		cd mkdir touch rm rmdir cp mv ln chmod tee gofmt`) {
		m[name] = always
	}
	return m
}()
