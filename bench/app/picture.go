package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"os"
	"time"
)

// picture is what the screen shows: 0xRRGGBB for each dot.
type picture struct {
	w, h int
	dots []uint32
}

// connect is a program on the X server with this number, and what that says about its screen: its window, and its size.
func connect(number string) (c net.Conn, screen []byte, err error) {
	if c, err = net.Dial("unix", "/tmp/.X11-unix/X"+number); err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			c.Close()
		}
	}()
	c.SetDeadline(time.Now().Add(patience))
	order := binary.LittleEndian
	hello := make([]byte, 12) // the order of the bytes, version 11.0, no key
	hello[0], hello[2] = 'l', 11
	if _, err = c.Write(hello); err != nil {
		return
	}
	head := make([]byte, 8)
	if _, err = io.ReadFull(c, head); err != nil {
		return
	}
	about := make([]byte, 4*int(order.Uint16(head[6:])))
	if _, err = io.ReadFull(c, about); err != nil {
		return
	}
	if head[0] != 1 || len(about) < 32 {
		return c, nil, fmt.Errorf("the X server does not let this in: %q", about)
	}
	// The first screen comes after the maker's name and the formats.
	from := 32 + (int(order.Uint16(about[16:]))+3)/4*4 + 8*int(about[21])
	if len(about) < from+24 {
		return c, nil, errors.New("the X server says nothing about its screen")
	}
	// What this program makes has numbers from here on.
	return c, append(about[from:from+24:from+24], about[4:8]...), nil
}

// read asks the X server with this number for a picture of its screen. It does one thing after the other, so
// nobody draws meanwhile. The file of -fbdir can be half old and half new.
func read(number string) (*picture, error) {
	c, screen, err := connect(number)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	order := binary.LittleEndian
	p := &picture{w: int(order.Uint16(screen[20:])), h: int(order.Uint16(screen[22:]))}
	ask := []byte{73, 2, 5, 0} // GetImage, dot by dot, 5 words long
	ask = append(ask, screen[:4]...)
	ask = append(ask, 0, 0, 0, 0) // from the corner
	ask = append(ask, screen[20:24]...)
	ask = append(ask, 255, 255, 255, 255) // all of each color
	if _, err := c.Write(ask); err != nil {
		return nil, err
	}
	answer := make([]byte, 32)
	for answer[0] != 1 { // the server also tells everybody when the keys change
		if _, err := io.ReadFull(c, answer); err != nil {
			return nil, err
		}
		if answer[0] == 0 {
			return nil, fmt.Errorf("the X server gives no picture: error %d", answer[1])
		}
	}
	if int(order.Uint32(answer[4:])) != p.w*p.h { // 4 bytes for each dot
		return nil, errors.New("the picture of the screen has another format")
	}
	b := make([]byte, 4*p.w*p.h)
	if _, err := io.ReadFull(c, b); err != nil {
		return nil, err
	}
	p.dots = make([]uint32, p.w*p.h)
	for i := range p.dots {
		p.dots[i] = order.Uint32(b[4*i:]) & 0xffffff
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

// highestFill finds the highest button that is not the main one and at least this high: 38, or 28 for the small ones that choose something.
func (p *picture) highestFill(in image.Rectangle, high int) (at image.Point, ok bool) {
	for {
		now, more := p.lowest(in, high, func(c uint32) bool { return apart(c, fill) < 3 })
		if !more {
			return
		}
		at, ok = now, true
		in.Max.Y = at.Y - high/2 // what is above it
	}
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

// field finds the highest box to write a line in, by the color of a card: it is much wider than high, and a card is higher.
func (p *picture) field(in image.Rectangle) (image.Point, bool) {
	in = in.Intersect(image.Rect(0, 0, p.w, p.h))
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			from, low := x, y
			for x < in.Max.X && p.at(x, y) == card {
				x++
			}
			if x-from < 180 {
				continue
			}
			for low < in.Max.Y && p.at(from, low) == card { // in front of the words
				low++
			}
			if low-y >= 26 && low-y <= 44 {
				return image.Pt((from+x)/2, (y+low)/2), true
			}
		}
	}
	return image.Point{}, false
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
