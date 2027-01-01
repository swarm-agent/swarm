package standin

import (
	"encoding/binary"
	"math"
	"strings"
	"time"

	"swarm/internal/provider/script"
)

// The letters of script.Sound are lost in a microphone, where the app takes away what is deep. These are not: each letter is a tone
// of its own pitch with a short pause after it, so whoever hears them needs nothing but the sound.
const (
	toneLasts = 30 * time.Millisecond
	toneRests = 10 * time.Millisecond
	toneLoud  = 8000
	toneFirst = ' ' // and all up to '~', the others are left out
)

func pitch(r rune) float64 { return 400 + 50*float64(r-toneFirst) }

// tones is a text at script.SpeakRate. Every letter takes the same time.
func tones(text string) (pcm []byte) {
	const all, on = int((toneLasts + toneRests) * script.SpeakRate / time.Second), int(toneLasts * script.SpeakRate / time.Second)
	for _, r := range text {
		for i := range all {
			v := 0.
			if i < on && r >= toneFirst && r <= '~' {
				v = toneLoud * math.Sin(2*math.Pi*pitch(r)*float64(i)/script.SpeakRate)
			}
			pcm = binary.LittleEndian.AppendUint16(pcm, uint16(int16(v)))
		}
	}
	return
}

// toned is the text of tones at script.HearRate.
func toned(pcm []byte) string {
	const rests, least = script.HearRate / 200, script.HearRate / 100 // samples
	var text strings.Builder
	var one []float64
	quiet := 0
	for i := 0; i+1 < len(pcm)+2*rests; i += 2 {
		v := 0.
		if i+1 < len(pcm) {
			v = float64(int16(binary.LittleEndian.Uint16(pcm[i:])))
		}
		if quiet++; math.Abs(v) > toneLoud/8 {
			quiet = 0
		} else if len(one) == 0 {
			continue
		}
		if one = append(one, v); quiet == rests {
			if len(one) > least+rests {
				text.WriteRune(letterOf(one[:len(one)-rests]))
			}
			one = nil
		}
	}
	return text.String()
}

// letterOf is the one whose pitch is strongest.
func letterOf(sound []float64) (best rune) {
	most := 0.
	for r := rune(toneFirst); r <= '~'; r++ {
		var x, y float64
		for i, v := range sound {
			at := 2 * math.Pi * pitch(r) * float64(i) / script.HearRate
			x, y = x+v*math.Cos(at), y+v*math.Sin(at)
		}
		if now := x*x + y*y; now > most {
			most, best = now, r
		}
	}
	return
}
