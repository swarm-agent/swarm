package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"swarm/app/src/looks"
	"swarm/wire"
)

// The character of the companion is a design: one text, see docs/avatar.md. Swarm keeps the one that is worn and the
// last ones before it, so that every client shows the same. It cannot draw, so it checks only what any text can be
// checked for, with the same limits as app/src/design.rs. The rest is up to whoever draws it.
//
// They are few and count as they are in memory, like the settings: see own.go.

const (
	mostDesigns = 10     // before the one that is worn
	mostDesign  = 16_000 // bytes
	mostCalled  = 24     // letters of its name
)

// Designs gives what is worn and what was before, with the event number that this matches.
func (c *Core) Designs(ctx context.Context) (wire.Designs, error) {
	c.hub.mu.Lock()
	d := wire.Designs{Seq: c.hub.head, Before: []wire.Design{}} // before the rest, as in Sessions
	c.hub.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.designs) > 0 {
		worn := c.designs[0]
		d.Worn, d.Before = &worn, append(d.Before, c.designs[1:]...)
	}
	return d, ctx.Err()
}

// Wear puts on a design for every client. The person does it with a request, and the companion with a ready one, or with
// WearTried after a client drew and checked the design: nothing here does.
func (c *Core) Wear(ctx context.Context, in wire.Wear) (d wire.Design, err error) {
	if (in.ID == "") == (in.Text == "") {
		return d, refuse("give the text of a design, or the id of one from before")
	}
	if in.ID == "" {
		d.Text = plainDesign(in.Text)
		if d.Name, err = checkDesign(d.Text); err != nil {
			return d, err
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		list := c.designs
		if t.designs != nil { // another change that is saved together with this one
			list = t.designs
		}
		i := slices.IndexFunc(list, func(o wire.Design) bool { return o.ID == in.ID || in.ID == "" && o.Text == d.Text })
		switch {
		case i == 0: // so a retry changes nothing
			d = list[0]
			return nil
		case i > 0:
			d = list[i]
		case in.ID != "":
			return notThere{fmt.Errorf("there is no design %s any more: the last %d are kept", in.ID, mostDesigns)}
		default:
			d.ID = newID("d")
		}
		d.At = t.now
		now := []wire.Design{d}
		for j, o := range list {
			if j != i && len(now) <= mostDesigns {
				now = append(now, o)
			}
		}
		if err := t.putDesigns(now); err != nil {
			return err
		}
		t.designs = now
		return t.event(wire.Event{Design: &d})
	})
	return d, err
}

// plainDesign is a text as it is kept, wherever it was pasted from.
func plainDesign(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

// checkDesign gives the name in a design, or says what is wrong with the text.
func checkDesign(text string) (name string, err error) {
	if err := errors.Join(short("the design", text, mostDesign), noSecret(text)); err != nil {
		return "", err
	}
	// What is no UTF-8 arrives as utf8.RuneError.
	if strings.ContainsFunc(text, func(r rune) bool { return r == utf8.RuneError || unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return "", refuse("a design is only text, and this has something else in it")
	}
	for l := range strings.Lines(text) {
		key, value, _ := strings.Cut(l, ":")
		if key = strings.TrimSpace(key); key == "shape" {
			break // all after it is the function
		}
		if key != "name" {
			continue
		}
		name = strings.TrimSpace(value)
		if n := utf8.RuneCountInString(name); n == 0 || n > mostCalled || strings.ContainsFunc(name, unicode.IsControl) {
			return "", refuse("the name of a design has to have 1 to %d letters", mostCalled)
		}
	}
	if name == "" {
		return "", refuse(`the design has no name: it needs a line like "name: Pip"`)
	}
	return name, nil
}

// nameTaken says whether another look has this name: Pip, the one that is worn or one from before. A new look is made from
// one of them, and easily keeps its name. A text that is there already is no other look.
func (c *Core) nameTaken(name, text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	all := append([]wire.Design{{Name: "Pip", Text: plainDesign(looks.Pip)}}, c.designs...)
	return !slices.ContainsFunc(all, func(d wire.Design) bool { return d.Text == text }) &&
		slices.ContainsFunc(all, func(d wire.Design) bool { return strings.EqualFold(d.Name, name) })
}

// putDesigns saves all of them in place of those that are there.
func (t *Tx) putDesigns(list []wire.Design) error {
	if _, err := t.exec("delete from designs"); err != nil {
		return err
	}
	for i, d := range list {
		if _, err := t.exec("insert into designs values(?,?,?,?,?)", i, d.ID, d.Name, d.Text, d.At); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) readDesigns() error {
	rows, err := c.r.QueryContext(context.Background(), "select id,name,text,at from designs order by n")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var d wire.Design
		if err := rows.Scan(&d.ID, &d.Name, &d.Text, &d.At); err != nil {
			return err
		}
		c.designs = append(c.designs, d)
	}
	return rows.Err()
}
