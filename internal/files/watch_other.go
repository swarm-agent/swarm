//go:build !linux

package files

import (
	"errors"
	"io/fs"
)

func changed(fs.FileInfo) int64 { return 0 }

// Watcher is only there on Linux. Elsewhere the folder is looked through again and again.
type Watcher struct{}

func (f *Folder) Watch(func(p string)) (*Watcher, error) {
	return nil, errors.New("this system is not listened to")
}

func (w *Watcher) Add(string) error { return nil }

func (w *Watcher) Drain() bool { return false }
