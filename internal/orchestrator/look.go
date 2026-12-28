package orchestrator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/internal/tools"
	"swarm/wire"
)

func computer(b *bench) tools.Reader { return reach{b.pc, b.files} }

// kept is the same for what can change files too: only those in the folder for files.
func kept(b *bench) tools.Writer { return reach{b.pc, b.files} }

var lookTools = []tools.Tool[*bench]{
	tools.New("find_folders", "Find repositories and folders on this computer by a part of their name. Without a name it gives the repositories used last.",
		`{"type":"object","properties":{"name":{"type":"string"}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Name string }) (string, error) {
			return b.pc.find(ctx, in.Name)
		}),
	tools.Lend(tools.Read, "Read a file or list a folder of the person, by its full path or ~/path. What Swarm's agents changed is not there: see read_task."+tools.Pictures, computer),
	tools.Lend(tools.Search, "Search a repository, or a folder in it, for a regular expression. path is required.", computer),
	tools.Lend(tools.Write, "Make a new file in the folder for files, or replace a whole one, by its full path. Folders are made too. Nothing can be written elsewhere.", kept),
	tools.Lend(tools.Edit, "Replace text in a file in the folder for files. `old` has to be in it exactly once, with the same spaces; add lines around it until it is.", kept),
}

// reach is what a chat gets to: the folder for files, and all else only to look at.
type reach struct {
	pc
	files *core.Shelf
}

func (r reach) kept(p string) (string, bool) {
	p, err := r.full(p)
	return p, err == nil && r.files.Has(p)
}

func (r reach) Read(ctx context.Context, p string) (string, error) {
	if f, ok := r.kept(p); ok {
		return r.files.Read(f)
	}
	return r.pc.Read(ctx, p)
}

func (r reach) IsDir(ctx context.Context, p string) bool {
	if f, ok := r.kept(p); ok {
		return r.files.IsDir(f)
	}
	return r.pc.IsDir(ctx, p)
}

func (r reach) List(ctx context.Context, p string) ([]string, error) {
	if f, ok := r.kept(p); ok {
		return r.files.List(f)
	}
	return r.pc.List(ctx, p)
}

func (r reach) Search(ctx context.Context, pattern, p, files string) ([]string, error) {
	if f, ok := r.kept(p); ok {
		return r.files.Search(ctx, pattern, f, files)
	}
	return r.pc.Search(ctx, pattern, p, files)
}

func (r reach) Write(_ context.Context, p, text string) error {
	f, ok := r.kept(p)
	if !ok {
		return fmt.Errorf("you can only write files below %s, by their full path", r.files.Dir())
	}
	return r.files.Write(f, text)
}

// pc is the person's computer, only to look at. Whatever is read goes to a model,
// so files that hold keys and everything hidden stay out of reach.
type pc struct {
	home      string
	elsewhere func(context.Context) []string // the folders of projects, which can be outside of home
}

func newPC(home string) (pc, error) {
	home, err := filepath.EvalSymlinks(home)
	return pc{home: home}, err
}

// full turns a path into a full one.
func (c pc) full(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = c.home + p[1:]
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q has to be a full path, or begin with ~/", p)
	}
	return filepath.Clean(p), nil
}

// short is a path as people write it.
func (c pc) short(p string) string {
	if rest, ok := strings.CutPrefix(p, c.home+"/"); ok {
		return "~/" + rest
	}
	return p
}

// harmless are hidden names that belong to a project and hold no keys.
var harmless = []string{".github", ".gitlab", ".gitlab-ci.yml", ".vscode", ".devcontainer", ".gitignore", ".gitattributes", ".gitmodules",
	".dockerignore", ".editorconfig", ".env.example", ".env.sample", ".nvmrc", ".node-version", ".python-version", ".ruby-version", ".tool-versions",
	".golangci.yml", ".golangci.yaml", ".prettierrc", ".eslintrc", ".eslintrc.json", ".eslintrc.js", ".cargo"}

// Words in the name of a file that hint at what is in it. Folders with one of the
// first few are meant for nothing else.
var telling = []string{"secret", "secrets", "credential", "credentials", "password", "passwords", "passwd", "htpasswd", "token", "tokens",
	"apikey", "apikeys", "env", "kubeconfig"}

const tellingFolders = 4

// private says whether a path inside a folder is hidden or likely to hold keys.
func private(rel string, dir bool) bool {
	names := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	last := plainEnd(names[len(names)-1])
	for i, name := range names {
		if strings.HasPrefix(name, ".") && name != "." && !slices.Contains(harmless, name) {
			return true
		}
		name = plainEnd(name)
		switch filepath.Ext(name) {
		case ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk", ".gpg", ".age", ".tfstate", ".tfvars":
			return true
		}
		if dir || code(last) || slices.Contains(harmless, names[len(names)-1]) {
			continue // a folder with such a name can be about them, and so can source code
		}
		words := telling
		if i < len(names)-1 {
			words = telling[:tellingFolders]
		}
		for _, w := range strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("._- ", r) }) {
			if slices.Contains(words, w) {
				return true
			}
		}
		for _, start := range []string{"id_rsa", "id_dsa", "id_ed25519", "id_ecdsa", "service-account", "service_account"} {
			if strings.HasPrefix(name, start) && !strings.HasSuffix(name, ".pub") {
				return true
			}
		}
	}
	return false
}

// plainEnd takes off the endings of copies: a copy of a key is a key.
func plainEnd(name string) string {
	for {
		short := strings.TrimSuffix(name, "~")
		for _, end := range []string{".bak", ".backup", ".old", ".orig", ".save", ".swp", ".tmp", ".copy"} {
			short = strings.TrimSuffix(short, end)
		}
		if short == name || short == "" {
			return name
		}
		name = short
	}
}

// code says whether a name is one of source code, or of text for people.
func code(name string) bool {
	return slices.Contains([]string{".go", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".java", ".kt", ".kts", ".swift", ".dart", ".scala", ".js", ".mjs", ".cjs",
		".jsx", ".ts", ".tsx", ".vue", ".svelte", ".py", ".rb", ".php", ".ex", ".exs", ".lua", ".sh", ".sql", ".proto", ".html", ".css", ".scss", ".md",
		".example", ".sample", ".template"}, filepath.Ext(name))
}

// see checks a path and follows links to where it really is.
func (c pc) see(ctx context.Context, p string) (string, error) {
	p, err := c.full(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	s, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	rel, ok := below(c.home, real)
	if !ok && c.elsewhere != nil {
		for _, f := range c.elsewhere(ctx) {
			if rel, ok = below(f, real); ok {
				break
			}
		}
	}
	if !ok {
		return "", fmt.Errorf("%s is neither below the home folder nor in a project", p)
	}
	if private(rel, s.IsDir()) {
		return "", fmt.Errorf("%s is private: Swarm shows no model what is hidden or can hold keys", p)
	}
	return real, nil
}

func below(dir, p string) (rel string, ok bool) {
	rel, err := filepath.Rel(dir, p)
	return rel, err == nil && filepath.IsLocal(rel)
}

// mayMake says whether a new project can be made at a path.
func (c pc) mayMake(p string) error {
	rel, ok := below(c.home, p)
	if !ok || rel == "." || private(rel, true) {
		return fmt.Errorf("a new project has to be below the home folder, and not hidden: not %s", p)
	}
	// The part of the path that is there must not lead elsewhere.
	for dir := p; dir != c.home; dir = filepath.Dir(dir) {
		if s, err := os.Lstat(dir); err == nil && s.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a link", dir)
		}
	}
	return nil
}

const mostRead = 8 << 20

func (c pc) Read(ctx context.Context, p string) (string, error) {
	p, err := c.see(ctx, p)
	if err != nil {
		return "", err
	}
	s, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !s.Mode().IsRegular() || s.Size() > mostRead {
		return "", errors.New("this is no file that can be read here, or it is too big")
	}
	b, err := os.ReadFile(p)
	return string(b), err
}

func (c pc) IsDir(ctx context.Context, p string) bool {
	p, err := c.see(ctx, p)
	if err != nil {
		return false
	}
	s, err := os.Stat(p)
	return err == nil && s.IsDir()
}

func (c pc) List(ctx context.Context, p string) (names []string, err error) {
	if p, err = c.see(ctx, p); err != nil {
		return nil, err
	}
	list, err := os.ReadDir(p)
	for _, e := range list {
		if private(e.Name(), e.IsDir()) {
			continue
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	return names, err
}

func (c pc) Search(ctx context.Context, pattern, p, files string) ([]string, error) {
	if p == "." {
		return nil, errors.New("say in which folder: path")
	}
	p, err := c.see(ctx, p)
	if err != nil {
		return nil, err
	}
	dir := p
	if s, err := os.Stat(p); err == nil && !s.IsDir() {
		dir = filepath.Dir(p)
	}
	r, err := repo.Find(ctx, dir)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(r.Root, p)
	if err != nil {
		return nil, err
	}
	found, err := r.Search(ctx, pattern, rel, files)
	var list []string
	for _, m := range found {
		if !private(m.File, false) {
			list = append(list, m.String())
		}
	}
	return list, err
}

const (
	findDepth = 5
	findMost  = 40
	findTime  = 5 * time.Second
)

// Folders gives the repositories below the home folder.
func (d *Desk) Folders(ctx context.Context) (wire.Folders, error) { return d.pc.folders(ctx, "") }

// folders walks the home folder for repositories. It does not go into them, or into
// what is hidden or was installed. A name also finds folders without Git.
func (c pc) folders(ctx context.Context, name string) (found wire.Folders, err error) {
	hits := []wire.Folder{}
	name = plainName(name)
	end := time.Now().Add(findTime)
	cut := false
	err = filepath.WalkDir(c.home, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || p == c.home {
			return nil // what cannot be opened is skipped
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if cut = time.Now().After(end); cut {
			return fs.SkipAll
		}
		if private(d.Name(), true) || slices.Contains([]string{"node_modules", "vendor", "target", "__pycache__", "snap"}, d.Name()) {
			return fs.SkipDir
		}
		rel, _ := filepath.Rel(c.home, p)
		fits := name == "" || strings.Contains(plainName(rel), name)
		// A copy that Git made of another repository has a file there, not a folder.
		if s, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			if s.IsDir() && fits {
				used := s.ModTime()
				for _, f := range []string{"index", "HEAD", "logs/HEAD"} {
					if s, err := os.Stat(filepath.Join(p, ".git", f)); err == nil && s.ModTime().After(used) {
						used = s.ModTime()
					}
				}
				hits = append(hits, wire.Folder{Path: p, Name: c.short(p), Used: used.UnixMilli(), Git: true})
			}
			return fs.SkipDir
		}
		if name != "" && strings.Contains(plainName(d.Name()), name) {
			s, _ := os.Stat(p)
			if s != nil {
				hits = append(hits, wire.Folder{Path: p, Name: c.short(p), Used: s.ModTime().UnixMilli()})
			}
		}
		if strings.Count(rel, string(filepath.Separator)) >= findDepth-1 {
			return fs.SkipDir
		}
		return nil
	})
	slices.SortFunc(hits, func(a, b wire.Folder) int {
		if a.Git != b.Git {
			if a.Git {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Used, a.Used)
	})
	return wire.Folders{Folders: hits, Cut: cut}, err
}

// find is the same as a text for a model.
func (c pc) find(ctx context.Context, name string) (string, error) {
	found, err := c.folders(ctx, name)
	if err != nil {
		return "", err
	}
	hits := found.Folders
	var s []string
	for i, h := range hits {
		if i == findMost {
			s = append(s, fmt.Sprintf("(and %d more)", len(hits)-i))
			break
		}
		kind := "repository"
		if !h.Git {
			kind = "folder without Git"
		}
		s = append(s, fmt.Sprintf("%s (%s, changed %s)", h.Name, kind, ago(h.Used)))
	}
	if len(s) == 0 {
		s = append(s, "nothing found")
	}
	if found.Cut {
		s = append(s, "(not all folders were searched: it took too long)")
	}
	return strings.Join(s, "\n"), nil
}

// plainName lets "my shop" find "My-Shop".
func plainName(s string) string {
	return strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(strings.ToLower(s))
}
