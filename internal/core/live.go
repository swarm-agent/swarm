package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"swarm/wire"
)

const (
	showEvery = 16 * time.Millisecond  // one screen refresh
	saveEvery = 200 * time.Millisecond // the most text a crash can lose
	queueLen  = 256                    // updates a client may fall behind, about 4 seconds
)

type part struct {
	buf          []byte
	shown, saved int
}

// Live is the text of the step a session is working on, held in memory.
type Live struct {
	mu             sync.Mutex
	session        string
	step, try      int
	next           int     // the try that replaces this text with its first word, after a restart
	parts          [2]part // answer, thinking
	at             int64
	toShow, toSave bool
	ending         bool
}

// hub sends live text and saved changes to every client.
type hub struct {
	c        *Core
	mu       sync.Mutex // held while an update is put together, so all clients see one order
	subs     map[*Sub]struct{}
	head     int64 // newest event that was sent
	dropped  int64
	came     int                // clients so far
	drawings map[string]drawing // that clients make now; see draw.go
	lives    map[string]*Live

	dirtyMu         sync.Mutex
	show, save      []*Live
	showing, saving bool

	saveMu      sync.Mutex
	saveFailing bool
}

// Sub is one connected client.
type Sub struct {
	C     chan []byte
	all   bool
	only  []string
	draws bool // it can draw a design
	n     int  // a later one has a higher one
}

func (s *Sub) wants(session string) bool { return s.all || slices.Contains(s.only, session) }

// add takes new text from the model. It touches memory only.
func (h *hub) add(l *Live, think bool, text string) {
	if text == "" {
		return
	}
	l.mu.Lock()
	if l.next > 0 {
		l.try, l.next, l.parts = l.next, 0, [2]part{}
	}
	p := &l.parts[kind(think)]
	p.buf = append(p.buf, text...)
	if l.at == 0 {
		l.at = time.Now().UnixMicro()
	}
	show, save := !l.toShow, !l.toSave
	l.toShow, l.toSave = true, true
	l.mu.Unlock()
	if show || save {
		h.dirtyMu.Lock()
		if show {
			h.show = append(h.show, l)
			if !h.showing {
				h.showing = true
				time.AfterFunc(showEvery, h.tick)
			}
		}
		if save {
			h.save = append(h.save, l)
			h.armSave()
		}
		h.dirtyMu.Unlock()
	}
}

func kind(think bool) int {
	if think {
		return 1
	}
	return 0
}

func (h *hub) armSave() { // dirtyMu is held
	if !h.saving {
		h.saving = true
		time.AfterFunc(saveEvery, func() { h.savePartials() })
	}
}

// tick sends everything new, once per screen refresh.
func (h *hub) tick() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dirtyMu.Lock()
	h.showing = false
	h.dirtyMu.Unlock()
	h.send(h.fresh())
}

// fresh collects text that no client has yet. h.mu is held.
func (h *hub) fresh() (f wire.Frame) {
	h.dirtyMu.Lock()
	dirty := h.show
	h.show = nil
	h.dirtyMu.Unlock()
	for _, l := range dirty {
		l.mu.Lock()
		if l.toShow {
			for i := range l.parts {
				if p := &l.parts[i]; p.shown < len(p.buf) {
					f.Text = append(f.Text, wire.Delta{Session: l.session, Step: l.step, Try: l.try, Think: i == 1, Off: p.shown, Text: string(p.buf[p.shown:])})
					p.shown = len(p.buf)
				}
			}
			if f.At == 0 || l.at < f.At {
				f.At = l.at
			}
			l.at, l.toShow = 0, false
		}
		l.mu.Unlock()
	}
	return f
}

// publish sends saved changes, right after the last text that belongs before them.
func (h *hub) publish(evs []wire.Event, ended []*Live) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.fresh()
	f.Events = evs
	for _, l := range ended {
		l.mu.Lock()
		l.step, l.try, l.next, l.parts, l.ending = l.step+1, 1, 0, [2]part{}, false
		l.at = 0 // toShow and toSave stay: they say whether it is in a list
		l.mu.Unlock()
	}
	if len(evs) > 0 {
		h.head = evs[len(evs)-1].Seq
	}
	h.send(f)
}

// send puts an update in every client's queue. A full queue means the client
// is too slow: it is cut off and catches up when it connects again.
func (h *hub) send(f wire.Frame) { // h.mu is held
	if len(f.Text)+len(f.Events) == 0 || len(h.subs) == 0 {
		return
	}
	var all []byte
	for s := range h.subs {
		var b []byte
		if s.all {
			if all == nil {
				all = Encode(f)
			}
			b = all
		} else {
			own := wire.Frame{Events: f.Events}
			for _, d := range f.Text {
				if s.wants(d.Session) {
					own.Text, own.At = append(own.Text, d), f.At
				}
			}
			if len(own.Text)+len(own.Events) == 0 {
				continue
			}
			b = Encode(own)
		}
		select {
		case s.C <- b:
		default:
			h.dropped++
			h.leave(s)
			close(s.C)
		}
	}
}

// Encode writes an update as a server-sent event. Its id is the number a
// client gives when it connects again.
func Encode(f wire.Frame) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // code is full of <, > and &
	e.Encode(f)
	data := bytes.TrimSpace(b.Bytes())
	if n := len(f.Events); n > 0 {
		return fmt.Appendf(nil, "id: %d\ndata: %s\n\n", f.Events[n-1].Seq, data)
	}
	return fmt.Appendf(nil, "data: %s\n\n", data)
}

// Subscribe adds a client. It returns the newest event the client will not get
// from the queue, and the half-written text so far. Nothing falls between them. One that draws
// is asked for that too.
func (c *Core) Subscribe(all bool, only []string, draws bool) (*Sub, int64, wire.Frame) {
	h := &c.hub
	s := &Sub{C: make(chan []byte, queueLen), all: all, only: only, draws: draws}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.came++
	s.n = h.came
	h.subs[s] = struct{}{}
	var f wire.Frame
	for _, l := range h.lives {
		if !s.wants(l.session) {
			continue
		}
		l.mu.Lock()
		for i := range l.parts {
			if p := &l.parts[i]; p.shown > 0 {
				f.Text = append(f.Text, wire.Delta{Session: l.session, Step: l.step, Try: l.try, Think: i == 1, Text: string(p.buf[:p.shown])})
			}
		}
		l.mu.Unlock()
	}
	return s, h.head, f
}

func (c *Core) Unsubscribe(s *Sub) {
	c.hub.mu.Lock()
	c.hub.leave(s)
	c.hub.mu.Unlock()
}

func (h *hub) closeAll() {
	h.mu.Lock()
	for s := range h.subs {
		h.leave(s)
		close(s.C)
	}
	h.mu.Unlock()
}

// savePartials saves the new text of every running step in one change. Only
// one runs at a time: the next must know what this one saved.
func (h *hub) savePartials() error {
	h.saveMu.Lock()
	defer h.saveMu.Unlock()
	h.dirtyMu.Lock()
	dirty := h.save
	h.save = nil
	for _, l := range dirty {
		l.mu.Lock()
		l.toSave = false
		l.mu.Unlock()
	}
	h.dirtyMu.Unlock()
	type piece struct {
		l               *Live
		step, try, kind int
		off, end        int
		text            string
	}
	var pieces []piece
	var err error
	if len(dirty) > 0 {
		err = h.c.write(context.Background(), nil, func(t *Tx) error {
			for _, l := range dirty {
				l.mu.Lock()
				if !l.ending { // a step that is ending is saved whole
					for i := range l.parts {
						if p := &l.parts[i]; p.saved < len(p.buf) {
							pieces = append(pieces, piece{l, l.step, l.try, i, p.saved, len(p.buf), string(p.buf[p.saved:])})
						}
					}
				}
				l.mu.Unlock()
			}
			for _, p := range pieces {
				if _, err := t.exec("insert into partial values(?,?,?,?,?,?)", p.l.session, p.step, p.try, p.kind, p.off, p.text); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err == nil {
		for _, p := range pieces {
			p.l.mu.Lock()
			if p.l.step == p.step && p.l.try == p.try {
				p.l.parts[p.kind].saved = p.end
			}
			p.l.mu.Unlock()
		}
	}
	if failing := err != nil && err != ErrClosed; failing != h.saveFailing {
		h.saveFailing = failing
		if failing {
			log.Printf("half-written text is not being saved, trying again: %v", err)
		} else {
			log.Print("half-written text is being saved again")
		}
	}
	h.dirtyMu.Lock()
	defer h.dirtyMu.Unlock()
	if err != nil { // the text is still in memory: try again soon
		for _, l := range dirty {
			l.mu.Lock()
			if !l.toSave {
				l.toSave = true
				h.save = append(h.save, l)
			}
			l.mu.Unlock()
		}
	}
	h.saving = false
	if len(h.save) > 0 && err != ErrClosed {
		h.armSave()
	}
	return err
}

// EncodeReset tells a client to load everything again and go on from head.
func EncodeReset(head int64) []byte {
	return fmt.Appendf(nil, "id: %d\ndata: {\"reset\":true}\n\n", head)
}
