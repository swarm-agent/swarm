package tools

import (
	"encoding/binary"
	"errors"
	"image"
	"io"
	"iter"
	"strings"

	"golang.org/x/image/webp"
)

// FirstFrame is said of a picture that moves.
const FirstFrame = "animated, and this is only its first frame"

// still opens a picture, and of one that moves only the first frame. That can be a part of the whole, and then its bounds say which.
func still(file, kind string, whole image.Rectangle) (p image.Image, moves bool, err error) {
	if kind == "webp" {
		return webpStill(file, whole)
	}
	p, _, err = image.Decode(strings.NewReader(file))
	return p, kind == "gif" && gifMoves(file), err
}

// gifMoves looks for a second frame without opening any.
func gifMoves(file string) bool {
	at := 10 // the flags of the whole
	table := func() {
		if at < len(file) && file[at]&0x80 != 0 {
			at += 3 << (file[at]&7 + 1)
		}
	}
	table()
	at += 3
	for frames := 0; at < len(file); {
		switch file[at] {
		case 0x21: // an extension
			at += 2
		case 0x2c:
			if frames++; frames == 2 {
				return true
			}
			at += 9
			table()
			at += 2
		default:
			return false
		}
		for at < len(file) && file[at] != 0 { // its blocks
			at += 1 + int(file[at])
		}
		at++
	}
	return false
}

// webpStill does what x/image does not: it knows no frames, and no file that says it can be seen through and is not. So it gets
// one with only what belongs to the first frame.
func webpStill(file string, whole image.Rectangle) (p image.Image, moves bool, err error) {
	var from io.Reader = strings.NewReader(file)
	size, frames := whole, 0
	if file[12:16] == "VP8X" {
		all := file[12:]
		for id, data := range riffChunks(all) {
			if id != "ANMF" || len(data) < 16 {
				continue
			}
			if frames++; frames == 1 {
				x, y := 2*uint24(data), 2*uint24(data[3:])
				size = image.Rect(x, y, x+uint24(data[6:])+1, y+uint24(data[9:])+1)
				all = data[16:]
			}
		}
		if !size.In(whole) { // the limit on pixels was only held against the whole
			return nil, false, errors.New("webp: a frame is larger than the picture")
		}
		if from, err = webpOf(all, size); err != nil {
			return nil, false, err
		}
	}
	if p, err = webp.Decode(from); err != nil {
		return nil, false, err
	}
	switch m := p.(type) {
	case *image.YCbCr:
		widen(m)
		m.Rect = m.Rect.Add(size.Min)
	case *image.NYCbCrA:
		widen(&m.YCbCr)
		m.Rect = m.Rect.Add(size.Min)
	case *image.NRGBA:
		m.Rect = m.Rect.Add(size.Min)
	}
	return p, frames > 1, nil
}

// webpOf makes a file of the chunks of one frame.
func webpOf(chunks string, size image.Rectangle) (io.Reader, error) {
	var alpha, id, data string
	for i, d := range riffChunks(chunks) {
		if i == "ALPH" {
			alpha = d
		} else if i == "VP8 " || i == "VP8L" {
			id, data = i, d
			break
		}
	}
	if id == "" {
		return nil, errors.New("webp: there is no picture in it")
	}
	head := make([]byte, 10)
	binary.LittleEndian.PutUint32(head[4:], uint32(size.Dx()-1)) // three bytes, and the height goes over the fourth
	copy(head[7:], binary.LittleEndian.AppendUint32(nil, uint32(size.Dy()-1))[:3])
	list := []string{"VP8X", string(head)}
	if alpha != "" && id == "VP8 " { // VP8L has its own
		head[0] = 1 << 4
		list = []string{"VP8X", string(head), "ALPH", alpha}
	}
	list = append(list, id, data)
	var parts []io.Reader
	n := 4
	for i := 0; i < len(list); i += 2 {
		length := binary.LittleEndian.AppendUint32(nil, uint32(len(list[i+1])))
		pad := strings.Repeat("\x00", len(list[i+1])%2)
		parts = append(parts, strings.NewReader(list[i]+string(length)), strings.NewReader(list[i+1]), strings.NewReader(pad))
		n += 8 + len(list[i+1]) + len(pad)
	}
	top := "RIFF" + string(binary.LittleEndian.AppendUint32(nil, uint32(n))) + "WEBP"
	return io.MultiReader(append([]io.Reader{strings.NewReader(top)}, parts...)...), nil
}

// riffChunks gives the parts of a WebP that are whole.
func riffChunks(s string) iter.Seq2[string, string] {
	return func(yield func(id, data string) bool) {
		for len(s) >= 8 {
			n := int64(binary.LittleEndian.Uint32([]byte(s[4:8])))
			if n > int64(len(s)-8) || !yield(s[:4], s[8:8+n]) {
				return
			}
			s = s[min(8+n+n%2, int64(len(s))):]
		}
	}
}

func uint24(s string) int { return int(s[0]) | int(s[1])<<8 | int(s[2])<<16 }

// widen makes the colors of a WebP those of a JPEG, which is what Go takes them for. In a WebP black is 16 and white is 235.
func widen(p *image.YCbCr) {
	var light, color [256]uint8
	for i := range 256 {
		light[i] = uint8(min(max((float64(i)-16)*255/219+0.5, 0), 255))
		color[i] = uint8(min(max((float64(i)-128)*255/224+128.5, 0), 255))
	}
	for i, v := range p.Y {
		p.Y[i] = light[v]
	}
	for i, v := range p.Cb {
		p.Cb[i] = color[v]
	}
	for i, v := range p.Cr {
		p.Cr[i] = color[v]
	}
}
