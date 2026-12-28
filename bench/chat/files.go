package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// files is the folder for what agents and chats make: who can write there, its tags, that every change is a version, whoever made
// it, and that it is the same on another computer.
func files() {
	fmt.Println("files: files of agents and chats, with tags and every earlier version")
	w := newWorld("shop")
	defer w.end()
	from := Must(w.C.Status(bg)).Seq
	dir := Must(w.C.Files(bg, wire.FilesQuery{})).Folder
	at := func(p string) string { return filepath.Join(dir, p) }
	if dir != Must(filepath.EvalSymlinks(w.Dir))+"/files" {
		Wrong("the files are in %s", dir)
	}

	// A thread and the companion write with their tools.
	chat := w.chat("Plan the shop")
	w.yes(chat, "write", in{"path": at("plans/shop.md"), "text": "one\n"}, "done")
	w.yes(chat, "edit", in{"path": at("plans/shop.md"), "old": "one", "new": "two"}, "done")
	w.yes(chat, "write", in{"path": at("plans/shop.md.tags"), "text": "Shop, #draft"}, "done")
	w.yes(chat, "read", in{"path": at("plans/shop.md")}, "two")
	w.yes(chat, "read", in{"path": dir}, "plans/")
	w.yes(chat, "search", in{"pattern": "^tw", "path": dir}, at("plans/shop.md")+":1:two")
	own := Must(w.C.Companion(bg)).Session.ID
	Must(w.C.SetModel(bg, own, wire.Agent{Model: model}))
	w.yes(own, "write", in{"path": at("list.txt"), "text": "tea\n"}, "done")
	f := w.has("plans/shop.md", 2, "two\n")
	if v := w.versions(f.ID); v[0].By == nil || v[0].By.Session != chat || v[1].By == nil || w.content(f.ID, 1) != "one\n" || v[0].At == 0 {
		Wrong("the versions of a thread are %+v", v)
	}
	if !slices.Equal(f.Tags, []string{"shop", "draft"}) {
		Wrong("the tags are %q", f.Tags)
	}
	if l := w.has("list.txt", 1, "tea\n"); l.By == nil || l.By.Kind != wire.Companion {
		Wrong("the file of the companion is by %+v", l.By)
	}

	// They reach nothing else, also not through a link.
	secret := filepath.Join(w.home, "secret.txt")
	put(secret, "secret\n")
	Must(0, os.Symlink(secret, at("link.txt")))
	Must(0, os.Symlink(w.home, at("out")))
	for _, p := range []string{at("link.txt"), at("out/secret.txt"), at("out/new.txt"), at("../new.txt"), filepath.Join(w.home, "new.txt"), filepath.Join(w.home, "shop/README.md"), at(".hidden")} {
		for _, c := range []string{chat, own} {
			if a, failed := w.do(c, "write", in{"path": p, "text": "x"}); !failed {
				Wrong("write to %s said %q", p, a)
			}
		}
	}
	for _, p := range []string{at("link.txt"), at("out/secret.txt"), at("../swarm.db"), at("../keys")} {
		if a, failed := w.do(chat, "read", in{"path": p}); !failed {
			Wrong("read of %s said %q", p, a)
		}
	}
	if b := string(Must(os.ReadFile(secret))); b != "secret\n" {
		Wrong("a file elsewhere is %q now", b)
	}

	// An agent has its own tools and bash. RISKY would make its command wait, so only what no model has to look at runs here.
	Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{filepath.Join(w.home, "shop")}}))
	brief := script.Calls(
		[]provider.Call{call("write", in{"path": at("report.md"), "text": "agent\n"})},
		[]provider.Call{call("bash", in{"command": "mkdir -p $SWARM_FILES/art && echo RISKY > $SWARM_FILES/art/a.txt && cp README.md " + at("art/b.md") + " && echo report > $SWARM_FILES/report.md.tags && cat $SWARM_FILES/report.md"})},
		[]provider.Call{call("read", in{"path": at("art/a.txt")})})
	task := Must(w.C.StartTask(bg, wire.NewTask{Project: "Shop", Title: "Make a report", Brief: brief, Model: model}))
	if s := w.wait(task.ID); s.Status != wire.Idle || s.Branch != "" {
		Wrong("the agent ended as %+v", s)
	}
	for _, m := range Must(w.C.Messages(bg, task.ID, 0, 100)) {
		if m.Role == "tools" && (m.Calls[0].Failed || m.Calls[0].Name == "bash" && m.Text != "agent") {
			Wrong("%s of the agent said %q", m.Calls[0].Name, m.Text)
		}
	}
	if r := w.has("report.md", 1, "agent\n"); r.By == nil || r.By.Session != task.ID || r.By.Title != "Make a report" || !slices.Equal(r.Tags, []string{"report"}) {
		Wrong("the report of the agent is %+v", r)
	}
	if a := w.has("art/a.txt", 1, "RISKY\n"); a.By != nil || len(a.Maybe) != 1 || a.Maybe[0].Session != task.ID {
		Wrong("a file of its command is by %+v, maybe %+v", a.By, a.Maybe)
	}

	// The person, in place and as editors do. Nobody is named.
	put(at("plans/shop.md"), "three\n")
	if f = w.has("plans/shop.md", 3, "three\n"); f.By != nil || f.Maybe != nil {
		Wrong("a change of nobody known is by %+v, maybe %+v", f.By, f.Maybe)
	}
	put(at("plans/.new"), "four\n")
	Must(0, os.Rename(at("plans/.new"), at("plans/shop.md")))
	w.has("plans/shop.md", 4, "four\n")
	put(at("plans/shop.md"), "one\n")
	w.has("plans/shop.md", 5, "one\n")
	if n := len(Must(filepath.Glob(filepath.Join(w.Dir, "versions/*/*")))); n != 10 { // one, two, three, four, both tags, tea, agent, RISKY, README
		Wrong("%d contents are kept, not 10", n)
	}
	Must(0, os.Remove(at("plans/shop.md")))
	w.until("a deleted file is no longer listed", func() bool { return len(Must(w.C.Files(bg, wire.FilesQuery{Tags: []string{"shop"}})).Files) == 0 })
	if gone := Must(w.C.Files(bg, wire.FilesQuery{Tags: []string{"shop"}, Deleted: true})).Files; len(gone) != 1 || !gone[0].Deleted || w.content(gone[0].ID, 5) != "one\n" {
		Wrong("the deleted file is %+v", gone)
	}

	// While Swarm is off, and as it is killed.
	w.End(syscall.SIGKILL)
	put(at("list.txt"), "coffee\n")
	put(at("new/deep.bin"), "\x00\xff")
	w.Start()
	w.has("list.txt", 2, "coffee\n")
	deep := w.has("new/deep.bin", 1, "\x00\xff")
	Must(0, os.RemoveAll(at("new")))
	put(at("new/deep.bin"), "again")
	w.has("new/deep.bin", 2, "again")

	// What clients hear is what the list says.
	end, over := Must(w.C.Status(bg)).Seq, fmt.Errorf("over")
	heard := map[string]wire.File{}
	ctx, cancel := context.WithTimeout(bg, 10*time.Second)
	defer cancel()
	w.C.Follow(ctx, from, "none", func(fr wire.Frame, seq int64) error {
		for _, e := range fr.Events {
			if e.File != nil {
				heard[e.File.ID] = *e.File
			}
		}
		if seq >= end {
			return over
		}
		return nil
	})
	list := Must(w.C.Files(bg, wire.FilesQuery{Deleted: true}))
	for _, f := range list.Files {
		if fmt.Sprint(heard[f.ID].N, heard[f.ID].Tags, heard[f.ID].Hash) != fmt.Sprint(f.N, f.Tags, f.Hash) {
			Wrong("clients heard %+v, and the list has %+v", heard[f.ID], f)
		}
	}
	if len(heard) != len(list.Files) || list.Wrong != "" {
		Wrong("clients heard of %d files, and %d are listed; %s", len(heard), len(list.Files), list.Wrong)
	}
	w.filesAfar(deep.ID)
}

// has waits until a file has this version, and looks at what is in it.
func (w *world) has(p string, n int, want string) (f wire.File) {
	w.until(fmt.Sprintf("%s has version %d", p, n), func() bool {
		for _, x := range Must(w.C.Files(bg, wire.FilesQuery{})).Files {
			if x.Path == p {
				f = x
			}
		}
		return f.N >= n
	})
	if got := w.content(f.ID, f.N); f.N != n || got != want {
		Wrong("%s has version %d with %q, not %d with %q", p, f.N, got, n, want)
	}
	return f
}

func (w *world) versions(id string) []wire.FileVersion {
	return Must(w.C.FileVersions(bg, id, 0)).Versions
}

func (w *world) content(id string, n int) string {
	r := Must(w.C.FileContent(bg, id, n))
	defer r.Close()
	return string(Must(io.ReadAll(r)))
}

// filesAfar gets the same through a connection to another computer, which is this one again.
func (w *world) filesAfar(id string) {
	there := Must(os.MkdirTemp("", "swarm-afar"))
	defer os.RemoveAll(there)
	Must(0, os.Symlink(w.Dir, filepath.Join(there, ".swarm")))
	ssh := Afar("box.example", there, w.home)
	if ssh == nil {
		fmt.Println("no sshd here: the other computer is left out")
		return
	}
	defer ssh.End()
	w.End(syscall.SIGTERM)
	w.Env = append(w.Env, "PATH="+w.home+":"+os.Getenv("PATH"))
	w.Start()
	Must(w.C.AddServer(bg, "box.example"))
	w.until("the other computer answers", func() bool { return Must(w.C.Servers(bg))[0].State == wire.Up })
	url := "http://swarm/v1/computers/" + Must(w.C.Servers(bg))[0].ID + "/files"
	for path, want := range map[string]string{"?tag=report": `"path":"report.md"`, "/" + id: `"n":1`, "/" + id + "/versions/2": "again"} {
		if out, err := exec.Command("curl", "-s", "-m", "10", "--unix-socket", client.Socket(w.Dir), url+path).Output(); err != nil || !strings.Contains(string(out), want) {
			Wrong("over the other computer, %s gives %q (%v)", path, out, err)
		}
	}
}
