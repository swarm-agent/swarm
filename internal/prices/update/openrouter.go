package main

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"swarm/wire"
)

var openrouter = seller{
	pages: []string{"https://openrouter.ai/api/v1/models"},
	read:  readOpenRouter,
	least: 200,
}

// dollars for one token, as text
type openrouterPrice struct {
	Prompt, Completion string
	Read               string `json:"input_cache_read"`
	Write              string `json:"input_cache_write"`
	WriteLong          string `json:"input_cache_write_1h"`
	Above              int64  `json:"min_prompt_tokens"`
}

// readOpenRouter takes the models that write only text and have one price at every
// hour of the day.
func readOpenRouter(pages []string) (map[string]wire.Priced, error) {
	var in struct {
		Data []struct {
			ID, Name     string
			Context      int64 `json:"context_length"`
			Architecture struct {
				Output []string `json:"output_modalities"`
			}
			Top struct {
				Output int64 `json:"max_completion_tokens"`
			} `json:"top_provider"`
			Pricing struct {
				openrouterPrice
				Overrides []openrouterPrice
			}
		}
	}
	if err := json.Unmarshal([]byte(pages[0]), &in); err != nil {
		return nil, err
	}
	models := map[string]wire.Priced{}
	for _, d := range in.Data {
		if !slices.Equal(d.Architecture.Output, []string{"text"}) || strings.HasPrefix(d.Pricing.Prompt, "-") || strings.HasSuffix(d.ID, ":batch") {
			continue
		}
		m := wire.Priced{Name: d.Name, Context: d.Context, Output: d.Top.Output}
		ok := true
		for _, p := range append([]openrouterPrice{d.Pricing.openrouterPrice}, d.Pricing.Overrides...) {
			if len(m.Rates) > 0 && p.Above == 0 { // by the time of day
				ok = false
				break
			}
			r, err := p.rate()
			if err != nil {
				return nil, err
			}
			if w := r.CacheWrite; w != nil && strings.Contains(d.ID, "google/") {
				*w = math.Round((*w+r.Input)*1e6) / 1e6 // theirs is only for keeping it, on top of reading it
			}
			m.Rates = append(m.Rates, r)
		}
		if ok {
			models[d.ID] = m
		}
	}
	return models, nil
}

func (p openrouterPrice) rate() (r wire.Rate, err error) {
	read := func(s string) *float64 {
		if s == "" {
			return nil
		}
		f, e := strconv.ParseFloat(s, 64)
		if e != nil {
			err = e
		}
		f = math.Round(f*1e12) / 1e6
		return &f
	}
	r.Above = p.Above
	in, out := read(p.Prompt), read(p.Completion)
	if in == nil || out == nil {
		return r, strconv.ErrSyntax
	}
	r.Input, r.Output, r.CacheRead, r.CacheWrite, r.CacheWriteLong = *in, *out, read(p.Read), read(p.Write), read(p.WriteLong)
	return r, err
}
