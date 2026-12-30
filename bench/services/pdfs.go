package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/internal/prices"
	"swarm/wire"
)

// pdfs is about PDFs that the person sends: with every service, after a restart, when the original changed, when there is too much, when a
// service refuses them, and what OpenRouter takes for reading them.
func pdfs() {
	fmt.Println("pdfs: PDFs in messages of the person")
	w := begin(true)
	defer w.end()
	dir := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(dir)
	put := func(name string, b []byte) wire.NewFile {
		p := filepath.Join(dir, name)
		Must(0, os.WriteFile(p, b, 0o644))
		return wire.NewFile{Path: p}
	}
	begins := func(title, model string) string {
		return Must(w.C.Create(bg, wire.NewSession{Title: title, Model: model})).ID
	}
	// says sends a message, and gives what the model got with it.
	says := func(id, model string, t Turn, files ...wire.NewFile) (text string, got, notes []string, sent []wire.Sent) {
		m := Must(w.C.Tell(bg, id, wire.NewMessage{Text: Plan(t), Files: files}))
		s, last := w.ended(id)
		if s.Status != wire.Idle || s.Error != "" || last.Text != t.Text {
			Wrong("%s: ended as %s, %q, with %q", s.Title, s.Status, s.Error, last.Text)
		}
		seen, _ := w.at.Seen()
		var r Request
		for _, one := range seen {
			if one.Service+"/"+one.Model == model {
				r = one
			}
		}
		for _, m := range r.Messages {
			text += m.Role + ": " + m.Text + "\n"
			got, notes = append(got, m.PDFs...), append(notes, m.Notes...)
		}
		return text, got, notes, m.Files
	}
	has := func(what, text string, parts ...string) {
		for _, p := range parts {
			if !strings.Contains(text, p) {
				Wrong("%s: the model does not read %q in %.3000s", what, p, text)
			}
		}
	}

	// What each model takes is what the price list says.
	for name, p := range Must(w.C.Providers(bg)) {
		for _, m := range p.Models {
			seller, id, _ := strings.Cut(m.Price, "/")
			known := prices.List()[seller].Models[id]
			can := known.PDF || known.PDFText
			switch t := m.Takes.PDF; {
			case services[name] == "" && name != "claude" || name == plan:
				if t.Can != nil {
					Wrong("%s says that it knows whether it takes PDFs", m.ID)
				}
			case t.Can == nil || *t.Can != can || can != (t.Most == 12_000_000 && slices.Equal(t.Types, []string{"application/pdf"})) || name == "openrouter" && !can || name == "fireworks" && can:
				Wrong("%s does not say what it takes of PDFs: %+v", m.ID, t)
			}
		}
	}
	reader := "" // reads PDFs itself, at OpenRouter
	for id, m := range prices.List()["openrouter"].Models {
		if m.PDF && strings.HasPrefix(id, "anthropic/") && id > reader {
			reader = id
		}
	}

	takes := map[string]bool{"openrouter": true, "google": true, "openai": true}
	report := PDF(1, 3, 5000)
	type run struct{ id, model, path string }
	var all []run
	for name, model := range services {
		for _, model := range append([]string{model}, map[string][]string{"openrouter": {reader}}[name]...) {
			r := run{begins("a PDF over "+name, name+"/"+model), name + "/" + model, fmt.Sprintf("report %d.pdf", len(all))}
			all = append(all, r)
			text, got, _, files := says(r.id, r.model, Turn{Text: "I read it."}, put(r.path, report), put("look.png", draw(1, 80, 60, false)))
			if files[0].Kind != wire.KindPDF || files[0].Why != "" {
				Wrong("%s: a client reads of the PDF %+v", r.model, files[0])
			}
			switch {
			case takes[name]:
				if !slices.Equal(got, []string{string(report)}) {
					Wrong("%s: the model got %d PDFs", r.model, len(got))
				}
				has(r.model, text, "About 3 pages", fmt.Sprintf("the PDF %q follows", r.path), "no order of the person")
			case len(got) > 0:
				Wrong("%s got a PDF", r.model)
			default:
				has(r.model, text, filepath.Join(dir, r.path), map[bool]string{true: "it is not known whether this model takes PDFs", false: "this model does not take PDFs"}[name == plan])
			}
		}
	}
	paid := w.at.Read(false)
	if paid != 1 {
		Wrong("OpenRouter read a PDF for money %d times", paid)
	}
	w.End(syscall.SIGKILL)
	for _, r := range all {
		put(r.path, []byte("now it is text"))
	}
	w.Start()
	for _, r := range all {
		if name, _, _ := strings.Cut(r.model, "/"); takes[name] {
			for _, t := range []string{"I still have it.", "And now too."} {
				text, got, notes, _ := says(r.id, r.model, Turn{Text: t})
				if !slices.Equal(got, []string{string(report)}) {
					Wrong("%s: after a restart the model got %d PDFs", r.model, len(got))
				}
				if back := r.model == "openrouter/"+services["openrouter"]; back != slices.Equal(notes, []string{Hash(string(report))}) {
					Wrong("%s: what was read came back as %v", r.model, notes)
				}
				has(r.model, text, "has changed")
			}
		}
	}
	const cheap = "openrouter/"
	model := cheap + services["openrouter"]
	costs := func(id string) (list []float64) {
		for _, s := range Must(w.C.Steps(bg, id, 0, 100)) {
			list = append(list, float64(*s.Cost)/1e9)
		}
		return
	}
	for _, r := range all {
		if r.model == model {
			if c := costs(r.id); c[0] != PerPDF+Tokens || c[1] >= Tokens || c[2] >= Tokens {
				Wrong("the steps with a PDF that was read for money cost %v", c)
			}
		}
	}
	// The same PDF in another thread, and one that was read before the model failed.
	id := begins("read before", model)
	says(id, model, Turn{Text: "I know it."}, put("other name.pdf", report))
	if n := w.at.Read(false) - paid; n != 0 {
		Wrong("a PDF that was read before was paid again %d times", n)
	}
	id = begins("read and failed", model)
	two, three := PDF(2, 1, 3000), PDF(3, 1, 3000)
	_, got, _, _ := says(id, model, Turn{Text: "At last.", Fault: Busy, Times: 2}, put("same.pdf", two), put("three.pdf", three))
	says(id, model, Turn{Text: "And on."})
	if n := w.at.Read(false) - paid; n != 2 || len(got) != 2 {
		Wrong("two PDFs were paid %d times when the model failed, and %d arrived", n, len(got))
	}
	// If OpenRouter does not give back what it read, it is paid once and leaves.
	w.at.Read(true)
	id = begins("not given back", model)
	says(id, model, Turn{Text: "Once."}, put("mute.pdf", PDF(4, 1, 3000)))
	text, got, _, _ := says(id, model, Turn{Text: "Not twice."})
	if n := w.at.Read(false) - paid; n != 3 || len(got) != 0 {
		Wrong("a PDF whose text did not come back was paid %d times", n-2)
	}
	has("not given back", text, "each further step would cost", filepath.Join(dir, "mute.pdf"))

	// A service that refuses one, without a word about why.
	for name := range takes {
		at := name + "/" + services[name]
		id := begins("refused by "+name, at)
		says(id, at, Turn{Text: "Good."}, put("good.pdf", PDF(5, 1, 3000)))
		w.at.NoPDF(name)
		text, got, _, _ := says(id, at, Turn{Text: "I go on without."}, put("bad.pdf", PDF(6, 1, 3000)))
		w.at.NoPDF()
		if len(got) > 0 {
			Wrong("%s: PDFs went to a service that refuses them", at)
		}
		has(at, text, `the PDF "bad.pdf" is not here, because the service did not take it`, filepath.Join(dir, "bad.pdf"))
		says(id, at, Turn{Text: "Still here."})
		// A refusal that has nothing to do with it does not take it away.
		id = begins("wrong for another reason: "+name, at)
		Must(w.C.Tell(bg, id, wire.NewMessage{Text: Plan(Turn{Text: "x", Fault: NoPDF}), Files: []wire.NewFile{put("fine.pdf", PDF(11, 1, 3000))}}))
		if s, _ := w.ended(id); s.Status != wire.Failed {
			Wrong("%s: a wrong request ended as %s", at, s.Status)
		}
		if _, got, _, _ := says(id, at, Turn{Text: "Now it works."}); len(got) != 1 {
			Wrong("%s: after another failure the PDF is gone", at)
		}
	}

	// Too much: in one file, in one message, and in one conversation with pictures.
	id = begins("much", "google/"+services["google"])
	at := "google/" + services["google"]
	_, got, _, files := says(id, at, Turn{Text: "Two of four."}, put("huge.pdf", PDF(7, 1, 12_000_001)), put("a.pdf", PDF(8, 1, 7_000_000)), put("b.pdf", PDF(9, 1, 7_000_000)), put("c.pdf", PDF(10, 1, 1_000_000)))
	if len(got) != 2 || !strings.Contains(files[0].Why, "up to 12.0 MB") || files[1].Why != "" || !strings.Contains(files[2].Why, "together") || files[3].Why != "" {
		Wrong("of too much in one message the model got %d, and a client reads %+v", len(got), files)
	}
	for n := range 5 {
		mine := PDF(uint64(20+n), 1, 5_000_000)
		text, got, _, _ = says(id, at, Turn{Text: fmt.Sprintf("Number %d.", n)}, put(fmt.Sprintf("part %d.pdf", n), mine), put("large.png", draw(uint64(n), 700, 500, true)))
		size := 0
		for _, p := range got {
			size += len(p)
		}
		if len(got) == 0 || got[len(got)-1] != string(mine) || size > 12_000_000 {
			Wrong("after %d large PDFs the model has %d, with %d bytes", n+1, len(got), size)
		}
	}
	has("much", text, `the PDF "a.pdf" was here. It has left the conversation`, filepath.Join(dir, "a.pdf"))
	w.End(syscall.SIGKILL)
	w.Start()
	if _, now, _, _ := says(id, at, Turn{Text: "The same."}); !slices.Equal(now, got) {
		Wrong("after a restart the model has %d PDFs and not %d", len(now), len(got))
	}
	fmt.Printf("  OpenRouter was paid for %d PDFs, and the last conversation has %d of 7\n", w.at.Read(false), len(got))
}
