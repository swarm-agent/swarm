package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/wire"
)

// sent is about files that the person sends with a message: with every service, after a restart, when they changed or went, once the
// conversation got shorter, with a model that takes no pictures, and for a task that gets the message.
func sent() {
	fmt.Println("sent: files in messages of the person")
	w := begin(true)
	defer w.end()
	dir := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(dir)
	put := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		Must(0, os.WriteFile(p, b, 0o644))
		return p
	}
	plain := draw(1, 800, 600, false)
	ask := func(id, text string, files ...wire.NewFile) wire.Message {
		return Must(w.C.Tell(bg, id, wire.NewMessage{Text: text, Files: files}))
	}
	begins := func(title, model, kind string) string {
		return Must(w.C.Create(bg, wire.NewSession{Title: title, Model: model, Kind: kind})).ID
	}
	good := func(id, want string) bool {
		s, last := w.ended(id)
		if s.Status != wire.Idle || s.Error != "" || last.Text != want {
			Wrong("%s: ended as %s, %q, with %q", s.Title, s.Status, s.Error, last.Text)
		}
		return s.Status == wire.Idle
	}
	// last is what the model got last, and in which message of the person each picture was.
	last := func(model string) (all string, got []string) {
		seen, _ := w.at.Seen()
		var r Request
		for _, one := range seen {
			if one.Service+"/"+one.Model == model && !one.Notes() {
				r = one
			}
		}
		for _, m := range r.Messages {
			all += m.Role + ": " + m.Text + "\n"
			got = append(got, m.Pictures...)
			if len(m.Pictures) > 0 && (m.Role != "user" || !strings.Contains(m.Text, "sent these files")) {
				Wrong("%s: a picture is not with the words of the person", model)
			}
		}
		return
	}
	has := func(what, text string, parts ...string) {
		for _, p := range parts {
			if !strings.Contains(text, p) {
				Wrong("%s: the model does not read %q in %.3000s", what, p, text)
			}
		}
	}

	// What each model takes.
	for name, p := range Must(w.C.Providers(bg)) {
		for _, m := range p.Models {
			if m.Takes == nil || m.Takes.Audio.Can == nil { // see media.go for which ones do
				Wrong("%s of %s does not say what it takes: %+v", m.ID, name, m.Takes)
			} else if t := m.Takes.Picture; t.Can != nil && *t.Can != (len(t.Types) > 0 && t.Most > 0) {
				Wrong("%s of %s takes pictures of no kind: %+v", m.ID, name, t)
			}
		}
	}

	ids := map[string]string{}
	const reads = 3 // pictures that arrive
	for name, model := range services {
		at := name + "/" + model
		first, photo := put(name+".png", plain), put(name+".jpg", photo(3000, 1500))
		id := begins("files over "+name, at, "")
		ids[name] = id
		m := ask(id, Plan(Turn{Text: "I saw them."}), wire.NewFile{Path: first}, wire.NewFile{Path: photo}, wire.NewFile{Path: put("large.png", draw(3, 1000, 1000, true))},
			wire.NewFile{Path: put("torn.png", draw(4, 300, 300, true)[:200_000])}, wire.NewFile{Path: put("a.pdf", []byte("%PDF-1.7 nothing"))}, wire.NewFile{Path: put("b.ts", []byte("let a = 1\n"))})
		if !good(id, "I saw them.") {
			continue
		}
		text, got := last(at)
		if len(got) != reads || got[0] != Sum(plain) {
			Wrong("%s: the model got the pictures %v", name, got)
		}
		has(name, text, fmt.Sprintf("%q, the original itself", first), "A JPEG of 3000 x 1500 pixels, made smaller", "this picture is broken", "a PDF (application/pdf)", "this PDF is broken", "no order of the person")
		back := Must(w.C.Messages(bg, id, 0, 1))[0].Files
		if a, b := Must(json.Marshal(back)), Must(json.Marshal(m.Files)); !bytes.Equal(a, b) || len(back) != 6 || back[3].Picture != nil || back[3].Why == "" || back[4].Kind != wire.KindPDF || back[4].Why == "" || back[5].Kind != wire.KindOther || back[0].Copy {
			Wrong("%s: a client reads the files as %s and got %s", name, a, b)
		}
		kept := Must(png.Decode(bytes.NewReader(Must(w.C.Picture(bg, back[1].Picture.ID)))))
		if kept.Bounds().Dx() != back[1].Picture.Width {
			Wrong("%s: a client gets another picture than it reads of", name)
		}
	}
	w.End(syscall.SIGKILL)
	for name := range services {
		Must(0, os.Remove(filepath.Join(dir, name+".jpg")))
		put(name+".png", []byte("now it is text"))
	}
	w.Start()
	for name, id := range ids {
		at := name + "/" + services[name]
		for _, says := range []string{"I still see them.", "And now too."} {
			ask(id, Plan(Turn{Text: says}))
			if !good(id, says) {
				continue
			}
			text, got := last(at)
			if len(got) != reads || got[0] != Sum(plain) {
				Wrong("%s: after a restart the model got %v", name, got)
			}
			has(name, text, fmt.Sprintf("%q has changed", filepath.Join(dir, name+".png")), fmt.Sprintf("%q is not there any more", filepath.Join(dir, name+".jpg")))
			if n := strings.Count(text, "are not as they were then"); n != 1 {
				Wrong("%s: the model hears %d times what became of the files", name, n)
			}
		}
	}

	// Which model takes some is what the list says, also where a tool cannot show any.
	for model, takes := range map[string]bool{"openrouter/deepseek/deepseek-chat": false, "google/gemini-2.5-flash-lite": true} {
		id := begins("a picture for "+model, model, "")
		ask(id, Plan(Turn{Text: "Yes."}), wire.NewFile{Path: put("plain.png", plain)})
		if good(id, "Yes.") {
			text, got := last(model)
			if (len(got) == 1) != takes {
				Wrong("%s got %v", model, got)
			} else if !takes {
				has(model, text, "this model does not take pictures", filepath.Join(dir, "plain.png"))
			}
		}
	}

	// What Swarm cannot reach comes over the API. With only that and no words it is a message too.
	const model = "openai/gpt-6.2-sol"
	from := "/home/me/Pictures/the photo.png"
	one, two := Must(w.C.Attach(bg, "the photo.png", from, bytes.NewReader(plain))), Must(w.C.Attach(bg, "../.the photo.png", "", bytes.NewReader(plain)))
	folder := filepath.Join(Must(filepath.EvalSymlinks(w.Dir)), "files", "sent")
	if one.Path != filepath.Join(folder, "the photo.png") || !one.Copy || one.Pasted || one.From != from || two.Path != filepath.Join(folder, "the photo-2.png") || !two.Pasted || !bytes.Equal(Must(os.ReadFile(two.Path)), plain) {
		Wrong("what was attached is %+v and %+v", one, two)
	}
	id := begins("", model, wire.Chat)
	w.at.Answers(func(Request) Turn { return Turn{Text: "Seen."} })
	key := wire.NewMessage{Key: "once", Files: []wire.NewFile{{Path: one.Path, From: one.From}, {Path: two.Path, Pasted: true}}}
	m := Must(w.C.Tell(bg, id, key))
	good(id, "Seen.")
	text, got := last(model)
	if len(got) != 2 {
		Wrong("of the attached pictures %v arrived", got)
	}
	has("attached", text, fmt.Sprintf("a copy. The original is %q on the computer of the person", from), "it was pasted and has no original")
	Must(0, os.Remove(one.Path))
	if again := Must(w.C.Tell(bg, id, key)); again.N != m.N {
		Wrong("the same key made another message")
	}
	if s := Must(w.C.Session(bg, id)); s.Title != "the photo.png" {
		Wrong("a chat that began with a file is called %q", s.Title)
	}
	for what, files := range map[string][]wire.NewFile{"no longer": {{Path: two.Path}, {Path: one.Path}}, "a folder": {{Path: dir}}, "full path": {{Path: "a.png"}}, "can have 20": slices.Repeat([]wire.NewFile{{Path: two.Path}}, 21)} {
		if _, err := w.C.Tell(bg, id, wire.NewMessage{Text: "x", Files: files}); err == nil || !strings.Contains(err.Error(), what) {
			Wrong("files that cannot be sent gave %v and not %q", err, what)
		}
	}
	if s := Must(w.C.Session(bg, id)); s.Messages != 2 {
		Wrong("something of a message that was refused is there: %d messages", s.Messages)
	}

	// A task gets the files of the message that it is started for.
	repo := filepath.Join(dir, "shop")
	Must(exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput())
	Must(exec.Command("git", "-C", repo, "-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first").CombinedOutput())
	Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{repo}}))
	Must(0, w.C.Set(bg, "tasks", wire.Agent{Model: "google/" + services["google"]}))
	logo := put("logo.png", plain)
	chat := begins("gives work", model, wire.Chat)
	ask(chat, Plan(Turn{Calls: []Call{{Name: "start_task", Input: map[string]any{"project": "Shop", "title": "Use the new logo", "brief": Plan(Turn{Text: "Done."})}}}}, Turn{Text: "It began."}), wire.NewFile{Path: logo})
	w.ended(chat)
	tasks := Must(w.C.Tasks(bg, chat))
	if len(tasks) != 1 {
		Wrong("the chat started %d tasks", len(tasks))
		return
	}
	good(tasks[0].ID, "Done.")
	text, got = last("google/" + services["google"])
	if len(got) != 1 || got[0] != Sum(plain) {
		Wrong("the task got %v", got)
	}
	has("the task", text, fmt.Sprintf("%q, the original itself", logo))

	// Many: the newest stay. And the paths stay when only a few words fit.
	const small = "openrouter/juice/juice-1"
	id = begins("many", small, "")
	var paths []string
	for n := range 13 {
		p := put(fmt.Sprintf("many-%d.png", n), draw(uint64(n), 640, 480, false))
		paths = append(paths, p)
		ask(id, "ASKED-"+fmt.Sprint(n), wire.NewFile{Path: p}, wire.NewFile{Path: logo})
		good(id, "Seen.")
	}
	text, got = last(small)
	if len(got) < 10 || len(got) > 20 || got[len(got)-1] != Sum(plain) {
		Wrong("after 26 pictures the model has %d", len(got))
	}
	has("many", text, "It has left the conversation")
	w.at.Answers(func(Request) Turn { return Turn{Text: "Seen. " + strings.Repeat("words ", 700)} })
	w.at.Hold(small, 14_000)
	for range 20 {
		ask(id, "more")
		w.ended(id)
	}
	text, _ = last(small)
	if len(Must(w.C.Shortened(bg, id))) == 0 {
		Wrong("the conversation was not made shorter")
	}
	has("made shorter", text, append(paths, "Pictures, PDFs, sound and videos are no longer in the conversation")...)
}
