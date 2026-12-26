package plain

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// Hears has the models of a seller in the price list that hear, the recommended one first. has
// says whether one is to be there.
func Hears(seller string, has func(id string) bool) []provider.VoiceModel {
	return voices(seller, prices.List()[seller].Hear, has)
}

// Speaks is the same for those that speak.
func Speaks(seller string, has func(id string) bool) []provider.VoiceModel {
	return voices(seller, prices.List()[seller].Speak, has)
}

func voices(seller string, from *wire.VoiceList, has func(id string) bool) (list []provider.VoiceModel) {
	if from == nil {
		return nil
	}
	for id, m := range from.Models {
		if has(id) {
			list = append(list, provider.VoiceModel{ID: id, Name: m.Name, Price: seller + "/" + id, Recommended: id == from.Recommended})
		}
	}
	slices.SortFunc(list, func(a, b provider.VoiceModel) int {
		if a.Recommended != b.Recommended {
			if a.Recommended {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return list
}

const (
	firstPiece = 40   // bytes: a short first sentence begins soon
	nextPiece  = 300  // later ones wait for more, because longer pieces sound better
	mostPiece  = 2000 // without the end of a sentence
)

// ReadAloud is a Speaking for a service that takes a whole text with each request and streams the sound
// of it. It cuts the text at the ends of sentences, so sound comes before the whole text is there,
// and calls once for each piece, one after the other. The text can come much later: use Service.Warm for the way to the service. once gives sound to out as it comes, in pieces of
// any length, and says what it used; what it leaves 0 is counted by Swarm.
func ReadAloud(ctx context.Context, rate int, once func(ctx context.Context, text string, out func(pcm []byte)) (provider.VoiceUsage, error)) provider.Speaking {
	ctx, cancel := context.WithCancel(ctx)
	a := &aloud{ctx: ctx, cancel: cancel, rate: rate, more: make(chan struct{}, 1), sound: make(chan provider.Spoken), ended: make(chan struct{})}
	go a.run(once)
	return a
}

type aloud struct {
	ctx    context.Context
	cancel context.CancelFunc
	rate   int
	more   chan struct{} // there is more text, or its end
	sound  chan provider.Spoken
	ended  chan struct{} // run is over; err and used stay as they are
	err    error
	used   provider.VoiceUsage

	mu   sync.Mutex
	text string
	last bool
}

func (a *aloud) Rate() int                 { return a.rate }
func (a *aloud) Text(s string) error       { return a.add(s, false) }
func (a *aloud) End() error                { return a.add("", true) }
func (a *aloud) Used() provider.VoiceUsage { a.Close(); return a.used }
func (a *aloud) Close()                    { a.cancel(); <-a.ended }

func (a *aloud) add(s string, last bool) error {
	a.mu.Lock()
	a.text += s
	a.last = a.last || last
	a.mu.Unlock()
	select {
	case a.more <- struct{}{}:
	default:
	}
	if a.ctx.Err() != nil {
		return context.Cause(a.ctx)
	}
	return nil
}

func (a *aloud) Next() (provider.Spoken, error) {
	select {
	case b := <-a.sound:
		return b, nil
	case <-a.ended:
		return provider.Spoken{}, a.err
	}
}

func (a *aloud) run(once func(context.Context, string, func([]byte)) (provider.VoiceUsage, error)) {
	defer close(a.ended)
	defer a.cancel()
	least := firstPiece
	for {
		a.mu.Lock()
		piece, rest := Piece(a.text, least, a.last)
		a.text = rest
		over := a.last && rest == ""
		a.mu.Unlock()
		if strings.ContainsFunc(piece, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			least = nextPiece
			var half []byte                  // of a sample
			said := strings.TrimSpace(piece) // until its first sound
			u, err := once(a.ctx, said, func(pcm []byte) {
				pcm = append(half, pcm...)
				n := len(pcm) &^ 1
				half = slices.Clone(pcm[n:])
				if n > 0 {
					select {
					case a.sound <- provider.Spoken{Sound: pcm[:n:n], Text: said}:
						said = ""
					case <-a.ctx.Done():
					}
				}
			})
			a.used.Characters += cmp.Or(u.Characters, int64(utf8.RuneCountInString(piece)))
			a.used.Sound += u.Sound
			a.used.TextIn += u.TextIn
			a.used.SoundIn += u.SoundIn
			a.used.TextOut += u.TextOut
			a.used.SoundOut += u.SoundOut
			if err != nil {
				a.err = err
				return
			}
		}
		switch {
		case over:
			a.err = io.EOF
			return
		case piece != "":
			continue
		}
		select {
		case <-a.more:
		case <-a.ctx.Done():
			a.err = context.Cause(a.ctx)
			return
		}
	}
}

// Piece cuts whole sentences off the beginning of a text, at least so many bytes if it can. It gives
// nothing if the text has to grow first, and all if this is the last of it.
func Piece(text string, least int, last bool) (piece, rest string) {
	end := 0
	for i, r := range text {
		after := i + utf8.RuneLen(r)
		next, _ := utf8.DecodeRuneInString(text[min(after, len(text)):])
		switch {
		case r == '\n' || strings.ContainsRune("。！？", r) || strings.ContainsRune(".!?…:;", r) && after < len(text) && unicode.IsSpace(next):
			end = after
		}
		if end >= least {
			return text[:end], text[end:]
		}
		if after >= mostPiece {
			if end == 0 {
				if end = strings.LastIndexByte(text[:after], ' ') + 1; end == 0 {
					end = after
				}
			}
			return text[:end], text[end:]
		}
	}
	if last {
		return text, ""
	}
	return "", text
}
