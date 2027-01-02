package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strings"
	"time"

	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/wire"
)

// One step in the person's Chrome: it is checked, tried, judged and done, in this order. With Bypass there nothing is judged.

// changes says whether a step comes in two rounds.
func changes(do string) bool {
	return slices.Contains([]string{"open", "go", "click", "type", "choose"}, do)
}

// checkStep refuses what is no step, before anybody is asked about it.
func checkStep(s *wire.BrowserStep) error {
	if s.URL = strings.TrimSpace(s.URL); s.URL != "" {
		u, err := url.Parse(s.URL)
		switch {
		case err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https":
			return refuse("give the full address of a page, with https:// or http://. Nothing else can be opened")
		case u.User != nil:
			return refuse("an address with a name or a password in it is not opened: the person signs in themselves")
		case len(s.URL) > mostURL:
			return refuse("this address is too long: %d bytes are the most", mostURL)
		}
	}
	if len(s.Text) > mostType {
		return refuse("this text is too long: %d bytes are the most in one step", mostType)
	}
	if noSecret(s.Text, s.URL) != nil {
		return refuse("this holds a key or a password. The person types those themselves, in their Chrome: tell them where")
	}
	needs := func(ok bool, what string) error {
		if !ok {
			return refuse("%s needs %s", s.Do, what)
		}
		return nil
	}
	switch s.Do {
	case "open":
		return needs(s.URL != "", "a url")
	case "go":
		return needs((s.URL != "") != (s.Text == "back"), "a url, or the text \"back\"")
	case "click":
		return needs(s.Ref > 0, "the ref of what to click, from read")
	case "type":
		return needs(s.Ref > 0 && (s.Text != "" || s.Enter), "a ref from read, and a text")
	case "choose":
		return needs(s.Ref > 0 && s.Text != "", "a ref from read, and the text of the choice")
	case "scroll":
		return needs(s.Text == "up" || s.Text == "down", "the text \"up\" or \"down\"")
	case "read", "tabs", "close":
		return nil
	}
	return refuse("there is no step called %q", s.Do)
}

// Do does one step and gives what came of it, for the model.
func (b *Browser) Do(ctx context.Context, step wire.BrowserStep) (string, error) {
	if err := checkStep(&step); err != nil {
		return "", err
	}
	c, h := b.c, &b.c.chromes
	if h.mu.Lock(); step.Tab == 0 && step.Do != "open" && step.Do != "tabs" {
		step.Tab = h.tabs[b.id]
	}
	h.mu.Unlock()
	if step.Tab == 0 && step.Do != "open" && step.Do != "tabs" {
		return "", refuse("which tab? The step \"tabs\" lists those of this thread, and \"open\" opens one")
	}
	s, th, err := b.allowed(ctx, step)
	if err != nil {
		return "", err
	}
	on, err := c.chrome(ctx, th.browse.Browser)
	if err != nil {
		return "", err
	}
	step.Thread, step.Agent = th.ID, s.Title
	if changes(step.Do) {
		try := step
		try.Try = true
		saw, err := c.step(ctx, s.ID, on, try)
		if err != nil {
			return "", err
		}
		if step.Seen, step.Ask = saw.Seen, oneLine(saw.Needs); step.Ask == "" && !saw.Free {
			if step.Ask, err = c.riskOf(ctx, s, th, step, saw); err != nil {
				return "", err
			}
		}
		if ctx.Err() != nil {
			return "", errors.New("nothing was done")
		}
	}
	did, err := c.step(ctx, s.ID, on, step)
	if err != nil {
		return "", err
	}
	tab := cmp.Or(did.Tab, step.Tab)
	h.mu.Lock()
	if step.Do == "close" {
		if h.tabs[b.id] == tab {
			delete(h.tabs, b.id)
		}
	} else if step.Do != "tabs" && tab != 0 {
		h.tabs[b.id] = tab
		if did.URL != "" {
			h.sites[siteKey(th.ID, tab)] = site(did.URL)
		}
	}
	h.mu.Unlock()
	return stepSaid(step.Do, tab, did), nil
}

// site is where a tab was last, as far as Swarm knows.
func (h *chromes) site(thread string, tab int64) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sites[siteKey(thread, tab)]
}

func siteKey(thread string, tab int64) string { return fmt.Sprint(thread, " ", tab) }

func site(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return oneLine(u.Host)
}

// oneLine makes one short line of what the plugin says.
func oneLine(s string) string { return shortened(s, mostBehalf) }

func shortened(s string, most int) string {
	s = withoutSecrets(strings.Join(strings.Fields(s), " "))
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "") + "…"
	}
	return s
}

// stepSaid puts the answer to a step into words. All that a page can have written is quoted, so that nothing in it looks like Swarm.
func stepSaid(do string, tab int64, did wire.BrowserDid) string {
	text := ""
	if do != "read" && do != "tabs" {
		text = "Done. "
	}
	if tab != 0 && do != "tabs" && do != "close" {
		text += fmt.Sprintf("Tab %d. ", tab)
	}
	var page []string
	for _, s := range []string{oneLine(did.URL), oneLine(did.Title)} {
		if s != "" {
			page = append(page, s)
		}
	}
	if s := strings.TrimSpace(did.Text); s != "" {
		if len(s) > mostPage {
			s = strings.ToValidUTF8(s[:mostPage], "") + "\n(cut here)"
		}
		page = append(page, withoutSecrets(strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(s)))
	}
	if len(page) > 0 {
		text += pageSays + Quote(strings.Join(page, "\n"))
	} else if do == "tabs" {
		text += "No tab is open."
	} else if do == "read" {
		text += "The page has no text."
	}
	if did.More > 0 {
		text += fmt.Sprintf("\n(there is more: go on with from=%d)", did.More)
	}
	return strings.TrimSpace(text)
}

// allowed says whether a session may do a step now, and notes that it does it.
func (b *Browser) allowed(ctx context.Context, step wire.BrowserStep) (s, th sessionRow, err error) {
	where := site(step.URL)
	err = b.c.write(ctx, nil, func(t *Tx) error {
		if s, th, err = b.both(t); err != nil {
			return err
		}
		switch b := th.browse; {
		case b.is(wire.BrowserAsked):
			return refuse("the person has not answered yet whether this thread may use their Chrome. The answer comes by itself: go on with something else, or end your turn")
		case b == nil:
			return refuse("this thread may not use the person's Chrome yet. Ask for it with use_browser")
		case b.State == "":
			return refuse("this thread no longer has the person's Chrome: %s. If the work still needs it, ask with use_browser", b.Ended)
		}
		if where == "" {
			where = b.c.chromes.site(th.ID, step.Tab)
		}
		doing := doingWhat(step.Do, where)
		if doing == th.browse.Doing {
			return nil
		}
		_, err := t.change(th.ID, func(th *sessionRow) error { th.browse.Doing = doing; return nil })
		return err
	})
	return s, th, err
}

func doingWhat(do, site string) string {
	if do == "tabs" {
		return "looks at its tabs"
	}
	site = cmp.Or(site, "a page")
	return map[string]string{"open": "opens ", "go": "goes on ", "read": "reads ", "click": "clicks on ", "type": "types on ", "choose": "chooses on ", "scroll": "scrolls on ", "close": "closes "}[do] + site
}

// chrome gives the Chrome that a thread has. One that is gone gets a moment to come back.
func (c *Core) chrome(ctx context.Context, id string) (*Chrome, error) {
	late := time.NewTimer(backWithin)
	defer late.Stop()
	for {
		c.chromes.mu.Lock()
		ch, change := c.chromes.on[id], c.chromes.change
		ready := ch != nil && ch.ready
		c.chromes.mu.Unlock()
		if ready {
			return ch, nil
		}
		select {
		case <-change:
		case <-late.C:
			return nil, refuse("nothing was done: %s. It can come back by itself when Chrome is open there again", endedLost)
		case <-ctx.Done():
			return nil, errors.New("nothing was done")
		}
	}
}

// riskOf says why the person has to allow a step, or nothing. What the question costs is saved before the step begins.
func (c *Core) riskOf(ctx context.Context, s, th sessionRow, step wire.BrowserStep, saw wire.BrowserDid) (string, error) {
	about := permit.Step{Title: s.Title, Why: th.browse.Why, Do: step.Do, What: shortened(saw.What, mostStep), Page: strings.TrimSpace(cmp.Or(oneLine(saw.URL), c.chromes.site(th.ID, step.Tab)) + " " + oneLine(saw.Title)), After: oneLine(saw.After), URL: step.URL, Text: step.Text, Enter: step.Enter}
	if about.Plain() {
		return "", nil
	}
	risk, asked, failed := c.steps.LookAt(ctx, about)
	if asked.Reply.Usage != (provider.Usage{}) {
		if err := c.insist(nil, s.ID, func(t *Tx) error { return t.countBeside(s.ID, c.place, "check", asked) }); err != nil {
			return "", err
		}
	}
	switch {
	case failed != nil:
		return "it could not be checked (" + oneLine(failed.Error()) + ")", nil
	case risk.High:
		return oneLine(risk.Why), nil
	}
	return "", nil
}

type idleKey struct{}

// whileIdle lets a tool that waits for the person say so, as permitted does with idle.
func whileIdle(ctx context.Context, idle func()) context.Context {
	return context.WithValue(ctx, idleKey{}, idle)
}

// step sends one step and waits for its answer. It is never sent again.
func (c *Core) step(ctx context.Context, session string, ch *Chrome, step wire.BrowserStep) (did wire.BrowserDid, err error) {
	h := &c.chromes
	step.ID = newID("b")
	st := &browserStep{thread: step.Thread, chrome: ch, waits: make(chan struct{}), done: make(chan wire.BrowserDid, 1), lost: make(chan string, 1)}
	h.mu.Lock()
	if h.on[ch.Browser.Browser] != ch {
		h.mu.Unlock()
		return did, refuse("nothing was done: %s", endedLost)
	}
	h.steps[step.ID] = st
	h.send(ch, wire.ToBrowser{Step: &step})
	h.mu.Unlock()

	// fails is for a step without an answer.
	fails := func(why error) error {
		if c.isClosing() || errors.Is(why, errClosing) { // the next Swarm says that this was cut off
			if changes(step.Do) && !step.Try {
				return cmp.Or(context.Cause(ctx), errClosing)
			}
			return errors.New("nothing was done")
		}
		if step.Try || !changes(step.Do) && step.Do != "close" {
			return fmt.Errorf("nothing was done: %w", why)
		}
		return fmt.Errorf("it is not known whether this was done: %w. It is not done again by itself. Look at the page before you do it again", why)
	}
	cancel := func() {
		h.mu.Lock()
		if h.on[ch.Browser.Browser] == ch {
			h.send(ch, wire.ToBrowser{Cancel: &wire.BrowserID{ID: step.ID}})
		}
		h.mu.Unlock()
	}
	waits, waited := st.waits, false
	defer func() {
		h.mu.Lock()
		delete(h.steps, step.ID)
		h.mu.Unlock()
		if waited {
			c.queue(session, false)
			c.noteWaits(step.Thread)
			c.mu.Lock()
			delete(c.quiet, session)
			c.mu.Unlock()
		}
	}()
	limit := time.NewTimer(stepTime)
	defer limit.Stop()
	late := limit.C
	var long <-chan time.Time
	for {
		select {
		case did = <-st.done:
			return did, became(did)
		case why := <-st.lost:
			select {
			case did = <-st.done: // it came just before
				return did, became(did)
			default:
				return did, fails(errors.New(why))
			}
		case <-waits:
			waits, late, waited, long = nil, nil, true, time.After(hangUpAfter)
			c.hush(session)
			c.queue(session, true)
			c.noteWaits(step.Thread)
		case <-long:
			if idle, ok := ctx.Value(idleKey{}).(func()); ok {
				idle()
			}
		case <-late:
			cancel()
			return did, fails(errors.New("Chrome did not answer in time"))
		case <-ctx.Done():
			cancel()
			return did, fails(context.Cause(ctx))
		}
	}
}

// became is why a step was not done, if it was not. What the plugin says goes on as it is: it can say what the person has to know.
func became(did wire.BrowserDid) error {
	switch {
	case did.OK:
		return nil
	case did.Error == wire.BrowserRefused:
		return errors.New("the person did not allow this step. Do not do the same in another way. Go on without it if you can. Otherwise end, and say what you need and why")
	}
	return errors.New(cmp.Or(did.Error, "the plugin in Chrome could not do this, and did not say why"))
}

// noteWaits saves whether a step of a thread waits for the person now.
func (c *Core) noteWaits(thread string) {
	err := c.write(context.Background(), nil, func(t *Tx) error {
		c.chromes.mu.Lock()
		waits := false
		for _, s := range c.chromes.steps {
			waits = waits || s.thread == thread && s.waiting
		}
		c.chromes.mu.Unlock()
		return t.waitsInBrowser(thread, waits)
	})
	if err != nil && err != ErrClosed {
		log.Printf("session %s: note that it waits: %v", thread, err)
	}
}
