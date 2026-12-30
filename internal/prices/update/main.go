// Command update makes the price list from swarm-models, the one place where models
// and their prices are kept. To change a price, change it there and run this again.
//
//	go run ./internal/prices/update            from the folder next to this one
//	go run ./internal/prices/update <folder>   from another one
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"swarm/internal/prices"
	"swarm/wire"
)

const file = "internal/prices/list.json"

// Codex is not here: swarm-models has no prices for it.
var sellers = []string{"anthropic", "elevenlabs", "fireworks", "google", "openai", "openrouter"}

// maybe are not in every swarm-models yet.
var maybe = []string{"elevenlabs"}

// voices are the sellers whose models Swarm can hear and speak with.
var voices = []string{"elevenlabs", "google", "openai"}

// model is what this needs of a model in swarm-models.
type model struct {
	ID      string `json:"model_id"`
	Name    string `json:"display_name"`
	Context int64  `json:"context_window_tokens"`
	Limits  struct {
		Context int64 `json:"context_window_tokens"`
		Output  int64 `json:"max_output_tokens"`
	}
	Status     string `json:"availability_status"`
	Modalities struct{ Input, Output []string }
	Can        struct {
		Pictures *bool `json:"supports_image_input"` // null: not known
		PDF      *bool `json:"supports_pdf_input"`
		Audio    *bool `json:"supports_audio_input"`
		Video    *bool `json:"supports_video_input"`
	} `json:"capabilities"`
	Pricing struct {
		Input   *float64 `json:"input_price_per_million_tokens"`
		Output  *float64 `json:"output_price_per_million_tokens"`
		Cached  *float64 `json:"cached_input_price_per_million_tokens"`
		Billing struct{ Lines []line }
	}
	Sources []struct {
		URL     string `json:"source_url"`
		Fetched string `json:"fetched_at"`
		Fields  []string
	}
	Own struct {
		Fireworks struct {
			Path string `json:"request_model_path"`
		}
		OpenRouter struct{ Pricing *tokenPrices }
	} `json:"provider_specific"`
}

// line is one price for one kind of token under some conditions.
type line struct {
	Billable, Unit string
	USD            float64 `json:"price_usd"`
	If             struct {
		Tier    string `json:"service_tier"`
		Cache   string `json:"cache_operation"`
		Cached  bool
		Minutes int    `json:"ttl_minutes"`
		Above   int64  `json:"prompt_tokens_gt"`
		From    string `json:"effective_from"`
	} `json:"conditions"`
}

func main() {
	from := "../swarm-models"
	if len(os.Args) > 1 {
		from = os.Args[1]
	}
	old, now := map[string]wire.Seller{}, map[string]wire.Seller{}
	if b, err := os.ReadFile(file); err == nil {
		check(json.Unmarshal(b, &old))
	}
	for _, name := range sellers {
		s, err := read(filepath.Join(from, "dist/v1/models", name+".json"), slices.Contains(voices, name))
		if errors.Is(err, os.ErrNotExist) && slices.Contains(maybe, name) {
			fmt.Printf("%s: not there yet\n", name)
			continue
		}
		if err != nil {
			check(fmt.Errorf("%s: %w", name, err))
		}
		now[name] = s
		changes(name, "models", rates(old[name].Models), rates(s.Models))
		changes(name, "that hear", voiceRates(old[name].Hear), voiceRates(s.Hear))
		changes(name, "that speak", voiceRates(old[name].Speak), voiceRates(s.Speak))
	}
	check(os.WriteFile(file, encode(now), 0o644))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "prices:", err)
		os.Exit(1)
	}
}

// read takes the models of one seller that write only text and have a price, and with voice those
// that hear or speak.
func read(path string, voice bool) (s wire.Seller, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	var in struct {
		Models      []model
		Recommended map[string]struct{ Model, Thinking string } `json:"recommendations"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return s, err
	}
	for theirs, ours := range map[string]string{"orchestrator": "orchestrator", "task": "tasks"} {
		if r, ok := in.Recommended[theirs]; ok {
			if s.Recommended == nil {
				s.Recommended = map[string]wire.Agent{}
			}
			s.Recommended[ours] = wire.Agent{Model: r.Model, Effort: r.Thinking}
		}
	}
	s.Models = map[string]wire.Priced{}
	hear, speak := in.Recommended[wire.Hear].Model, in.Recommended[wire.Speak].Model
	for _, m := range in.Models {
		for _, from := range m.Sources {
			if day, _, _ := strings.Cut(from.Fetched, "T"); day > s.Checked {
				s.Checked = day
			}
			if s.Source == "" && slices.ContainsFunc(from.Fields, func(f string) bool { return strings.HasPrefix(f, "pricing") }) {
				s.Source = from.URL
			}
		}
		if voice {
			hears, speaks := m.voice()
			if hears || m.ID == hear {
				s.Hear = m.add(s.Hear, wire.Hear, hear)
			}
			if speaks || m.ID == speak {
				s.Speak = m.add(s.Speak, wire.Speak, speak)
			}
			if hears || speaks {
				continue
			}
		}
		if !slices.Equal(m.Modalities.Output, []string{"text"}) || strings.HasSuffix(m.ID, ":batch") {
			continue
		}
		rates, err := m.rates()
		if err != nil {
			fmt.Printf("%s is left out: %v\n", m.ID, err)
			continue
		}
		if len(rates) == 0 {
			continue
		}
		id := or(m.Own.Fireworks.Path, m.ID)
		if bare := prices.Undated(id); !slices.ContainsFunc(in.Models, func(o model) bool { return o.ID == bare }) {
			id = bare // it is found by its name with the day, too
		}
		if _, twice := s.Models[id]; twice {
			return s, fmt.Errorf("%s is there twice", id)
		}
		it := wire.Priced{Name: m.Name, Context: or(m.Context, m.Limits.Context), Output: m.Limits.Output, Pictures: slices.Contains(m.Modalities.Input, "image"), Rates: rates}
		if !it.Pictures && m.Can.Pictures == nil {
			it.Unknown = []string{wire.KindPicture}
		}
		if m.Can.PDF == nil {
			it.Unknown = append(it.Unknown, wire.KindPDF)
		} else if *m.Can.PDF { // OpenRouter says it of every model, and turns it into text for those that take no file
			it.PDF = slices.Contains(m.Modalities.Input, "file")
			it.PDFText = !it.PDF
		}
		for _, k := range []struct {
			kind string
			can  *bool
			to   *bool
		}{{wire.KindAudio, m.Can.Audio, &it.Audio}, {wire.KindVideo, m.Can.Video, &it.Video}} {
			if k.can == nil {
				it.Unknown = append(it.Unknown, k.kind)
			} else {
				*k.to = *k.can
			}
		}
		s.Models[id] = it
	}
	if len(s.Models) == 0 && s.Hear == nil && s.Speak == nil {
		return s, fmt.Errorf("no model has a price")
	}
	return s, nil
}

func or[T comparable](a, b T) T {
	var none T
	if a == none {
		return b
	}
	return a
}

// rates are the normal prices of a model, the one that counts for every request first.
// None means the price is not known.
func (m model) rates() (list []wire.Rate, err error) {
	if p := m.Own.OpenRouter.Pricing; p != nil {
		list, err = p.rates(strings.Contains(m.ID, "google/"))
	} else if list, err = fromLines(m.Pricing.Billing.Lines); len(list) == 0 && err == nil && m.Pricing.Input != nil && m.Pricing.Output != nil {
		list = []wire.Rate{{Input: *m.Pricing.Input, CacheRead: m.Pricing.Cached, Output: *m.Pricing.Output}}
	}
	if err != nil || len(list) == 0 {
		return nil, err
	}
	if list[0].Above != 0 || list[0].From != "" {
		return nil, fmt.Errorf("it has no normal price")
	}
	for _, r := range list {
		if r.CacheRead != nil && *r.CacheRead > r.Input || r.Input < 0 || r.Output < 0 || r.Input > 1000 || r.Output > 5000 {
			return nil, fmt.Errorf("a price cannot be right: %s", brief(r))
		}
	}
	return list, nil
}

// fromLines puts the prices together that count at the same time and size: those for text, and with them those for sound and video.
// Batches and other speeds are left out.
func fromLines(lines []line) (list []wire.Rate, err error) {
	type when struct {
		from  string
		above int64
	}
	type rate struct{ in, out, read, write, long, audio, audioRead, video *float64 }
	all := map[when]*rate{}
	for _, l := range lines {
		if l.Unit != "million_tokens" || l.If.Tier != "standard" || !slices.Contains([]string{"text_input", "text_output", "audio_input", "video_input"}, l.Billable) {
			continue
		}
		at := when{l.If.From, l.If.Above}
		if all[at] == nil {
			all[at] = &rate{}
		}
		r := all[at]
		var p **float64
		switch {
		case l.Billable == "text_output":
			p = &r.out
		case l.Billable == "audio_input" && (l.If.Cached || l.If.Cache == "read"):
			p = &r.audioRead
		case l.Billable != "text_input" && (l.If.Cached || l.If.Cache != ""):
			continue
		case l.Billable == "audio_input":
			p = &r.audio
		case l.Billable == "video_input":
			p = &r.video
		case l.If.Cached || l.If.Cache == "read":
			p = &r.read
		case l.If.Cache == "write" && l.If.Minutes > 30:
			p = &r.long
		case l.If.Cache == "write":
			p = &r.write
		case l.If.Cache == "":
			p = &r.in
		default:
			return nil, fmt.Errorf("%q is not known for a cache", l.If.Cache)
		}
		if *p != nil {
			return nil, fmt.Errorf("two prices for the same: %+v", l)
		}
		*p = &l.USD
	}
	for at, r := range all {
		if r.in == nil && r.out == nil && r.read == nil && r.write == nil && r.long == nil {
			continue // only sound or video
		}
		if r.in == nil || r.out == nil {
			return nil, nil // it is sold for more than text
		}
		it := wire.Rate{From: at.from, Above: at.above, Input: *r.in, CacheRead: r.read, CacheWrite: r.write, CacheWriteLong: r.long, Output: *r.out}
		media(&it, r.audio, r.audioRead, r.video)
		list = append(list, it)
	}
	slices.SortFunc(list, func(a, b wire.Rate) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return int(a.Above - b.Above)
	})
	return list, nil
}

// media adds the prices for sound and video, if they are not those of all other input.
func media(r *wire.Rate, audio, audioRead, video *float64) {
	if audio != nil && audioRead == nil && *audio == r.Input {
		audioRead = r.CacheRead
	}
	if audio != nil && (*audio != r.Input || audioRead != nil && (r.CacheRead == nil || *audioRead != *r.CacheRead)) {
		r.Audio, r.AudioRead = audio, audioRead
	}
	if video != nil && *video != r.Input {
		r.Video = video
	}
}

// tokenPrices is how OpenRouter gives them: dollars for one token, as text. Its
// other prices are for long requests, or for some hours of the day.
type tokenPrices struct {
	Prompt, Completion string
	Read               string `json:"input_cache_read"`
	Write              string `json:"input_cache_write"`
	WriteLong          string `json:"input_cache_write_1h"`
	Audio              string
	AudioRead          string `json:"input_audio_cache"`
	Above              int64  `json:"min_prompt_tokens"`
	Overrides          []tokenPrices
}

func (p tokenPrices) rates(google bool) (list []wire.Rate, err error) {
	for i, q := range append([]tokenPrices{p}, p.Overrides...) {
		if strings.HasPrefix(q.Prompt, "-") || i > 0 && q.Above == 0 {
			return nil, nil // it changes with the model that is chosen, or by the hour
		}
		million := func(s string) *float64 {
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
		in, out := million(q.Prompt), million(q.Completion)
		if in == nil || out == nil {
			return nil, fmt.Errorf("a price is missing")
		}
		r := wire.Rate{Above: q.Above, Input: *in, Output: *out, CacheRead: million(q.Read), CacheWrite: million(q.Write), CacheWriteLong: million(q.WriteLong)}
		if w := r.CacheWrite; w != nil && google {
			*w = math.Round((*w+r.Input)*1e6) / 1e6 // theirs is only for keeping it, on top of reading it
		}
		media(&r, million(or(q.Audio, p.Audio)), million(or(q.AudioRead, p.AudioRead)), nil)
		list = append(list, r)
	}
	return list, err
}

func brief(r wire.Rate) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// changes says what is new, so a person can see whether it makes sense.
func changes(name, what string, old, now map[string]any) {
	if len(old)+len(now) == 0 {
		return
	}
	var added, gone, other []string
	for _, id := range slices.Sorted(maps.Keys(now)) {
		if o, ok := old[id]; !ok {
			added = append(added, id)
		} else if !reflect.DeepEqual(o, now[id]) {
			other = append(other, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		if _, ok := now[id]; !ok {
			gone = append(gone, id)
		}
	}
	fmt.Printf("%s: %d %s\n", name, len(now), what)
	for _, l := range []struct {
		what string
		ids  []string
	}{{"new", added}, {"gone", gone}, {"other price", other}} {
		if len(l.ids) > 0 {
			fmt.Printf("  %s: %s\n", l.what, strings.Join(l.ids, ", "))
		}
	}
}

// encode writes one model a line, so a change is easy to read.
func encode(all map[string]wire.Seller) []byte {
	var b bytes.Buffer
	line := func(v any) string {
		var l bytes.Buffer
		e := json.NewEncoder(&l)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			check(err)
		}
		return strings.TrimSpace(l.String())
	}
	b.WriteString("{\n")
	names := slices.Sorted(maps.Keys(all))
	for i, name := range names {
		s := all[name]
		fmt.Fprintf(&b, "%s: {\"source\": %s, \"checked\": %s, ", line(name), line(s.Source), line(s.Checked))
		if len(s.Recommended) > 0 {
			fmt.Fprintf(&b, "\"recommended\": %s, ", line(s.Recommended))
		}
		for _, v := range []struct {
			what string
			list *wire.VoiceList
		}{{wire.Hear, s.Hear}, {wire.Speak, s.Speak}} {
			if v.list == nil {
				continue
			}
			fmt.Fprintf(&b, "\n %s: {", line(v.what))
			if v.list.Recommended != "" {
				fmt.Fprintf(&b, "\"recommended\": %s, ", line(v.list.Recommended))
			}
			b.WriteString("\"models\": {\n")
			ids := slices.Sorted(maps.Keys(v.list.Models))
			for j, id := range ids {
				fmt.Fprintf(&b, "  %s: %s%s\n", line(id), line(v.list.Models[id]), comma(j, len(ids)))
			}
			b.WriteString(" }},\n ")
		}
		b.WriteString("\"models\": {\n")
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
