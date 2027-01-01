// Package prices knows what the makers of models charge for tokens. The list is
// made from swarm-models, where the models of every seller are kept; see update.
package prices

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

//go:embed list.json
var data []byte

var list = func() (l map[string]wire.Seller) {
	if err := json.Unmarshal(data, &l); err != nil {
		panic("the price list is broken: " + err.Error())
	}
	return
}()

// List is everything Swarm knows, by seller.
func List() map[string]wire.Seller { return list }

// A service may answer with the day a model was made behind its name.
var dated = regexp.MustCompile(`-(\d{8}|\d{4}-\d\d-\d\d)$`)

// Undated is the name of a model without the day.
func Undated(model string) string { return dated.ReplaceAllString(model, "") }

func find(seller, model string) (wire.Priced, bool) {
	models := list[seller].Models
	m, ok := models[model]
	if !ok {
		m, ok = models[Undated(model)]
	}
	return m, ok
}

// PDFReader is the service that OpenRouter has read a PDF for a model that cannot, and readerPrice is what it takes for that.
const (
	PDFReader   = "mistral-ocr"
	readerPrice = "$2 per 1,000 pages"
)

// Takes says what a model gets itself of the files that the person sends. Only the list decides it. count is how the model counts
// a picture, and media is what its provider passes on.
func Takes(seller, model string, count *wire.Pictures, media provider.Media) *wire.Takes {
	m, ok := find(seller, model)
	var picture, pdf wire.Take
	if ok && !slices.Contains(m.Unknown, wire.KindPicture) {
		if picture.Can = &m.Pictures; m.Pictures {
			picture.Types, picture.Most, picture.Count = provider.PictureTypes, provider.MostPicture, count
		}
	}
	if ok && !slices.Contains(m.Unknown, wire.KindPDF) {
		can := m.PDF || m.PDFText
		if pdf.Can = &can; can {
			pdf.Types, pdf.Most, pdf.Text = provider.PDFTypes, provider.MostFiles, m.PDFText
			if m.PDFText {
				pdf.Paid = readerPrice
			}
			// A page is its text and, if the model looks at it, a picture. This rather expects too many.
			if pdf.Page = 1000; m.PDF && picture.Count != nil {
				pdf.Page += picture.Count.Tokens(1000, 1400)
			}
		}
	}
	knows := func(kind string, can bool) *bool {
		if !ok || slices.Contains(m.Unknown, kind) {
			return nil
		}
		return &can
	}
	return &wire.Takes{Picture: picture, PDF: pdf, Audio: media.Takes(wire.KindAudio, knows(wire.KindAudio, m.Audio)), Video: media.Takes(wire.KindVideo, knows(wire.KindVideo, m.Video))}
}

// PDFText says whether a seller turns a PDF into text for a model, for money.
func PDFText(seller, model string) bool {
	m, _ := find(seller, model)
	return m.PDFText
}

// Cost is the list price of one request in billionths of a dollar. It is not
// known when the seller or the model is not in the list.
func Cost(seller, model string, at time.Time, u provider.Usage) (nanos int64, known bool) {
	m, ok := find(seller, model)
	if !ok {
		return 0, false
	}
	r, ok := rate(m.Rates, at, u.Input)
	if !ok {
		return 0, false
	}
	return cost(r, u), true
}

// Total is the list price of several requests that were counted together. It is not
// known if a long one among them could have had another price.
func Total(seller, model string, at time.Time, u provider.Usage) (nanos int64, known bool) {
	m, _ := find(seller, model)
	short, ok := rate(m.Rates, at, 0)
	r, _ := rate(m.Rates, at, u.Input)
	if !ok || r.Above != short.Above {
		return 0, false
	}
	return cost(r, u), true
}

// rate is the newest price that has begun, for a request that reads so much.
func rate(all []wire.Rate, at time.Time, input int64) (best wire.Rate, ok bool) {
	day := at.UTC().Format(time.DateOnly)
	for _, r := range all {
		if r.From <= day && (r.Above == 0 || input > r.Above) && (!ok || r.From > best.From || r.From == best.From && r.Above > best.Above) {
			best, ok = r, true
		}
	}
	return
}

func cost(r wire.Rate, u provider.Usage) int64 {
	// Whoever has no own price for the cache takes the normal one for it.
	read, write := or(r.CacheRead, r.Input), or(r.CacheWrite, r.Input)
	long := or(r.CacheWriteLong, write)
	// A dollar for a million tokens is a million picodollars for one. These are whole
	// numbers, so nothing is lost in adding up.
	pico := func(tokens int64, price float64) int64 { return tokens * int64(math.Round(price*1e6)) }
	sum := pico(u.Input-u.CacheRead-u.CacheWrite, r.Input) + pico(u.CacheRead, read) +
		pico(u.CacheWrite-u.CacheWriteLong, write) + pico(u.CacheWriteLong, long) + pico(u.Output, r.Output)
	// Sound and video are in there as if they were text. What they cost otherwise comes on top.
	if r.Audio != nil {
		fresh, kept := *r.Audio, or(r.AudioRead, *r.Audio)
		sum += pico(u.Audio-u.AudioRead, fresh) - pico(u.Audio-u.AudioRead, r.Input) + pico(u.AudioRead, kept) - pico(u.AudioRead, read)
	}
	if r.Video != nil {
		sum += pico(u.Video, *r.Video) - pico(u.Video, r.Input)
	}
	return (sum + 500) / 1000
}

// VoiceCost is the list price of hearing or speaking, which is wire.Hear or wire.Speak. Tokens count
// first if there is a price for them, then characters, then the time.
func VoiceCost(what, seller, model string, at time.Time, u provider.VoiceUsage) (nanos int64, known bool) {
	from := list[seller].Hear
	if what == wire.Speak {
		from = list[seller].Speak
	}
	if from == nil {
		return 0, false
	}
	m, ok := from.Models[model]
	if !ok {
		m, ok = from.Models[Undated(model)]
	}
	var r wire.VoiceRate
	day, found := at.UTC().Format(time.DateOnly), false
	for _, q := range m.Rates {
		if q.From <= day && (!found || q.From > r.From) {
			r, found = q, true
		}
	}
	if !ok || !found {
		return 0, false
	}
	dollars, priced := 0.0, true
	add := func(n int64, price *float64) {
		if n > 0 && price == nil {
			priced = false
		} else if n > 0 {
			dollars += float64(n) / 1e6 * *price
		}
	}
	if u.TextIn+u.SoundIn+u.TextOut+u.SoundOut > 0 {
		add(u.TextIn, r.TextIn)
		add(u.SoundIn, r.SoundIn)
		add(u.TextOut, r.TextOut)
		add(u.SoundOut, r.SoundOut)
		if priced {
			return int64(math.Round(dollars * 1e9)), true
		}
	}
	switch {
	case r.Characters != nil && what == wire.Speak:
		return int64(math.Round(float64(u.Characters) * *r.Characters * 1e3)), true
	case r.Minute != nil:
		return int64(math.Round(u.Sound.Minutes() * *r.Minute * 1e9)), true
	}
	return 0, false
}

func or(p *float64, normal float64) float64 {
	if p == nil {
		return normal
	}
	return *p
}
