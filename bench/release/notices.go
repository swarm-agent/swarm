package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Authors have their mail address in the copyright notices of their libraries, and a license asks to keep those as
// they are. So an address in LICENSES.txt is no find if all of the text it is in is, word for word, a license that
// a library named above that text was published with, or one in cmd/licenses/kept. Nothing else is let through.

const (
	licenses = "LICENSES.txt"
	mail     = "a private mail address" // as internal/keys calls it. With another name there it is a find
)

var (
	heads  = regexp.MustCompile(`(?m)^={80}\n\d+\. For (.+)\n\n`) // as cmd/licenses writes them
	called = regexp.MustCompile(`(?i)licen[sc]e|^copying|^notice|^copyright|^patents`)
	locked = regexp.MustCompile(`(?m)^name = "(.+)"\nversion = "(.+)"\nsource = "registry\+.*"\nchecksum = "([0-9a-f]{64})"$`)
	tags   = regexp.MustCompile(`<[^>]*>`)
)

// published are the licenses of libraries as their authors published them, each read once.
type published struct {
	of    map[string]map[string]string // for each library its texts, with the names of their files
	mods  map[string]string            // the folder of each Go module, once all are compared with go.sum
	sums  map[string]string            // the checksum of each crate, from Cargo.lock
	cargo string
}

// explain says why the address at that place of LICENSES.txt is no find, or nothing if it is one.
func (p *published) explain(ctx context.Context, list []byte, at int) (string, error) {
	var who, text string
	all := heads.FindAllSubmatchIndex(list, -1)
	for i, m := range all {
		end := len(list)
		if i+1 < len(all) {
			end = all[i+1][0]
		}
		if m[1] <= at && at < end {
			who, text = string(list[m[2]:m[3]]), words(string(list[m[1]:end]))
		}
	}
	if who == "" {
		return "", nil
	}
	const rust = "The standard library of Rust, "
	names := strings.Split(who, ", ")
	if i := strings.Index(who, rust); i >= 0 {
		version, _, _ := strings.Cut(who[i+len(rust):], ", ")
		names = append(names, rust+version)
	}
	for _, name := range names {
		if p.of[name] == nil {
			var err error
			if v, ok := strings.CutPrefix(name, rust); ok {
				p.of[name], err = rustPage(ctx, v)
			} else {
				p.of[name], err = p.library(ctx, name)
			}
			if err != nil {
				return "", unknown("the published licenses of %s cannot be read: %w", name, err)
			}
		}
		for file, t := range p.of[name] {
			if t == text {
				return fmt.Sprintf("is in a notice that is word for word in %s of %s", file, name), nil
			}
		}
	}
	kept, err := filepath.Glob("cmd/licenses/kept/*.txt")
	if err != nil {
		return "", err
	}
	for _, file := range kept {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", unknown("%w", err)
		}
		if words(string(b)) == text {
			return "is in a notice that is word for word in " + file, nil
		}
	}
	return "", nil
}

func words(s string) string { return strings.Join(strings.Fields(s), " ") }

// library gives the licenses of a crate or a Go module, none if it is not one that Swarm is built with.
func (p *published) library(ctx context.Context, name string) (map[string]string, error) {
	if p.mods == nil {
		if err := p.know(ctx); err != nil {
			return nil, err
		}
	}
	if dir := p.mods[name]; dir != "" {
		return module(dir)
	}
	if sum := p.sums[name]; sum != "" {
		return p.crate(name, sum)
	}
	return map[string]string{}, nil
}

// know loads what is missing and looks up what each library has to be. Go compares its modules itself.
func (p *published) know(ctx context.Context) error {
	if out, err := exec.CommandContext(ctx, "go", "mod", "verify").CombinedOutput(); err != nil {
		return fmt.Errorf("go mod verify: %w\n%s", err, out)
	}
	list, err := exec.CommandContext(ctx, "go", "list", "-m", "-f", `{{with .Replace}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{else}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}`, "all").Output()
	if err != nil {
		return fmt.Errorf("go list: %w", err)
	}
	fetch := exec.CommandContext(ctx, "cargo", "fetch", "--locked", "--quiet", "--target", "x86_64-unknown-linux-gnu")
	fetch.Dir = "app"
	if out, err := fetch.CombinedOutput(); err != nil {
		return fmt.Errorf("cargo fetch: %w\n%s", err, out)
	}
	lock, err := os.ReadFile("app/Cargo.lock")
	if err != nil {
		return err
	}
	if p.cargo = os.Getenv("CARGO_HOME"); p.cargo == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		p.cargo = filepath.Join(home, ".cargo")
	}
	p.mods, p.sums = map[string]string{}, map[string]string{}
	for line := range strings.Lines(string(list)) {
		name, dir, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if strings.Contains(name, " v") { // else it is Swarm, or a folder that nobody published
			p.mods[name] = dir
		}
	}
	for _, m := range locked.FindAllStringSubmatch(string(lock), -1) {
		p.sums[m[1]+" "+m[2]] = m[3]
	}
	return nil
}

func module(dir string) (map[string]string, error) {
	texts := map[string]string{}
	err := filepath.WalkDir(dir, func(at string, f os.DirEntry, err error) error {
		if err != nil || !f.Type().IsRegular() || !called.MatchString(f.Name()) {
			return err
		}
		b, err := os.ReadFile(at)
		name, _ := filepath.Rel(dir, at)
		texts[name] = words(string(b))
		return err
	})
	return texts, err
}

// crate reads the file that crates.io gave, and not the folder that Cargo made of it.
func (p *published) crate(name, sum string) (map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(p.cargo, "registry/cache/*", strings.ReplaceAll(name, " ", "-")+".crate"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != sum {
			return nil, fmt.Errorf("%s does not have the checksum in Cargo.lock", file)
		}
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		texts := map[string]string{}
		for in := tar.NewReader(z); ; {
			h, err := in.Next()
			if errors.Is(err, io.EOF) {
				return texts, nil
			} else if err != nil {
				return nil, err
			}
			if h.Typeflag != tar.TypeReg || !called.MatchString(path.Base(h.Name)) {
				continue
			}
			t, err := io.ReadAll(in)
			if err != nil {
				return nil, err
			}
			_, inside, _ := strings.Cut(h.Name, "/")
			texts[inside] = words(string(t))
		}
	}
	return nil, errors.New("Cargo did not load it")
}

// rustPage is what the Rust project publishes with that version of the compiler about its standard library.
func rustPage(ctx context.Context, version string) (map[string]string, error) {
	ask := func(what ...string) (string, error) {
		c := exec.CommandContext(ctx, "rustc", what...)
		c.Dir = "app" // as release.sh builds
		b, err := c.Output()
		return strings.TrimSpace(string(b)), err
	}
	is, err := ask("--version")
	if err != nil {
		return nil, err
	}
	if is != version {
		return nil, fmt.Errorf("this computer has %s", is)
	}
	root, err := ask("--print", "sysroot")
	if err != nil {
		return nil, err
	}
	const name = "COPYRIGHT-library.html"
	b, err := os.ReadFile(filepath.Join(root, "share/doc/rust", name))
	if err != nil {
		return nil, err
	}
	_, page, ok := strings.Cut(string(b), "<body>")
	if !ok {
		return nil, fmt.Errorf("%s has another form than before", name)
	}
	return map[string]string{name: words(html.UnescapeString(tags.ReplaceAllString(page, "")))}, nil
}
