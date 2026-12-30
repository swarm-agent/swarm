// Command licenses writes the licenses of all that is built into the two programs of a release:
//
//	go run ./cmd/licenses PROGRAM DEPENDENCIES
//
// PROGRAM is the built swarm, and DEPENDENCIES the file swarm-app.d that Cargo writes beside the app. The Go
// modules are those that the program names itself, with the notices of others in their compiled files. The crates
// are those that Cargo builds into the app, and the embedded files those that both compilers read. If one has no
// license that can be found, it names it and writes nothing. What to do then is at the top of kept.go.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

const target = "x86_64-unknown-linux-gnu"

// part is something of others that is built in.
type part struct {
	name, license string // license is what it says itself in a word, if it does
	source        string // where its source code is, if its license wants that said
	texts         []string
}

type list struct {
	parts []part
	wrong []string
}

func (l *list) miss(format string, a ...any) { l.wrong = append(l.wrong, fmt.Sprintf(format, a...)) }

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "licenses PROGRAM DEPENDENCIES")
		os.Exit(2)
	}
	var l list
	err := errors.Join(l.golang(os.Args[1]), l.rust(), l.app(os.Args[2]))
	if err == nil && len(l.wrong) > 0 {
		err = fmt.Errorf("the licenses are not complete, see cmd/licenses/kept.go:\n  %s", strings.Join(l.wrong, "\n  "))
	}
	if err == nil {
		err = l.write(os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func output(dir, name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...)
	c.Dir, c.Stderr = dir, os.Stderr
	c.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=", "GOOS=linux", "GOARCH=amd64", "GOAMD64=v1") // as release.sh builds
	b, err := c.Output()
	if err != nil {
		err = fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return b, err
}

var called = regexp.MustCompile(`(?i)(licen[sc]e|^copying|^notice|^copyright|^patents|^ofl)`)

// text says whether a file has the name of a license or a notice.
func text(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".rs", ".go", ".c", ".h", ".py", ".sh", ".toml", ".json", ".html":
		return false
	}
	return called.MatchString(name)
}

// whole says whether one of them is a license, and not only a line that leads to one.
func whole(texts []string) bool {
	return slices.ContainsFunc(texts, func(t string) bool { return len(t) > 500 })
}

func read(path string) (string, error) {
	b, err := os.ReadFile(path)
	if !utf8.Valid(b) { // an old text from Windows
		var s []rune
		for _, c := range b {
			if r := rune(c); 0x91 <= r && r <= 0x97 {
				s = append(s, []rune("‘’“”•–—")[r-0x91])
			} else {
				s = append(s, r)
			}
		}
		b = []byte(string(s))
	}
	return strings.Trim(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"), "\n"), err
}

// golang takes the modules in the program, and of each the licenses at its top and beside the packages used.
func (l *list) golang(program string) error {
	info, err := buildinfo.ReadFile(program)
	if err != nil {
		return err
	}
	b, err := output("", "go", "list", "-deps", "-json=ImportPath,Dir,Standard,GoFiles,SFiles,HFiles,EmbedFiles,Module", "./cmd/swarm")
	if err != nil {
		return err
	}
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	compiled := map[string][]string{} // the files of each module, and under "" those of the standard library
	dirs, tops := map[string]map[string]bool{}, map[string]string{}
	for d := json.NewDecoder(bytes.NewReader(b)); ; {
		var p struct {
			ImportPath, Dir string
			Standard        bool
			GoFiles, SFiles []string
			HFiles          []string
			EmbedFiles      []string
			Module          *struct {
				Path, Dir string
				Main      bool
			}
		}
		if err := d.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		in := ""
		if p.Module != nil {
			in = p.Module.Path
		}
		for _, f := range slices.Concat(p.GoFiles, p.SFiles, p.HFiles) {
			compiled[in] = append(compiled[in], filepath.Join(p.Dir, f))
		}
		switch {
		case p.Standard:
			// The Go project keeps its own golang.org/x in there, under the license of Go.
			if rest, ok := strings.CutPrefix(p.ImportPath, "vendor/"); ok && !strings.HasPrefix(rest, "golang.org/x/") {
				l.miss("%s, which is in the standard library of Go, but not of the Go project", rest)
			}
		case p.Module == nil:
			l.miss("%s, which belongs to no module", p.ImportPath)
		case p.Module.Main:
			for _, f := range p.EmbedFiles {
				at, err := filepath.Rel(here, filepath.Join(p.Dir, f))
				if err != nil {
					return err
				}
				l.embedded(at)
			}
			for _, f := range compiled[in] {
				if err := l.notices("Swarm, "+strings.TrimPrefix(f, here+"/"), f, here, nil, true); err != nil {
					return err
				}
			}
			delete(compiled, in)
		default:
			m := p.Module
			if dirs[m.Path] == nil {
				dirs[m.Path] = map[string]bool{}
			}
			tops[m.Path] = m.Dir
			for at := p.Dir; ; at = filepath.Dir(at) {
				dirs[m.Path][at] = true
				if at == m.Dir || len(at) < len(m.Dir) {
					break
				}
			}
		}
	}
	for _, m := range info.Deps {
		if m.Replace != nil {
			m = m.Replace
		}
		name := m.Path + " " + m.Version
		p := part{name: name}
		for _, dir := range slices.Sorted(maps.Keys(dirs[m.Path])) {
			files, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, f := range files {
				if f.Type().IsRegular() && text(f.Name()) {
					t, err := read(filepath.Join(dir, f.Name()))
					if err != nil {
						return err
					}
					p.texts = append(p.texts, t)
				}
			}
		}
		if file := translated[m.Path]; file != "" {
			t, err := read(file)
			if err != nil {
				l.miss("the Go module %s: %v", name, err)
			}
			p.texts = append(p.texts, t)
		}
		if !whole(p.texts) {
			l.miss("the Go module %s has no license in %s", name, cmp.Or(tops[m.Path], "what go list says"))
		}
		l.parts = append(l.parts, p)
		for _, f := range compiled[m.Path] {
			top := tops[m.Path]
			if err := l.notices(name+", "+strings.TrimPrefix(f, top+"/"), f, top, p.texts, false); err != nil {
				return err
			}
		}
	}

	root, err := output("", "go", "env", "GOROOT")
	if err != nil {
		return err
	}
	std := part{name: "The standard library of Go, " + info.GoVersion}
	for _, f := range []string{"LICENSE", "PATENTS"} {
		t, err := read(filepath.Join(strings.TrimSpace(string(root)), f))
		if err != nil {
			l.miss("the standard library of Go: %v", err)
		}
		std.texts = append(std.texts, t)
	}
	if v := strings.TrimSpace(info.GoVersion); v != runtime.Version() {
		l.miss("the program was built with %s, and this is %s", v, runtime.Version())
	}
	l.parts = append(l.parts, std)
	for _, f := range compiled[""] {
		top := strings.TrimSpace(string(root))
		if err := l.notices(std.name+", "+strings.TrimPrefix(f, top+"/src/"), f, top, std.texts, false); err != nil {
			return err
		}
	}
	return nil
}

// rust takes the crates that Cargo builds into the app. What only runs while it builds, such as macros, is not in it.
func (l *list) rust() error {
	tree, err := output("app", "cargo", "tree", "--locked", "--edges", "normal,no-proc-macro", "--target", target, "--prefix", "none", "--no-dedupe", "--format", "{p}")
	if err != nil {
		return err
	}
	about, err := output("app", "cargo", "metadata", "--locked", "--format-version", "1", "--filter-platform", target)
	if err != nil {
		return err
	}
	var all struct {
		Packages []struct {
			Name, Version, License string
			Source                 string
			LicenseFile            string `json:"license_file"`
			Manifest               string `json:"manifest_path"`
		}
	}
	if err := json.Unmarshal(about, &all); err != nil {
		return err
	}
	in := map[string]bool{}
	for line := range strings.Lines(string(tree)) {
		if f := strings.Fields(line); len(f) > 1 && f[0] != "swarm-app" {
			in[f[0]+" "+strings.TrimPrefix(f[1], "v")] = true
		}
	}
	for _, c := range all.Packages {
		name := c.Name + " " + c.Version
		if !in[name] {
			continue
		}
		delete(in, name)
		p := part{name: name, license: c.License}
		if strings.Contains(c.License, "MPL") {
			if !strings.HasSuffix(c.Source, "/crates.io-index") {
				l.miss("the crate %s (%s) is not as crates.io has it, and its license wants its source code offered", name, c.License)
			}
			p.source = "https://crates.io/crates/" + c.Name + "/" + c.Version
		}
		dir := filepath.Dir(c.Manifest)
		var top []string // one deeper down is only for what lies there
		err := filepath.WalkDir(dir, func(path string, f fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if f.IsDir() {
				switch f.Name() { // these are not built in
				case "tests", "examples", "benches", "scripts", "target":
					return filepath.SkipDir
				}
				return nil
			}
			in := strings.ToLower(filepath.Base(filepath.Dir(path))) // such as LICENSES/MIT.txt
			if !text(f.Name()) && !(in == "licenses" || in == "license") && path != filepath.Join(dir, c.LicenseFile) {
				return nil
			}
			t, err := read(path)
			p.texts = append(p.texts, t)
			if filepath.Dir(path) == dir {
				top = append(top, t)
			}
			return err
		})
		if err != nil {
			return err
		}
		for _, f := range more[c.Name] {
			t, err := read(filepath.Join(dir, f))
			if ext := filepath.Ext(f); ext == ".c" || ext == ".h" {
				t, _, _ = strings.Cut(t, "\n#")
			}
			if err != nil || t == "" {
				l.miss("the crate %s has no notice in %s any more", name, f)
			}
			p.texts = append(p.texts, t)
		}
		k, ok := keeps(c.Name)
		switch {
		case ok && k.license != c.License:
			l.miss("the crate %s says %q now, and what is kept for it is for %q", name, c.License, k.license)
		case ok:
			t, err := read(k.file)
			if err != nil {
				l.miss("the crate %s: %v", name, err)
			}
			p.texts = append(p.texts, t)
		case !whole(top):
			l.miss("the crate %s (%s) has no license in %s", name, cmp.Or(c.License, "which does not say its license"), dir)
		}
		l.parts = append(l.parts, p)
	}
	for name := range in {
		l.miss("the crate %s, which Cargo builds in but does not describe", name)
	}
	return errors.Join(l.std(), l.starts())
}

var (
	tags    = regexp.MustCompile(`<[^>]*>`)
	empty   = regexp.MustCompile(`\n\s*\n\s*\n`)
	says    = regexp.MustCompile(`(?m)^\s*License: (.*)$`)
	license = regexp.MustCompile(`[A-Za-z]+-[0-9.]+[A-Za-z0-9.-]*|MIT|ISC|Zlib`)
)

// std takes what the Rust project says about its standard library, which comes with the compiler.
func (l *list) std() error {
	root, err := output("app", "rustc", "--print", "sysroot")
	if err != nil {
		return err
	}
	version, err := output("app", "rustc", "--version")
	if err != nil {
		return err
	}
	docs := filepath.Join(strings.TrimSpace(string(root)), "share/doc/rust")
	page, err := read(filepath.Join(docs, "COPYRIGHT-library.html"))
	if err != nil {
		l.miss("the standard library of Rust: %v", err)
		return nil
	}
	_, page, _ = strings.Cut(page, "<body>")
	page = html.UnescapeString(tags.ReplaceAllString(page, ""))
	p := part{name: "The standard library of Rust, " + strings.TrimSpace(string(version)), texts: []string{strings.TrimSpace(empty.ReplaceAllString(page, "\n\n"))}}
	// Its own part names licenses without their text, which lies beside it. Those of others in it have theirs.
	_, own, _ := strings.Cut(page, "following licenses cover the in-tree")
	own, _, found := strings.Cut(own, "Out-of-tree dependencies")
	names := map[string]bool{}
	for _, m := range says.FindAllStringSubmatch(own, -1) {
		for _, n := range license.FindAllString(m[1], -1) {
			names[n] = true
		}
	}
	if !found || len(names) == 0 {
		l.miss("the standard library of Rust: COPYRIGHT-library.html has another form than before")
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		t, err := read(filepath.Join(docs, "licenses", n+".txt"))
		if err != nil {
			l.miss("the standard library of Rust: %v", err)
		}
		p.texts = append(p.texts, t)
	}
	// The page leaves some out, so it is compared with what is really there.
	libs, err := filepath.Glob(filepath.Join(strings.TrimSpace(string(root)), "lib/rustlib", target, "lib/lib*.rlib"))
	if err != nil || len(libs) == 0 {
		return errors.Join(err, errors.New("the standard library of Rust is not where it was"))
	}
	for _, lib := range libs {
		name := strings.TrimPrefix(filepath.Base(lib), "lib")
		name = name[:strings.LastIndex(name, "-")]
		if slices.Contains(rusts, name) || regexp.MustCompile("📦 "+strings.ReplaceAll(name, "_", "[-_]")+`-\d`).MatchString(page) {
			continue
		}
		t, err := read("cmd/licenses/kept/std-" + name + ".txt")
		if err != nil {
			l.miss("%s, which is in the standard library of Rust: %v", name, err)
		}
		p.texts = append(p.texts, t)
	}
	l.parts = append(l.parts, p)
	return nil
}

// starts takes the few files of the C library and of GCC that the linker puts into each program. Their licenses
// are where Ubuntu has them.
func (l *list) starts() error {
	for _, s := range [][]string{{"The start files of glibc", "Scrt1.o", "crti.o", "crtn.o"}, {"The start files of GCC", "crtbeginS.o", "crtendS.o"}} {
		p := part{name: s[0] + ", " + strings.Join(s[1:], ", ")}
		for _, f := range s[1:] {
			at, err := output("", "cc", "-print-file-name="+f)
			if err != nil {
				return err
			}
			path, err := filepath.EvalSymlinks(strings.TrimSpace(string(at)))
			if err != nil {
				return err
			}
			from, err := output("", "dpkg", "-S", path)
			if err != nil {
				return err
			}
			owner, _, _ := strings.Cut(string(from), ":")
			t, err := read(filepath.Join("/usr/share/doc", owner, "copyright"))
			if err != nil {
				l.miss("%s: %v", path, err)
			}
			p.texts = append(p.texts, t)
		}
		l.parts = append(l.parts, p)
	}
	return nil
}

// app looks at each file that the compiler read for the app and that is no Rust.
func (l *list) app(dependencies string) error {
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	f, err := os.Open(dependencies)
	if err != nil {
		return err
	}
	defer f.Close()
	seen := 0
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		_, files, _ := strings.Cut(s.Text(), ": ")
		for _, file := range strings.Fields(strings.ReplaceAll(files, `\ `, "\x00")) {
			at, err := filepath.Rel(here, strings.ReplaceAll(file, "\x00", " "))
			if err != nil {
				return err
			}
			seen++
			if filepath.Ext(at) != ".rs" && !strings.HasPrefix(at, "app/patches/") { // those are crates
				l.embedded(at)
			}
		}
	}
	if err := s.Err(); err != nil {
		return err
	}
	if seen == 0 {
		return fmt.Errorf("%s names no files", dependencies)
	}
	return nil
}

// embedded looks whose a file is that is built in as it lies here.
func (l *list) embedded(at string) {
	at = filepath.ToSlash(at)
	for _, o := range ours {
		if ok, _ := filepath.Match(o, at); ok {
			return
		}
	}
	for _, w := range works {
		if w.of != at {
			continue
		}
		t, err := read(w.file)
		if err != nil {
			l.miss("%s: %v", at, err)
		} else if !whole([]string{t}) {
			l.miss("%s: there is no license in %s", at, w.file)
		}
		l.parts = append(l.parts, part{name: w.name, license: w.license, texts: []string{t}})
		return
	}
	l.miss("the file %s is built in, and nothing says whose it is", at)
}

const line = "================================================================================"

// write gives each text once, with the names of all that it is for.
func (l *list) write(to io.Writer) error {
	slices.SortFunc(l.parts, func(a, b part) int { return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	var texts []string
	who, number := map[string][]string{}, map[string]int{}
	same := func(t string) string { return strings.Join(strings.Fields(t), " ") }
	w := bufio.NewWriter(to)
	fmt.Fprintf(w, "The programs swarm and swarm-app have works of others in them. These are all of them, with the numbers of their\nlicenses and notices, which follow below. The license of Swarm itself is in the file LICENSE.\n\n")
	for _, p := range l.parts {
		var at []string
		for _, t := range p.texts {
			k := same(t)
			if k == "" {
				continue
			}
			if number[k] == 0 {
				texts = append(texts, t)
				number[k] = len(texts)
			}
			if n := fmt.Sprint(number[k]); !slices.Contains(at, n) {
				at = append(at, n)
				who[k] = append(who[k], p.name)
			}
		}
		says := ""
		if p.license != "" {
			says = " (" + p.license + ")"
		}
		fmt.Fprintf(w, "%s%s: %s\n", p.name, says, strings.Join(at, ", "))
		if p.source != "" {
			fmt.Fprintf(w, "    Its source code, unchanged: %s\n", p.source)
		}
	}
	for i, t := range texts {
		fmt.Fprintf(w, "\n%s\n%d. For %s\n\n%s\n", line, i+1, strings.Join(who[same(t)], ", "), t)
	}
	return w.Flush()
}
