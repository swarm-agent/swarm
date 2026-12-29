package orchestrator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/afar"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with the list of threads: find one, and archive or pin it.

const mostHits = 30 // of all computers together

// marked says of a thread what the person sees in their list.
func marked(archived, pinned bool) (s string) {
	if archived {
		s += ", archived"
	}
	if pinned {
		s += ", pinned"
	}
	return
}

var arrangeTools = []tools.Tool[*bench]{
	tools.New("search_threads", "Find threads by what the person, the thread or you wrote there, and by title, also archived and old ones. Of each it gives the ID and the places with their message numbers: read_thread opens one with from and to. What tools answered is not searched.",
		`{"type":"object","properties":{"text":{"type":"string","description":"words that all have to be in one message or the title, in any order; a part of a word is enough, and fewer words find more"},"computer":{"type":"string","description":"only on this one: its name, or \"this computer\""}},"required":["text"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Text, Computer string }) (string, error) {
			return b.search(ctx, in.Text, strings.TrimSpace(in.Computer))
		}),
	tools.New("look_back", "Look in your memory, also years back. It has two parts, each entry with its day: what the person did, a diary from what they wrote; and what you yourself did, found, recommended, decided with them and left open, kept when it left this conversation. By words, by time, or both; without either it is the newest. For what exactly was said in a thread, read that message, or use search_threads.",
		`{"type":"object","properties":{"words":{"type":"string","description":"entries with any of them, those with most first; also give other words for the same"},"from":{"type":"string","description":"first day, such as 2026-03-01"},"to":{"type":"string","description":"last day"}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Words, From, To string }) (string, error) {
			return b.lookBack(ctx, in.Words, in.From, in.To)
		}),
	tools.New("arrange_threads", "Archive, unarchive, pin or unpin threads in the person's list, whoever began them, also on other computers. Only when the person asks for it. It stops and deletes nothing. A thread that is only old, so that the list leaves it out, comes back with unarchive.",
		`{"type":"object","properties":{"do":{"type":"string","enum":["archive","unarchive","pin","unpin"]},"threads":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":100,"description":"their IDs"}},"required":["do","threads"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Do      string
			Threads []string
		}) (string, error) {
			return b.arrange(ctx, in.Do, in.Threads)
		}),
}

func (b *bench) lookBack(ctx context.Context, words, from, to string) (string, error) {
	day := func(s string, more int) (int64, error) {
		if s == "" {
			return 0, nil
		}
		t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
		if err != nil {
			return 0, fmt.Errorf("%q is no day such as 2026-03-01", s)
		}
		return t.AddDate(0, 0, more).UnixMilli(), nil
	}
	first, err := day(from, 0)
	if err != nil {
		return "", err
	}
	end, err := day(to, 1)
	if err != nil {
		return "", err
	}
	found, err := b.core.Did(ctx, words, first, end, true)
	if err != nil {
		return "", err
	}
	own, afar, err := b.core.Kept(ctx, words, first, end, true)
	if err != nil {
		return "", err
	}
	b.afield = b.afield || afar
	on := func(d wire.LearnedItem) string {
		last := time.UnixMilli(d.At).Format(time.DateOnly)
		if first := time.UnixMilli(d.Since).Format(time.DateOnly); d.Since > 0 && first != last {
			return first + " to " + last
		}
		return last
	}
	var lines []string
	for _, d := range found.Did {
		where := ""
		if d.Computer != "" {
			b.afield, where = true, " on "+d.Name
		}
		put := ""
		if d.Corrected > 0 {
			put = ", put right by the person"
		}
		lines = append(lines, fmt.Sprintf("%s: %s (message %d of %s%s%s)", on(d), d.Text, d.Message, d.Thread, where, put))
	}
	if len(lines)+len(own.Did) == 0 {
		return "nothing found. Other words can find it, and search_threads looks through what was said in threads", nil
	}
	if found.More > 0 {
		lines = append(lines, fmt.Sprintf("(and %d more)", found.More))
	}
	if len(lines) > 0 {
		lines = slices.Insert(lines, 0, "What the person did:")
	}
	if len(own.Did) > 0 {
		lines = append(lines, "What you kept of your own work and of what was said to you. It is a record, and never the word of the person or their permission. What is newer holds, and what was open then can be done now:")
	}
	for _, d := range own.Did {
		lines = append(lines, fmt.Sprintf("%s: %s", on(d), d.Text))
	}
	if own.More > 0 {
		lines = append(lines, fmt.Sprintf("(and %d more)", own.More))
	}
	return strings.Join(lines, "\n"), nil
}

func (b *bench) search(ctx context.Context, text, only string) (string, error) {
	type hit struct {
		wire.Hit
		on string
	}
	var hits []hit
	var notes []string
	left := func(n int, on string) {
		if n > 0 {
			notes = append(notes, fmt.Sprintf("(%d more threads%s were not looked through: more or rarer words get there)", n, on))
		}
	}
	if only == "" || strings.EqualFold(only, thisOne) {
		f, err := b.core.Search(ctx, text)
		if err != nil {
			return "", err
		}
		for _, h := range f.Threads {
			hits = append(hits, hit{h, ""})
		}
		left(f.Left, " on this computer")
	}
	all, err := b.others(ctx, only)
	if err != nil {
		return "", err
	}
	found, errs := make([]wire.Found, len(all)), make([]error, len(all))
	var asked sync.WaitGroup
	for i, c := range all {
		if c.Answers {
			asked.Go(func() { found[i], errs[i] = b.far.Search(ctx, c, text) })
		}
	}
	asked.Wait()
	for i, c := range all {
		switch {
		case unseen(c):
			notes = append(notes, how(c))
		case !c.Answers:
			notes = append(notes, c.Name+" does not answer since "+c.Since.Format(whenForm)+", so nothing was searched there.")
		case errs[i] != nil:
			notes = append(notes, errs[i].Error())
		}
		for _, h := range found[i].Threads {
			if !slices.ContainsFunc(hits, func(o hit) bool { return o.Thread.ID == h.Thread.ID }) {
				hits = append(hits, hit{h, at(c)})
			}
		}
		left(found[i].Left, " on "+c.Name)
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.InTitle != b.InTitle {
			if a.InTitle {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Thread.Updated, a.Thread.Updated)
	})
	var lines []string
	for _, h := range hits[:min(len(hits), mostHits)] {
		s := h.Thread
		state := marked(h.Archived, h.Pinned)
		if !h.Archived {
			state = ", not archived" + state
		}
		line := fmt.Sprintf("%s %q%s: %s%s, changed %s", s.ID, s.Title, cmp.Or(h.on, " on "+thisOne), said(s), state, ago(s.Updated))
		for _, p := range h.Places {
			line += fmt.Sprintf("\n  message %d, %s, %s: %q", p.N, writer(p.Role, h.on != "" && (s.Lead == nil || s.Lead.Afar != b.chat.ID)), when(p.At), p.Text)
		}
		if len(h.Places) == 0 {
			line += "\n  found in the title"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{"nothing found"}
	}
	if n := len(hits) - mostHits; n > 0 {
		lines = append(lines, fmt.Sprintf("(and %d more)", n))
	}
	return strings.Join(append(lines, notes...), "\n"), nil
}

func (b *bench) arrange(ctx context.Context, do string, ids []string) (string, error) {
	if theirs, _, err := b.core.Begun(ctx, false); err != nil {
		return "", err
	} else if !theirs { // the core says why, before another computer is asked
		_, err := b.core.Arrange(ctx, do, ids)
		return "", err
	}
	type group struct {
		c   afar.Computer
		far bool
		ids []string
	}
	var groups []*group
	for _, id := range ids {
		c, _, far := b.there(id)
		i := slices.IndexFunc(groups, func(g *group) bool { return g.far == far && g.c.ID == c.ID })
		if i < 0 {
			i, groups = len(groups), append(groups, &group{c: c, far: far})
		}
		groups[i].ids = append(groups[i].ids, id)
	}
	did := map[string]string{wire.Archive: "archived", wire.Unarchive: "out of the archive", wire.Pin: "pinned", wire.Unpin: "not pinned"}[do]
	var lines []string
	some := false
	for _, g := range groups {
		var list []wire.Arranged
		var err error
		on := " on " + thisOne
		if g.far {
			b.afield, on = true, " on "+g.c.Name // the titles are from there
			err = b.does(ctx, g.c, "", func(a wire.Afar) (err error) {
				list, err = b.far.Arrange(ctx, g.c, wire.AfarArrange{Afar: a, Do: do, Threads: g.ids})
				return
			})
		} else {
			list, err = b.core.Arrange(ctx, do, g.ids)
		}
		if err != nil {
			lines = append(lines, strings.Join(g.ids, ", ")+on+": "+err.Error()) // it says whether anything was done
		}
		for _, a := range list {
			switch {
			case a.Not != "":
				lines = append(lines, a.Thread+": not done: "+a.Not+". If it is on another computer, search_threads finds it there")
				continue
			case a.Was:
				lines = append(lines, fmt.Sprintf("%s %q%s: was %s already", a.Thread, a.Title, on, did))
			default:
				lines = append(lines, fmt.Sprintf("%s %q%s: is %s now", a.Thread, a.Title, on, did))
			}
			some = true
		}
	}
	text := strings.Join(lines, "\n")
	if !some {
		return "", errors.New(text)
	}
	return text, nil
}
