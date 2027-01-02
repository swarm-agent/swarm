package core

import (
	"cmp"
	"context"
	"log"
	"slices"
	"sync"
	"time"

	"swarm/wire"
)

// The Chromes that are connected, and what goes to them and comes from them.

// Chrome is one that is connected.
type Chrome struct {
	wire.Browser
	Lines chan wire.ToBrowser
	Gone  chan struct{} // closed when it is over
	ready bool          // it said which threads have the permission
}

// chromes is what is connected, and what goes on there. Nothing of it is saved.
type chromes struct {
	mu     sync.Mutex
	on     map[string]*Chrome // by the ID of the browser
	steps  map[string]*browserStep
	tabs   map[string]int64 // of each session: the tab it used last
	sites  map[string]string
	change chan struct{} // closed when a Chrome becomes ready
}

// browserStep is one that was sent and has no answer yet.
type browserStep struct {
	thread  string
	chrome  *Chrome
	waits   chan struct{} // closed once it waits for the person
	waiting bool
	done    chan wire.BrowserDid // the answer
	lost    chan string          // or why there will be none
}

// forChrome is something to send once a change is saved.
type forChrome struct {
	line wire.ToBrowser
	to   string // the ID of a browser; empty: all
	not  string // but this one
	end  string // why the steps of the thread have no answer any more
}

func (h *chromes) tell(f forChrome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f.end != "" {
		for _, s := range h.steps {
			if s.thread == f.line.Over.Thread {
				s.lose(f.end)
			}
		}
	}
	for id, ch := range h.on {
		if (f.to == "" || f.to == id) && f.not != id {
			h.send(ch, f.line)
		}
	}
}

func (s *browserStep) lose(why string) {
	select {
	case s.lost <- why:
	default:
	}
}

// send never waits. A Chrome that reads nothing is cut off, and says what it has when it connects again.
func (h *chromes) send(ch *Chrome, l wire.ToBrowser) { // mu is held
	select {
	case ch.Lines <- l:
	default:
		h.leave(ch)
	}
}

// leave takes a Chrome away. It says whether that one was still there.
func (h *chromes) leave(ch *Chrome) bool { // mu is held
	if h.on[ch.Browser.Browser] != ch {
		return false
	}
	delete(h.on, ch.Browser.Browser)
	close(ch.Gone)
	for _, s := range h.steps {
		if s.chrome == ch {
			s.lose(endedLost)
		}
	}
	return true
}

// Browsers lists the Chromes that are connected.
func (c *Core) Browsers() wire.Browsers {
	c.chromes.mu.Lock()
	defer c.chromes.mu.Unlock()
	list := []wire.Browser{}
	for _, ch := range c.chromes.on {
		list = append(list, ch.Browser)
	}
	slices.SortFunc(list, func(a, b wire.Browser) int { return cmp.Compare(a.Since, b.Since) })
	return wire.Browsers{Connected: list}
}

// Connect lets a Chrome in. The first it gets is every request that is open. Call Disconnect when it is over.
func (c *Core) Connect(ctx context.Context, in wire.BrowserWork) (*Chrome, error) {
	name, err := line("the name", in.Name, 100)
	if err != nil {
		return nil, err
	}
	if in.Browser == "" || len(in.Browser) > 100 {
		return nil, refuse("a browser says who it is, with an ID of its own")
	}
	ch := &Chrome{Browser: wire.Browser{Browser: in.Browser, Name: cmp.Or(name, "Chrome")}, Gone: make(chan struct{})}
	err = c.write(ctx, nil, func(t *Tx) error { // so that no request falls between those that are here and those that come
		list, err := listed(t.conn, "browser<>'' and browser->>'state'='asked'")
		if err != nil {
			return err
		}
		ch.Since, ch.Lines = t.now, make(chan wire.ToBrowser, len(list)+256)
		for _, s := range list {
			ch.Lines <- wire.ToBrowser{Ask: s.asksFor()}
		}
		h := &c.chromes
		h.mu.Lock()
		defer h.mu.Unlock()
		if old := h.on[in.Browser]; old != nil { // it lost the connection before Swarm did
			h.leave(old)
		}
		h.on[in.Browser] = ch
		return nil
	})
	if err != nil {
		c.Disconnect(ch)
	} else {
		go func() { // Swarm ends, and nobody waits for this answer
			select {
			case <-c.closed:
				c.Disconnect(ch)
			case <-ch.Gone:
			}
		}()
	}
	return ch, err
}

func (s *sessionRow) asksFor() *wire.BrowserAsk {
	return &wire.BrowserAsk{ID: s.browse.ID, Thread: s.ID, Title: s.Title, Why: s.browse.Why}
}

// Disconnect notes that a Chrome is gone.
func (c *Core) Disconnect(ch *Chrome) {
	c.chromes.mu.Lock()
	c.chromes.leave(ch)
	c.chromes.mu.Unlock()
	c.missing(ch.Browser.Browser)
}

// missing takes the browser from its threads if it does not come back soon. If it comes later and still has the
// permission, they have it again.
func (c *Core) missing(browser string) {
	time.AfterFunc(backWithin, func() {
		c.chromes.mu.Lock()
		back := c.chromes.on[browser] != nil
		c.chromes.mu.Unlock()
		if back || c.isClosing() {
			return
		}
		if err := c.noBrowser(context.Background(), nil, endedLost, "browser->>'browser'=? and browser->>'state' in ('on','waits')", browser); err != nil && err != ErrClosed {
			log.Printf("note that a browser is gone: %v", err)
		}
	})
}

// resumeBrowsers is for the start: no step goes on, and a Chrome that had something has to come back.
func (c *Core) resumeBrowsers() error {
	var gone []string
	err := c.write(context.Background(), nil, func(t *Tx) error {
		gone = nil
		list, err := listed(t.conn, "browser<>'' and browser->>'state' in ('on','waits')")
		if err != nil {
			return err
		}
		for _, s := range list {
			if err := t.waitsInBrowser(s.ID, false); err != nil {
				return err
			}
			if !slices.Contains(gone, s.browse.Browser) {
				gone = append(gone, s.browse.Browser)
			}
		}
		return nil
	})
	for _, b := range gone {
		c.missing(b)
	}
	return err
}

// BrowserSaid takes what a Chrome says.
func (c *Core) BrowserSaid(ctx context.Context, in wire.FromBrowser) error {
	c.chromes.mu.Lock()
	ch := c.chromes.on[in.Browser]
	if ch != nil && (in.Mode == wire.BrowserAuto || in.Mode == wire.BrowserBypass) {
		ch.Mode = in.Mode
	}
	var st *browserStep
	if in.Waits != nil {
		st = c.chromes.steps[in.Waits.ID]
	} else if in.Did != nil {
		st = c.chromes.steps[in.Did.ID]
	}
	if st != nil && st.chrome == ch && ch != nil {
		if in.Did != nil {
			select {
			case st.done <- *in.Did:
			default: // the first answer counts
			}
		} else if !st.waiting {
			st.waiting = true
			close(st.waits)
		}
	}
	c.chromes.mu.Unlock()
	switch {
	case ch == nil:
		return refuse("this browser is not connected to Swarm: connect first")
	case in.Answer != nil:
		return c.answerBrowser(ctx, ch, *in.Answer)
	case in.Ended != nil:
		why := map[string]string{"person": endedByPerson, "idle": endedIdle}[in.Ended.Why]
		return c.noBrowser(ctx, nil, cmp.Or(why, endedClosed), "id=? and browser->>'browser'=? and browser->>'state' in ('on','waits')", in.Ended.Thread, in.Browser)
	case in.Has != nil:
		return c.hasBrowser(ctx, ch, *in.Has)
	case in.Waits == nil && in.Did == nil && in.Mode == "":
		return refuse("this says nothing that Swarm knows")
	}
	return nil // nobody may wait for that step any more, which is no fault
}
