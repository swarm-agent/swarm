package completions

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"

	"swarm/internal/provider"
)

// For a model that cannot read a PDF itself, OpenRouter turns it into text, and that costs money for each page. It gives the text as an
// annotation of the answer. Whoever sends that back on an answer after the PDF does not pay again:
// https://openrouter.ai/docs/guides/overview/multimodal/pdfs#skip-parsing-costs.

const native = "native" // nothing is made of it

// pdf is one in the conversation.
type pdf struct {
	at       int // its message in said
	id, name string
	read     json.RawMessage // the annotation; nil: not there yet
}

// keep notes the PDFs of the message that said gets next.
func (c *chat) keep(all []provider.Picture) {
	for _, p := range all {
		if p.PDF {
			c.pdfs = append(c.pdfs, pdf{len(c.said), p.ID, p.Name, p.Read})
		}
	}
}

// unread is the first PDF that the next request pays for, or -1.
func (c *chat) unread() int {
	if c.PDF == native {
		return -1
	}
	return slices.IndexFunc(c.pdfs, func(p pdf) bool { return p.read == nil })
}

// withRead is the conversation with what was read from its PDFs.
func (c *chat) withRead() []map[string]any {
	said := slices.Clone(c.said)
	if c.PDF == native {
		return said
	}
	back := map[string]bool{}
	for _, p := range c.pdfs {
		if p.read == nil || back[p.id] {
			continue
		}
		back[p.id] = true
		i := p.at
		for i < len(said) && said[i]["role"] != "assistant" {
			i++
		}
		if i == len(said) { // there is no answer yet, as after a try that failed
			said = append(said, map[string]any{"role": "assistant", "content": "I have the PDF."})
		}
		m := maps.Clone(said[i])
		notes, _ := m["annotations"].([]json.RawMessage)
		m["annotations"] = append(slices.Clip(notes), p.read)
		said[i] = m
	}
	return said
}

// hash names what was read; empty if an annotation is of another kind.
func hash(note json.RawMessage) (id, name string) {
	var n struct {
		Type string
		File struct{ Hash, Name string }
	}
	if json.Unmarshal(note, &n) != nil || n.Type != "file" {
		return "", ""
	}
	return n.File.Hash, n.File.Name
}

// took keeps what came back of PDFs after a request, also with an error. What an answer does not have would be paid for again.
func (c *chat) took(notes []json.RawMessage, failed error) {
	if c.unread() < 0 {
		return
	}
	var e *provider.Error
	if errors.As(failed, &e) && e.Said != nil {
		var in struct {
			Error struct {
				Metadata struct {
					Notes []json.RawMessage `json:"file_annotations"`
				}
			}
		}
		json.Unmarshal(e.Said, &in)
		notes = append(notes, in.Error.Metadata.Notes...)
	}
	known := map[string]bool{"": true}
	for _, p := range c.pdfs {
		id, _ := hash(p.read)
		known[id] = true
	}
	tell := func(id string, as json.RawMessage) {
		if c.set.Reads != nil {
			c.set.Reads(id, as)
		}
	}
	for _, note := range notes {
		id, name := hash(note)
		i := slices.IndexFunc(c.pdfs, func(p pdf) bool { return p.read == nil && p.name == name })
		if i < 0 {
			i = c.unread()
		}
		if known[id] || i < 0 {
			continue
		}
		known[id] = true
		of := c.pdfs[i].id
		for j := range c.pdfs {
			if c.pdfs[j].id == of {
				c.pdfs[j].read = note
			}
		}
		tell(of, note)
	}
	if failed == nil {
		for _, p := range c.pdfs {
			if p.read == nil {
				tell(p.id, nil)
			}
		}
	}
}

// charged is what OpenRouter says that it took for a request, in billionths of a dollar. With a key of the person at the maker of
// the model, what that one takes is beside it.
func (a *answer) charged() int64 {
	cost := a.used.Cost
	if a.used.Own {
		cost += a.used.Costs.Upstream
	}
	return int64(math.Round(cost * 1e9))
}
