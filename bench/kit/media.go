package kit

import (
	"encoding/binary"
	"math/rand/v2"
)

// noise is so many bytes that are not twice the same. n makes other ones.
func noise(n uint64, size int) []byte {
	b := make([]byte, max(size, 0)+8)
	r := rand.New(rand.NewPCG(n, 2))
	for i := 0; i < len(b)-7; i += 8 {
		binary.LittleEndian.PutUint64(b[i:], r.Uint64())
	}
	return b[:max(size, 0)]
}

// WAV makes sound of so many seconds and about so many bytes. n makes it another one.
func WAV(n uint64, seconds, size int) []byte {
	rate := max(size/seconds, 1)
	data := noise(n, rate*seconds)
	le := binary.LittleEndian
	b := le.AppendUint32([]byte("RIFF"), uint32(36+len(data)))
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), 1) // PCM, one channel
	b = le.AppendUint32(le.AppendUint32(b, uint32(rate)), uint32(rate))
	b = le.AppendUint16(le.AppendUint16(b, 1), 8)
	b = le.AppendUint32(append(b, "data"...), uint32(len(data)))
	return append(b, data...)
}

// MP3 makes sound of about so many seconds, with 128 kbit in each.
func MP3(n uint64, seconds int) []byte {
	b := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x05"), "title"...)
	for range seconds * 44100 / 1152 {
		b = append(append(b, 0xff, 0xfb, 0x90, 0x00), noise(n, 413)...)
	}
	return b
}

// MP4 makes a video, or with a brand such as "M4A " what that stands for. Its list comes last, as from most cameras.
func MP4(n uint64, brand string, seconds, size int) []byte {
	be := binary.BigEndian
	box := func(kind string, in []byte) []byte {
		return append(append(be.AppendUint32(nil, uint32(8+len(in))), kind...), in...)
	}
	head := make([]byte, 100)
	be.PutUint32(head[12:], 1000)
	be.PutUint32(head[16:], uint32(seconds*1000))
	b := box("ftyp", append([]byte(brand), 0, 0, 0, 0))
	b = append(b, box("mdat", noise(n, size))...)
	return append(b, box("moov", box("mvhd", head))...)
}
