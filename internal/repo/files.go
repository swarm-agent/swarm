package repo

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Paths here are inside the copy, with slashes, and "." for all of it.

// entry is a file that Git has and that is not on the disk to save space.
type entry struct{ mode, id string }

func (c *Copy) entry(ctx context.Context, p string) (entry, error) {
	// This looks at Git's list only, never at the copy.
	out, err := git(ctx, c.Repo.Root, nil, "--git-dir="+c.admin, "--work-tree="+c.Dir, "ls-files", "-t", "-s", "-z", "--", only(p))
	if err != nil {
		return entry{}, err
	}
	for _, l := range strings.Split(out, "\x00") {
		about, name, _ := strings.Cut(l, "\t")
		if f := strings.Fields(about); name == p && len(f) == 4 && f[0] == "S" {
			return entry{f[1], f[2]}, nil
		}
	}
	return entry{}, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
}

func (c *Copy) blob(ctx context.Context, e entry) (string, error) {
	text, err := git(ctx, c.Repo.Root, nil, "cat-file", "blob", e.id)
	if err == nil && len(text) > MaxFile {
		return "", errBig
	}
	return text, err
}

const (
	gitLink       = "120000"
	gitExecutable = "100755"
)

// follow finds the file a path stands for: links can lead to files that are not
// on the disk. The entry is empty for a file on the disk or a new one.
func (c *Copy) follow(ctx context.Context, p string) (string, entry, error) {
	for range 10 {
		if slices.Contains(strings.Split(p, "/"), ".git") { // also through a link to a folder
			return "", entry{}, errors.New("this belongs to Git, and Swarm takes care of it")
		}
		var to string
		if s, err := c.files.Lstat(p); err == nil {
			if s.Mode()&fs.ModeSymlink == 0 {
				return p, entry{}, nil
			}
			if to, err = c.files.Readlink(p); err != nil {
				return "", entry{}, err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", entry{}, err
		} else if e, err := c.entry(ctx, p); errors.Is(err, fs.ErrNotExist) {
			return p, entry{}, nil
		} else if err != nil || e.mode != gitLink {
			return p, e, err
		} else if to, err = c.blob(ctx, e); err != nil {
			return "", entry{}, err
		}
		if p = path.Join(path.Dir(p), to); path.IsAbs(to) || !filepath.IsLocal(p) {
			return "", entry{}, errors.New("this is a link that leads out of the repository")
		}
	}
	return "", entry{}, errors.New("these links go round in circles")
}

// MaxFile is the most of a file that is held in memory.
const MaxFile = 32 << 20

var errBig = fmt.Errorf("this is over %d MB, or no ordinary file: look at it with bash", MaxFile>>20)

// ReadIn reads a file below a folder, if it is an ordinary one of ordinary size.
func ReadIn(root *os.Root, p string) (string, error) {
	s, err := root.Stat(p) // opening a pipe would wait
	if err != nil {
		return "", err
	}
	if s.IsDir() {
		return "", &fs.PathError{Op: "read", Path: p, Err: errors.New("it is a folder")}
	}
	if !s.Mode().IsRegular() || s.Size() > MaxFile {
		return "", errBig
	}
	b, err := root.ReadFile(p)
	return string(b), err
}

// Read gives a whole file.
func (c *Copy) Read(ctx context.Context, p string) (string, error) {
	p, e, err := c.follow(ctx, p)
	if err != nil {
		return "", err
	}
	if e.id != "" {
		return c.blob(ctx, e)
	}
	return ReadIn(c.files, p)
}

// IsDir says whether a path is a folder, on the disk or only in Git.
func (c *Copy) IsDir(ctx context.Context, p string) bool {
	if s, err := c.files.Stat(p); err == nil {
		return s.IsDir()
	}
	out, err := git(ctx, c.Repo.Root, nil, "--git-dir="+c.admin, "--work-tree="+c.Dir, "ls-files", "-z", "--", ":(top,literal)"+p+"/")
	return err == nil && out != ""
}

// draftName starts the name of a file that is being written.
const draftName = ".swarm-writing-"

// undraft removes what Write left when Swarm was killed.
func (c *Copy) undraft(ctx context.Context) error {
	out, err := c.behind(ctx, false, "ls-files", "-z", "--others", "--", ":(top,glob)**/"+draftName+"*")
	for _, p := range split(out) {
		err = errors.Join(err, c.files.Remove(p))
	}
	return err
}

// Write replaces a file or makes a new one. A crash leaves the old file or the
// new one, never half of it.
func (c *Copy) Write(ctx context.Context, p, text string) error {
	p, e, err := c.follow(ctx, p)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if e.mode == gitExecutable {
		mode = 0o755
	}
	if s, err := c.files.Stat(p); err == nil {
		if !s.Mode().IsRegular() {
			return errors.New("this is not a file")
		}
		mode = s.Mode().Perm()
	}
	dir := path.Dir(p)
	if err := c.files.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path.Join(dir, draftName+strings.ToLower(rand.Text()[:12]))
	f, err := c.files.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err == nil {
		err = c.files.Rename(tmp, p)
	}
	if err != nil {
		c.files.Remove(tmp)
	}
	return err
}

// List names what is in a folder, with a slash after folders. What Git ignores
// is left out.
func (c *Copy) List(ctx context.Context, dir string) ([]string, error) {
	out, err := c.behind(ctx, false, "ls-files", "-t", "-z", "--cached", "--others", "--exclude-standard", "--", only(dir))
	if err != nil {
		return nil, err
	}
	prefix := dir + "/"
	if dir == "." {
		prefix = ""
	}
	names := map[string]bool{}
	for _, l := range strings.Split(out, "\x00") {
		tag, p, _ := strings.Cut(l, " ")
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			continue
		}
		if tag != "S" {
			if _, err := c.files.Lstat(strings.TrimSuffix(p, "/")); err != nil {
				continue // deleted
			}
		}
		if name, _, deeper := strings.Cut(rest, "/"); deeper {
			names[name+"/"] = true
		} else {
			names[name] = true
		}
	}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	slices.Sort(list)
	return list, nil
}

// only limits Git to a file or folder, whatever signs its name has.
func only(p string) string {
	if p == "." {
		return ":(top)"
	}
	return ":(top,literal)" + p
}

// Match is one line that a search found.
type Match struct {
	File, Line string // the line's number
	Text       string
}

// searchTime is the most a search takes.
const searchTime = 30 * time.Second

// Search looks for a regular expression in every file of the repository, except
// what Git ignores. files can narrow it to names such as *.go.
func (c *Copy) Search(ctx context.Context, pattern, dir, files string) ([]Match, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, searchTime, errors.New("the search took too long: narrow it down"))
	defer cancel()
	run := func(args ...string) (string, error) { return c.behind(ctx, false, args...) }
	list, err := grep(run, pattern, dir, files, "--untracked") // what is on the disk
	if err != nil || c.full {
		return list, err
	}
	rest, err := grep(run, pattern, dir, files, "--cached")
	if err != nil {
		return nil, err
	}
	onDisk := map[string]bool{}
	for _, m := range rest {
		on, known := onDisk[m.File]
		if !known {
			_, err := c.files.Lstat(m.File)
			on = err == nil
			onDisk[m.File] = on
		}
		if !on {
			list = append(list, m)
		}
	}
	slices.SortStableFunc(list, func(a, b Match) int { return strings.Compare(a.File, b.File) })
	return list, nil
}

// grep searches with Git, however run runs it.
func grep(run func(args ...string) (string, error), pattern, dir, files, which string) ([]Match, error) {
	where := only(dir)
	if files != "" {
		where = ":(top,glob)"
		if dir != "." {
			where += globQuote.Replace(dir) + "/"
		}
		where += "**/" + strings.TrimPrefix(files, "**/")
	}
	var out string
	var err error
	for _, kind := range []string{"-P", "-E"} { // not every Git has Perl's expressions
		out, err = run("grep", "--no-color", "--no-column", "--no-recurse-submodules", "-I", "-n", "-z", "--full-name", "--max-count=100", kind, which, "-e", pattern, "--", where)
		var e *exitError
		if errors.As(err, &e) {
			if e.code == 1 { // nothing found
				return nil, nil
			}
			if strings.Contains(e.said, "Perl-compatible") {
				continue
			}
		}
		break
	}
	if err != nil {
		return nil, err
	}
	var list []Match
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		file, rest, ok := strings.Cut(l, "\x00")
		n, text, ok2 := strings.Cut(strings.Replace(rest, "\x00", ":", 1), ":")
		if ok && ok2 {
			list = append(list, Match{file, n, text})
		}
	}
	return list, nil
}

var globQuote = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`, `]`, `\]`)

// String is how an agent sees a match.
func (m Match) String() string { return fmt.Sprintf("%s:%s:%s", m.File, m.Line, m.Text) }
