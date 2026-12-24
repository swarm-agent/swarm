package main

import (
	"fmt"
	"strings"

	"swarm/wire"
)

var openai = seller{
	pages: []string{"https://developers.openai.com/api/docs/pricing.md"},
	read:  readOpenAI,
	least: 15,
}

const (
	openaiLong = 272_000 // tokens; the page says it in words, which are checked below
	openaiRule = "use **Short** for requests with up to 272,000 input tokens, including cached input. Above 272,000 input tokens, Long rates apply to all input and output tokens in that request."
)

func readOpenAI(pages []string) (map[string]wire.Priced, error) {
	page := pages[0]
	if !strings.Contains(page, openaiRule) {
		return nil, fmt.Errorf("the rule about long requests has changed")
	}
	_, page, ok := strings.Cut(page, "### Standard pricing data")
	if !ok {
		return nil, errNoTable
	}
	tiers, page, err := rows(page, "| Model | Short context input | Short context output | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |")
	if err != nil {
		return nil, err
	}
	flat, _, err := rows(page, "| Model | Input | Output | Cached input |")
	if err != nil {
		return nil, err
	}
	models := map[string]wire.Priced{}
	for _, c := range append(tiers, flat...) {
		id, _, _ := strings.Cut(c[0], " (")
		p, err := prices(c[1:])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		for len(p) < 10 {
			p = append(p, nil)
		}
		if p[0] == nil || p[1] == nil {
			return nil, fmt.Errorf("%s has no price", id)
		}
		m := wire.Priced{Name: id, Rates: []wire.Rate{{Input: *p[0], Output: *p[1], CacheRead: p[2], CacheWrite: p[3], CacheWriteLong: p[4]}}}
		if p[5] != nil && p[6] != nil {
			m.Rates = append(m.Rates, wire.Rate{Above: openaiLong, Input: *p[5], Output: *p[6], CacheRead: p[7], CacheWrite: p[8], CacheWriteLong: p[9]})
		}
		models[id] = m
	}
	return models, nil
}
