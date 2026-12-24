package main

import (
	"fmt"
	"regexp"
	"strings"

	"swarm/wire"
)

var fireworks = seller{
	pages: []string{"https://docs.fireworks.ai/serverless/pricing.md"},
	read:  readFireworks,
	least: 10,
}

var (
	fireLink = regexp.MustCompile(`^\[([^\]]+)\]\(https://app\.fireworks\.ai/models/fireworks/([^)]+)\)$`)
	fireKind = regexp.MustCompile(`( (Fast|Flex|Ultra-fast( \(Preview\))?)| \(US\))$`) // the same model, sold in another way
)

func readFireworks(pages []string) (map[string]wire.Priced, error) {
	if !strings.Contains(pages[0], "**input / cached input / output**") {
		return nil, fmt.Errorf("the order of the prices has changed")
	}
	table, _, err := rows(pages[0], "| Model | Standard | Priority | Spot |")
	if err != nil {
		return nil, err
	}
	models := map[string]wire.Priced{}
	for _, c := range table {
		link := fireLink.FindStringSubmatch(c[0])
		if link == nil {
			return nil, fmt.Errorf("%q is not a model", c[0])
		}
		if fireKind.MatchString(link[1]) {
			continue
		}
		p, err := prices(strings.Split(c[1], " / "))
		if err != nil || len(p) != 3 {
			return nil, fmt.Errorf("%s: %q is not three prices", link[1], c[1])
		}
		id := "accounts/fireworks/models/" + link[2]
		if _, twice := models[id]; twice {
			return nil, fmt.Errorf("%s has two normal prices", link[1])
		}
		models[id] = wire.Priced{Name: link[1], Rates: []wire.Rate{{Input: *p[0], CacheRead: p[1], Output: *p[2]}}}
	}
	return models, nil
}
