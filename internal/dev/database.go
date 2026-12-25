package dev

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

// snapshot copies a database that is in use, as it is at one moment. A reader holds up nobody.
func snapshot(ctx context.Context, from, to string) error {
	db, err := sql.Open("sqlite", "file:"+from+"?mode=ro&_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Raw(func(d any) error {
		b, err := d.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		}).NewBackup(to)
		if err != nil {
			return err
		}
		for more := true; more && err == nil; {
			more, err = b.Step(-1)
		}
		return errors.Join(err, b.Finish())
	})
}

// version gives the version of a database that nobody uses, and the number of its newest saved
// change. Afterwards all of it is in the one file.
func version(path string) (version int, change int64, err error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, 0, err
	}
	db.SetMaxOpenConns(1)
	err = db.QueryRow("pragma user_version").Scan(&version)
	if err == nil {
		err = db.QueryRow("select coalesce((select seq from sqlite_sequence where name='events'),0)").Scan(&change)
	}
	if err == nil {
		_, err = db.Exec("pragma wal_checkpoint(truncate)")
	}
	if err = errors.Join(err, db.Close()); err != nil {
		return version, change, err
	}
	if s, err := os.Stat(path + "-wal"); err == nil && s.Size() > 0 {
		return version, change, fmt.Errorf("%s-wal is still in use", path)
	}
	return version, change, nil
}

func (h home) database() string { return filepath.Join(string(h), "swarm.db") }

func copyFile(from, to string) error {
	return whole(to, 0o600, func(f *os.File) error {
		in, err := os.Open(from)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(f, in)
		return err
	})
}

// returnDatabase puts the database back as it was before a newer Swarm updated it, because the
// one from before refuses it then. If the newer one had saved more, its database is kept, and
// note says where.
func (h home) returnDatabase(before int) (note string, err error) {
	path := h.database()
	now, change, bad := version(path)
	if bad == nil && now <= before {
		return "", nil
	}
	if !h.has("old/swarm.db") {
		return "", errors.Join(bad, errors.New("the database from before the update is not there"))
	}
	kept := h.file("failed-" + time.Now().Format("20060102-150405.000"))
	if err := os.Mkdir(kept, 0o700); err != nil {
		return "", err
	}
	// First a second name for the new one. Then the old one takes its place in one step, so there
	// is no moment without a database: a Swarm that starts then would make an empty one.
	if err := os.Link(path, filepath.Join(kept, "swarm.db")); err != nil {
		return "", err
	}
	for _, end := range []string{"-wal", "-shm"} { // they belong to the new one
		if err := os.Rename(path+end, filepath.Join(kept, "swarm.db"+end)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if err := copyFile(h.file("old", "swarm.db"), path); err != nil {
		return "", err
	}
	_, old, err := version(path)
	if err != nil {
		return "", err
	}
	if bad == nil && change == old {
		return "", os.RemoveAll(kept)
	}
	what := fmt.Sprintf("the %d changes that the new Swarm had saved", change-old)
	if bad != nil {
		what = "what the new Swarm had saved, which cannot be read (" + bad.Error() + ")"
	}
	return fmt.Sprintf("The database is as it was before the update. It does not have %s. They are in %s.", what, filepath.Join(kept, "swarm.db")), nil
}
