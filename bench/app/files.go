package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

var (
	toFiles = image.Pt(140, height-76)
	// These are below the middle of the box to look for a file: see onFiles.
	firstTag    = image.Pt(322, 43)
	firstFile   = image.Pt(500, 90) // once one was looked for by name, and there are tags
	itsVersions = image.Pt(1085, 105)
	itsFolder   = image.Pt(1066, 202)
	oldVersion  = image.Pt(1060, 310) // of three versions
)

// findFile is the middle of the box to look for a file. What is said above it takes one line or two, as the font has it.
func (p *person) findFile() (at image.Point) {
	p.until("the page has no box to look for a file", func() (ok bool) {
		at, ok = p.look().field(page)
		return
	})
	return
}

// onFiles is a place on the page with files, wherever the font has it.
func (p *person) onFiles(below image.Point) image.Point {
	return image.Pt(below.X, p.findFile().Y+below.Y)
}

// keepsFiles is a person with a server who looks for what agents and chats made, on both computers. The programs that show files are
// scripts that note what they get, and nothing that a file says may run.
func (r *run) keepsFiles(pictures string) {
	defer r.end()
	p := r.sit()
	p.all, p.step = pictures, "files"
	if !p.try(p.findsFiles) {
		p.keepFailed()
	}
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
}

// programs are those that show files. They note what they get.
func (p *person) programs() {
	apps := filepath.Join(p.home, ".local", "share", "applications")
	need(0, os.MkdirAll(apps, 0o700))
	list := "[Default Applications]\n"
	for name, kind := range map[string]string{"editor": "text/plain", "browser": "text/html", "manager": "inode/directory"} {
		program(p.path("bin", name), `echo "`+name+` $1" >> "`+p.path("shown")+`"`)
		need(0, os.WriteFile(filepath.Join(apps, name+".desktop"), []byte("[Desktop Entry]\nType=Application\nName=The "+name+"\nExec=\""+p.path("bin", name)+"\" %f\n"), 0o600))
		list += kind + "=" + name + ".desktop\n"
	}
	need(0, os.WriteFile(filepath.Join(apps, "mimeapps.list"), []byte(list), 0o600))
}

func (p *person) findsFiles() {
	p.swarm = filepath.Join(p.home, ".swarm")
	p.programs()

	here := p.serves(p.swarm, "Done.")
	defer here.End(syscall.SIGTERM)
	p.C = here.C
	home := p.path(named)
	need(0, os.Mkdir(home, 0o700))
	ssh := Afar(named, home, p.path("bin"))
	if ssh == nil {
		fmt.Println("  no sshd here: files are left out")
		return
	}
	defer ssh.End()
	box := p.serves(filepath.Join(home, ".swarm"), "Done.")
	defer func() { box.End(syscall.SIGTERM) }()
	puts := func(s *Swarm, name, text string, mode os.FileMode) {
		at := filepath.Join(s.Dir, "files", name)
		need(0, os.MkdirAll(filepath.Dir(at), 0o700))
		need(0, os.WriteFile(at, []byte(text), mode))
	}
	// More than one answer has.
	for i := range 1100 {
		puts(box, fmt.Sprintf("notes/note-%04d.md", i), fmt.Sprintf("Note %d\n", i), 0o600)
	}
	ran := p.path("ran")
	puts(box, "far.html", "<p>From the server</p>\n", 0o600)
	puts(here, "run.sh", "#!/bin/sh\ntouch "+ran+"\n", 0o700)
	puts(here, "Click me.desktop", "[Desktop Entry]\nType=Application\nName=Click me\nExec=touch "+ran+"\n", 0o700)
	puts(here, "tool.exe", "MZ\x00\x01", 0o700)
	puts(here, "old idea.md", "Sell coffee\n", 0o600)
	count := func(c *Swarm) int { return len(need(c.C.Files(bg, wire.FilesQuery{Limit: 1000})).Files) }
	p.until("Swarm did not see the files", func() bool { return count(box) == 1000 && count(here) == 4 })
	need(0, os.Remove(filepath.Join(here.Dir, "files", "old idea.md")))

	need(p.C.AddServer(bg, named))
	p.until("the server is not connected", func() bool { l := need(p.C.Servers(bg)); return l[0].State == "up" })
	p.begins()
	plan := filepath.Join(here.Dir, "files", "plans", "shop.md")
	p.set("orchestrator", plays("The plan is there.", call("write", in{"path": plan, "text": "Sell tea\n"}), call("write", in{"path": plan + ".tags", "text": "shop plan"})))
	chat := need(p.C.Create(bg, wire.NewSession{Key: "files", Kind: wire.Chat, Title: "Plan the shop"}))
	need(p.C.Send(bg, chat.ID, "files-1", "Write a plan"))
	p.until("the thread did not write the plan", func() bool { return count(here) == 4 }) // one was deleted
	p.click(toFiles)
	p.until("the page did not come", func() bool { return p.look().ink(page) > 3*least(page) })
	time.Sleep(time.Second)
	p.still()
	shot := func(name string) { p.keep(p.all, "files "+name) }
	shot("1 all")

	seen := 0
	shown := func(what string) (got string) {
		p.until(what+" was not shown", func() bool {
			all := strings.Split(p.log("shown"), "\n")
			got = all[len(all)-1]
			return got != "" && len(all) > seen
		})
		seen++
		return
	}
	finds := func(words string) {
		p.click(p.findFile())
		p.key("ctrl+a")
		p.key("BackSpace")
		p.write(words)
		time.Sleep(300 * time.Millisecond)
	}
	wants := func(what, want string) {
		if got := shown(what); got != want {
			fail("%s: %q was shown and not %q", what, got, want)
		}
	}
	finds("shop")
	p.click(p.onFiles(firstFile))
	wants("the plan", "editor "+plan)
	// Something changes while the page is open.
	puts(here, "plans/shop.md", "Sell tea and cake\n", 0o600)
	p.until("there is no second version", func() bool { return need(here.C.Files(bg, wire.FilesQuery{Limit: 1})).Files[0].N == 2 })
	p.click(p.onFiles(itsVersions))
	// An agent's command that names the folder is only perhaps who did it.
	shop := filepath.Join(p.home, "shop")
	need(0, os.Mkdir(shop, 0o700))
	p.git("init", "-q", "-b", "main")
	p.git("commit", "-q", "--allow-empty", "-m", "first")
	need(p.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{shop}}))
	p.set("tasks", plays("Added.", call("bash", in{"command": "echo and coffee >> $SWARM_FILES/plans/shop.md; sleep 1"})))
	need(p.C.StartTask(bg, wire.NewTask{Project: "Shop", Title: "Add coffee", Brief: "Add it"}))
	p.until("nobody is perhaps the one who made the third version", func() bool {
		f := need(here.C.Files(bg, wire.FilesQuery{Limit: 1})).Files[0]
		return f.N == 3 && f.By == nil && len(f.Maybe) == 1
	})
	time.Sleep(time.Second)
	shot("2 versions")
	p.click(p.onFiles(oldVersion))
	old := strings.TrimPrefix(shown("the old version"), "editor ")
	if text, err := os.ReadFile(old); err != nil || string(text) != "Sell tea\n" || filepath.Base(old) != "shop (old version 1 of 3).md" || need(os.Stat(old)).Mode() != 0o400 {
		fail("the old version was shown as %q: %q %v", old, text, err)
	}
	time.Sleep(time.Second)
	shot("2 an old one")
	p.click(p.onFiles(itsFolder))
	wants("the folder", "manager "+filepath.Dir(plan))
	p.click(p.onFiles(itsVersions))
	finds("")
	p.click(p.onFiles(firstTag))
	time.Sleep(time.Second)
	shot("2 with a tag")
	p.click(p.onFiles(firstFile))
	wants("the plan, found by its tag", "editor "+plan)
	p.click(p.onFiles(firstTag))
	for _, x := range []string{"run.sh", "Click me.desktop"} {
		finds(strings.ToLower(x))
		p.click(p.onFiles(firstFile))
		wants(x, "editor "+filepath.Join(here.Dir, "files", x))
	}
	finds("tool")
	p.click(p.onFiles(firstFile))
	time.Sleep(time.Second)
	shot("3 a program")
	finds("far")
	p.click(p.onFiles(firstFile))
	got := strings.TrimPrefix(shown("the page on the server"), "browser ")
	if text, err := os.ReadFile(got); err != nil || string(text) != "<p>From the server</p>\n" || filepath.Base(got) != "far (copy from "+named+").html" {
		fail("the page on the server was shown as %q: %q %v", got, text, err)
	}
	time.Sleep(time.Second)
	shot("4 on a server")
	finds("note-0003")
	time.Sleep(time.Second)
	shot("5 one of many")
	finds("idea")
	time.Sleep(time.Second)
	shot("6 a deleted one")
	if _, err := os.Stat(ran); err == nil {
		fail("a file was run")
	}
}
