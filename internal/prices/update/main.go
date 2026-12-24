// Command update makes the price list again from the public price pages of every
// seller. It needs no key. When a page has changed so that it cannot be read for
// sure, that seller keeps its old prices and the command fails.
//
//	go run ./internal/prices/update            all of them
//	go run ./internal/prices/update openai     only one
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"swarm/wire"
)

const file = "internal/prices/list.json"

// A seller has one file here, which turns its pages into prices. Only the normal
// price counts, not the one for batches, for more speed or for a region.
type seller struct {
	pages []string // the first one is where a person can look a price up
	read  func(pages []string) (map[string]wire.Priced, error)
	least int // fewer models than this means the page was not understood
}

var sellers = map[string]seller{
	"anthropic":  anthropic,
	"openai":     openai,
	"google":     google,
	"fireworks":  fireworks,
	"openrouter": openrouter,
}

func main() {
	old := map[string]wire.Seller{}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &old); err != nil {
			fail(err)
		}
	}
	names := slices.Sorted(maps.Keys(sellers))
	if len(os.Args) > 1 {
		names = os.Args[1:]
	}
	now := maps.Clone(old)
	var mu sync.Mutex
	var wg sync.WaitGroup
	bad := false
	for _, name := range names {
		s, ok := sellers[name]
		if !ok {
			fail(fmt.Errorf("there is no seller %q", name))
		}
		wg.Go(func() {
			models, err := s.load()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				fmt.Printf("%s: NOT UPDATED: %v\n", name, err)
				bad = true
				return
			}
			now[name] = wire.Seller{Source: s.pages[0], Checked: time.Now().UTC().Format(time.DateOnly), Models: models}
		})
	}
	wg.Wait()
	for _, name := range names {
		changes(name, old[name].Models, now[name].Models)
	}
	compare(now)
	if err := os.WriteFile(file, encode(now), 0o644); err != nil {
		fail(err)
	}
	if bad {
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "prices:", err)
	os.Exit(1)
}

func (s seller) load() (map[string]wire.Priced, error) {
	pages := make([]string, len(s.pages))
	for i, url := range s.pages {
		b, err := get(url)
		if err != nil {
			return nil, err
		}
		pages[i] = string(b)
	}
	models, err := s.read(pages)
	if err != nil {
		return nil, err
	}
	if len(models) < s.least {
		return nil, fmt.Errorf("only %d models were found, so the page must have changed", len(models))
	}
	for id, m := range models {
		if id == "" || len(m.Rates) == 0 || m.Rates[0].Above != 0 || m.Rates[0].From != "" {
			return nil, fmt.Errorf("%q has no normal price", id)
		}
		for _, r := range m.Rates {
			if r.CacheRead != nil && *r.CacheRead > r.Input || r.Input < 0 || r.Output < 0 || r.Input > 1000 || r.Output > 5000 {
				return nil, fmt.Errorf("%q has a price that cannot be right: %+v", id, r)
			}
		}
	}
	return models, nil
}

func get(url string) ([]byte, error) {
	c := http.Client{Timeout: 60 * time.Second}
	r, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", url, r.Status)
	}
	return io.ReadAll(r.Body)
}

// changes says what is new, so a person can see whether it makes sense.
func changes(name string, old, now map[string]wire.Priced) {
	var added, gone, other []string
	for _, id := range slices.Sorted(maps.Keys(now)) {
		if o, ok := old[id]; !ok {
			added = append(added, id)
		} else if !reflect.DeepEqual(o.Rates, now[id].Rates) {
			other = append(other, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		if _, ok := now[id]; !ok {
			gone = append(gone, id)
		}
	}
	fmt.Printf("%s: %d models\n", name, len(now))
	for _, l := range []struct {
		what string
		ids  []string
	}{{"new", added}, {"gone", gone}, {"other price", other}} {
		if len(l.ids) > 0 {
			fmt.Printf("  %s: %s\n", l.what, strings.Join(l.ids, ", "))
		}
	}
}

// compare holds the makers' own prices against what OpenRouter says about them.
// OpenRouter may sell for another price, so a difference is only something to look at.
func compare(all map[string]wire.Seller) {
	plain := strings.NewReplacer(".", "-", ":", "-")
	theirs := map[string]wire.Priced{}
	for id, m := range all["openrouter"].Models {
		theirs[plain.Replace(id)] = m
	}
	same := 0
	for _, name := range []string{"anthropic", "openai", "google"} {
		for _, id := range slices.Sorted(maps.Keys(all[name].Models)) {
			t, ok := theirs[name+"/"+plain.Replace(id)]
			if !ok {
				continue
			}
			a, b := all[name].Models[id].Rates[0], t.Rates[0]
			if a.Input == b.Input && a.Output == b.Output && (a.CacheRead == nil || b.CacheRead == nil || *a.CacheRead == *b.CacheRead) {
				same++
			} else {
				fmt.Printf("%s/%s: its maker says %s, OpenRouter %s\n", name, id, brief(a), brief(b))
			}
		}
	}
	fmt.Printf("%d models have the same price at their maker and at OpenRouter\n", same)
}

func brief(r wire.Rate) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// encode writes one model a line, so a change is easy to read.
func encode(all map[string]wire.Seller) []byte {
	var b bytes.Buffer
	line := func(v any) string {
		var l bytes.Buffer
		e := json.NewEncoder(&l)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			fail(err)
		}
		return strings.TrimSpace(l.String())
	}
	b.WriteString("{\n")
	names := slices.Sorted(maps.Keys(all))
	for i, name := range names {
		s := all[name]
		fmt.Fprintf(&b, "%s: {\"source\": %s, \"checked\": %s, \"models\": {\n", line(name), line(s.Source), line(s.Checked))
		ids := slices.Sorted(maps.Keys(s.Models))
		for j, id := range ids {
			fmt.Fprintf(&b, "  %s: %s%s\n", line(id), line(s.Models[id]), comma(j, len(ids)))
		}
		fmt.Fprintf(&b, "}}%s\n", comma(i, len(names)))
	}
	b.WriteString("}\n")
	return b.Bytes()
}

func comma(i, n int) string {
	if i < n-1 {
		return ","
	}
	return ""
}

var errNoTable = errors.New("the price table was not found")

// rows gives the cells of every row of the first Markdown table whose heading
// begins like this, and the text after it.
func rows(page, heading string) (list [][]string, rest string, err error) {
	_, after, ok := strings.Cut(page, "\n"+heading)
	if !ok {
		return nil, "", errNoTable
	}
	_, after, _ = strings.Cut(after, "\n") // the rest of the heading
	_, after, _ = strings.Cut(after, "\n") // the line below it
	for strings.HasPrefix(after, "|") {
		var row string
		row, after, _ = strings.Cut(after, "\n")
		cells := strings.Split(strings.Trim(strings.TrimSpace(row), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		list = append(list, cells)
	}
	return list, after, nil
}

var number = regexp.MustCompile(`^\\?\$(\d+(?:\.\d+)?)$`)

// dollars reads a price that stands alone. A dash means there is none.
func dollars(s string) (*float64, error) {
	if s == "-" || s == "—" {
		return nil, nil
	}
	m := number.FindStringSubmatch(s)
	if m == nil {
		return nil, fmt.Errorf("%q is not a price", s)
	}
	f, err := strconv.ParseFloat(m[1], 64)
	return &f, err
}

// prices reads several at once.
func prices(cells []string) ([]*float64, error) {
	var list []*float64
	for _, c := range cells {
		p, err := dollars(c)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, nil
}
