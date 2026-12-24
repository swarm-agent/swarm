package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"swarm/wire"
)

var google = seller{
	pages: []string{"https://ai.google.dev/gemini-api/docs/pricing.md.txt"},
	read:  readGoogle,
	least: 8,
}

var (
	googleName = regexp.MustCompile(`^(.*?) \{#`)
	googleIDs  = regexp.MustCompile(`(?s)\n\*\[` + "`" + `.*?\)\*`)
	googleID   = regexp.MustCompile("`([^`]+)`")
	tableRow   = regexp.MustCompile(`(?s)<tr>(.*?)</tr>`)
	tableCell  = regexp.MustCompile(`(?s)<t[hd][^>]*>(.*?)</t[hd]>`)
	googleCell = regexp.MustCompile(`^\$(\d+(?:\.\d+)?)(.*)$`)
	overPrompt = regexp.MustCompile(`^, prompts > (\d+)k( tokens)?$`)
	startingOn = regexp.MustCompile(`^ starting (\w+ \d+, \d{4})\.?$`)
	untilThen  = regexp.MustCompile(`^( through \w+ \d+, \d{4}\.?|, prompts <= \d+k( tokens)?)?$`)
)

// readGoogle takes the models that read text and write only text.
func readGoogle(pages []string) (map[string]wire.Priced, error) {
	models := map[string]wire.Priced{}
	for _, part := range strings.Split(pages[0], "\n## ")[1:] {
		name, ids := googleName.FindStringSubmatch(part), googleID.FindAllStringSubmatch(googleIDs.FindString(part), -1)
		_, table, ok := strings.Cut(part, "\nStandard\n")
		if name == nil || ids == nil || !ok {
			continue // no model, or none that is paid for by the token
		}
		table, _, _ = strings.Cut(table, "</table>")
		cells := map[string]string{} // what the paid tier costs
		for _, r := range tableRow.FindAllStringSubmatch(table, -1) {
			if c := tableCell.FindAllStringSubmatch(r[1], -1); len(c) > 1 {
				what, _, _ := strings.Cut(strings.TrimSpace(c[0][1]), " price")
				cells[what] = c[len(c)-1][1]
			}
		}
		in, err1 := googlePrices(cells["Input"], true)
		out, err2 := googlePrices(cells["Output"], false)
		if err1 != nil || err2 != nil || len(in) == 0 || len(out) == 0 {
			continue // sounds, pictures, or another way to pay
		}
		cached, err := googlePrices(cells["Context caching"], true)
		if err != nil {
			return nil, fmt.Errorf("%s: the cache: %w", name[1], err)
		}
		var rates []wire.Rate
		for at, p := range in {
			o, ok := out[at]
			if !ok {
				return nil, fmt.Errorf("%s: its prices for reading and writing do not match", name[1])
			}
			r := wire.Rate{From: at.from, Above: at.above, Input: p, Output: o}
			if c, ok := cached[at]; ok {
				r.CacheRead = &c
			} else if len(cached) > 0 {
				return nil, fmt.Errorf("%s: its prices for the cache do not match", name[1])
			}
			rates = append(rates, r)
		}
		slices.SortFunc(rates, func(a, b wire.Rate) int {
			if a.From != b.From {
				return strings.Compare(a.From, b.From)
			}
			return int(a.Above - b.Above)
		})
		for _, id := range ids {
			models[id[1]] = wire.Priced{Name: name[1], Rates: rates}
		}
	}
	return models, nil
}

type when struct {
	from  string
	above int64
}

// googlePrices reads one cell: a price a line, each for some time, size or kind of
// input. Other text says nothing about tokens. mixed allows prices for other kinds
// than text, which are left out.
func googlePrices(cell string, mixed bool) (map[when]float64, error) {
	list := map[when]float64{}
	for _, l := range strings.Split(cell, "\n") {
		m := googleCell.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || strings.Contains(m[2], "per hour") { // keeping a cache is not a price for reading it
			continue
		}
		rest := strings.TrimSuffix(m[2], "*")
		if head, kinds, ok := strings.Cut(rest, " ("); ok {
			kinds, tail, _ := strings.Cut(kinds, ")")
			if !strings.Contains(kinds, "text") {
				if !mixed {
					return nil, fmt.Errorf("it writes more than text")
				}
				continue
			}
			rest = head + tail
		}
		var at when
		if x := overPrompt.FindStringSubmatch(rest); x != nil {
			k, _ := strconv.ParseInt(x[1], 10, 64)
			at.above = k * 1000
		} else if x := startingOn.FindStringSubmatch(rest); x != nil {
			day, err := time.Parse("January 2, 2006", x[1])
			if err != nil {
				return nil, err
			}
			at.from = day.Format(time.DateOnly)
		} else if !untilThen.MatchString(rest) {
			return nil, fmt.Errorf("%q is not a price", l)
		}
		p, _ := strconv.ParseFloat(m[1], 64)
		if _, twice := list[at]; twice {
			return nil, fmt.Errorf("two prices for the same: %q", cell)
		}
		list[at] = p
	}
	return list, nil
}
