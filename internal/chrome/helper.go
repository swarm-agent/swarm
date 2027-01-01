// Package chrome connects the plugin in the person's Chrome with their Swarms: the helper that Chrome starts, and
// installing both. The plugin itself is in the folder chrome. Nothing here is written to a log, as it is from the
// person's pages.
package chrome

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	plugin "swarm/chrome"
	"swarm/client"
	"swarm/internal/holder"
	"swarm/wire"
)

const (
	pc     = "pc" // the Swarm on this computer; the others have the ID in its list
	silent = 45 * time.Second
	soon   = time.Second
	late   = 15 * time.Second
	older  = time.Minute     // until a Swarm that knows nothing of this is asked again
	most   = 1<<20 - 1<<10   // Chrome takes no more at once
	take   = 64 << 20        // nor sends more
	look   = 5 * time.Second // how often the list of computers is read
	lookup = 3 * time.Second // for the addresses of a name, while a step waits
)

// computer is what the plugin shows of one.
type computer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	PC    bool   `json:"pc,omitempty"`
	State string `json:"state"` // up, away or old
	Why   string `json:"why,omitempty"`
}

// line leads to one Swarm.
type line struct {
	computer
	to   func() http.RoundTripper // nil while there is no way
	path string
	said chan []byte
	left atomic.Int32 // of said, what did not get there yet
	poke chan struct{}
	end  context.CancelFunc
}

type helper struct {
	dir   string
	hello map[string]any

	out    sync.Mutex
	chrome io.Writer

	mu    sync.Mutex
	lines []*line
	moved time.Time // when something last went to or from the plugin for a thread

	free chan struct{} // the plugin wants newer files, as nobody uses it
}

// Help is the program that Chrome starts for the plugin. It ends when Chrome closes its input.
func Help(dir, from string, in io.Reader, out io.Writer) error {
	if from != "chrome-extension://"+plugin.ID+"/" {
		return errors.New("only the plugin in Chrome starts this")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &helper{dir: dir, chrome: out, free: make(chan struct{}, 1)}
	o := over{runs: starting(dir)}
	r := bufio.NewReader(in)
	for {
		var m struct {
			Hello   map[string]any
			To      string
			Said    map[string]json.RawMessage
			Refresh bool
			Find    int
			Name    string
		}
		b, err := hear(r)
		if err != nil {
			return nil
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch {
		case m.Hello != nil && h.hello == nil:
			h.hello = m.Hello
			go h.connect(ctx)
			go h.keep(ctx, o)
		case m.Said != nil && h.hello != nil:
			h.pass(m.To, m.Said)
		case m.Find > 0:
			go h.find(ctx, m.Find, m.Name)
		case m.Refresh && h.hello != nil:
			select {
			case h.free <- struct{}{}:
			default:
			}
		case m.Refresh: // a helper from before asks, see brings
			if renew(dir) == nil {
				h.tell(map[string]any{"fresh": true})
			}
		}
	}
}

// find tells the plugin which addresses a name has here. None also means that it could not be looked up.
func (h *helper) find(ctx context.Context, id int, name string) {
	ctx, cancel := context.WithTimeout(ctx, lookup)
	defer cancel()
	ips, _ := net.DefaultResolver.LookupHost(ctx, name) // the error has the name in it, and nobody needs either
	h.tell(map[string]any{"found": id, "ips": ips})
}

func hear(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.NativeEndian, &n); err != nil {
		return nil, err
	}
	if n > take {
		return nil, errors.New("too long")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func (h *helper) tell(v any) bool {
	b, err := json.Marshal(v)
	if err != nil || len(b) > most {
		return false
	}
	h.out.Lock()
	defer h.out.Unlock()
	_, err = h.chrome.Write(append(binary.NativeEndian.AppendUint32(nil, uint32(len(b))), b...))
	return err == nil
}

// pass hands on what the plugin says, in its order.
func (h *helper) pass(to string, said map[string]json.RawMessage) {
	said["browser"], _ = json.Marshal(h.hello["browser"])
	b, err := json.Marshal(said)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.moved = time.Now()
	for _, l := range h.lines {
		if l.ID == to {
			l.left.Add(1)
			select {
			case l.said <- b:
			default: // so many only wait if that Swarm takes nothing, and then it is about to be left
				l.left.Add(-1)
			}
		}
	}
}

func (h *helper) connect(ctx context.Context) {
	sock := &http.Transport{DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", client.Socket(h.dir))
	}}
	here := func() http.RoundTripper { return sock }
	h.set(ctx, wire.Server{ID: pc, Address: "This computer", State: wire.Up}, here, "")
	for ctx.Err() == nil {
		if list, err := listed(ctx, sock); err == nil {
			h.servers(ctx, list, func(id string) (func() http.RoundTripper, string) { return here, holder.Path + url.PathEscape(id) })
			rest(ctx, look, nil)
			continue
		}
		h.alone(ctx, sock)
	}
}

// listed asks the Swarm of this computer for the others.
func listed(ctx context.Context, sock http.RoundTripper) ([]wire.Server, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, "GET", "http://swarm/v1/computers", nil)
	if err != nil {
		return nil, err
	}
	a, err := sock.RoundTrip(q)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return nil, errors.New(a.Status)
	}
	var out wire.Servers
	err = json.NewDecoder(a.Body).Decode(&out)
	return out.Computers, err
}

// alone holds the connections itself, until a Swarm here does or the list is another one.
func (h *helper) alone(ctx context.Context, sock http.RoundTripper) {
	file := filepath.Join(h.dir, "computers.json")
	stamp := func() (t time.Time) {
		if i, err := os.Stat(file); err == nil {
			t = i.ModTime()
		}
		return
	}
	h.servers(ctx, nil, nil) // the ways through that Swarm are gone
	was := stamp()
	var own *holder.Holder
	if _, err := os.Stat(file); err == nil { // it would put a broken one aside, which is for Swarm to do
		if b, err := os.ReadFile(file); err == nil && json.Valid(b) {
			own, _ = holder.Open(holder.Options{File: file, Shared: true})
		}
	}
	if own != nil {
		defer own.Close()
		defer h.servers(ctx, nil, nil)
	}
	for ctx.Err() == nil {
		var change <-chan struct{}
		if own != nil {
			var list []wire.Server
			list, change = own.List()
			h.servers(ctx, list, func(id string) (func() http.RoundTripper, string) {
				return func() http.RoundTripper { return own.To(id) }, ""
			})
		}
		rest(ctx, look, change)
		if _, err := listed(ctx, sock); err == nil || !stamp().Equal(was) {
			return
		}
	}
}

func rest(ctx context.Context, d time.Duration, or <-chan struct{}) {
	select {
	case <-time.After(d):
	case <-or:
	case <-ctx.Done():
	}
}

// servers takes over the list of other computers.
func (h *helper) servers(ctx context.Context, list []wire.Server, way func(id string) (func() http.RoundTripper, string)) {
	h.mu.Lock()
	before := len(h.lines)
	h.lines = slices.DeleteFunc(h.lines, func(l *line) bool {
		off := l.ID != pc && !slices.ContainsFunc(list, func(s wire.Server) bool { return s.ID == l.ID })
		if off {
			l.end()
		}
		return off
	})
	less := len(h.lines) < before
	h.mu.Unlock()
	for _, s := range list {
		if s.ID != pc {
			to, path := way(s.ID)
			h.set(ctx, s, to, path)
		}
	}
	if less {
		h.show()
	}
}

// set notes how it is with a computer, and begins to follow one that is new.
func (h *helper) set(ctx context.Context, s wire.Server, to func() http.RoundTripper, path string) {
	h.mu.Lock()
	i := slices.IndexFunc(h.lines, func(l *line) bool { return l.ID == s.ID })
	if i < 0 {
		on, end := context.WithCancel(ctx)
		l := &line{computer: computer{ID: s.ID, Name: s.Address, PC: s.ID == pc, State: "away"}, to: to, path: path, said: make(chan []byte, 256), poke: make(chan struct{}, 1), end: end}
		if s.State != wire.Up {
			l.Why = s.Why
		}
		h.lines = append(h.lines, l)
		h.mu.Unlock()
		h.show()
		go h.follow(on, l)
		return
	}
	l := h.lines[i]
	changed := l.State != "up" && s.State != wire.Up && l.Why != s.Why
	if changed {
		l.Why = s.Why
	}
	h.mu.Unlock()
	if s.State == wire.Up {
		select {
		case l.poke <- struct{}{}: // it can be there again
		default:
		}
	}
	if changed {
		h.show()
	}
}

// show tells the plugin which computers there are.
func (h *helper) show() {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := []computer{}
	for _, l := range h.lines {
		list = append(list, l.computer)
	}
	h.tell(map[string]any{"computers": list})
}

func (h *helper) is(l *line, state, why string) {
	h.mu.Lock()
	same := l.State == state && l.Why == why
	l.State, l.Why = state, why
	h.mu.Unlock()
	if !same {
		h.show()
	}
}

var errOlder = errors.New("this Swarm is from before")

// follow stays connected to one Swarm.
func (h *helper) follow(ctx context.Context, l *line) {
	pause := soon
	for ctx.Err() == nil {
		begun := time.Now()
		err := h.work(ctx, l)
		if ctx.Err() != nil {
			return
		}
		if time.Since(begun) > late {
			pause = soon
		}
		if errors.Is(err, errOlder) {
			h.is(l, "old", "")
			rest(ctx, older, nil)
			continue
		}
		why := "Swarm does not run there, or does not answer."
		if l.PC {
			why = "Swarm does not run here."
		}
		h.is(l, "away", why)
		select { // what it heard before is old
		case <-l.poke:
		default:
		}
		rest(ctx, pause, l.poke)
		pause = min(pause*2, late)
	}
}

// work is one connection, from its beginning to its end.
func (h *helper) work(ctx context.Context, l *line) error {
	to := l.to()
	if to == nil {
		return errors.New("no way there")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(silent, cancel)
	defer quiet.Stop()
	post := func(ctx context.Context, what string, body []byte) (*http.Response, error) {
		q, err := http.NewRequestWithContext(ctx, "POST", "http://swarm"+l.path+"/v1/browser/"+what, bytes.NewReader(body))
		if l.path != "" {
			q, err = http.NewRequestWithContext(ctx, "POST", "http://swarm"+l.path+"/browser/"+what, bytes.NewReader(body))
		}
		if err != nil {
			return nil, err
		}
		q.Header.Set("Content-Type", "application/json")
		return to.RoundTrip(q)
	}
	hello, err := json.Marshal(h.hello)
	if err != nil {
		return err
	}
	a, err := post(ctx, "work", hello)
	if err != nil {
		return err
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusNotFound {
		return errOlder
	}
	if a.StatusCode != http.StatusOK {
		return errors.New(a.Status)
	}
	for len(l.said) > 0 { // was meant for the connection before
		<-l.said
		l.left.Add(-1)
	}
	h.is(l, "up", "")
	h.tell(map[string]any{"up": l.ID})
	defer h.tell(map[string]any{"down": l.ID})
	go func() {
		for {
			select {
			case b := <-l.said:
				on, done := context.WithTimeout(ctx, 20*time.Second)
				a, err := post(on, "said", b)
				if err == nil {
					io.Copy(io.Discard, io.LimitReader(a.Body, 1<<20))
					a.Body.Close()
				}
				done()
				l.left.Add(-1)
				if err != nil {
					cancel() // nobody knows whether it got there: begin anew
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	r := bufio.NewReaderSize(a.Body, 64<<10)
	for {
		b, err := r.ReadBytes('\n')
		if err != nil {
			return err
		}
		quiet.Reset(silent)
		var m struct {
			Step *struct {
				ID json.RawMessage `json:"id"`
			} `json:"step"`
		}
		if json.Unmarshal(b, &m) != nil || len(bytes.TrimSpace(b)) <= 2 {
			continue
		}
		h.mu.Lock()
		h.moved = time.Now()
		h.mu.Unlock()
		if !h.tell(map[string]any{"from": l.ID, "line": json.RawMessage(b)}) && m.Step != nil {
			id, _ := json.Marshal(map[string]any{"id": m.Step.ID, "ok": false, "error": "That is too long for Chrome."})
			h.pass(l.ID, map[string]json.RawMessage{"did": id})
		}
	}
}
