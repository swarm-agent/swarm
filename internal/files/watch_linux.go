package files

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

func changed(s fs.FileInfo) int64 {
	if t, ok := s.Sys().(*syscall.Stat_t); ok {
		return t.Ctim.Nano()
	}
	return 0
}

const watches = syscall.IN_CLOSE_WRITE | syscall.IN_MOVED_TO | syscall.IN_MOVED_FROM | syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_DELETE_SELF | syscall.IN_ONLYDIR | syscall.IN_DONT_FOLLOW

// Watcher hears from the system what changes.
type Watcher struct {
	fd      int
	file    *os.File // the same, to wait for it
	dir     string
	changed func(p string)

	mu   sync.Mutex
	dirs map[int32]string
	buf  []byte
}

// Watch begins to listen. changed gets the path of a file that somebody has finished to write, moved or deleted, or nothing
// if all has to be looked at. It must not block. The watcher lives as long as Swarm.
func (f *Folder) Watch(changed func(p string)) (*Watcher, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	w := &Watcher{fd: fd, file: os.NewFile(uintptr(fd), "inotify"), dir: f.Dir, changed: changed, dirs: map[int32]string{}, buf: make([]byte, 64<<10)}
	raw, err := w.file.SyscallConn()
	if err != nil {
		w.file.Close()
		return nil, err
	}
	go func() {
		for raw.Read(func(uintptr) bool { return w.Drain() }) == nil {
		}
	}()
	return w, nil
}

// Add listens to a folder, also if it does already: then it can have another name now.
func (w *Watcher) Add(p string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := syscall.InotifyAddWatch(w.fd, filepath.Join(w.dir, p), watches)
	if err == nil {
		w.dirs[int32(n)] = p
	}
	return err
}

// Drain passes on all that has happened up to now, and says whether there was anything.
func (w *Watcher) Drain() (some bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		n, err := syscall.Read(w.fd, w.buf)
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			return some
		}
		some = true
		w.pass(w.buf[:n])
	}
}

func (w *Watcher) pass(buf []byte) { // mu is held
	for len(buf) >= syscall.SizeofInotifyEvent {
		e := *(*syscall.InotifyEvent)(unsafe.Pointer(&buf[0]))
		end := syscall.SizeofInotifyEvent + int(e.Len)
		name := string(bytes.TrimRight(buf[syscall.SizeofInotifyEvent:end], "\x00"))
		buf = buf[end:]
		dir, known := w.dirs[e.Wd]
		p := path.Join(dir, name)
		switch {
		case e.Mask&(syscall.IN_Q_OVERFLOW|syscall.IN_DELETE_SELF) != 0:
			w.changed("")
		case e.Mask&syscall.IN_IGNORED != 0:
			delete(w.dirs, e.Wd)
		case !known || Hidden(p):
		case e.Mask&syscall.IN_ISDIR != 0:
			w.changed("")
		case e.Mask&syscall.IN_CREATE == 0: // what is in a new file is there when it is closed
			w.changed(p)
		}
	}
}
