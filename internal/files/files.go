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

	drafts = ".swarm-writing-" // begins the names of files in the folder that are not whole yet

	spareRoom = 2 << 30  // free space that versions leave on the disk, as agents do
	lookAgain = 64 << 20 // after so many bytes of a content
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
	more, _ := filepath.Glob(filepath.Join(f.Dir, drafts+"*"))
	for _, l := range append(left, more...) { // it was being written when Swarm ended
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
	draft, hash, n, err := f.draft(from, size, 1)
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(draft)
	return hash, n, f.settle(draft, hash, n)
}

// draft writes a content beside the others. size is what is expected, or -1. copies says how often it is to be on the disk in the end.
func (f *Folder) draft(from io.Reader, size, copies int64) (name, hash string, n int64, err error) {
	if err := f.room(size * copies); err != nil {
		return "", "", 0, err
	}
	draft, err := os.OpenFile(filepath.Join(f.store, strings.ToLower(rand.Text()[:16])+".new"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
	if err != nil {
		return "", "", 0, err
	}
	sum := sha256.New()
	n, err = io.Copy(io.MultiWriter(&measured{f: f, size: size, copies: copies, next: lookAgain}, draft, sum), from)
	if err = errors.Join(err, draft.Sync(), draft.Close()); err != nil {
		os.Remove(draft.Name())
		return "", "", 0, err
	}
	return draft.Name(), hex.EncodeToString(sum.Sum(nil)), n, nil
}

// settle puts a draft among the contents, unless that one is there already.
func (f *Folder) settle(draft, hash string, n int64) error {
	to := f.Content(hash)
	if s, err := os.Stat(to); err == nil && s.Size() == n {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(draft, to); err != nil {
		return err
	}
	return errors.Join(syncDir(filepath.Dir(to)), syncDir(f.store))
}

// room says no if the disk has too little for so many bytes more.
func (f *Folder) room(more int64) error {
	free, err := run.Room(f.store)
	if more = max(more, 0); err == nil && free-more < spareRoom {
		err = fmt.Errorf("the disk has only %.1f GB free, this needs %.1f GB, and Swarm leaves %d GB, so nothing new is kept there", float64(free)/(1<<30), float64(more)/(1<<30), spareRoom>>30)
	}
	return err
}

// measured looks at the room again and again while a large content comes: its size can be unknown, and others write too.
type measured struct {
	f                     *Folder
	size, copies, n, next int64
}

func (m *measured) Write(b []byte) (int, error) {
	if m.n += int64(len(b)); m.n >= m.next {
		m.next = m.n + lookAgain
		if err := m.f.room(max(m.size, m.n)*m.copies - m.n); err != nil {
			return 0, err
		}
	}
	return len(b), nil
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

// Fits says why there can be no file with this path.
func (f *Folder) Fits(p string) error {
	root, err := f.in()
	if err != nil {
		return err
	}
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) { // else it would be there under two names
		if s, err := root.Lstat(dir); err == nil && !s.IsDir() {
			return fmt.Errorf("%s is a link or a file, not a folder", dir)
		}
	}
	if s, err := root.Lstat(p); err == nil && !s.Mode().IsRegular() {
		return errors.New("this is not a file")
	}
	return nil
}

// Draft is a content that is whole on the disk, once for its version and once for the file, which is not there yet.
type Draft struct {
	Hash string
	Size int64
	kept string
	root *os.Root
	file string
}

// Draft reads a content to its end. That can take long, and nobody else has to wait meanwhile. size is what is expected, or -1.
func (f *Folder) Draft(from io.Reader, size int64) (d Draft, err error) {
	if d.root, err = f.in(); err != nil {
		return d, err
	}
	if d.kept, d.Hash, d.Size, err = f.draft(from, size, 2); err != nil {
		return d, err
	}
	d.file = drafts + strings.ToLower(rand.Text()[:12])
	if err = d.copy(); err != nil {
		d.Drop()
	}
	return d, err
}

func (d Draft) copy() error {
	from, err := os.Open(d.kept)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := d.root.OpenFile(d.file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from) // some disks share the space of both
	return errors.Join(err, to.Sync(), to.Close())
}

// Drop deletes what is left of it.
func (d Draft) Drop() {
	os.Remove(d.kept)
	d.root.Remove(d.file)
}

// Put replaces a file or makes a new one, and keeps its content. A crash leaves the old file or the new one.
func (f *Folder) Put(p string, d Draft) (t Taken, err error) {
	if err := f.Fits(p); err != nil {
		return t, err
	}
	if s, err := d.root.Lstat(p); err == nil {
		if err := d.root.Chmod(d.file, s.Mode().Perm()); err != nil {
			return t, err
		}
	}
	t.Hash, t.Size = d.Hash, d.Size
	if err = f.settle(d.kept, d.Hash, d.Size); err != nil {
		return t, err
	}
	if err = d.root.MkdirAll(path.Dir(p), 0o700); err != nil {
		return t, err
	}
	if err = d.root.Rename(d.file, p); err != nil {
		return t, err
	}
	if s, err := d.root.Lstat(p); err == nil { // if somebody wrote since, the watcher sees another content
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
