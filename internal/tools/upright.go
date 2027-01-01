package tools

import (
	"encoding/binary"
	"image"
	"strings"
)

// A camera saves a photo as its sensor lies, and marks in the EXIF data how it has to be turned.

// markOf is that mark, from 1 to 8. 1 is upright, also if there is none.
func markOf(file, kind string) int {
	switch kind {
	case "jpeg":
		for s := file[2:]; len(s) >= 4 && s[0] == 0xff; {
			if s[1] == 0xff { // only fills up
				s = s[1:]
				continue
			}
			n := 2 + (int(s[2])<<8 | int(s[3]))
			if s[1] == 0xda || n < 4 || n > len(s) { // the picture itself begins
				break
			}
			if s[1] == 0xe1 && strings.HasPrefix(s[4:n], "Exif\x00\x00") {
				return exifMark(s[4:n])
			}
			s = s[n:]
		}
	case "png":
		for s := file[8:]; len(s) >= 12; {
			n := int64(binary.BigEndian.Uint32([]byte(s[:4])))
			if n > int64(len(s)-12) {
				break
			}
			if s[4:8] == "eXIf" {
				return exifMark(s[8 : 8+n])
			}
			s = s[12+n:]
		}
	case "webp":
		for id, data := range riffChunks(file[12:]) {
			if id == "EXIF" {
				return exifMark(data)
			}
		}
	}
	return 1
}

func exifMark(s string) int {
	b := []byte(strings.TrimPrefix(s[:min(len(s), 1<<16)], "Exif\x00\x00"))
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(b[:2]) == "II" {
		order = binary.LittleEndian
	} else if string(b[:2]) != "MM" {
		return 1
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	list := b[at+2:]
	for range order.Uint16(b[at:]) {
		if len(list) < 12 {
			break
		}
		if order.Uint16(list) == 0x0112 && order.Uint16(list[2:]) == 3 { // Orientation, a short
			if mark := int(order.Uint16(list[8:])); mark >= 1 && mark <= 8 {
				return mark
			}
			break
		}
		list = list[12:]
	}
	return 1
}

// upright turns a picture as its mark says. From 5 on its sides change places.
func upright(p *image.RGBA, mark int) *image.RGBA {
	if mark == 1 {
		return p
	}
	w, h := p.Rect.Dx(), p.Rect.Dy()
	to := image.NewRGBA(image.Rect(0, 0, w, h))
	if mark >= 5 {
		to = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var a, b int
			switch mark {
			case 2:
				a, b = w-1-x, y
			case 3:
				a, b = w-1-x, h-1-y
			case 4:
				a, b = x, h-1-y
			case 5:
				a, b = y, x
			case 6:
				a, b = h-1-y, x
			case 7:
				a, b = h-1-y, w-1-x
			case 8:
				a, b = y, w-1-x
			}
			copy(to.Pix[b*to.Stride+4*a:][:4], p.Pix[y*p.Stride+4*x:][:4])
		}
	}
	return to
}
