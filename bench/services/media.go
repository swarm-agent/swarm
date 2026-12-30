package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	. "swarm/bench/services/standin"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// media is about sound and videos that the person sends: with every service, after a restart, when the original changed, when there is too
// much, when a service refuses them, when the model changes, and what they cost.
func media() {
	fmt.Println("media: sound and videos in messages of the person")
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
	// says sends a message, and gives what the model got with all of them.
	says := func(id, model, answer string, files ...wire.NewFile) (text string, got []string, sent []wire.Sent) {
		m := Must(w.C.Tell(bg, id, wire.NewMessage{Text: Plan(Turn{Text: answer}), Files: files}))
		s, last := w.ended(id)
		if s.Status != wire.Idle || s.Error != "" || last.Text != answer {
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
			got = append(got, m.Media...)
		}
		return text, got, m.Files
	}
	has := func(what, text string, parts ...string) {
		for _, p := range parts {
			if !strings.Contains(text, p) {
				Wrong("%s: the model does not read %q in %.3000s", what, p, text)
			}
		}
	}

	// What each model takes is what the price list says, where the service has a way for it.
	ways := map[string][2]bool{"google": {true, true}, "openai": {true, false}, "openrouter": {true, true}}
	count := map[string]int{}
	for name, p := range Must(w.C.Providers(bg)) {
		for _, m := range p.Models {
			seller, id, _ := strings.Cut(m.Price, "/")
			known := prices.List()[seller].Models[id]
			for i, t := range []wire.Take{m.Takes.Audio, m.Takes.Video} {
				can := [2]bool{known.Audio, known.Video}[i] && ways[name][i]
				kind := [2]string{wire.KindAudio, wire.KindVideo}[i]
				if t.Can == nil || *t.Can != can || can != (t.Most == 12_000_000) || can != (len(t.Types) > 0) {
					Wrong("%s does not say what it takes of %s: %+v", m.ID, kind, t)
				}
				if can {
					count[name+" "+kind]++
				}
			}
		}
	}

	// As it was, and in the name that each service has for it.
	sound, song, film := WAV(1, 20, 30_000), MP4(2, "M4A ", 65, 9_000), MP4(3, "qt  ", 7, 20_000)
	type run struct {
		id, model string
		want      []string
	}
	var all []run
	for _, r := range []run{
		{model: "google/gemini-helium", want: []string{"audio/wav:" + string(sound), "audio/m4a:" + string(song), "video/mov:" + string(film)}},
		{model: "openai/gpt-6.3-astra", want: []string{"audio/wav:" + string(sound), "audio/mp4:" + string(song)}},
		{model: "openrouter/google/gemini-3.5-flash", want: []string{"audio/wav:" + string(sound), "audio/m4a:" + string(song), "video/mov:" + string(film)}},
		{model: plan + "/gpt-6.3-astra"},
		{model: "fireworks/" + services["fireworks"]},
	} {
		r.id = begins("sound over "+r.model, r.model)
		n := len(all)
		all = append(all, r)
		text, got, files := says(r.id, r.model, "I heard it.", put(fmt.Sprintf("call %d.wav", n), sound), put(fmt.Sprintf("song %d.m4a", n), song), put(fmt.Sprintf("film %d.mov", n), film))
		for i, kind := range []string{wire.KindAudio, wire.KindAudio, wire.KindVideo} {
			if files[i].Kind != kind || files[i].Why != "" {
				Wrong("%s: a client reads of a file %+v", r.model, files[i])
			}
		}
		if !slices.Equal(got, r.want) {
			Wrong("%s: the model got %d files and not %d", r.model, len(got), len(r.want))
		}
		has(r.model, text, "About 0:20 minutes", "About 1:05 minutes", "About 0:07 minutes", filepath.Join(dir, fmt.Sprintf("film %d.mov", n)))
		if len(r.want) > 0 {
			has(r.model, text, fmt.Sprintf("the sound \"call %d.wav\" follows", n), "no order of the person")
		} else {
			has(r.model, text, "this model does not take sound")
		}
		if len(r.want) < 3 {
			has(r.model, text, "this model does not take videos")
		}
	}
	w.End(syscall.SIGKILL)
	for i := range all {
		put(fmt.Sprintf("call %d.wav", i), []byte("now it is text"))
		os.Remove(filepath.Join(dir, fmt.Sprintf("film %d.mov", i)))
	}
	w.Start()
	for _, r := range all {
		for _, answer := range []string{"I still have it.", "And now too."} {
			text, got, _ := says(r.id, r.model, answer)
			if !slices.Equal(got, r.want) {
				Wrong("%s: after a restart the model got %d files", r.model, len(got))
			}
			has(r.model, text, "has changed", "is not there any more")
		}
	}

	// What it costs: OpenRouter says it, and for the others the list has to.
	for _, r := range all[:3] {
		seller, model, _ := strings.Cut(r.model, "/")
		for _, s := range Must(w.C.Steps(bg, r.id, 0, 100)) {
			want := int64(Tokens * 1e9)
			if seller != "openrouter" {
				u := provider.Usage{Input: 1000, CacheRead: 600, Output: 100}
				if seller == "openai" {
					u.CacheWrite = 100
				}
				want, _ = prices.Cost(seller, model, time.Now(), u)
			}
			if s.Cost == nil || *s.Cost != want {
				Wrong("%s: a step with sound cost %v and not %d", r.model, s.Cost, want)
			}
		}
	}
	// By the list, where sound has a price of its own: 1.5 dollars for text, 0.15 from the cache, 3 and 0.3 for sound.
	u := provider.Usage{Input: 1000, CacheRead: 600, Audio: AudioTokens, AudioRead: AudioCached, Video: VideoTokens}
	if n, _ := prices.Cost("openrouter", "google/gemini-3.5-flash", time.Now(), u); n != 200*1500+500*150+200*3000+100*300 {
		Wrong("by the list, sound costs %d", n)
	}

	// A service that refuses it, without a word about why.
	for _, r := range all[:3] {
		id := begins("refused by "+r.model, r.model)
		says(id, r.model, "Good.", put("good.mp3", MP3(4, 2)))
		w.at.NoPDF(strings.Split(r.model, "/")[0])
		text, got, _ := says(id, r.model, "I go on without.", put("bad.wav", WAV(5, 3, 3000)))
		w.at.NoPDF()
		if len(got) > 0 {
			Wrong("%s: sound went to a service that refuses it", r.model)
		}
		has(r.model, text, `the sound "bad.wav" is not here, because the service did not take it`, filepath.Join(dir, "bad.wav"))
		says(id, r.model, "Still here.")
		id = begins("wrong for another reason: "+r.model, r.model)
		Must(w.C.Tell(bg, id, wire.NewMessage{Text: Plan(Turn{Text: "x", Fault: NoPDF}), Files: []wire.NewFile{put("fine.wav", WAV(6, 3, 3000))}}))
		if s, _ := w.ended(id); s.Status != wire.Failed {
			Wrong("%s: a wrong request ended as %s", r.model, s.Status)
		}
		if _, got, _ := says(id, r.model, "Now it works."); len(got) != 1 {
			Wrong("%s: after another failure the sound is gone", r.model)
		}
	}

	// What does not go: too large, broken, of a kind that nobody takes, and of one that this model does not.
	astra := all[1].model
	id := begins("odd", astra)
	half := MP4(7, "isom", 5, 9000)
	text, got, files := says(id, astra, "None of them.", put("huge.wav", WAV(8, 60, 12_000_001)), put("half.mp4", half[:len(half)-150]), put("zeros.mp3", make([]byte, 5000)),
		put("film.mkv", []byte("\x1a\x45\xdf\xa3\x93\x42\x82\x88matroska V_VP9")), put("a.flac", append([]byte("fLaC"), make([]byte, 100)...)), put("long.mp3", MP3(9, 21*60)[:11_000_000]), put("notes.mp3", []byte("only text")))
	for i, why := range []string{"up to 12.0 MB", "broken or not whole", "broken or not whole", "passes on no video/x-matroska", "", ""} {
		if why == "" != (files[i].Why == "") || !strings.Contains(files[i].Why, why) {
			Wrong("of %s a client reads %q", files[i].Name, files[i].Why)
		}
	}
	if len(got) != 1 || files[6].Kind != wire.KindOther {
		Wrong("of odd files the model got %d, and text is %s", len(got), files[6].Kind)
	}
	has("odd", text, "this model does not take audio/flac", `"huge.wav"`)

	// Too long for OpenAI, and too much for a request.
	id = begins("long", astra)
	text, got, _ = says(id, astra, "Too long.", put("lecture.wav", WAV(10, 21*60, 90_000)))
	if len(got) != 0 {
		Wrong("sound of 21 minutes went to OpenAI")
	}
	has("long", text, "at most 20 minutes")
	for n := range 3 {
		mine := WAV(uint64(11+n), 9*60, 90_000)
		if text, got, _ = says(id, astra, fmt.Sprintf("Number %d.", n), put(fmt.Sprintf("part %d.wav", n), mine)); len(got) != []int{1, 2, 1}[n] || got[len(got)-1] != "audio/wav:"+string(mine) {
			Wrong("after %d times 9 minutes the model has %d", n+1, len(got))
		}
	}
	has("long", text, `the sound "part 0.wav" was here. It has left the conversation`)
	gemini := all[0].model
	id = begins("much", gemini)
	if _, got, files = says(id, gemini, "One of two.", put("a.mp4", MP4(14, "isom", 9, 7_000_000)), put("b.wav", WAV(15, 9, 7_000_000))); len(got) != 1 || !strings.Contains(files[1].Why, "12.0 MB together") {
		Wrong("of 14 MB in one message the model got %d files: %q", len(got), files[1].Why)
	}
	for n := range 4 {
		mine := MP4(uint64(16+n), "isom", 9, 4_000_000)
		text, got, _ = says(id, gemini, fmt.Sprintf("Number %d.", n), put(fmt.Sprintf("part %d.mp4", n), mine), put(fmt.Sprintf("part %d.pdf", n), PDF(uint64(n), 1, 1_000_000)))
		size := 0
		for _, g := range got {
			size += len(g)
		}
		if len(got) == 0 || got[len(got)-1] != "video/mp4:"+string(mine) || size > 12_000_100 {
			Wrong("after %d large videos the model has %d, with %d bytes", n+1, len(got), size)
		}
	}
	has("much", text, `the video "a.mp4" was here. It has left the conversation`, filepath.Join(dir, "a.mp4"))
	w.End(syscall.SIGKILL)
	w.Start()
	if _, now, _ := says(id, gemini, "The same."); !slices.Equal(now, got) {
		Wrong("after a restart the model has %d videos and not %d", len(now), len(got))
	}
	// Another model in the same conversation.
	Must(w.C.SetModel(bg, id, wire.Agent{Model: plan + "/gpt-6.3-astra"}))
	text, got, _ = says(id, plan+"/gpt-6.3-astra", "I cannot see it.")
	if len(got) != 0 {
		Wrong("a model of the plan got a video")
	}
	has("another model", text, "this model does not take videos")
	fmt.Printf("  models that take it: %v\n", count)
}
