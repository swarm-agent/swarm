package core

import (
	"bytes"
	"encoding/binary"
	"math"
	"path/filepath"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// Sound and videos of the person go the way of a PDF: see pdf.go. This finds out what is in such a file, and how long it is.

const (
	headBytes = 4096 // of a file, to see what is in it

	// What one second counts before the service says it. Google has the most: https://aistudio.google.com/docs/tokens.
	soundSecond = 32
	videoSecond = 300
	// Bytes of a second where the length is not known. That rather expects too many seconds.
	soundBytes = 4_000
	videoBytes = 40_000
)

// mediaIn is what a file with sound or a video is by its beginning, or nothing. named is what it is by its name.
func mediaIn(name, named string, head []byte) string {
	at := func(i int, s string) bool { return len(head) >= i+len(s) && string(head[i:i+len(s)]) == s }
	end := strings.ToLower(filepath.Ext(name))
	sound := strings.HasPrefix(named, "audio/")
	switch {
	case at(0, "RIFF") && at(8, "WAVE"):
		return "audio/wav"
	case at(0, "RIFF") && at(8, "AVI "):
		return "video/x-msvideo"
	case at(0, "FORM") && (at(8, "AIFF") || at(8, "AIFC")):
		return "audio/aiff"
	case at(0, "fLaC"):
		return "audio/flac"
	case at(0, "OggS"):
		if bytes.Contains(head, []byte("\x80theora")) {
			return "video/ogg"
		}
		return "audio/ogg"
	case at(0, "FLV\x01"):
		return "video/x-flv"
	case at(0, "\x00\x00\x01\xba"), at(0, "\x00\x00\x01\xb3"):
		return "video/mpeg"
	case at(0, "\x30\x26\xb2\x75\x8e\x66\xcf\x11"):
		if sound || end == ".wma" {
			return "audio/x-ms-wma"
		}
		return "video/x-ms-wmv"
	case at(0, "\x1a\x45\xdf\xa3"):
		is := "/x-matroska"
		if bytes.Contains(head, []byte("webm")) {
			is = "/webm"
		}
		if sound || bytes.Contains(head, []byte("A_")) && !bytes.Contains(head, []byte("V_")) {
			return "audio" + is
		}
		return "video" + is
	case at(4, "ftypM4A"), at(4, "ftypM4B"):
		return "audio/mp4"
	case at(4, "ftypqt  "), end == ".mov" && (at(4, "moov") || at(4, "mdat") || at(4, "wide") || at(4, "free") || at(4, "skip")):
		return "video/quicktime"
	case at(4, "ftyp3g"):
		return "video/3gpp"
	case at(4, "ftyp"):
		for _, picture := range []string{"avif", "avis", "heic", "heix", "hevc", "mif1", "msf1"} {
			if at(8, picture) {
				return ""
			}
		}
		if sound || end == ".m4a" || end == ".m4b" {
			return "audio/mp4"
		}
		return "video/mp4"
	case at(0, "ID3") && end != ".aac" && end != ".flac":
		return "audio/mpeg"
	case end == ".aac" && (at(0, "ID3") || at(0, "\xff\xf1") || at(0, "\xff\xf9")):
		return "audio/aac"
	case end == ".flac" && at(0, "ID3"):
		return "audio/flac"
	case end == ".mp3" || named == "audio/mpeg":
		if _, ok := frameIn(head); ok {
			return "audio/mpeg"
		}
	}
	return ""
}

// frame is what the beginning of a piece of MP3 says.
type frame struct{ at, rate, bits, samples int }

// frameIn finds the first one.
func frameIn(b []byte) (f frame, ok bool) {
	for i := 0; i+4 <= len(b); i++ {
		if b[i] != 0xff || b[i+1]&0xe0 != 0xe0 {
			continue
		}
		version, layer, bits, rate := b[i+1]>>3&3, 4-int(b[i+1]>>1&3), int(b[i+2]>>4), int(b[i+2]>>2&3)
		if version == 1 || layer == 4 || bits == 0 || bits == 15 || rate == 3 {
			continue
		}
		f = frame{at: i, rate: []int{44100, 48000, 32000}[rate], samples: 1152}
		table := [][]int{
			{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
			{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
			{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
		}
		if layer == 1 {
			f.samples = 384
		}
		if version != 3 { // the slower ones
			table = [][]int{
				{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
				{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
				{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
			}
			if f.rate /= 2; version == 0 {
				f.rate /= 2
			}
			if layer == 3 {
				f.samples = 576
			}
		}
		f.bits = table[layer-1][bits] * 1000
		return f, true
	}
	return f, false
}

// boxes goes through those of an MP4 that lie beside each other.
func boxes(b []byte, do func(kind string, in []byte)) {
	for len(b) >= 8 {
		size, head := uint64(binary.BigEndian.Uint32(b)), uint64(8)
		if size == 1 && len(b) >= 16 {
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size == 0 {
			size = uint64(len(b))
		}
		if size < head || size > uint64(len(b)) {
			return
		}
		do(string(b[4:8]), b[head:size])
		b = b[size:]
	}
}

// secondsIn is how long sound or a video is, or 0 if that is not known. whole is false if the file cannot be complete.
func secondsIn(kind string, b []byte) (seconds int, whole bool) {
	long, whole := 0.0, true
	switch kind {
	case "audio/wav":
		rate := 0
		for at := 12; at+8 <= len(b); {
			size := int(binary.LittleEndian.Uint32(b[at+4:]))
			rest := b[at+8:]
			if string(b[at:at+4]) == "fmt " && len(rest) >= 12 {
				rate = int(binary.LittleEndian.Uint32(rest[8:]))
			}
			if string(b[at:at+4]) == "data" {
				if rate > 0 { // what is written while it is recorded can have any size
					long = float64(min(size, len(rest))) / float64(rate)
				}
				break
			}
			at += 8 + size + size&1
		}
	case "audio/mpeg":
		if len(b) > 10 && string(b[:3]) == "ID3" {
			b = b[min(10+(int(b[6]&0x7f)<<21|int(b[7]&0x7f)<<14|int(b[8]&0x7f)<<7|int(b[9]&0x7f)), len(b)):]
		}
		f, ok := frameIn(b)
		if !ok {
			break
		}
		b = b[f.at:]
		long = float64(len(b)) * 8 / float64(f.bits)
		for _, name := range []string{"Xing", "Info"} { // it says how many there are, as they need not be equally large
			if i := bytes.Index(b[:min(len(b), 200)], []byte(name)); i > 0 && len(b) >= i+12 && b[i+7]&1 == 1 {
				long = float64(binary.BigEndian.Uint32(b[i+8:])) * float64(f.samples) / float64(f.rate)
			}
		}
	case "audio/flac":
		if len(b) >= 26 && string(b[:4]) == "fLaC" {
			x := binary.BigEndian.Uint64(b[18:])
			if rate := x >> 44; rate > 0 {
				long = float64(x&(1<<36-1)) / float64(rate)
			}
		}
	case "audio/ogg":
		rate := 0.0
		if i := bytes.Index(b[:min(len(b), headBytes)], []byte("\x01vorbis")); i > 0 && len(b) >= i+16 {
			rate = float64(binary.LittleEndian.Uint32(b[i+12:]))
		} else if bytes.Contains(b[:min(len(b), headBytes)], []byte("OpusHead")) {
			rate = 48_000
		}
		if i := bytes.LastIndex(b, []byte("OggS")); i >= 0 && len(b) >= i+14 && rate > 0 {
			long = float64(binary.LittleEndian.Uint64(b[i+6:])) / rate
		}
	case "audio/webm", "video/webm":
		head := b[:min(len(b), headBytes)]
		scale := 1e6
		if i := bytes.Index(head, []byte("\x2a\xd7\xb1\x83")); i >= 0 && len(head) >= i+7 {
			scale = float64(int(head[i+4])<<16 | int(head[i+5])<<8 | int(head[i+6]))
		}
		if i := bytes.Index(head, []byte("\x44\x89\x88")); i >= 0 && len(head) >= i+11 {
			long = math.Float64frombits(binary.BigEndian.Uint64(head[i+3:])) * scale / 1e9
		} else if i := bytes.Index(head, []byte("\x44\x89\x84")); i >= 0 && len(head) >= i+7 {
			long = float64(math.Float32frombits(binary.BigEndian.Uint32(head[i+3:]))) * scale / 1e9
		}
	case "audio/mp4", "video/mp4", "video/quicktime", "video/3gpp":
		whole = false // the list of what is in it can be at the end
		boxes(b, func(kind string, in []byte) {
			if kind != "moov" {
				return
			}
			whole = true
			boxes(in, func(kind string, in []byte) {
				if kind != "mvhd" || len(in) < 32 {
					return
				}
				scale, n := binary.BigEndian.Uint32(in[12:]), uint64(binary.BigEndian.Uint32(in[16:]))
				if in[0] == 1 {
					scale, n = binary.BigEndian.Uint32(in[20:]), binary.BigEndian.Uint64(in[24:])
				}
				if scale > 0 {
					long = float64(n) / float64(scale)
				}
			})
		})
	}
	if !(long > 0 && long < 1e6) { // also what is no number
		return 0, whole
	}
	return int(math.Ceil(long)), whole
}

// mediaTokens is what sound or a video counts as.
func mediaTokens(p provider.Picture) int64 {
	each, per := int64(soundSecond), soundBytes
	if strings.HasPrefix(p.Media, wire.KindVideo+"/") {
		each, per = videoSecond, videoBytes
	}
	seconds := p.Seconds
	if seconds == 0 {
		seconds = p.Bytes/per + 1
	}
	return int64(seconds) * each
}
