package run

import (
	"path/filepath"
	"syscall"
)

// Room is how many bytes are free on the disk that holds a path.
func Room(path string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(filepath.Clean(path), &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}
