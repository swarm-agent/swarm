package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sync"
)

// release is one archive, read once: all tests see the same bytes.
type release struct {
	file  string // as it was named to this program
	sum   string
	dir   string // has both programs, as they were packed, and in the folder release the archive with its checksum
	parts []part
	tmp   string // where each test gets a folder of its own

	had      sync.Once // the release before this one is in the folder before
	hadNot   error     // or why not
	built    sync.Once // bench/app is there, as the program person
	notBuilt error
}

const archive = "swarm-linux-x86_64.tar.gz"

// part is a file of the archive, or what the archive says about its files.
type part struct {
	name string
	data []byte
}

func unpack(file string) (r *release, err error) {
	defer func() {
		if err != nil {
			if r != nil {
				os.RemoveAll(r.dir)
			}
			r, err = nil, unknown("the archive cannot be used: %w", err)
		}
	}()
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r = &release{file: file, sum: fmt.Sprintf("%x", sha256.Sum256(b))}
	if r.tmp, err = filepath.EvalSymlinks(os.TempDir()); err != nil {
		return r, err
	}
	if r.dir, err = os.MkdirTemp(r.tmp, "swarm-release"); err != nil {
		return r, err
	}
	if err := os.Setenv("TMPDIR", r.dir); err != nil { // all that is started here leaves nothing elsewhere
		return r, err
	}
	check, err := os.ReadFile(file + ".sha256") // people get that one too, so none is made here
	if err != nil {
		return r, err
	}
	if err := errors.Join(os.Mkdir(r.at("release"), 0o700), os.WriteFile(filepath.Join(r.at("release"), archive), b, 0o600),
		os.WriteFile(filepath.Join(r.at("release"), archive+".sha256"), check, 0o600)); err != nil {
		return r, err
	}
	about, owners := fmt.Appendln(nil, z.Name, z.Comment, string(z.Extra)), []byte(nil)
	missing := map[string]bool{"swarm": true, "swarm-app": true}
	files := tar.NewReader(z)
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return r, err
		}
		about = fmt.Appendln(about, h.Name, h.Linkname, h.PAXRecords)
		for _, who := range []string{h.Uname, h.Gname} {
			if who != "" && who != "root" { // who packed it has a home folder of that name
				owners = fmt.Appendln(owners, "/home/"+who)
			}
		}
		data, err := io.ReadAll(files)
		if err != nil {
			return r, err
		}
		name := path.Clean(h.Name)
		r.parts = append(r.parts, part{name, data})
		if name != "swarm" && name != "swarm-app" {
			continue
		}
		if !missing[name] {
			return r, fmt.Errorf("%s is in it twice", name)
		}
		if h.Typeflag != tar.TypeReg {
			return r, fmt.Errorf("%s in it is no ordinary file", name)
		}
		delete(missing, name)
		if err := os.WriteFile(r.at(name), data, h.FileInfo().Mode()&fs.ModePerm|0o400); err != nil {
			return r, err
		}
	}
	for name := range missing {
		return r, fmt.Errorf("%s is not at its top", name)
	}
	rest, err := io.ReadAll(z)
	r.parts = append(r.parts, part{"what the archive says about its files", about}, part{"the owner that the archive names", owners}, part{"what follows after the last file", rest})
	return r, err
}

func (r *release) at(program string) string { return filepath.Join(r.dir, program) }
