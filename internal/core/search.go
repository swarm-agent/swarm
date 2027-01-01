package core

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"swarm/wire"
)

const (
	mostFound   = 20              // threads
	mostPlaces  = 2               // of one thread
	searches    = 6 * time.Second // then it says how far it came: another computer waits for the answer
	around      = 100             // letters before and after what was found
	saidQuery   = "select n,role,text,at from messages where session=? and role in ('user','assistant','companion') and text<>'' order by n desc"
	threadQuery = sessionCols + " where kind='chat' order by updated desc,id"
)

// Chats lists every chat, those that changed last first.
func (c *Core) Chats(ctx context.Context) ([]wire.Session, error) {
	return c.sessions(ctx, threadQuery)
}

// Search finds threads by their title and by what the person, the thread and the companion wrote there. All words have to be in one
// message, except those that are in the title.
func (c *Core) Search(ctx context.Context, text string) (f wire.Found, err error) {
	var words []string
	for _, w := range strings.Fields(lower(text)) {
		if w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }); w != "" && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return f, refuse("say which words to look for")
	}
	all, err := c.Chats(ctx)
	if err != nil {
		return f, err
	}
	end, marks := time.Now().Add(searches), c.Marks()
	missing := func(s wire.Session) (list []string) { // from its title
		title := lower(s.Title)
		for _, w := range words {
			if !strings.Contains(title, w) {
				list = append(list, w)
			}
		}
		return
	}
	f.Threads = []wire.Hit{}
	var rest []wire.Session
	look := func(s wire.Session, words []string, titled bool) error {
		if len(f.Threads) == mostFound || time.Now().After(end) {
			if titled && len(f.Threads) < mostFound {
				f.Threads = append(f.Threads, wire.Hit{Thread: s, InTitle: true})
			} else {
				f.Left++
			}
			return nil
		}
		places, err := c.places(ctx, s.ID, words)
		if titled || len(places) > 0 {
			f.Threads = append(f.Threads, wire.Hit{Thread: s, InTitle: titled, Places: places})
		}
		return err
	}
	for _, s := range all {
		if len(missing(s)) > 0 {
			rest = append(rest, s)
		} else if err := look(s, words, true); err != nil {
			return f, err
		}
	}
	for _, s := range rest {
		if err := look(s, missing(s), false); err != nil {
			return f, err
		}
	}
	for i := range f.Threads {
		h := &f.Threads[i]
		h.Archived, h.Pinned = marks[wire.Archived+h.Thread.ID], marks[wire.Pinned+h.Thread.ID]
	}
	return f, nil
}

func (c *Core) places(ctx context.Context, thread string, words []string) (list []wire.Place, err error) {
	rows, err := c.r.QueryContext(ctx, saidQuery, thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for len(list) < mostPlaces && rows.Next() {
		var p wire.Place
		if err := rows.Scan(&p.N, &p.Role, &p.Text, &p.At); err != nil {
			return nil, err
		}
		low := lower(p.Text)
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
			continue
		}
		p.Text = excerpt(p.Text, utf8.RuneCountInString(low[:strings.Index(low, words[0])]))
		list = append(list, p)
	}
	return list, rows.Err()
}

// lower keeps the number of letters, so that a place in it is the same place in the text.
func lower(s string) string { return strings.Map(unicode.ToLower, s) }

// excerpt is what stands around a letter, in one line.
func excerpt(text string, at int) string {
	all := []rune(text)
	from, to := max(at-around, 0), min(at+around, len(all))
	s := strings.Join(strings.Fields(string(all[from:to])), " ")
	if from > 0 {
		s = "…" + s
	}
	if to < len(all) {
		s += "…"
	}
	return s
}
