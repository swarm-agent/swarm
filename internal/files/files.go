// Package files is the folder for files that agents and chats make, on the disk: what is in it, what changed, and the
// content of every version. Who made what, and which versions there are, is in the database: see internal/core/files.go.
package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"swarm/internal/repo"
	"swarm/internal/run"
)

const (
	Name     = "files"    // of the folder, inside that of Swarm
	versions = "versions" // beside it: the content of all versions, each once, by its hash

	spareRoom = 2 << 30 // free space that versions leave on the disk, as agents do
)

var (
	// ErrMoving is about a file that changed while it was read. It is looked at again.
	ErrMoving = errors.New("the file is being written")
	errLink   = errors.New("the folder for files is a link or no folder, so Swarm does not use it")
)

// Folder is that folder. Paths in it are relative to it, with slashes.
type Folder struct {
	Dir   string
	store string

	mu   sync.Mutex
	root *os.Root // every way in goes through it, so that no link leads elsewhere
}

func Open(dir string) (*Folder, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return nil, err
	}
	f := &Folder{Dir: filepath.Join(dir, Name), store: filepath.Join(dir, versions)}
	if err := os.MkdirAll(f.store, 0o700); err != nil {
		return nil, err
	}
	left, _ := filepath.Glob(filepath.Join(f.store, "*.new"))
	for _, l := range left { // it was being written when Swarm ended
		os.Remove(l)
	}
	return f, nil
}

func (f *Folder) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.root != nil {
		f.root.Close()
		f.root = nil
	}
}

// in gives the folder as it is now. If somebody deleted it, it is made again.
func (f *Folder) in() (*os.Root, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := os.Lstat(f.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err = os.Mkdir(f.Dir, 0o700); err == nil {
			s, err = os.Lstat(f.Dir)
		}
	}
	if err != nil {
		return nil, err
	}
	if !s.IsDir() {
		return nil, errLink
	}
	if f.root != nil {
		if is, err := f.root.Stat("."); err == nil && os.SameFile(is, s) {
			return f.root, nil
		}
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return nil, err
	}
	if is, err := root.Stat("."); err != nil || !os.SameFile(is, s) {
		root.Close()
		return nil, errLink
	}
	f.root = root // the old one closes itself when nobody uses it any more
	return root, nil
}

// Hidden says whether Swarm leaves a file out: hidden ones, and copies that editors make beside a file while they save it.
func Hidden(p string) bool {
	for _, n := range strings.Split(p, "/") {
		if strings.HasPrefix(n, ".") && n != "." || strings.HasSuffix(n, "~") {
			return true
		}
	}
	return false
}

// Inside gives the path in the folder of one that begins with the folder.
func (f *Folder) Inside(p string) (string, bool) {
	rel, err := filepath.Rel(f.Dir, filepath.Clean(p))
	return filepath.ToSlash(rel), filepath.IsAbs(p) && err == nil && filepath.IsLocal(rel)
}

// Stamp says how a file was, so that one that did not change is not read again.
func Stamp(s fs.FileInfo) string {
	var ino uint64
	if t, ok := s.Sys().(*syscall.Stat_t); ok {
		ino = uint64(t.Ino)
	}
	return fmt.Sprintf("%d %d %d %d", s.Size(), s.ModTime().UnixNano(), changed(s), ino)
}

// Look gives an ordinary file as it is. A link is none.
func (f *Folder) Look(p string) (fs.FileInfo, error) {
	root, err := f.in()
	if err != nil {
		return nil, err
	}
	s, err := root.Lstat(p)
	if err == nil && !s.Mode().IsRegular() || errors.Is(err, syscall.ENOTDIR) {
		err = &fs.PathError{Op: "look at", Path: p, Err: fs.ErrNotExist}
	}
	return s, err
}

// Walk calls dir for each folder and file for each ordinary file. What cannot be read is named in the error, and the rest is
// there all the same. Links are not followed.
func (f *Folder) Walk(ctx context.Context, dir func(p string), file func(p string, s fs.FileInfo)) error {
	root, err := f.in()
	if err != nil {
		return err
	}
	var failed error
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			if !errors.Is(err, fs.ErrNotExist) {
				failed = err
			}
			return nil
		case Hidden(p) && d.IsDir():
			return fs.SkipDir
		case Hidden(p):
		case d.IsDir():
			dir(p)
		case d.Type().IsRegular():
			if s, err := d.Info(); err == nil {
				file(p, s)
			}
		}
		return nil
	})
	return errors.Join(err, failed)
}

// Taken is a file whose content is kept.
type Taken struct {
	Hash     string
	Size     int64
	Modified int64 // milliseconds
	Stamp    string
}

// Take keeps the content that a file has now.
func (f *Folder) Take(ctx context.Context, p string) (t Taken, err error) {
	root, err := f.in()
	if err != nil {
		return t, err
	}
	if _, err = f.Look(p); err != nil { // to open a pipe would wait
		return t, err
	}
	in, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return t, err
	}
	defer in.Close()
	was, err := in.Stat()
	if err != nil {
		return t, err
	}
	if !was.Mode().IsRegular() {
		return t, ErrMoving
	}
	if t.Hash, t.Size, err = f.keep(reader{ctx, in}, was.Size()); err != nil {
		return t, err
	}
	is, err := in.Stat()
	if err == nil && (Stamp(is) != Stamp(was) || t.Size != is.Size()) {
		err = ErrMoving
	}
	t.Modified, t.Stamp = was.ModTime().UnixMilli(), Stamp(was)
	return t, err
}

type reader struct {
	ctx context.Context
	io.Reader
}

func (r reader) Read(b []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	return r.Reader.Read(b)
}

// keep saves a content, unless it is there already.
func (f *Folder) keep(from io.Reader, size int64) (hash string, n int64, err error) {
	free, err := run.Room(f.store)
	if err != nil {
		return "", 0, err
	}
	if int64(free)-size < spareRoom {
		return "", 0, fmt.Errorf("the disk has only %.1f GB free, and Swarm leaves %d GB, so new versions are not kept", float64(free)/(1<<30), spareRoom>>30)
	}
	draft, err := os.OpenFile(filepath.Join(f.store, strings.ToLower(rand.Text()[:16])+".new"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(draft.Name())
	sum := sha256.New()
	n, err = io.Copy(io.MultiWriter(draft, sum), from)
	hash = hex.EncodeToString(sum.Sum(nil))
	to := f.Content(hash)
	if s, there := os.Stat(to); err == nil && there == nil && s.Size() == n {
		return hash, n, draft.Close()
	}
	if err = errors.Join(err, draft.Sync(), draft.Close()); err != nil {
		return "", 0, err
	}
	if err = os.MkdirAll(filepath.Dir(to), 0o700); err == nil {
		err = os.Rename(draft.Name(), to)
	}
	if err == nil {
		err = errors.Join(syncDir(filepath.Dir(to)), syncDir(f.store))
	}
	return hash, n, err
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// Drop deletes a content that no version has any more. If that fails, it only takes space.
func (f *Folder) Drop(hash string) { os.Remove(f.Content(hash)) }

// Hash is what a text is kept under.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Content is the file with a content that was kept.
func (f *Folder) Content(hash string) string { return filepath.Join(f.store, hash[:2], hash) }

// Write replaces a file or makes a new one, and keeps its content. A crash leaves the old file or the new one.
func (f *Folder) Write(p, text string) (t Taken, err error) {
	root, err := f.in()
	if err != nil {
		return t, err
	}
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) { // else it would be there under two names
		if s, err := root.Lstat(dir); err == nil && !s.IsDir() {
			return t, fmt.Errorf("%s is a link or a file, not a folder", dir)
		}
	}
	mode := fs.FileMode(0o600)
	if s, err := root.Lstat(p); err == nil {
		if !s.Mode().IsRegular() {
			return t, errors.New("this is not a file")
		}
		mode = s.Mode().Perm()
	}
	if t.Hash, t.Size, err = f.keep(strings.NewReader(text), int64(len(text))); err != nil {
		return t, err
	}
	if err = root.MkdirAll(path.Dir(p), 0o700); err != nil {
		return t, err
	}
	draft := path.Join(path.Dir(p), ".swarm-writing-"+strings.ToLower(rand.Text()[:12]))
	to, err := root.OpenFile(draft, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return t, err
	}
	_, err = to.WriteString(text)
	err = errors.Join(err, to.Chmod(mode), to.Sync(), to.Close())
	if err == nil {
		err = root.Rename(draft, p)
	}
	if err != nil {
		root.Remove(draft)
		return t, err
	}
	if s, err := root.Lstat(p); err == nil { // if somebody wrote since, the watcher sees another content
		t.Modified, t.Stamp = s.ModTime().UnixMilli(), Stamp(s)
	}
	return t, nil
}

// Read gives a whole file. It follows links only inside the folder.
func (f *Folder) Read(p string) (string, error) {
	root, err := f.in()
	if err != nil {
		return "", err
	}
	return repo.ReadIn(root, p)
}

func (f *Folder) IsDir(p string) bool {
	root, err := f.in()
	if err != nil {
		return false
	}
	s, err := root.Stat(p)
	return err == nil && s.IsDir()
}

// List names what is in a folder, with a slash after folders.
func (f *Folder) List(p string) (names []string, err error) {
	root, err := f.in()
	if err != nil {
		return nil, err
	}
	list, err := fs.ReadDir(root.FS(), p)
	for _, e := range list {
		switch {
		case Hidden(e.Name()):
		case e.IsDir():
			names = append(names, e.Name()+"/")
		case e.Type().IsRegular():
			names = append(names, e.Name())
		}
	}
	return names, err
}
