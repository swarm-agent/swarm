package dev

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"swarm/wire"
)

// home is the folder in Swarm's own where dev mode keeps its things.
type home string

func (h home) file(name ...string) string {
	return filepath.Join(append([]string{string(h), "dev"}, name...)...)
}

func (h home) has(name string) bool {
	_, err := os.Stat(h.file(name))
	return err == nil
}

// state is what has to be known after a restart. It is not in the database, because that can go
// back to how it was before an update.
type state struct {
	Failed map[string]wire.NotTaken `json:"failed,omitempty"` // by commit, or by version for a release
	Last   string                   `json:"last,omitempty"`   // the newest of them, until another commit is taken
	Told   bool                     `json:"told,omitempty"`   // the person was
}

const mostFailed = 100

func (h home) state() (s state) {
	if err := h.read("state.json", &s); err != nil && !errors.Is(err, os.ErrNotExist) {
		s = state{}
	}
	if s.Failed == nil {
		s.Failed = map[string]wire.NotTaken{}
	}
	return s
}

// fail notes that a commit is not to be tried again.
func (h home) fail(commit, why string) error {
	s := h.state()
	if len(s.Failed) >= mostFailed {
		oldest := commit
		for c, f := range s.Failed {
			if o, ok := s.Failed[oldest]; !ok || f.At < o.At {
				oldest = c
			}
		}
		delete(s.Failed, oldest)
	}
	s.Failed[commit] = wire.NotTaken{Commit: commit, Why: why, At: time.Now().UnixMilli()}
	s.Last, s.Told = commit, false
	return h.write("state.json", s)
}

// forget lets every commit be tried again. Releases have nothing to do with dev mode, so they stay.
func (h home) forget() error {
	s := h.state()
	for id := range s.Failed {
		if !isRelease(id) {
			delete(s.Failed, id)
		}
	}
	if !isRelease(s.Last) {
		s.Last = ""
	}
	return h.write("state.json", s)
}

func (h home) read(name string, into any) error {
	b, err := os.ReadFile(h.file(name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

func (h home) write(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "\t")
	if err != nil {
		return err
	}
	return whole(h.file(name), 0o600, func(f *os.File) error { _, err := f.Write(b); return err })
}

// flock takes a lock that ends with this process.
func flock(path string, patience time.Duration) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return f, nil
		}
		if !time.Now().Before(end) {
			f.Close()
			return nil, fmt.Errorf("%s is in use: %w", path, err)
		}
	}
}

func sum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

// place copies a program so that it is there whole or not at all, and gives its sum.
func place(from, to string) (string, error) {
	h := sha256.New()
	err := whole(to, 0o755, func(f *os.File) error {
		in, err := os.Open(from)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(io.MultiWriter(f, h), in)
		return err
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

// whole makes a file in one step, safe on the disk.
func whole(path string, mode os.FileMode, fill func(*os.File) error) error {
	f, err := os.OpenFile(path+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := errors.Join(f.Chmod(mode), fill(f)); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil { // Linux starts no program that is open for writing
		return err
	}
	return move(f.Name(), path)
}

func move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// tail is the end of a text, where compilers and crashes say what is wrong.
func tail(text string, most int) string {
	text = strings.TrimSpace(text)
	if len(text) > most {
		text = "…" + strings.ToValidUTF8(text[len(text)-most:], "")
	}
	return text
}
