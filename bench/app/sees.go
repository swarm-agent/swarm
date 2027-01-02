package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/prices"
	"swarm/wire"
)

const (
	whichNumbers = "Which number is in each file that I sent? Look at what you got with this message, use no tools, and answer with nothing but the numbers."

	digits  = 5  // of each number
	larger  = 8  // than the letters of the font
	letterX = 10 // of the font 7, and 3 more so that the digits stand apart
	letterY = 13 // of the font
)

// sendsFiles pastes a small picture and a small PDF into the box of the companion, as after a copy in a file manager. In each stands a
// number that is new in every run and nowhere else, so whoever says it has seen what is in the file. The model may use tools, but nothing
// except that message may show it one of the numbers or any picture: no answer of a tool, also none that failed, no news, and no thread, as
// Swarm tells the companion of those. All that it says after the question counts: each number has to be there, and no other one with as many
// digits. A kind that the model does not take is not sent, and the report says so.
func (p *person) sendsFiles() {
	takes, known := p.takes()
	type file struct{ kind, name, number string }
	var sent []file
	var paths []string
	for _, k := range []struct {
		kind, name string
		take       wire.Take
		listed     bool
		make       func(string) []byte
	}{
		{wire.KindPicture, "one.png", takes.Picture, known.Pictures, numberPicture},
		{wire.KindPDF, "two.pdf", takes.PDF, known.PDF || known.PDFText, Paper},
	} {
		if can := k.take.Can; can == nil || !*can {
			if can != nil && k.listed {
				fail("the price list says that %s takes a %s, and Swarm says that it does not", p.seller.cheap, k.kind)
			}
			why := "by the price list this model does not take it"
			if can == nil {
				why = "nobody knows whether this model takes it"
			}
			fmt.Printf("  %s: %s: NOT SENT and not seen by the model, because %s\n", p.seller.name, k.kind, why)
			continue
		}
		f := file{k.kind, k.name, fmt.Sprint(10_000 + need(rand.Int(rand.Reader, big.NewInt(90_000))).Int64())}
		path := filepath.Join(p.home, k.name)
		need(0, os.WriteFile(path, k.make(f.number), 0o600))
		sent, paths = append(sent, f), append(paths, path)
	}
	if len(sent) == 0 {
		return
	}

	p.until("the companion is not open", p.companionOpen)
	p.still()
	id := p.companionID()
	bar := p.abovePlan(p.composer())
	p.click(image.Pt(box.X, bar.Min.Y+28)) // the words, not the buttons below them
	above := func() bool { return p.look().at(bar.Min.X+4, bar.Min.Y-10) == card }
	if above() {
		fail("the box is high before there is a file")
	}
	copied := p.copiesFiles(paths)
	defer copied.Close()
	p.key("ctrl+v")
	p.until("the files that were pasted are not at the box", above)
	p.still()
	p.keep(p.all, "7 files at the box")
	p.write(whichNumbers)
	p.key("Return")

	// From the step on in which the model gets the message with the files. What it was still writing before is no answer to it.
	after := func() []wire.Message {
		all := need(p.C.Messages(bg, id, 0, 1000))
		i := slices.IndexFunc(all, func(m wire.Message) bool { return m.Role == "user" && m.Text == whichNumbers })
		if i < 0 {
			return nil
		}
		read := all[i].Step
		return slices.DeleteFunc(all, func(m wire.Message) bool { return m.Step < read })
	}
	p.untilSeller(oneAnswer, "the files got no answer", func() bool {
		return need(p.C.Session(bg, id)).Status == wire.Idle &&
			slices.ContainsFunc(after(), func(m wire.Message) bool { return m.Role == "assistant" && len(m.Calls) == 0 })
	})
	p.untilSeller(oneAnswer, "something still works after the answer", func() bool { return need(p.C.Status(bg)).Running == 0 })
	since := after()
	has := func(text string) bool {
		numbers := numbersIn(text)
		return slices.ContainsFunc(sent, func(f file) bool { return strings.Contains(text, f.number) || slices.Contains(numbers, f.number) })
	}
	var got []wire.Sent
	var used, shown []string
	said, cut := "", false
	for _, m := range since {
		got = append(got, m.Files...)
		if m.Role == "assistant" {
			said, cut = said+m.Text+"\n", m.Cut
			for _, c := range m.Calls {
				if !slices.Contains(used, c.Name) {
					used = append(used, c.Name)
				}
			}
			continue
		}
		by := m.Role
		pictures := 0
		for _, c := range m.Calls {
			by = c.Name
			pictures += len(c.Pictures)
		}
		if has(m.Text) || pictures > 0 {
			shown = append(shown, fmt.Sprintf("%s, with %d pictures and %.500q", by, pictures, m.Text))
		}
	}
	// At each step Swarm also tells the companion how its threads are, with titles, errors and questions. No message has that.
	for _, s := range p.sessions() {
		all := s.Title + "\n" + s.Error
		for _, m := range need(p.C.Messages(bg, s.ID, 0, 1000)) {
			all += "\n" + m.Text
			for _, c := range m.Calls {
				all += "\n" + string(c.Input)
			}
		}
		if has(all) {
			shown = append(shown, fmt.Sprintf("the %s %q, which has a number", s.Kind, s.Title))
		}
	}
	if !slices.EqualFunc(got, sent, func(g wire.Sent, f file) bool {
		return g.Kind == f.kind && g.Path == filepath.Join(p.home, f.name) && !g.Copy && g.Why == ""
	}) {
		fail("the files did not go along with the message as they were pasted: %+v", got)
	}
	if len(shown) > 0 {
		fail("not only the message could show the model a number or a picture, so nothing proves that it saw what is in the files: %s. It said %.300q", strings.Join(shown, "; "), said)
	}
	numbers, wrong := numbersIn(said), ""
	for _, n := range numbers {
		if len(n) == digits && !slices.ContainsFunc(sent, func(f file) bool { return f.number == n }) {
			wrong = fmt.Sprintf("the model said %s, which is in no file. It said %.300q", n, said)
			break
		}
	}
	tools := "no tool"
	if len(used) > 0 {
		tools = strings.Join(used, ", ") + ", and was shown no number and no picture by that"
	}
	who := "the model"
	if !p.seller.real {
		who = "the stand-in for the model"
	}
	var unseen []string
	for _, f := range sent {
		if !slices.Contains(numbers, f.number) {
			unseen = append(unseen, fmt.Sprintf("%s with %s in it", f.kind, f.number))
			continue
		}
		how := "seen by " + who + ", which used " + tools
		if f.kind == wire.KindPDF && !known.PDF {
			how = "its text was read by a service of " + p.seller.name + " for money, and " + who + " saw that and used " + tools
		}
		fmt.Printf("  %s: %s: %s\n", p.seller.name, f.kind, how)
	}
	if len(unseen) > 0 && wrong == "" {
		wrong = fmt.Sprintf("the model did not see the %s. It said %.300q", strings.Join(unseen, ", nor the "), said)
	}
	if wrong != "" && (cut || strings.TrimSpace(said) == "") { // that is no answer
		fail("%s", wrong)
	}
	if wrong != "" {
		p.slips("%s", wrong)
	}
	for _, s := range need(p.C.Steps(bg, id, 0, 100)) {
		if s.N < since[0].Step || s.N > since[len(since)-1].Step {
			continue
		}
		var cost int64
		if s.Cost != nil {
			cost = *s.Cost
		}
		fmt.Printf("  %s: the step with the files: %+v, %.4f dollars\n", p.seller.name, s.Tokens, float64(cost)/1e9)
	}
	p.spent()
}

var (
	listNumber  = regexp.MustCompile(`(?m)^\s*[12]\.`)
	spelled     = regexp.MustCompile(`\b[0-9](?: [0-9])+\b`)
	digitsOrNot = regexp.MustCompile(`[0-9]+|[^0-9]+`)
	thousands   = regexp.MustCompile(`^[.,'’ \x{a0}\x{2009}\x{202f}]$`)
	hangs       = regexp.MustCompile(`^[.,'’]$`)
)

// numbersIn gives the numbers that stand in an answer, each without its separators for thousands. One that hangs together with fewer or
// more digits than a whole number has, as in 29543.1, is left out. Single digits with a space between each, as in 2 9 5 4 3, are one number
// if there are as many as it has.
func numbersIn(said string) (whole []string) {
	said = spelled.ReplaceAllStringFunc(listNumber.ReplaceAllString(said, " "), func(single string) string {
		if n := strings.ReplaceAll(single, " ", ""); len(n) == digits {
			return n
		}
		return single
	})
	parts := digitsOrNot.FindAllString(" "+said+" ", -1) // every second one is a number
	var all, before []string                             // the numbers, and what stands before each
	for i := 1; i < len(parts); i += 2 {
		n, by := parts[i], parts[i+1]
		before = append(before, parts[i-1])
		for thousands.MatchString(by) && parts[i+1] == by && len(parts[i]) <= 3 && i+2 < len(parts) && len(parts[i+2]) == 3 {
			i += 2
			n += parts[i]
		}
		all = append(all, n)
	}
	for i, n := range all {
		if i > 0 && hangs.MatchString(before[i]) && len(all[i-1]) != digits ||
			i+1 < len(all) && hangs.MatchString(before[i+1]) && len(all[i+1]) != digits {
			continue
		}
		whole = append(whole, n)
	}
	return
}

// takes is what Swarm says that the chosen model gets itself, and what the price list has about it.
func (p *person) takes() (t wire.Takes, known wire.Priced) {
	for _, m := range need(p.C.Providers(bg))[p.seller.id].Models {
		if m.ID == p.seller.cheap || m.ID == p.seller.model() {
			if m.Takes == nil {
				fail("Swarm does not say which files %s takes", m.ID)
			}
			seller, id, _ := strings.Cut(m.Price, "/")
			return *m.Takes, prices.List()[seller].Models[id]
		}
	}
	fail("Swarm does not know the model %s", p.seller.cheap)
	return
}

// copiesFiles is a file manager in which somebody copied these files. It has the clipboard until it is closed.
func (p *person) copiesFiles(paths []string) net.Conn {
	c, screen, err := connect(p.screen)
	need(0, err)
	order := binary.LittleEndian
	id := order.Uint32(screen[24:])
	// Each request begins with its number, a byte, and how many words it has.
	ask := func(what, detail byte, words ...uint32) {
		b := order.AppendUint16([]byte{what, detail}, uint16(1+len(words)))
		for _, w := range words {
			b = order.AppendUint32(b, w)
		}
		need(c.Write(b))
	}
	padded := func(text string) (words []uint32) {
		b := append([]byte(text), make([]byte, (4-len(text)%4)%4)...)
		for ; len(b) > 0; b = b[4:] {
			words = append(words, order.Uint32(b))
		}
		return
	}
	answer := make([]byte, 32)
	atom := func(name string) uint32 { // InternAtom
		ask(16, 0, append([]uint32{uint32(len(name))}, padded(name)...)...)
		for answer[0] = 255; answer[0] != 1; {
			need(io.ReadFull(c, answer))
			if answer[0] == 0 {
				fail("the X server has no name for %s: error %d", name, answer[1])
			}
		}
		return order.Uint32(answer[8:])
	}
	clipboard, list := atom("CLIPBOARD"), atom("text/uri-list")
	text := ""
	for _, path := range paths {
		text += (&url.URL{Scheme: "file", Path: path}).String() + "\r\n"
	}
	ask(1, 0, id, order.Uint32(screen), 0, 1|1<<16, 0, 0, 0) // CreateWindow, which nobody sees
	ask(22, 0, id, clipboard, 0)                             // SetSelectionOwner
	atom("CLIPBOARD")                                        // its answer comes after all that was asked before
	c.SetDeadline(time.Time{})
	go func() {
		for event := make([]byte, 32); ; {
			if _, err := io.ReadFull(c, event); err != nil {
				return // it was closed
			}
			if event[0] != 30 { // SelectionRequest
				continue
			}
			var asks [6]uint32 // when, this window, who asks, the clipboard, as what, and where to
			for i := range asks {
				asks[i] = order.Uint32(event[4+4*i:])
			}
			to := asks[5]
			b := []byte{}
			if asks[4] != list {
				to = 0 // it has nothing else
			} else { // ChangeProperty
				words := append([]uint32{asks[2], to, list, 8, uint32(len(text))}, padded(text)...)
				b = order.AppendUint16([]byte{18, 0}, uint16(1+len(words)))
				for _, w := range words {
					b = order.AppendUint32(b, w)
				}
			}
			b = append(b, 25, 0, 11, 0) // SendEvent, with SelectionNotify
			for _, w := range []uint32{asks[2], 0, 31, asks[0], asks[2], asks[3], asks[4], to, 0, 0} {
				b = order.AppendUint32(b, w)
			}
			if _, err := c.Write(b); err != nil {
				return
			}
		}
	}()
	return c
}

// numberPicture shows a number in large black digits on white.
func numberPicture(number string) []byte {
	small := image.NewGray(image.Rect(0, 0, letterX*(len(number)+2), 2*letterY))
	draw.Draw(small, small.Rect, image.White, image.Point{}, draw.Src)
	for i, d := range number {
		(&font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(letterX*(i+1), letterY+4)}).DrawString(string(d))
	}
	img := image.NewGray(image.Rect(0, 0, small.Rect.Max.X*larger, small.Rect.Max.Y*larger))
	for i := range img.Pix {
		img.Pix[i] = small.GrayAt(i%img.Stride/larger, i/img.Stride/larger).Y
	}
	var b bytes.Buffer
	Must(0, png.Encode(&b, img))
	return b.Bytes()
}

// numberIn reads what numberPicture drew, digit by digit from its dots. It is empty if there is none.
func numberIn(picture []byte) (number string) {
	got, err := png.Decode(bytes.NewReader(picture))
	if err != nil {
		return ""
	}
	for place := range digits {
		at := image.Rect(letterX*(place+1)*larger, 0, letterX*(place+2)*larger, 2*letterY*larger)
		for _, d := range "0123456789" {
			if want := Must(png.Decode(bytes.NewReader(numberPicture(strings.Repeat(string(d), digits))))); want.Bounds() == got.Bounds() && same(got, want, at) {
				number += string(d)
			}
		}
	}
	return
}

func same(a, b image.Image, in image.Rectangle) bool {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if color.GrayModel.Convert(a.At(x, y)) != color.GrayModel.Convert(b.At(x, y)) {
				return false
			}
		}
	}
	return true
}

var onPaper = regexp.MustCompile(`\((\d+)\) Tj`)

// seesFiles is what the stand-in for a provider says to whichNumbers. It knows the numbers only from the files in the request.
func seesFiles(r standin.Request) (t standin.Turn, asked bool) {
	if len(r.Messages) == 0 {
		return
	}
	m := r.Messages[len(r.Messages)-1]
	if m.Role != "user" || !strings.Contains(m.Text, whichNumbers) {
		return
	}
	t.Text = "I see:"
	for _, sum := range m.Pictures {
		t.Text += " " + numberIn(standin.Picture(sum))
	}
	for _, pdf := range m.PDFs {
		if n := onPaper.FindStringSubmatch(pdf); n != nil {
			t.Text += " " + n[1]
		}
	}
	return t, true
}
