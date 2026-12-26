package main

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
)

// picture is what the screen shows: 0xRRGGBB for each dot.
type picture struct {
	w, h int
	dots []uint32
}

// read takes a picture from the file in which Xvfb keeps its screen. Its format is that of
// xwd: a head of big-endian numbers, a list of colors, and the dots.
func read(file string) (*picture, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(b) < 100 {
		return nil, errors.New("the picture of the screen has no head")
	}
	head := func(i int) int { return int(binary.BigEndian.Uint32(b[4*i:])) }
	p := &picture{w: head(4), h: head(5)}
	from, line := head(0)+12*head(19), head(12)
	if head(11) != 32 || head(7) != 0 || line < 4*p.w || len(b) < from+line*p.h {
		return nil, errors.New("the picture of the screen has another format")
	}
	p.dots = make([]uint32, 0, p.w*p.h)
	for y := range p.h {
		for x := range p.w {
			p.dots = append(p.dots, binary.LittleEndian.Uint32(b[from+y*line+4*x:])&0xffffff)
		}
	}
	return p, nil
}

func (p *picture) save(file string, in image.Rectangle) error {
	img := image.NewRGBA(in)
	p.each(in, func(i int) {
		c := p.dots[i]
		img.SetRGBA(i%p.w, i/p.w, color.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255})
	})
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func (p *picture) each(in image.Rectangle, f func(i int)) {
	in = in.Intersect(image.Rect(0, 0, p.w, p.h))
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			f(y*p.w + x)
		}
	}
}

// apart is how much two colors differ, from 0 to 255.
func apart(a, b uint32) (most int) {
	for range 3 {
		d := int(a&255) - int(b&255)
		most = max(most, d, -d)
		a, b = a>>8, b>>8
	}
	return
}

// far says that two colors differ so much that nobody can miss it.
func far(a, b uint32) bool { return apart(a, b) > 24 }

// back is the color that a part of the picture has most.
func (p *picture) back(in image.Rectangle) (most uint32) {
	n := map[uint32]int{}
	p.each(in, func(i int) { n[p.dots[i]]++ })
	for c, k := range n {
		if k > n[most] || k == n[most] && c < most {
			most = c
		}
	}
	return
}

// ink is how many dots stand out from what is behind them: text, lines, buttons.
func (p *picture) ink(in image.Rectangle) (n int) {
	back := p.back(in)
	p.each(in, func(i int) {
		if far(p.dots[i], back) {
			n++
		}
	})
	return
}

// changed is how many dots differ from an earlier picture.
func (p *picture) changed(old *picture, in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if far(p.dots[i], old.dots[i]) {
			n++
		}
	})
	return
}

// accent is the color of the one button that matters most, in the usual theme: graphite in
// app/src/theme.rs.
const accent = 0x8fbbe0

// fill is the color of the other buttons, on a card of that theme.
const fill = 0x333437

// button finds the lowest main button in a part of the picture, by its color.
func (p *picture) button(in image.Rectangle) (image.Point, bool) {
	return p.lowest(in, 26, func(c uint32) bool { return !far(c, accent) })
}

// quiet finds the lowest of the other buttons. All of it is in view: it is 38 high, and what
// else has its color is less.
func (p *picture) quiet(in image.Rectangle) (image.Point, bool) {
	return p.lowest(in, 38, func(c uint32) bool { return apart(c, fill) < 3 })
}

// lowest finds the lowest area of a color that is as wide as a button and at least this high.
func (p *picture) lowest(in image.Rectangle, high int, has func(uint32) bool) (at image.Point, ok bool) {
	in = in.Intersect(image.Rect(0, 0, p.w, p.h))
	is := func(x, y int) bool { return image.Pt(x, y).In(in) && has(p.dots[y*p.w+x]) }
	for y := in.Max.Y - 1; y >= in.Min.Y; y-- {
		for x := in.Min.X; x < in.Max.X; x++ {
			from := x
			for is(x, y) {
				x++
			}
			// Its lowest line is a little shorter than the button, which has round corners.
			if x-from < 35 {
				continue
			}
			top := y
			for is(from, top-1) {
				top--
			}
			if y-top+1 >= high {
				return image.Pt((from+x)/2, (y+top)/2), true
			}
		}
	}
	return
}

func (p *picture) at(x, y int) uint32 { return p.dots[y*p.w+x] }

// sides is how far the panels reach into the window, from the left and from the right. In the
// usual theme they have no line at their edge, but another color than the middle. The place
// where this looks is below their lists.
func (p *picture) sides() (l, r int) {
	const y, panel = height - 180, 0x1f2023
	for l < p.w && p.at(l, y) == panel {
		l++
	}
	for r < width && p.at(width-1-r, y) == panel {
		r++
	}
	return
}

// accents is how many dots have the color of main buttons, which charts have too.
func (p *picture) accents(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if !far(p.dots[i], accent) {
			n++
		}
	})
	return
}

// reds is how many dots have the color of what went wrong, in the usual theme.
func (p *picture) reds(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if !far(p.dots[i], 0xec9184) {
			n++
		}
	})
	return
}
