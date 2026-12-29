// Package holder holds the connections to the Swarms on other computers, and the one list of these
// computers. It is in Swarm itself, and where none runs the app starts it alone: see docs/companion.md.
//
// How the person's ssh names a computer is an address. It goes to the person's app and nowhere else:
// not into a log, an event or anything that a model reads.
package holder

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"swarm/wire"
)

// The pause before the next try doubles from the first to the second.
const firstPause, lastPause = time.Second, 30 * time.Second

// Options say what a holder is for.
type Options struct {
	File   string   // keeps the list; empty: nothing is kept
	Shared bool     // others may change the file too, so it is read before each change
	Only   []string // addresses for this time
}

type Holder struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	lines  sync.WaitGroup

	mu     sync.Mutex
	all    []*server
	env    []string // how the person's ssh finds their keys, as an app said last
	apps   int      // how many follow
	change chan struct{}
}

// kept is a computer in the file. The app reads that too, to know at its start what there is.
type kept struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Gone    bool   `json:"gone,omitempty"` // the person took it off, and Swarm there has not been told
}

type file struct {
	Computers []kept `json:"computers"`
}

// server is one computer. What is in it is guarded by the holder.
type server struct {
	wire.Server
	kept   bool // it answered once
	gone   bool // see kept
	way    *way // nil while there is none
	old    bool // Swarm there was from before when it answered last
	again  chan struct{}
	cancel context.CancelFunc
}

// Open begins to connect to all that are in the list.
func Open(o Options) (*Holder, error) {
	ctx, cancel := context.WithCancel(context.Background())
	h := &Holder{o: o, ctx: ctx, cancel: cancel, change: make(chan struct{})}
	list, err := h.read()
	if err != nil {
		// Swarm works without them. The file stays for whoever wants to look.
		log.Printf("%v. It is kept as %s.broken", err, filepath.Base(o.File))
		if err := os.Rename(o.File, o.File+".broken"); err != nil {
			cancel()
			return nil, err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range list {
		if !k.Gone || !o.Shared { // only Swarm itself has something to tell there
			h.begin(k, true)
		}
	}
	for _, a := range o.Only {
		if a, err := address(a); err == nil {
			h.begin(kept{ID: newID(), Address: a}, true)
		}
	}
	return h, nil
}

// Close ends all connections, with their ssh.
func (h *Holder) Close() {
	h.mu.Lock()
	h.cancel()
	h.mu.Unlock()
	h.lines.Wait()
}

func newID() string { return "c" + strings.ToLower(rand.Text()[:16]) }

// address is a name for ssh. It can be no option of it.
func address(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || text[0] == '-' || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", errors.New("that is not a name for ssh")
	}
	return text, nil
}

func (h *Holder) read() ([]kept, error) {
	if h.o.File == "" {
		return nil, nil
	}
	b, err := os.ReadFile(h.o.File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var f file
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		return nil, fmt.Errorf("the list of computers in %s cannot be read: %w", filepath.Base(h.o.File), err)
	}
	var list []kept
	for _, k := range f.Computers {
		a, err := address(k.Address)
		if err == nil && k.ID != "" && !slices.ContainsFunc(list, func(o kept) bool { return o.Address == a || o.ID == k.ID }) {
			list = append(list, kept{k.ID, a, k.Gone})
		}
	}
	return list, nil
}

// save keeps the list. What is in memory counts, and not what another program wrote into the file.
// h.mu is held.
func (h *Holder) save(change func([]kept) []kept) error {
	if h.o.File == "" {
		return nil
	}
	var list []kept
	if h.o.Shared {
		var err error
		if list, err = h.read(); err != nil {
			return err
		}
	} else {
		for _, s := range h.all {
			if s.kept {
				list = append(list, kept{s.ID, s.Address, s.gone})
			}
		}
	}
	b, err := json.Marshal(file{append([]kept{}, change(list)...)})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.o.File), 0o700); err != nil {
		return err
	}
	next := fmt.Sprintf("%s.%d", h.o.File, os.Getpid())
	if err := os.WriteFile(next, b, 0o600); err != nil {
		return err
	}
	return os.Rename(next, h.o.File)
}

// changed tells all who follow. h.mu is held.
func (h *Holder) changed() {
	close(h.change)
	h.change = make(chan struct{})
}

func (h *Holder) find(is func(*server) bool) *server {
	if i := slices.IndexFunc(h.all, is); i >= 0 {
		return h.all[i]
	}
	return nil
}

// begin adds a computer and connects to it. h.mu is held.
func (h *Holder) begin(k kept, answered bool) *server {
	ctx, cancel := context.WithCancel(h.ctx)
	s := &server{Server: wire.Server{ID: k.ID, Address: k.Address, State: wire.Connecting}, kept: answered, gone: k.Gone, again: make(chan struct{}, 1), cancel: cancel}
	h.all = append(h.all, s)
	h.lines.Go(func() { h.keep(ctx, s) })
	return s
}

// Add puts a computer into the list, once. It is kept when it has answered, or if it did before.
func (h *Holder) Add(name string, known bool) (wire.Server, error) {
	a, err := address(name)
	if err != nil {
		return wire.Server{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil {
		return wire.Server{}, errOver
	}
	s := h.find(func(s *server) bool { return s.Address == a })
	if s != nil && s.gone { // it is a new one for whoever was still to tell it that it is off
		if err := h.drop(s); err != nil {
			return wire.Server{}, err
		}
		s = nil
	}
	if s == nil {
		s = h.begin(kept{ID: newID(), Address: a}, false)
		h.changed()
	}
	if known {
		err = h.keeps(s)
	}
	one := s.Server
	one.Name = h.names()[s]
	return one, err
}

// keeps notes that a computer has answered. h.mu is held.
func (h *Holder) keeps(s *server) error {
	if s.kept || !slices.Contains(h.all, s) {
		return nil
	}
	s.kept = true
	err := h.save(func(list []kept) []kept {
		if i := slices.IndexFunc(list, func(k kept) bool { return k.Address == s.Address }); i >= 0 {
			list[i].Gone = false // it is on it again
			return list
		}
		return append(list, kept{ID: s.ID, Address: s.Address})
	})
	s.kept = err == nil
	return err
}

// Remove takes a computer off the list. Swarm goes on in the background until that one was told: see Forget.
func (h *Holder) Remove(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.find(func(s *server) bool { return s.ID == id && !s.gone })
	if s == nil {
		return errUnknown
	}
	if !s.kept {
		return h.drop(s) // nobody ever got there
	}
	if h.o.File == "" || h.o.Shared { // Swarm finds it in the file
		h.end(s)
	}
	s.gone = true
	defer h.changed()
	return h.save(func(list []kept) []kept {
		for i := range list {
			list[i].Gone = list[i].Gone || list[i].Address == s.Address
		}
		return list
	})
}

// Forget is for a computer that was removed and has nothing more to be told.
func (h *Holder) Forget(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.find(func(s *server) bool { return s.ID == id && s.gone }); s != nil {
		return h.drop(s)
	}
	return nil
}

// drop ends the connection and takes a computer out of the file. h.mu is held.
func (h *Holder) drop(s *server) error {
	h.end(s)
	h.changed()
	return h.save(func(list []kept) []kept {
		return slices.DeleteFunc(list, func(k kept) bool { return k.Address == s.Address })
	})
}

func (h *Holder) end(s *server) {
	h.all = slices.DeleteFunc(h.all, func(o *server) bool { return o == s })
	s.cancel()
}

// Again tries now to reach a computer, also if there seems to be a connection.
func (h *Holder) Again(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.find(func(s *server) bool { return s.ID == id && !s.gone })
	if s == nil {
		return errUnknown
	}
	s.now()
	return nil
}

func (s *server) now() {
	select {
	case s.again <- struct{}{}:
	default:
	}
}

// finds is what tells ssh in the environment where the keys are. The app is started by the desktop and has
// them. Swarm can be started before anybody signed in.
var finds = []string{"SSH_AUTH_SOCK", "KRB5CCNAME"}

// SignedIn takes over from an app how ssh finds the person's keys, and tries again where there is no connection.
func (h *Holder) SignedIn(env map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.env = nil
	for _, k := range finds {
		if v := env[k]; v != "" && !strings.ContainsRune(v, 0) {
			h.env = append(h.env, k+"="+v)
		}
	}
	h.retry()
}

// retry is for a moment at which it can work again. h.mu is held.
func (h *Holder) retry() {
	for _, s := range h.all {
		if s.State == wire.Lost {
			s.now()
		}
	}
}

// Follow calls f with the list, now and after each change. As long as somebody does, an app is open.
func (h *Holder) Follow(ctx context.Context, f func([]wire.Server) error) error {
	h.mu.Lock()
	h.apps++
	if h.apps == 1 {
		h.retry()
	}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.apps--
		h.changed() // see keep
		h.mu.Unlock()
	}()
	for {
		list, change := h.List()
		if err := f(list); err != nil {
			return err
		}
		select {
		case <-change:
		case <-ctx.Done():
			return ctx.Err()
		case <-h.ctx.Done():
			return errOver
		}
	}
}

// List gives all computers, and what is closed when that is not true any more.
func (h *Holder) List() ([]wire.Server, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	list, names := []wire.Server{}, h.names()
	for _, s := range h.all {
		if !s.gone {
			one := s.Server
			one.Name = names[s]
			list = append(list, one)
		}
	}
	return list, h.change
}

func (h *Holder) is(s *server, state, why string, w *way) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s.State, s.Why, s.way = state, why, w
	if w != nil {
		s.Home, s.Zone, s.old = w.home, w.zone, w.old
	}
	h.changed()
}

// noApp waits until no app is open.
func (h *Holder) noApp(ctx context.Context) <-chan struct{} {
	over := make(chan struct{})
	go func() {
		for {
			h.mu.Lock()
			n, change := h.apps, h.change
			h.mu.Unlock()
			if n == 0 {
				close(over)
				return
			}
			select {
			case <-change:
			case <-ctx.Done():
				return
			}
		}
	}()
	return over
}

// keep holds the connection to one computer, until ctx ends.
func (h *Holder) keep(ctx context.Context, s *server) {
	pause := firstPause
	for {
		h.is(s, wire.Connecting, "", nil)
		h.mu.Lock()
		env, apps := h.env, h.apps
		h.mu.Unlock()
		w, err := connect(ctx, s.Address, env, apps > 0)
		select {
		case <-s.again: // it was on its way already
		default:
		}
		if err == nil {
			pause = firstPause
			h.is(s, wire.Up, "", w)
			h.mu.Lock()
			h.keeps(s) // if that does not work now, it is only gone at the next start
			h.mu.Unlock()
			on, off := context.WithCancel(ctx)
			var alone <-chan struct{}
			if w.old {
				alone = h.noApp(on)
			}
			asked := false
			select {
			case <-w.gone:
			case <-alone:
			case <-s.again:
				asked = true
			case <-ctx.Done():
			}
			off()
			h.is(s, wire.Connecting, "", nil)
			w.end()
			if asked {
				continue
			}
			err = no{why: "The connection to " + s.Address + " was lost. Trying again."}
		}
		if ctx.Err() != nil {
			return
		}
		var n no
		errors.As(err, &n)
		if n.old {
			h.mu.Lock()
			s.old = true
			h.mu.Unlock()
		}
		h.is(s, wire.Lost, cmp.Or(n.why, err.Error()), nil)
		h.mu.Lock()
		if !slices.Equal(env, h.env) || apps == 0 && h.apps > 0 { // that came while it was tried
			s.now()
		}
		h.mu.Unlock()
		var next <-chan time.Time
		if !n.hopeless {
			next = time.After(pause)
		}
		pause = min(pause*2, lastPause)
		select {
		case <-next:
		case <-s.again:
			pause = firstPause
		case <-ctx.Done():
			return
		}
	}
}
