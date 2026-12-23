// Package fence runs commands that can reach only what they are given. What a
// command is not given does not exist for it: other folders, keys, logins, other
// programs, Swarm itself and everything on the local network.
//
// Each system has its own way to do this, in a file of its own. The rest of Swarm
// sees only Fence and Job.
package fence

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Job is one command and everything it can reach, besides the programs that are
// installed.
type Job struct {
	Args   []string
	Dir    string   // where it starts
	Read   []string // paths it can read; ones that do not exist are skipped
	Write  []string // folders it can change
	Mounts []Mount  // paths that look different inside
	Env    []string
	Online bool // it reaches the internet, but nothing on this computer or its network
	Heavy  bool // it runs something unknown, so its memory and processes are limited
	In     io.Reader
	Out    io.Writer
	Err    io.Writer // nil sends it to Out
}

// Mount shows From at the path To.
type Mount struct {
	From, To string
	Write    bool
}

// Killed is the code of a command that the system ended.
const Killed = 137

type Fence struct {
	dir    string // Swarm keeps what the fence needs here
	home   string // of the person; inside, another folder is in its place
	helper string // this program, for the part of it that runs inside
	proxy  *proxy
	tools  []string // folders with installed programs, below the home folder
	path   string   // PATH inside
	limits []string // what puts a command under a limit, if this system can
	Memory int64    // the most a Heavy command can use, in bytes
}

// New makes the fence. dir is a folder that only Swarm uses.
func New(dir string) (*Fence, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if home, err = filepath.EvalSymlinks(home); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f := &Fence{dir: dir, home: home, helper: filepath.Join(dir, "swarm")}
	if err := f.endOrphans(); err != nil {
		return nil, err
	}
	if err := keepProgram(f.helper); err != nil {
		return nil, fmt.Errorf("prepare the sandbox: %w", err)
	}
	if f.proxy, err = newProxy(filepath.Join(dir, "net.sock")); err != nil {
		return nil, err
	}
	f.path, f.tools = programs(os.Getenv("PATH"), home)
	f.Memory, f.limits = limits()
	if f.limits == nil {
		log.Print("commands run without a memory limit: systemd-run does not work here")
	}
	return f, nil
}

func (f *Fence) Close() { f.proxy.close() }

// Home is the person's home folder, as it is called inside too.
func (f *Fence) Home() string { return f.home }

// keepProgram gives the running program a second name that stays the same when a
// newer one is installed over it.
func keepProgram(as string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	os.Remove(as)
	if os.Link(self, as) == nil {
		return nil
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(as, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Run runs a command to its end and gives its exit code. An error means that it
// did not run, or that ctx ended it.
func (f *Fence) Run(ctx context.Context, j Job) (int, error) {
	if j.Err == nil {
		j.Err = j.Out
	}
	return f.run(ctx, j)
}

// programs finds what is installed below the home folder: the folders in PATH
// and what their links lead to. Only these are shown; the home folder is not.
func programs(path, home string) (inside string, dirs []string) {
	var keep []string
	seen := map[string]bool{}
	show := func(p string) {
		if below(home, p) && !seen[p] {
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	for _, p := range filepath.SplitList(path) {
		if !filepath.IsAbs(p) || seen["PATH "+p] {
			continue
		}
		seen["PATH "+p] = true
		keep = append(keep, p)
		if !below(home, p) {
			continue
		}
		show(p)
		show(whole(p, home))
		entries, _ := os.ReadDir(p)
		for _, e := range entries {
			if e.Type()&os.ModeSymlink == 0 {
				continue
			}
			if to, err := filepath.EvalSymlinks(filepath.Join(p, e.Name())); err == nil && below(home, to) {
				show(to)
				show(whole(filepath.Dir(to), home))
			}
		}
	}
	show(filepath.Join(home, ".rustup")) // where the programs in .cargo/bin really are
	return strings.Join(keep, string(filepath.ListSeparator)), dirs
}

// whole gives the folder of a program that keeps more than its bin, such as a
// compiler with its library, or "" if it is not clearly one.
func whole(bin, home string) string {
	top := filepath.Dir(bin)
	if filepath.Base(bin) != "bin" || !below(home, top) {
		return ""
	}
	switch rel, _ := filepath.Rel(home, top); rel {
	case ".local", ".cargo", ".config", "go": // these hold logins or work too
		return ""
	}
	if _, err := os.Lstat(filepath.Join(top, ".git")); err == nil {
		return "" // somebody's project
	}
	for _, d := range []string{"lib", "libexec", "pkg"} {
		if s, err := os.Stat(filepath.Join(top, d)); err == nil && s.IsDir() {
			return top
		}
	}
	return ""
}

func below(dir, p string) bool { return strings.HasPrefix(p, dir+string(filepath.Separator)) }
