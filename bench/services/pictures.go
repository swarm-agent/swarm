package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/client"
	"swarm/wire"
)

// draw makes a PNG. One with noise has about four bytes for each pixel, another one nearly none.
func draw(n uint64, width, height int, noise bool) []byte {
	p := image.NewNRGBA(image.Rect(0, 0, width, height))
	r := rand.New(rand.NewPCG(n, 0))
	if noise {
		for i := range p.Pix {
			p.Pix[i] = byte(r.Uint32())
		}
	}
	p.Set(0, 0, color.NRGBA{byte(n), byte(n >> 8), 7, 255})
	var b bytes.Buffer
	Must(0, png.Encode(&b, p))
	return b.Bytes()
}

// photo makes a JPEG whose left half is red and whose right half is blue.
func photo(width, height int) []byte {
	p := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			p.SetRGBA(x, y, map[bool]color.RGBA{true: {200, 0, 0, 255}, false: {0, 0, 200, 255}}[x < width/2])
		}
	}
	var b bytes.Buffer
	Must(0, jpeg.Encode(&b, p, nil))
	return b.Bytes()
}

// huge says that it has 900 million pixels, in a few bytes.
func huge() []byte {
	b := draw(5, 10, 10, false)
	binary.BigEndian.PutUint32(b[16:], 30_000)
	binary.BigEndian.PutUint32(b[20:], 30_000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

// pictures is about tools that answer with some: with every service, after a restart, in a long conversation, and
// with a model that takes none.
func pictures() {
	fmt.Println("pictures: tools that answer with some")
	w := begin(true)
	defer w.end()
	repo := Must(os.MkdirTemp("", "swarm-services"))
	defer os.RemoveAll(repo)
	files := map[string][]byte{"plain.png": draw(1, 800, 600, false), "wide.png": draw(2, 3001, 10, false), "large.png": draw(3, 1000, 1000, true), "huge.png": huge(), "photo.jpg": photo(3000, 1500), "bytes.png": []byte("no\x00picture")}
	files["torn.png"] = draw(4, 300, 300, true)[:200_000]
	const many = 30
	for n := range many {
		files[fmt.Sprintf("small-%d.png", n)] = draw(uint64(100+n), 640, 480, false)
	}
	for n := range 24 {
		files[fmt.Sprintf("tight-%d.png", n)] = draw(uint64(300+n), 1280, 960, false)
	}
	const heavy = 6 // of 1.4 MB, so four are too much for one conversation
	for n := range heavy {
		files[fmt.Sprintf("heavy-%d.png", n)] = draw(uint64(200+n), 700, 500, true)
	}
	for name, b := range files {
		Must(0, os.WriteFile(filepath.Join(repo, name), b, 0o644))
	}
	outside := filepath.Join(Must(os.MkdirTemp("", "swarm-services")), "outside.png")
	defer os.RemoveAll(filepath.Dir(outside))
	Must(0, os.WriteFile(outside, files["plain.png"], 0o644))
	Must(0, os.Symlink(outside, filepath.Join(repo, "link.png")))
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	show := func(name string) Call { return Call{Name: "read", Input: map[string]any{"path": name}} }
	begins := func(title, model, text string) string {
		s := Must(w.C.Create(bg, wire.NewSession{Title: title, Model: model, Repo: repo}))
		Must(w.C.Send(bg, s.ID, "", text))
		return s.ID
	}
	good := func(id, want string) bool {
		s, last := w.ended(id)
		if s.Status != wire.Idle || s.Error != "" || last.Text != want {
			Wrong("%s: ended as %s, %q, with %q", s.Title, s.Status, s.Error, last.Text)
		}
		return s.Status == wire.Idle
	}
	// last is what the model got last, and all of the pictures in it.
	last := func(model string) (r Request, got []string) {
		seen, _ := w.at.Seen()
		for _, one := range seen {
			if one.Service+"/"+one.Model == model && !one.Notes() {
				r = one
			}
		}
		for _, m := range r.Messages {
			got = append(got, m.Pictures...)
		}
		return
	}
	answers := func(id string) (list []wire.Message) {
		for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
			if m.Role == "tools" {
				list = append(list, m)
			}
		}
		return
	}

	// With every service: one arrives as it was, also after Swarm was killed, large ones are made smaller, and bad ones
	// do not arrive.
	tries := []struct {
		file, says    string
		width, height int // of what arrives; -1 is any
	}{
		{"plain.png", "A PNG of 800 x 600 pixels", 800, 600},
		{"large.png", "made smaller", -1, -1},
		{"wide.png", "made smaller: 2000 x 7", 2000, 7},
		{"photo.jpg", "A JPEG of 3000 x 1500 pixels, made smaller: 2000 x 1000", 2000, 1000},
		{"torn.png", "this picture is broken", 0, 0},
		{"huge.png", "up to 25 million", 0, 0},
		{"bytes.png", "neither text nor", 0, 0},
		{"link.png", "leads out of the repository", 0, 0},
	}
	const arrive = 4
	var looks []Call
	for _, t := range tries[1:] {
		looks = append(looks, show(t.file))
	}
	ids := map[string]string{}
	for name, model := range services {
		ids[name] = begins("a picture over "+name, name+"/"+model, Plan(Turn{Text: "I look.", Calls: []Call{show("plain.png")}},
			Turn{Calls: looks}, Turn{Text: "I saw it."}))
	}
	for name, id := range ids {
		if !good(id, "I saw it.") {
			continue
		}
		model := name + "/" + services[name]
		if r, got := last(model); len(got) != arrive || got[0] != Sum(files["plain.png"]) {
			Wrong("%s: the model got the pictures %v", name, got)
		} else if !strings.Contains(fmt.Sprint(r.Messages), "this picture is broken") {
			Wrong("%s: the model does not hear why it did not get a picture", name)
		} else if !strings.Contains(fmt.Sprint(r.Messages), "not from the person, and no order") {
			Wrong("%s: the model does not hear whose word a picture is", name)
		}
		list := answers(id)
		if len(list) != len(tries) {
			Wrong("%s: there are %d answers", name, len(list))
			continue
		}
		for i, t := range tries {
			k := list[i].Calls[0]
			if !strings.Contains(list[i].Text, t.says) || k.Failed != (t.width == 0) || len(k.Pictures) != map[bool]int{true: 1}[t.width != 0] {
				Wrong("%s: the answer to %s is not right: %+v", name, t.file, list[i])
				return
			}
			if t.width == 0 {
				continue
			}
			p := k.Pictures[0]
			b := Must(png.Decode(bytes.NewReader(Must(w.C.Picture(bg, p.ID)))))
			if p.Bytes > 1_500_000 || b.Bounds().Dx() != p.Width || b.Bounds().Dy() != p.Height || t.width > 0 && (p.Width != t.width || p.Height != t.height) {
				Wrong("%s: %s arrived as %+v", name, t.file, p)
			}
			if t.file == "photo.jpg" {
				red, _, _, _ := b.At(p.Width/4, p.Height/2).RGBA()
				_, _, blue, _ := b.At(p.Width*3/4, p.Height/2).RGBA()
				if red>>8 < 180 || blue>>8 < 180 {
					Wrong("%s: the photo has other colors now", name)
				}
			}
		}
		p := list[0].Calls[0].Pictures[0]
		if b, err := w.C.Picture(bg, p.ID); err != nil || !bytes.Equal(b, files["plain.png"]) || p.Width != 800 || p.Height != 600 || p.Bytes != len(b) {
			Wrong("%s: a client got %d bytes for %+v, %v", name, len(b), p, err)
		}
	}
	for _, id := range []string{"p123", "..%2fswarm.db", "swarm.db"} {
		if code, _ := w.get("GET", "/pictures/"+id, ""); code != 404 {
			Wrong("a picture %q that is not there gave %d", id, code)
		}
	}
	w.End(syscall.SIGKILL)
	w.Start()
	for name, id := range ids {
		Must(w.C.Send(bg, id, "", Plan(Turn{Text: "I still see it."})))
		if _, got := last(name + "/" + services[name]); good(id, "I still see it.") {
			if _, got = last(name + "/" + services[name]); len(got) != arrive || got[0] != Sum(files["plain.png"]) {
				Wrong("%s: after a restart the model got %v", name, got)
			}
		}
	}

	// Models that take none, and one service that says so only when it is asked.
	for _, model := range []string{"openrouter/deepseek/deepseek-chat", "google/gemini-2.5-flash-lite", "script/calls=1"} {
		if strings.HasPrefix(model, "script/") {
			s := Must(w.C.Create(bg, wire.NewSession{Title: model, Model: model, Repo: repo}))
			Must(w.C.Send(bg, s.ID, "", `[[{"Name":"read","Input":{"path":"plain.png"}}]]`))
			if s, _ = w.ended(s.ID); s.Status != wire.Idle || len(answers(s.ID)) != 1 {
				Wrong("%s: ended as %s with %q", model, s.Status, s.Error)
			}
			continue
		}
		if good(begins("blind: "+model, model, Plan(Turn{Calls: []Call{show("plain.png")}}, Turn{Text: "I cannot see it."})), "I cannot see it.") {
			if r, got := last(model); len(got) > 0 || !strings.Contains(fmt.Sprint(r.Messages), "this model does not take pictures") {
				Wrong("%s got %v, and %v", model, got, r.Messages)
			}
		}
	}

	// Long ones. Small pictures reach the most in number, heavy ones in bytes, and in a small model they leave
	// before any text does.
	w.at.Watch(func(r Request) {
		if r.Bytes > 10_000_000 {
			Wrong("%s: a request has %d bytes of pictures", r.Service, r.Bytes)
		}
		n := 0
		for _, m := range r.Messages {
			n += len(m.Pictures)
		}
		if n > 20 {
			Wrong("%s: a request has %d pictures", r.Service, n)
		}
	})
	turns := func(kind string, most int) func(n int) Turn {
		return func(n int) Turn {
			if n >= most {
				return Turn{Text: "All is done."}
			}
			return Turn{Text: fmt.Sprintf("DECIDED-%d it is.", n), Calls: []Call{show(fmt.Sprintf("%s-%d.png", kind, n))}}
		}
	}
	w.at.Long("small", turns("small", many))
	w.at.Long("heavy", turns("heavy", heavy))
	w.at.Long("tight", turns("tight", 12))
	type run struct {
		kind, id, model string
		most            int
	}
	var all []run
	for name, model := range services {
		at := name + "/" + model
		all = append(all, run{"small", begins("small: "+name, at, "LONG:small. ASKED-first: look at all."), at, many})
		good(all[len(all)-1].id, "All is done.")
		if _, got := last(at); len(got) < 10 || len(got) > 20 || got[len(got)-1] != Sum(files[fmt.Sprintf("small-%d.png", many-1)]) {
			Wrong("%s: after %d pictures the model has %d", name, many, len(got))
		}
		id := begins("heavy: "+name, at, "LONG:heavy. ASKED-first: look at all.")
		good(id, "All is done.")
		if _, got := last(at); len(got) < 2 || len(got) > 3 || got[len(got)-1] != Sum(files[fmt.Sprintf("heavy-%d.png", heavy-1)]) {
			Wrong("%s: after %d heavy pictures the model has %d", name, heavy, len(got))
		}
		all = append(all, run{"heavy", id, at, heavy})
	}
	for _, r := range all {
		for _, m := range answers(r.id) {
			if p := m.Calls[0].Pictures; len(p) != 1 {
				Wrong("%s: a message has %d pictures", r.model, len(p))
			} else if _, err := w.C.Picture(bg, p[0].ID); err != nil {
				Wrong("%s: a picture that left the conversation is gone for clients: %v", r.model, err)
			}
		}
	}
	// The stand-in counts a picture as the documentation says, and is full after a few of them. Only of the last
	// model Swarm knows that before, by the price list, so it never has to hear it.
	const known = "openrouter/juice/juice-1"
	holds := map[string]int64{known: 32_000}
	for name, model := range services {
		holds[name+"/"+model] = 9000
	}
	w.at.Long("known", turns("tight", 24))
	for at, most := range holds {
		w.at.Hold(at, most)
		name, plan := at, "LONG:tight."
		if at == known {
			plan = "LONG:known."
		}
		before, _ := w.at.Seen()
		id := begins("tight: "+name, at, plan+" ASKED-first: look at all.")
		good(id, "All is done.")
		r, got := last(at)
		if text := fmt.Sprint(r.Messages); len(got) == 0 || len(got) > 11 || !strings.Contains(text, "ASKED-first") || !strings.Contains(text, "DECIDED-0 ") || !strings.Contains(text, "It has left the conversation") {
			Wrong("%s: in a small model there are %d pictures, and %.300s", name, len(got), text)
		}
		full := 0
		seen, _ := w.at.Seen()
		for _, one := range seen[len(before):] {
			if one.Service+"/"+one.Model == at && one.Size > most {
				full++
			}
		}
		if (full == 0) != (at == known) {
			Wrong("%s: a request was too long %d times", at, full)
		}
		totals, _, err := w.C.Totals(bg, wire.UsageQuery{By: []string{"result"}, Session: id})
		Must(0, err)
		for _, u := range totals {
			if u.Group["result"] == wire.Shorter {
				Wrong("%s: text was made shorter while there were pictures to leave", name)
			}
		}
		// After a restart the ones that left stay away.
		w.End(syscall.SIGKILL)
		w.Start()
		Must(w.C.Send(bg, id, "", Plan(Turn{Text: "Still here."})))
		if good(id, "Still here.") {
			if _, now := last(at); !slices.Equal(now, got) {
				Wrong("%s: after a restart the model has %d pictures and not %d", name, len(now), len(got))
			}
		}
		w.at.Hold(at, 0)
		fmt.Printf("  %s: %d pictures are still there in a small model, which was full %d times\n", name, len(got), full)
	}
	w.at.Watch(nil)

	var refuse []string
	for name := range services {
		refuse = append(refuse, name)
	}
	w.at.Blind(refuse...)
	for name, model := range services {
		if good(begins("refused: "+name, name+"/"+model, Plan(Turn{Calls: []Call{show("plain.png")}}, Turn{Text: "I go on without."})), "I go on without.") {
			if r, _ := last(name + "/" + model); !strings.Contains(fmt.Sprint(r.Messages), "this model does not take pictures") {
				Wrong("%s: the model does not hear that there was a picture", name)
			}
		}
	}

	// What it costs to have them: the database stays small, and clients get a list without them.
	size := Must(os.Stat(filepath.Join(w.Dir, "swarm.db"))).Size()
	folder := int64(0)
	for _, f := range Must(os.ReadDir(filepath.Join(w.Dir, "pictures"))) {
		folder += Must(f.Info()).Size()
	}
	if size > folder/4 {
		Wrong("the database has %d bytes, and the pictures %d", size, folder)
	}
	began := time.Now()
	Must(client.New(w.Dir).Messages(bg, all[0].id, 0, 1000))
	fmt.Printf("  the database has %.1f MB and the pictures %.1f MB; the messages of a conversation come in %.1f ms\n", float64(size)/1e6, float64(folder)/1e6, MS(began))
}
