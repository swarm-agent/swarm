package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"swarm/wire"
)

// Swarm cannot draw, so a client does it. One that can says so when it follows the live stream, and gets a
// drawing there: one of them, once. What it answers is a request of its own. So Swarm knows at once when it went away.

const (
	drawFor   = 45 * time.Second // on software graphics and a busy computer the app needs 10
	mostWrong = 2000             // bytes of what is wrong with a design
)

// drawing is one that a client makes now.
type drawing struct {
	by   *Sub
	done chan wire.Drawn // closed if the client went away
}

// leave takes a client away, with what it draws. h.mu is held.
func (h *hub) leave(s *Sub) {
	delete(h.subs, s)
	for id, d := range h.drawings {
		if d.by == s {
			delete(h.drawings, id)
			close(d.done)
		}
	}
}

// ask gives a design to the client that came last of those that can draw, because that one is there most surely.
func (h *hub) ask(text string) (id string, done chan wire.Drawn, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var by *Sub
	for s := range h.subs {
		if s.draws && (by == nil || s.n > by.n) {
			by = s
		}
	}
	if by == nil {
		return "", nil, refuse("nothing that can draw is connected to Swarm now, so nobody can see what this looks like. Swarm's app on Linux draws it while it is open, also behind other windows")
	}
	id, done = newID("w"), make(chan wire.Drawn, 1)
	h.drawings[id] = drawing{by, done}
	select {
	case by.C <- Encode(wire.Frame{Draw: &wire.Drawing{ID: id, Text: text}}):
	default: // too slow, as in send
		h.dropped++
		h.leave(by)
		close(by.C)
	}
	return id, done, nil
}

// draw lets a client make pictures of a design. The error is what is wrong with it, or why nobody could draw it.
func (c *Core) draw(ctx context.Context, text string) ([]byte, error) {
	id, done, err := c.hub.ask(text)
	if err != nil {
		return nil, err
	}
	defer func() {
		c.hub.mu.Lock()
		delete(c.hub.drawings, id)
		c.hub.mu.Unlock()
	}()
	limit := time.NewTimer(drawFor)
	defer limit.Stop()
	select {
	case d, ok := <-done:
		switch {
		case !ok:
			return nil, refuse("the app that was drawing this went away before it had finished, so nobody saw what it looks like. Try it again")
		case d.Wrong != "":
			return nil, refuse("this design cannot be drawn: %s", d.Wrong)
		}
		if _, _, err := c.album.check(d.PNG); err != nil {
			return nil, refuse("the picture that the app made cannot be used: %w", err)
		}
		return d.PNG, nil
	case <-limit.C:
		return nil, refuse("the app did not draw this within %d seconds, so nobody saw what it looks like", int(drawFor.Seconds()))
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// Drawn takes what a client made of a drawing that it was given.
func (c *Core) Drawn(ctx context.Context, id string, in wire.Drawn) error {
	in.Wrong = strings.TrimSpace(in.Wrong)
	if (len(in.PNG) == 0) == (in.Wrong == "") {
		return refuse("give the picture, or what is wrong with the design")
	}
	if len(in.Wrong) > mostWrong {
		in.Wrong = strings.ToValidUTF8(in.Wrong[:mostWrong], "")
	}
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	d, ok := c.hub.drawings[id]
	if !ok {
		return notThere{fmt.Errorf("nobody waits for the drawing %s any more", id)}
	}
	delete(c.hub.drawings, id)
	d.done <- in
	return ctx.Err()
}

// tried is the last design that the companion let a client draw.
type tried struct {
	text string // empty if something was wrong with it
	step int    // of the companion
}

// TryDesign is for the companion: a picture of the nine states of a design, or what is wrong with it.
// same says that it is still the look whose name it has, a little changed.
func (c *Core) TryDesign(ctx context.Context, text string, same bool) ([]byte, error) {
	c.setTried(tried{})
	text = plainDesign(text)
	name, err := checkDesign(text)
	if err != nil {
		return nil, err
	}
	if !same && c.nameTaken(name, text) {
		return nil, refuse("another look is called %s already. If this is a new look, give it a name of its own in its line name, such as Snail for a snail. Only if it is still %s, a little changed, try it with same", name, name)
	}
	png, err := c.draw(ctx, text)
	if err != nil {
		return nil, err
	}
	s, err := c.session(ctx, c.companion)
	if err != nil {
		return nil, err
	}
	c.setTried(tried{text, s.Steps})
	return png, nil
}

func (c *Core) setTried(t tried) {
	c.mu.Lock()
	c.tried = t
	c.mu.Unlock()
}

// WearTried puts on what the companion tried last. It has to have been drawn, and the companion to have got the pictures:
// what it asks for in the same step as the pictures, it asked for without them.
func (c *Core) WearTried(ctx context.Context) (d wire.Design, err error) {
	c.mu.Lock()
	t := c.tried
	c.mu.Unlock()
	if t.text == "" {
		return d, refuse("there is nothing to wear: only a design that was tried just before and drawn without a complaint can be worn")
	}
	s, err := c.session(ctx, c.companion)
	if err != nil {
		return d, err
	}
	if s.Steps <= t.step {
		return d, refuse("you have not seen the pictures yet. Look at them first, and wear it only if they are right")
	}
	if d, err = c.Wear(ctx, wire.Wear{Text: t.text}); err == nil {
		c.setTried(tried{})
	}
	return d, err
}
