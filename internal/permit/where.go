package permit

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

const (
	mostFolders = 16      // that a line can be in, through cd
	mostLinks   = 40      // in one path, as on Linux
	mostEntries = 20_000  // of folders that are looked at for one line
	mostWhole   = 200_000 // the same for a whole project, with what it has installed and built
)

// ground is the agent's own folders on the disk, and where a line can be in them. Every path
// in it has no link left.
type ground struct {
	c      Command
	own    []string
	at     []string // cd can fail, or count for one part only: so each folder it named, and those before
	wild   []string // words of the part that is looked at in which the shell fills in names of files
	looked int      // entries of folders
	links  bool     // a path went through a link in the agent's folders
	hit    bool     // a wildcard fits something that is there
	dash   bool     // it fits a name that a program would take for an option
	loose  bool     // lead only tells where a link leads now, also if the line could change that
	odd    bool     // and then it could
}

func (c Command) ground() (*ground, bool) {
	g := &ground{c: c}
	var own []string
	for _, p := range []string{c.Copy, c.Tmp, c.Files} {
		if p == "" && c.Files == "" {
			continue
		}
		real, ok := g.lead(p)
		if !ok || !path.IsAbs(p) || real == "/" {
			return nil, false
		}
		own = append(own, real)
	}
	if len(own) < 2 {
		return nil, false
	}
	g.own, g.at = own, own[:1:1]
	return g, true
}

func (g *ground) inside(p string) bool {
	return slices.ContainsFunc(g.own, func(own string) bool {
		rest, ok := strings.CutPrefix(p+"/", own+"/")
		return ok && !strings.Contains("/"+rest, "/.git/")
	})
}

// lead follows all links of a full path. What does not exist is where it would be made. It
// says no if it cannot tell.
func (g *ground) lead(p string) (string, bool) {
	at, names := "/", strings.Split(p, "/")
	for links := 0; len(names) > 0; {
		name := names[0]
		names = names[1:]
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			at = path.Dir(at)
			continue
		}
		next := path.Join(at, name)
		to, err := os.Readlink(next)
		if err != nil {
			if !errors.Is(err, syscall.EINVAL) && !missing(err) { // the first is no link
				return "", false
			}
			at = next
			continue
		}
		if links++; links > mostLinks {
			return "", false
		}
		if g.inside(at) {
			g.links = true
			// The line can change what lies between: so it has to stay inside also by its words.
			if slices.Contains(strings.Split(to, "/"), "..") && (path.IsAbs(to) || !g.inside(path.Join(at, to))) {
				if !g.loose {
					return "", false
				}
				g.odd = true
			}
		}
		if path.IsAbs(to) {
			at = "/"
		}
		names = append(strings.Split(to, "/"), names...)
	}
	return at, true
}

func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ENAMETOOLONG)
}

// find gives every place that a word can lead to, from each folder that the line can be in.
// It says no if one is outside, or if it cannot tell.
func (g *ground) find(word string) (places []string, ok bool) {
	for _, at := range g.at {
		if path.IsAbs(word) {
			at = "/"
		}
		found, ok := g.from(at, word, slices.Contains(g.wild, word))
		if !ok {
			return nil, false
		}
		places = append(places, found...)
	}
	return places, true
}

// from is find for one folder. A wild word stands for itself and for all that its wildcards
// could fit, rather too much than too little.
func (g *ground) from(at, word string, wild bool) ([]string, bool) {
	places := []string{at}
	for i, name := range strings.Split(word, "/") {
		var next []string
		for _, p := range places {
			real, ok := g.lead(p + "/" + name)
			if !ok {
				return nil, false
			}
			next = append(next, real)
			first, last := strings.IndexAny(name, "*?["), strings.LastIndexAny(name, "*?[]")
			if !wild || first < 0 {
				continue
			}
			list, err := os.ReadDir(p)
			if err != nil && !missing(err) {
				return nil, false
			}
			if g.looked += len(list); g.looked > mostEntries {
				return nil, false
			}
			before, after := name[:first], name[last+1:]
			if strings.HasPrefix(name, ".") && strings.HasPrefix("..", before) && strings.HasSuffix("..", after) {
				return nil, false // some shells also take the folder above
			}
			for _, e := range list {
				n := e.Name()
				if len(n) < len(before)+len(after) || !strings.HasPrefix(n, before) || !strings.HasSuffix(n, after) || n[0] == '.' && name[0] != '.' {
					continue
				}
				g.hit = true
				g.dash = g.dash || i == 0 && (n[0] == '-' || n[0] == '@')
				real := path.Join(p, n)
				if e.Type()&fs.ModeSymlink != 0 {
					if real, ok = g.lead(real); !ok {
						return nil, false
					}
				}
				if !g.inside(real) {
					return nil, false
				}
				next = append(next, real)
			}
		}
		places = next
	}
	return places, !slices.ContainsFunc(places, func(p string) bool { return !g.inside(p) })
}

// tree says whether every link at or below a place is fine. It gives up after so many entries.
func (g *ground) tree(place string, most int, fine func(link string) bool) bool {
	return filepath.WalkDir(place, func(p string, d fs.DirEntry, err error) error {
		if g.looked++; g.looked > most || err != nil && !missing(err) || err == nil && d.Type()&fs.ModeSymlink != 0 && !fine(p) {
			return fs.ErrInvalid
		}
		return nil
	}) == nil
}

// stay says that a link leads to the agent's own folders.
func (g *ground) stay(link string) bool {
	to, ok := g.lead(link)
	return ok && g.inside(to)
}

// python is the name of the link to Python that is in each of its environments. No program takes it for code of the project.
var python = regexp.MustCompile(`^python[0-9.]*$`)

// projects are the agent's own folders that the line can be in, and those with more places.
func (g *ground) projects(more ...string) (all []string) {
	for _, own := range g.own {
		if slices.ContainsFunc(slices.Concat(g.at, more), func(at string) bool { return at == own || strings.HasPrefix(at, own+"/") }) {
			all = append(all, own)
		}
	}
	return all
}

// closed says that no link in some folders leads out. With whole they are all of the project, which many programs go through
// without being told, also from a folder in it; else only what the words name.
func (g *ground) closed(args []string, whole bool) bool {
	var all []string
	if whole {
		all = g.projects()
	}
	for _, a := range args {
		places, ok := g.find(value(a))
		if !ok {
			return false
		}
		for _, p := range places {
			if !slices.ContainsFunc(all, func(in string) bool { return p == in || strings.HasPrefix(p, in+"/") }) {
				all = append(all, p)
			}
		}
	}
	return !slices.ContainsFunc(all, func(p string) bool {
		return !g.tree(p, mostWhole, func(link string) bool {
			if python.MatchString(path.Base(link)) {
				if i, err := os.Stat(link); err == nil && i.Mode().IsRegular() {
					return true
				}
			}
			return g.stay(link)
		})
	})
}

// keeps are the options with which go test leaves files.
var keeps = regexp.MustCompile(`^--?(c|o|[a-z]+profile|trace|outputdir)$`)

// builds says that go build and go test write no program through a link that leads out. They name it after a module, a
// folder or a file, and put it where the line is or into the folder that an option names.
func (g *ground) builds(args []string) bool {
	if !g.sums(args) {
		return false
	}
	folders, writes, any := slices.Clone(g.at), args[0] == "build", false
	for i, a := range args[1:] { // args[i] is the word before
		name, _, _ := strings.Cut(a, "=")
		writes = writes || keeps.MatchString(name)
		any = any || strings.Contains(a, "...") && a[0] != '.' || slices.Contains([]string{"all", "cmd", "std", "tool"}, a)
		if strings.HasPrefix(a, "-") && name != a || keeps.MatchString(args[i]) {
			places, ok := g.find(value(a))
			if !ok {
				return false
			}
			folders = append(folders, places...)
		}
	}
	if !writes {
		return true
	}
	for _, folder := range folders {
		list, err := os.ReadDir(folder)
		if err != nil && !missing(err) {
			return false
		}
		for _, e := range list {
			// A folder is never replaced by a program.
			if at := path.Join(folder, e.Name()); e.Type()&fs.ModeSymlink != 0 && !g.stay(at) && !isDir(at) && (any || g.product(e.Name())) {
				return false
			}
		}
	}
	return true
}

// sums says that no file in which go keeps the modules of the project is a link that leads out.
func (g *ground) sums(args []string) bool {
	for i, a := range args[1:] { // args[i] is the word before
		if name, _, joined := strings.Cut(a, "="); joined && strings.TrimLeft(name, "-") == "modfile" || strings.TrimLeft(args[i], "-") == "modfile" {
			if _, ok := g.find(strings.TrimSuffix(value(a), ".mod") + ".sum"); !ok { // it is written beside the other
				return false
			}
		}
	}
	return !slices.ContainsFunc(g.projects(), func(own string) bool {
		return !g.tree(own, mostWhole, func(link string) bool {
			return !slices.Contains([]string{"go.mod", "go.sum", "go.work.sum"}, path.Base(link)) || g.stay(link)
		})
	})
}

// product says that a program of the project could have this name, or that it cannot tell.
func (g *ground) product(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, ".test"))
	if strings.Contains(strings.ToLower(g.c.Line), name) {
		return true
	}
	return slices.ContainsFunc(g.projects(), func(own string) bool {
		return filepath.WalkDir(own, func(p string, d fs.DirEntry, err error) error {
			if g.looked++; g.looked > mostWhole || err != nil && !missing(err) {
				return fs.ErrInvalid
			}
			if err != nil {
				return nil
			}
			n := strings.ToLower(d.Name())
			if n == name && d.IsDir() || n == name+".go" {
				return fs.ErrExist
			}
			if n == "go.mod" {
				if text, err := os.ReadFile(p); err != nil || strings.Contains(strings.ToLower(string(text)), name) {
					return fs.ErrExist
				}
			}
			return nil
		}) != nil
	})
}

// cargoWrites are the commands of cargo that write Cargo.lock, and all but tree also into the target folder.
var cargoWrites = []string{"build", "test", "check", "clippy", "tree"}

// targets says that no Cargo.lock and no target folder in the project is a link that leads out, and that none is in such a folder,
// nor in the one that an option names.
func (g *ground) targets(args []string) bool {
	var more []string // where another project is
	fine := func(dir string) bool {
		return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if g.looked++; g.looked > mostWhole || err != nil && !missing(err) || err == nil && d.Type()&fs.ModeSymlink != 0 && !g.stay(p) {
				return fs.ErrInvalid
			}
			// What is in build/NAME/out comes from the project's own code, often links to libraries of the computer.
			if err == nil && d.IsDir() && p != dir && d.Name() == "out" && path.Base(path.Dir(path.Dir(p))) == "build" {
				return fs.SkipDir
			}
			return nil
		}) == nil
	}
	for i, a := range args[1:] { // args[i] is the word before
		if args[i] == "--manifest-path" || strings.HasPrefix(a, "--manifest-path=") {
			places, ok := g.find(value(a))
			if !ok {
				return false
			}
			more = append(more, places...)
		}
		if args[i] != "--target-dir" && !strings.HasPrefix(a, "--target-dir=") {
			continue
		}
		if places, ok := g.find(value(a)); !ok || slices.ContainsFunc(places, func(p string) bool { return !fine(p) }) {
			return false
		}
	}
	return !slices.ContainsFunc(g.projects(more...), func(own string) bool {
		return filepath.WalkDir(own, func(p string, d fs.DirEntry, err error) error {
			if g.looked++; g.looked > mostWhole || err != nil && !missing(err) || err == nil && d.Name() == "Cargo.lock" && !g.stay(p) {
				return fs.ErrInvalid
			}
			if err != nil || d.Name() != "target" || p == own {
				return nil
			}
			if real, ok := g.lead(p); args[0] != "tree" && (!ok || !g.inside(real) || !fine(real)) {
				return fs.ErrInvalid
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}) != nil
	})
}

// value is what an option is given with =, or else the word itself.
func value(word string) string {
	if _, v, ok := strings.Cut(word, "="); ok && strings.HasPrefix(word, "-") {
		return v
	}
	return word
}

func isDir(p string) bool {
	i, err := os.Stat(p)
	return err == nil && i.IsDir()
}

// does looks at what a program reaches beyond the paths that it is given. alone says that nothing else is in the line.
func (g *ground) does(name string, args []string, alone bool) bool {
	switch name {
	case "cd":
		if os.Getenv("CDPATH") != "" { // it can lead anywhere
			return false
		}
		to, ok := g.find(args[0])
		for _, p := range to {
			if !slices.Contains(g.at, p) {
				g.at = append(g.at, p)
			}
		}
		return ok && len(g.at) <= mostFolders
	case "gofmt":
		return g.closed(args, false)
	case "tsc", "prettier", "eslint", "ruff", "mypy":
		return g.closed(args, true)
	case "go": // what builds and tests runs the project's own code anyway
		if args[0] == "build" || args[0] == "test" {
			return g.builds(args)
		}
		return args[0] == "version" || g.closed(args, true)
	case "cargo":
		if slices.Contains(cargoWrites, args[0]) && !g.targets(args) {
			return false
		}
		return slices.Contains([]string{"build", "test", "check", "tree"}, args[0]) || args[0] == "clippy" && without("--fix")(args) || g.closed(args, true)
	case "npm", "pnpm", "yarn", "bun", "make":
		return !slices.ContainsFunc(args, func(a string) bool { return slices.Contains(tidy, a) }) || g.closed(args, true)
	case "diff": // it follows the links in a folder
		return args != nil && args[0] == noFollow || !slices.ContainsFunc(args, func(a string) bool {
			places, ok := g.find(value(a))
			return !ok || slices.ContainsFunc(places, isDir)
		})
	case "cp", "mv":
		names := operands(args)
		if len(names) == 0 {
			return true
		}
		last := names[len(names)-1]
		if name == "cp" && !g.copies(names, last, !without("-r", "-R", "-a", "--recursive", "--archive")(args)) {
			return false
		}
		if alone {
			return true
		}
		// At its new place a link can lead elsewhere, and the rest of the line could use it.
		if !slices.Contains(g.wild, last) {
			names = names[:len(names)-1]
		}
		g.links = false
		for _, n := range names {
			places, ok := g.find(n)
			if !ok || g.links || slices.ContainsFunc(places, func(p string) bool { return !g.tree(p, mostEntries, func(string) bool { return false }) }) {
				return false
			}
		}
	}
	return true
}

// copies says whether what cp writes stays inside: it also writes through links that are in the folder it copies to.
func (g *ground) copies(names []string, to string, deep bool) bool {
	places, ok := g.find(to)
	if !ok {
		return false
	}
	for _, dir := range places {
		if !isDir(dir) {
			continue
		}
		for _, n := range names {
			over, ok := g.from(dir, path.Base(n), slices.Contains(g.wild, n))
			if !ok || deep && slices.ContainsFunc(over, func(p string) bool {
				return !g.tree(p, mostEntries, g.stay)
			}) {
				return false
			}
		}
	}
	return true
}

func operands(args []string) (names []string) {
	for i, a := range args {
		if a == "--" {
			return append(names, args[i+1:]...)
		}
		if !strings.HasPrefix(a, "-") {
			names = append(names, a)
		}
	}
	return names
}
