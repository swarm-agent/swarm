package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/wire"
)

// What voice mode looks like, from app/src/spoken.rs and app/src/theme.rs: the words, the sound of the talk below
// them, and the dot at its end, which has the color of whoever has the turn.
const (
	personDot = 0xb2d3f6
	swarmDot  = 0xfcd2af
	lastLine  = 206 // from the lower edge
	soundLine = 116
)

// tones are the colors of a theme: what is behind the words, the person's words and Swarm's, and the text.
var tones = map[string][4]uint32{
	"graphite": {0x18191b, 0xa9cdec, 0xf7cdb2, 0xececee},
	"ink":      {0x000000, 0xa9cdec, 0xf7cdb2, 0xe8e8e8},
	"dusk":     {0x171927, 0xa9cdec, 0xf7cdb2, 0xe7e9f3},
	"paper":    {0xffffff, 0x1c5a96, 0x9a4413, 0x141414},
	"sand":     {0xfbf8f2, 0x1c568c, 0x94400f, 0x2a251f},
}

// isTalk says whether the words are there and not the box to write in.
func (p *picture) isTalk(bar image.Rectangle) bool {
	return p.at(bar.Min.X+4, bar.Max.Y-40) != card && p.at(bar.Max.X-5, bar.Max.Y-40) != card
}

// dot is the color in the middle of the dot.
func (p *picture) dot(view image.Rectangle) uint32 {
	wide := float64(view.Dx() - left.Dx() - right.Dx())
	return p.at(left.Dx()+int(math.Round(wide*0.84))+16, view.Max.Y-soundLine)
}

func (p *person) isThread() {
	p.until("the thread is not there again after voice mode", func() bool {
		s, bar := p.look(), p.composer()
		return s.at(bar.Min.X+4, bar.Max.Y-40) == card && s.at(bar.Max.X-5, bar.Max.Y-40) == card
	})
}

// word is one of those on the screen.
type word struct {
	at   image.Rectangle
	lit  bool
	inks []int // how far each letter, or some that touch, is from what is behind it
}

// half says whether some letters are far paler than others. An edge that is not sharp takes a little.
func (w word) half() bool { return float64(slices.Min(w.inks)) < 0.6*float64(slices.Max(w.inks)) }

func mixed(a, b uint32, k float64) (c uint32) {
	for i := 0; i < 24; i += 8 {
		x, y := float64(a>>i&255), float64(b>>i&255)
		c |= uint32(math.Round(x+(y-x)*k)) << i
	}
	return
}

// letters is the size of the words, in a window so wide.
func letters(wide int) float64 { return math.Round(min(50, max(26, float64(wide)*0.036))) }

// wordsAt finds the words, line by line. A lit one has the full color.
func (p *person) wordsAt(s *picture, tone [4]uint32, color uint32) (list []word) {
	size := letters(p.view.Dx())
	high := size * 1.16
	for line := 4; line >= 1; line-- {
		from := float64(p.view.Max.Y-lastLine) - high*float64(line)
		y0, y1 := int(from), int(from+high)
		var now *word
		gap := 0
		for x := left.Dx() + 5; x < p.view.Dx()-right.Dx()-5; x++ {
			ink, lit, most := false, false, 0
			for y := y0; y < y1; y++ {
				c := s.at(x, y)
				most = max(most, apart(c, tone[0]))
				ink = most > 40
				lit = lit || apart(c, color) < 12
			}
			if !ink {
				gap++
				continue
			}
			if now == nil || float64(gap) > size*0.13 {
				list = append(list, word{at: image.Rect(x, y0, x, y1)})
				now = &list[len(list)-1]
				gap = 1
			}
			if gap > 0 {
				now.inks = append(now.inks, 0)
			}
			last := &now.inks[len(now.inks)-1]
			*last = max(*last, most)
			gap, now.at.Max.X, now.lit = 0, x+1, now.lit || lit
		}
	}
	return
}

// slides says whether the lines are on their way to other places, as they are for a moment when one more comes. Then what
// wordsAt takes for a line has parts of two. Where they rest, nothing is on the edge between two.
func (p *person) slides(s *picture, tone [4]uint32) bool {
	high := letters(p.view.Dx()) * 1.16
	for line := range 5 {
		y := int(float64(p.view.Max.Y-lastLine) - high*float64(line))
		for x := left.Dx() + 5; x < p.view.Dx()-right.Dx()-5; x++ {
			if apart(s.at(x, y), tone[0]) > 40 {
				return true
			}
		}
	}
	return false
}

// uses is how much of one core the app takes for a while, in percent.
func (p *person) uses(long time.Duration) float64 {
	ticks := func() (n float64) {
		b := string(need(os.ReadFile(fmt.Sprintf("/proc/%d/stat", p.app.Process.Pid))))
		f := strings.Fields(b[strings.LastIndex(b, ")")+1:])
		for _, x := range f[11:13] {
			var v float64
			fmt.Sscan(x, &v)
			n += v
		}
		return
	}
	was, at := ticks(), time.Now()
	time.Sleep(long)
	return (ticks() - was) / time.Since(at).Seconds() // a tick is a hundredth of a second
}

const (
	question = "Can you have someone make the checkout faster?"
	shortly  = "Sure. One agent is on it, and a second one checks the result. I will tell you when they are done."
	drawl    = 7 // then a letter takes as long as with a real voice
)

// looksLikeWords is what voice mode looks like, and what of it moves when.
func (p *person) looksLikeWords() {
	need(p.C.SetKey(bg, voice, p.good))
	var hear, speak wire.VoiceSetting
	p.setting(wire.Hear, &hear)
	p.setting(wire.Speak, &speak)
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	asks := func(v standin.Voice) { v.Words = question; v.Drawl = drawl; p.hears(v) }
	answers := func(a wire.Agent) { p.set("orchestrator", a) }

	thinking := thinks(3 * time.Second)
	answers(thinking)
	p.key("ctrl+n")
	p.still()
	asks(standin.Voice{})
	p.click(p.voiceButton())
	p.listens()
	time.Sleep(time.Second)
	Number("voice mode listens to silence, % of a core", p.uses(5*time.Second), 0)
	p.modelPicture("words, silence")

	// The person's words come while they are said, the guess paler.
	bar := p.composer()
	tone := tones["graphite"]
	p.words <- 8
	guessed := false
	p.until("the words do not appear while they are said", func() bool {
		s := p.look()
		if !s.isTalk(bar) {
			return true // the old look has them in the box
		}
		list := p.wordsAt(s, tone, tone[1])
		guessed = guessed || len(list) > 0 && !list[len(list)-1].lit
		return guessed && len(list) == 8
	})
	p.modelPicture("words, the person speaks")
	p.until("no thread was begun", func() bool { return need(p.C.Status(bg)).Running > 0 })
	chat := p.sessions()[0].ID
	time.Sleep(600 * time.Millisecond)
	Number("voice mode thinks, % of a core", p.uses(2*time.Second), 0)
	p.modelPicture("words, thinking")
	if s := p.look(); s.isTalk(bar) {
		p.looksRight(s, "thinking", "graphite", mixed(tone[0], tone[1], 0.45))
	}
	p.hearsLong("the first answer", thoughtOut)
	p.listens()

	need(p.C.SetModel(bg, chat, plays(shortly)))
	asks(standin.Voice{})
	p.pauses()
	p.words <- 8
	p.said(chat, p.count(chat)-1)
	p.speaksNow()
	if p.look().isTalk(bar) {
		p.lightsUp()
	}
	p.listens()

	// A long answer moves on by whole lines, and what is heard stays in sight.
	need(p.C.SetModel(bg, chat, plays(strings.TrimSpace(strings.Repeat(endless, 14)))))
	p.pauses()
	n := p.count(chat)
	p.words <- 1
	p.said(chat, n)
	p.speaksNow()
	time.Sleep(time.Second)
	Number("voice mode speaks, % of a core", p.uses(5*time.Second), 0)
	if p.look().isTalk(bar) {
		p.staysInSight()
		p.hides()
	}
	p.key("space")
	p.listens()
	p.typesBetween(chat)
	p.themes(chat, asks)
	p.isNarrow(chat, asks)

	p.key("Escape")
	p.isThread()
	need(p.C.SetKey(bg, voice, ""))
	p.set(wire.Hear, hear)
	p.set(wire.Speak, speak)
}

// slow is what the loudspeaker said with a drawl.
func (p *person) slow() string {
	var b strings.Builder
	for i, r := range []rune(p.played.text()) {
		if i%drawl == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (p *person) hearsLong(what, text string) {
	p.until(what+" was not read aloud", func() bool { return strings.Contains(tight(p.slow()), tight(text)) })
}

// showsBoth looks for both voices in the sound: the person's blue at the left, and then Swarm's warm one.
func (p *person) showsBoth() {
	blue, warm := 0, 0 // the furthest to the right, and to the left
	s := p.look()
	s.each(image.Rect(left.Max.X+20, height-soundLine-46, left.Max.X+538, height-soundLine+46), func(i int) {
		r, b := int(s.dots[i]>>16), int(s.dots[i]&255)
		if b > r+50 {
			blue = max(blue, i%s.w)
		} else if r > b+50 && (warm == 0 || i%s.w < warm) {
			warm = i % s.w
		}
	})
	if blue == 0 || warm < blue {
		fail("the sound does not show who spoke when: blue up to %d, warm from %d", blue, warm)
	}
}

// lightsUp compares the words that are lit with what came out of the loudspeaker.
func (p *person) lightsUp() {
	tone := tones["graphite"]
	all := strings.Fields(shortly)
	begins := []int{} // letters of the loudspeaker before each word
	for i := range all {
		begins = append(begins, len(standin.Voice{Drawl: drawl}.Drawn(strings.Join(all[:i], " ")+" "[:min(i, 1)])))
	}
	var early, late float64 // in milliseconds
	var ahead, behind, seen int
	both, shaped := false, false
	p.until("the answer did not light up to its end", func() bool {
		before := p.played.taken()
		s := p.look()
		list := p.wordsAt(s, tone, tone[2])
		said := float64(before+p.played.taken()) / 2
		shaped = shaped || s.hasShape(p.view)
		if len(list) != len(all) {
			return seen > 20
		}
		if p.slides(s, tone) {
			return false
		}
		lit := 0
		for _, w := range list {
			if w.lit {
				lit++
			}
		}
		for i, w := range list {
			if w.lit != (i < lit) {
				fail("word %d of the answer is lit, and one before it is not", i+1)
			}
			if w.half() {
				fail("word %d of the answer is half lit: its letters are %v from what is behind them", i+1, w.inks)
			}
		}
		if lit == len(all)/4 && !both {
			both = true
			p.showsBoth()
			p.modelPicture("words, Swarm speaks")
		}
		seen++
		due := 0
		for due < len(all) && float64(begins[due]) <= said {
			due++
		}
		ahead, behind = max(ahead, lit-due), max(behind, due-lit)
		if lit > 0 { // the last lit one begins after what was said
			early = max(early, (float64(begins[lit-1])-said)*10)
		}
		if lit < len(all) {
			late = max(late, (said-float64(begins[lit]))*10)
		}
		return lit == len(all)
	})
	Number("a word lights up before it is heard, at most ms", early, 0)
	Number("and after it, at most ms", late, 0)
	Number("words ahead of the voice, at most", float64(ahead), 0)
	Number("words behind the voice, at most", float64(behind), 0)
	if seen < 20 || ahead > 1 || behind > 2 {
		fail("the words that are lit are up to %d ahead of the voice and %d behind it, in %d looks", ahead, behind, seen)
	}
	if !shaped {
		fail("the bars do not show loud and soft words of Swarm and a flat pause between them")
	}
}

// hasShape says whether the newest bars are Swarm's, and there are high ones, low ones and a pause between two.
func (p *picture) hasShape(view image.Rectangle) bool {
	line, end := view.Max.Y-soundLine, left.Dx()+int(float64(view.Dx()-left.Dx()-right.Dx())*0.84)
	var high, low, pause bool
	began, flat := false, 0 // dots since the last bar that is more than a point
	for x := end - 200; x < end; x++ {
		tall := 0
		for y := line - 46; y <= line+46; y++ {
			if c := p.at(x, y); int(c>>16&255) > int(c&255)+30 {
				tall++
			}
		}
		if tall <= 5 {
			flat++
			continue
		}
		pause = pause || began && flat >= 30 // five bars
		began, flat = true, 0
		high, low = high || tall > 45, low || tall > 8 && tall < 35
	}
	return high && low && pause
}

// staysInSight watches a long answer for a while.
func (p *person) staysInSight() {
	tone := tones["graphite"]
	top := p.view.Max.Y - lastLine - int(4*letters(p.view.Dx())*1.16) - 2
	moved, was := 0, ""
	above := 0 // looks in which a line was above the four: one that goes is still there for a moment
	for end := time.Now().Add(9 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		s := p.look()
		if n := s.ink(image.Rect(left.Max.X+5, 60, right.Min.X-5, top)); n == 0 {
			above = 0
		} else if above++; above > 4 {
			fail("a long answer is higher than 4 lines: %d dots", n)
		}
		list := p.wordsAt(s, tone, tone[2])
		if len(list) < 8 {
			fail("only %d words of a long answer are there", len(list))
		}
		if !slices.ContainsFunc(list, func(w word) bool { return w.lit }) || list[len(list)-1].lit {
			fail("the word that is heard is not in sight, or nothing after it")
		}
		now := fmt.Sprint(list[0].at.Dx(), list[1].at.Dx(), list[2].at.Dx())
		if was != "" && now != was {
			moved++
		}
		was = now
	}
	if moved == 0 {
		fail("a long answer does not move on")
	}
	p.modelPicture("words, a long answer")
}

// hides takes the window off the screen for a while, as minimizing does: then the app draws nothing.
func (p *person) hides() {
	id := strings.TrimSpace(string(need(p.command("xdotool", "getactivewindow").Output())))
	p.xdo("windowunmap", id)
	time.Sleep(500 * time.Millisecond)
	used := p.uses(2 * time.Second)
	Number("voice mode speaks in a hidden window, % of a core", used, 0)
	p.xdo("windowmap", id)
	p.speaksNow()
	if used > 20 {
		fail("the app draws in a window that nobody sees: %.0f %% of a core", used)
	}
	p.click(image.Pt(right.Min.X-20, 200)) // it has the keys again
}

// typesBetween begins to write while something was heard.
func (p *person) typesBetween(chat string) {
	need(p.C.SetModel(bg, chat, thinks(2*time.Second)))
	p.hears(standin.Voice{Words: "buy the", Drawl: drawl, Rest: 5 * time.Second}) // so nothing is sent for 4 seconds
	p.pauses()
	n := p.count(chat)
	p.words <- 2
	time.Sleep(micLate + 700*time.Millisecond)
	was := p.composer()
	p.write(" tea")
	p.until("who writes does not get the box back", func() bool { return !p.look().isTalk(was) })
	p.still2("words, somebody writes")
	p.key("Return")
	if m := p.said(chat, n); m.Text != "buy the tea" {
		fail("what was heard and written arrived as %q", m.Text)
	}
	p.until("the words do not come back after Enter", func() bool {
		s := p.look()
		return s.isTalk(was) && len(p.wordsAt(s, tones["graphite"], 0)) == 3
	})
	p.hearsLong("the answer to that", thoughtOut)
	p.listens()
}

func (p *person) still2(name string) {
	time.Sleep(300 * time.Millisecond)
	p.modelPicture(name)
}

// looksRight measures the words of a picture: their place, their size and their color.
func (p *person) looksRight(s *picture, state, theme string, color uint32) {
	tone := tones[theme]
	list := p.wordsAt(s, tone, color)
	if len(list) == 0 {
		fail("%s, %s: there are no words", theme, state)
	}
	wide := float64(p.view.Dx() - left.Dx() - right.Dx())
	from := float64(left.Dx()) + min(90, max(22, wide*0.08))
	first := list[0].at.Min.X
	for _, w := range list {
		first = min(first, w.at.Min.X)
	}
	if d := float64(first) - from; d < -1 || d > 6 { // the first letter has a little room at its left
		fail("%s, %s: the words begin at %d, not at %.0f", theme, state, first, from)
	}
	if !slices.ContainsFunc(list, func(w word) bool { return w.lit }) {
		fail("%s, %s: no word has the color %06x", theme, state, color)
	}
	// The newest sound is right before the dot, and all of it in the middle of its line.
	line := p.view.Max.Y - soundLine
	x := left.Dx() + int(wide*0.84)
	high := 46
	if wide < 300 {
		high = 36 // the hints are close below
	}
	bars := image.Rect(x-120, line-high, x, line+high)
	top, low := bars.Max.Y, bars.Min.Y
	s.each(bars, func(i int) {
		if apart(s.dots[i], tone[0]) > 24 {
			top, low = min(top, i/s.w), max(low, i/s.w)
		}
	})
	if low <= top || math.Abs(float64(top+low)/2-float64(line)) > 1.5 {
		fail("%s, %s: the sound is from %d to %d, not around %d", theme, state, top, low, line)
	}
	if s.ink(image.Rect(left.Max.X+20, p.view.Max.Y-44, right.Min.X-20, p.view.Max.Y-18)) < 200 {
		fail("%s, %s: nothing says what one can do", theme, state)
	}
}

// themes looks at each state in each of the themes.
func (p *person) themes(chat string, asks func(standin.Voice)) {
	bar := p.composer()
	for i, theme := range []string{"ink", "dusk", "paper", "sand", "graphite"} {
		p.key("Escape")
		time.Sleep(500 * time.Millisecond) // the box has another color in each
		p.click(toSettings)
		p.still()
		at := []int{564, 708, 852, 996, 420}[i]
		p.click(image.Pt(at, graphite.Y))
		p.until("the theme is not "+theme, func() bool { return p.looks().Theme == theme })
		p.key("Escape")
		time.Sleep(400 * time.Millisecond)
		need(p.C.SetModel(bg, chat, thinksOf(shortly)))
		asks(standin.Voice{})
		tone := tones[theme]
		p.click(p.voiceButton())
		p.until(theme+": the talk is not there", func() bool {
			s := p.look()
			return s.at(bar.Min.X+4, bar.Max.Y-40) == tone[0] && s.ink(image.Rect(left.Max.X+20, height-44, right.Min.X-20, height-18)) > 200
		})
		time.Sleep(time.Second)
		n := p.count(chat)
		p.played.clear() // it says the same as before, and until its end Escape only cuts it off
		p.words <- 8
		time.Sleep(micLate + 1650*time.Millisecond) // all are there, and not sent yet
		p.modelPicture("words " + theme + ", listening")
		p.looksRight(p.look(), "listening", theme, mixed(tone[0], tone[1], 0.6)) // still a guess
		p.said(chat, n)
		time.Sleep(700 * time.Millisecond)
		p.modelPicture("words " + theme + ", thinking")
		p.looksRight(p.look(), "thinking", theme, mixed(tone[0], tone[1], 0.45))
		p.until(theme+": Swarm's words do not light up", func() bool {
			list := p.wordsAt(p.look(), tone, tone[2])
			lit := 0
			for _, w := range list {
				if w.lit {
					lit++
				}
			}
			return lit > 6 && lit < len(list)
		})
		p.modelPicture("words " + theme + ", speaking")
		s := p.look()
		p.looksRight(s, "speaking", theme, tone[2])
		p.looksRight(s, "speaking, not heard yet", theme, mixed(tone[0], tone[3], 0.32))
		// Something else that is read aloud, or a microphone elsewhere, makes it pause. So does a service that breaks.
		p.hearsLong(theme+": the answer", shortly)
		time.Sleep(time.Second)
	}
	p.listens()
}

// thinksOf is a model that thinks for a moment and then says this.
func thinksOf(says string) wire.Agent {
	a := plays(says)
	a.Model += "&wait=2000"
	return a
}

// isNarrow is a window 760 wide with both sides open.
func (p *person) isNarrow(chat string, asks func(standin.Voice)) {
	p.key("Escape")
	p.isThread()
	p.tile(760)
	asks(standin.Voice{})
	bar := p.composer()
	p.modelPicture("words 760 wide, before")
	p.click(image.Pt(bar.Max.X-23, bar.Min.Y+5)) // beside the text there, which takes two lines
	p.listens()
	n := p.count(chat)
	p.words <- 8
	time.Sleep(micLate + 1650*time.Millisecond) // all are there, and not sent yet
	p.modelPicture("words 760 wide, listening")
	p.looksRight(p.look(), "760 wide", "graphite", mixed(tones["graphite"][0], tones["graphite"][1], 0.6))
	p.said(chat, n)
	p.speaksNow()
	time.Sleep(1500 * time.Millisecond)
	p.modelPicture("words 760 wide, speaking")
	p.looksRight(p.look(), "760 wide, speaking", "graphite", tones["graphite"][2])
	p.key("space")
	p.listens()
	p.key("Escape")
	p.isThread()
	p.arrange("gaps right current set 0, floating enable, resize set 1180 800, move position 0 0", width, height)
	p.click(p.voiceButton())
	p.listens()
}
