package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"swarm/wire"
)

// voice says whether a model is only for hearing or only for speaking. What is recommended for it is
// taken too, whatever else it can do.
func (m model) voice() (hears, speaks bool) {
	in, out := m.Modalities.Input, m.Modalities.Output
	if m.Status == "retired" || slices.Contains(in, "image") || slices.Contains(in, "video") {
		return false, false
	}
	return slices.Contains(in, "audio") && slices.Equal(out, []string{"text"}),
		slices.Contains(in, "text") && (slices.Equal(out, []string{"audio"}) || slices.Equal(out, []string{"speech"}))
}

// add puts a model into the list of those that hear or speak, if its price is known.
func (m model) add(to *wire.VoiceList, what, recommended string) *wire.VoiceList {
	list, err := voiceLines(m.ID, what, m.Pricing.Billing.Lines)
	if err == nil && len(list) == 0 {
		err = errors.New("its price is not known")
	}
	if err != nil {
		fmt.Printf("%s is left out of those that %s: %v\n", m.ID, what, err)
		return to
	}
	if to == nil {
		to = &wire.VoiceList{Models: map[string]wire.PricedVoice{}}
	}
	if m.ID == recommended {
		to.Recommended = m.ID
	}
	to.Models[m.ID] = wire.PricedVoice{Name: m.Name, Rates: list}
	return to
}

// voiceLines puts the normal prices of a model together. A service can give the same price in more
// than one way, such as for tokens and for a minute; all of them are kept.
func voiceLines(id, what string, lines []line) (list []wire.VoiceRate, err error) {
	all := map[string]*wire.VoiceRate{}
	minutes := map[string]map[string]float64{} // hearing can cost for the sound and for its words
	for _, l := range lines {
		if l.If.Tier != "" && l.If.Tier != "standard" || l.If.Cached || l.If.Cache != "" || l.If.Above > 0 {
			continue
		}
		if l.USD < 0 {
			return nil, fmt.Errorf("a price is below zero: %+v", l)
		}
		r := all[l.If.From]
		if r == nil {
			r = &wire.VoiceRate{From: l.If.From}
			all[l.If.From], minutes[l.If.From] = r, map[string]float64{}
		}
		each, unit := 1.0, l.Unit
		for word, n := range map[string]float64{"million_": 1e6, "thousand_": 1e3, "1k_": 1e3, "1m_": 1e6} {
			if rest, ok := strings.CutPrefix(unit, word); ok {
				each, unit = n, rest
			}
		}
		set := func(p **float64, usd float64) {
			if *p != nil && **p != usd {
				fmt.Printf("%s has two prices for %s in %s: the higher one counts\n", id, l.Billable, l.Unit)
				usd = max(usd, **p)
			}
			*p = &usd
		}
		switch strings.TrimSuffix(unit, "s") {
		case "token":
			to := map[string]**float64{"text_input": &r.TextIn, "audio_input": &r.SoundIn, "text_output": &r.TextOut, "audio_output": &r.SoundOut}[l.Billable]
			if to != nil {
				set(to, round(l.USD*1e6/each))
			}
		case "character":
			set(&r.Characters, round(l.USD*1e6/each))
		case "second", "minute", "hour":
			if what == wire.Speak && l.Billable != "audio_output" || what == wire.Hear && l.Billable == "audio_output" {
				continue
			}
			usd := l.USD / each * map[string]float64{"second": 60, "minute": 1, "hour": 1. / 60}[strings.TrimSuffix(unit, "s")]
			minutes[l.If.From][l.Billable] = max(usd, minutes[l.If.From][l.Billable])
		}
	}
	for from, r := range all {
		sum := 0.0
		for _, usd := range minutes[from] {
			sum += usd
		}
		if len(minutes[from]) > 0 {
			sum = round(sum)
			r.Minute = &sum
		}
		if r.Minute != nil || r.Characters != nil || what == wire.Hear && r.SoundIn != nil || what == wire.Speak && r.SoundOut != nil {
			list = append(list, *r)
		}
	}
	slices.SortFunc(list, func(a, b wire.VoiceRate) int { return strings.Compare(a.From, b.From) })
	return list, nil
}

func round(usd float64) float64 { return float64(int64(usd*1e9+.5)) / 1e9 }

func rates(all map[string]wire.Priced) map[string]any {
	out := map[string]any{}
	for id, m := range all {
		out[id] = m.Rates
	}
	return out
}

func voiceRates(l *wire.VoiceList) map[string]any {
	out := map[string]any{}
	if l != nil {
		for id, m := range l.Models {
			out[id] = m.Rates
		}
	}
	return out
}
