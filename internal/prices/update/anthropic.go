package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"swarm/wire"
)

var anthropic = seller{
	pages: []string{"https://platform.claude.com/docs/en/about-claude/pricing.md", "https://platform.claude.com/docs/en/models/overview.md"},
	read:  readAnthropic,
	least: 10,
}

var (
	perMTok   = regexp.MustCompile(` / MTok(<sup>\d+</sup>)?$`)
	overTok   = regexp.MustCompile(`\(for prompts over ([\d,]+) tokens\)`)
	sizeOfIt  = regexp.MustCompile(`^(\d+)([KM]) tokens$`)
	linkedMod = regexp.MustCompile(`^\[([^\]]+)\]\(`)
)

func readAnthropic(pages []string) (map[string]wire.Priced, error) {
	table, _, err := rows(pages[0], "| Model | Base input tokens | 5m cache writes | 1h cache writes | Cache hits and refreshes | Output tokens |")
	if err != nil {
		return nil, err
	}
	models := map[string]wire.Priced{}
	for _, c := range table {
		if len(c) != 6 {
			return nil, fmt.Errorf("a row has %d cells: %v", len(c), c)
		}
		name, _, _ := strings.Cut(c[0], " (")
		for i := range c[1:] {
			c[i+1] = perMTok.ReplaceAllString(c[i+1], "")
		}
		p, err := prices(c[1:])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		r := wire.Rate{Input: *p[0], CacheWrite: p[1], CacheWriteLong: p[2], CacheRead: p[3], Output: *p[4]}
		if m := overTok.FindStringSubmatch(c[0]); m != nil {
			r.Above, _ = strconv.ParseInt(strings.ReplaceAll(m[1], ",", ""), 10, 64)
		}
		id := claudeID(name)
		m := models[id]
		m.Name, m.Rates = name, append(m.Rates, r)
		models[id] = m
	}
	sizes, _, err := rows(pages[1], "| Model | Capabilities: Context window | Capabilities: Max output |")
	if err != nil {
		return nil, fmt.Errorf("the sizes: %w", err)
	}
	for _, c := range sizes {
		name, _, _ := strings.Cut(c[0], " (")
		if m := linkedMod.FindStringSubmatch(c[0]); m != nil {
			name = m[1]
		}
		if m, ok := models[claudeID(name)]; ok {
			m.Context, m.Output = size(c[1]), size(c[2])
			models[claudeID(name)] = m
		}
	}
	return models, nil
}

// claudeID is the name in the API: "Claude Sonnet 5.6" is claude-sonnet-5-6.
func claudeID(name string) string {
	return strings.NewReplacer(" ", "-", ".", "-").Replace(strings.ToLower(name))
}

func size(s string) int64 {
	m := sizeOfIt.FindStringSubmatch(s)
	if m == nil {
		return 0 // not known
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	if m[2] == "M" {
		n *= 1000
	}
	return n * 1000
}
