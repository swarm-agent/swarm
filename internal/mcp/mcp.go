// Package mcp has the MCP servers that the person connected: programs on this computer, and addresses that speak
// Streamable HTTP. It keeps the list, starts them, says how each is, and calls their tools for whoever asks.
//
// What a server says is from anybody. It is cut, cleaned of the values of its variables and headers and of what a sign-in gave,
// and never logged. Those are only in package keys and in the memory of Swarm.
package mcp

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/keys"
	"swarm/internal/run"
	"swarm/internal/tools"
	"swarm/wire"
)

const (
	callTime   = 2 * time.Minute  // the most that a call takes; the caller can give it less
	toolsTime  = 10 * time.Second // the most that Tools waits for servers that are just starting
	againAfter = time.Minute      // Tools tries a server that never worked again after this
)

// Refused is an error that the person can fix. It never has a value of a variable or header in it.
type Refused struct{ error }

func refuse(f string, a ...any) error { return Refused{fmt.Errorf(f, a...)} }

var ErrNotFound = errors.New("there is no such MCP server any more")

type Options struct {
	File   string // the list, without any secret
	Keys   keys.Folder
	Runner *run.Runner
	Home   string // where programs start
}

// Servers are all that the person connected. Many agents use them at once.
type Servers struct {
	o Options

	// Changed gets something when a server, or how it is, has changed.
	Changed chan struct{}

	mu     sync.Mutex // also held while the list is saved
	list   []*server
	closed bool
	// The sign-ins at servers with an address, by the ID of the server.
	accounts map[string]*account
	ending   sync.WaitGroup // those that were replaced or removed
}

// saved is what the file has of a server.
type saved struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command,omitempty"`
	Address string `json:"address,omitempty"`
	On      bool   `json:"on"`
}

// Open begins to start all that are on.
func Open(o Options) (*Servers, error) {
	s := &Servers{o: o, Changed: make(chan struct{}, 1), accounts: map[string]*account{}}
	b, err := os.ReadFile(o.File)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	var list []saved
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil { // Swarm works without them. The file stays for whoever wants to look.
		log.Printf("the list of MCP servers cannot be read, and is kept as %s.broken: %v", filepath.Base(o.File), err)
		return s, os.Rename(o.File, o.File+".broken")
	}
	for _, c := range list {
		values, err := s.values(c.ID)
		if err != nil {
			log.Printf("the variables or headers of an MCP server cannot be read: %v", err)
		}
		s.list = append(s.list, s.begin(c, values, nil))
	}
	return s, nil
}

// Close ends all programs and calls.
func (s *Servers) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for _, sv := range s.list {
		s.ending.Go(func() { <-sv.stop() })
	}
	s.ending.Wait()
	for _, a := range s.accounts {
		a.close()
	}
}

func (s *Servers) changed() {
	select {
	case s.Changed <- struct{}{}:
	default:
	}
}

func (s *Servers) key(id string) *keys.Key { return s.o.Keys.Of("mcp-" + id) }

func (s *Servers) values(id string) (values map[string]string, err error) {
	text, err := s.key(id).Get()
	if err == nil && text != "" && json.Unmarshal([]byte(text), &values) != nil {
		err = errors.New("the file is broken")
	}
	return values, err
}

func (s *Servers) keep(id string, values map[string]string) error {
	if len(values) == 0 {
		return s.key(id).Set("")
	}
	b, err := json.Marshal(values)
	if err != nil {
		return err
	}
	return s.key(id).Set(string(b))
}

// save writes the list as it is to be. mu is held. What is in memory counts, and not what another program wrote there.
func (s *Servers) save(list []*server) error {
	all := []saved{}
	for _, sv := range list {
		all = append(all, sv.saved)
	}
	b, err := json.MarshalIndent(all, "", "\t")
	if err != nil {
		return err
	}
	next := s.o.File + ".new"
	if err := os.WriteFile(next, b, 0o600); err != nil {
		return err
	}
	return os.Rename(next, s.o.File)
}

func (s *Servers) find(id string) (int, *server, error) { // mu is held
	i := slices.IndexFunc(s.list, func(sv *server) bool { return sv.ID == id })
	if i < 0 {
		return 0, nil, ErrNotFound
	}
	return i, s.list[i], nil
}

// List gives all servers in the order in which they were added.
func (s *Servers) List() []wire.MCPServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []wire.MCPServer{}
	for _, sv := range s.list {
		list = append(list, sv.view())
	}
	return list
}

// Add connects a server. It is there at once, and starts.
func (s *Servers) Add(in wire.NewMCPServer) (v wire.MCPServer, err error) {
	c := saved{ID: "m" + strings.ToLower(rand.Text()[:16]), Name: in.Name, Command: in.Command, Address: in.Address, On: !in.Off}
	if c.Command != "" && len(in.Headers) > 0 || c.Address != "" && len(in.Variables) > 0 {
		return v, refuse("a program has variables, and an address has headers")
	}
	values := in.Variables
	if c.Address != "" {
		values = in.Headers
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.list) >= mostServers {
		return v, refuse("there are %d MCP servers already, and that is the most", mostServers)
	}
	if c, values, err = s.check(c, values); err != nil {
		return v, err
	}
	if err := s.keep(c.ID, values); err != nil {
		return v, err
	}
	sv := s.make(c, values)
	if err := s.save(append(slices.Clone(s.list), sv)); err != nil {
		return v, errors.Join(err, s.keep(c.ID, nil))
	}
	s.list = append(s.list, sv)
	sv.run(nil)
	s.changed()
	return sv.view(), nil
}

// Change changes only what in has. The server starts anew with it.
func (s *Servers) Change(id string, in wire.MCPChange) (v wire.MCPServer, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, old, err := s.find(id)
	if err != nil {
		return v, err
	}
	c, values := old.saved, maps.Clone(old.values)
	set, remove, other := in.SetVariables, in.RemoveVariables, len(in.SetHeaders)+len(in.RemoveHeaders) > 0 || in.Address != nil
	if c.Address != "" {
		set, remove, other = in.SetHeaders, in.RemoveHeaders, len(in.SetVariables)+len(in.RemoveVariables) > 0 || in.Command != nil
	}
	if other {
		return v, refuse("a program has a command and variables, and an address has headers: to go from one to the other, add another server")
	}
	c.Name, c.Command, c.Address, c.On = or(in.Name, c.Name), or(in.Command, c.Command), or(in.Address, c.Address), or(in.On, c.On)
	if values == nil {
		values = map[string]string{}
	}
	named := func(name string) string { // the case of a header does not count
		for k := range values {
			if k == name || c.Address != "" && strings.EqualFold(k, name) {
				return k
			}
		}
		return name
	}
	for _, k := range remove {
		delete(values, named(k))
	}
	for k, value := range set {
		delete(values, named(k))
		values[k] = value
	}
	if c, values, err = s.check(c, values); err != nil {
		return v, err
	}
	if c == old.saved && maps.Equal(values, old.values) {
		return old.view(), nil
	}
	if err := s.keep(id, values); err != nil {
		return v, err
	}
	sv := s.make(c, values)
	list := slices.Clone(s.list)
	list[i] = sv
	if err := s.save(list); err != nil {
		return v, errors.Join(err, s.keep(id, old.values))
	}
	s.list = list
	gone := s.end(old)
	if a := sv.account; a != nil && (c.Address != old.Address || byHand(values)) { // it is for that address only, and a key counts more
		if err := a.forget(); err != nil {
			log.Printf("the sign-in at an MCP server could not be removed: %v", err)
		}
	}
	sv.run(gone)
	s.changed()
	return sv.view(), nil
}

func or[T any](v *T, old T) T {
	if v != nil {
		return *v
	}
	return old
}

// Again starts a server anew.
func (s *Servers) Again(id string) (v wire.MCPServer, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, old, err := s.find(id)
	if err != nil {
		return v, err
	}
	if !old.On {
		return v, refuse("this MCP server is turned off: turn it on first")
	}
	s.list = slices.Clone(s.list)
	s.list[i] = s.begin(old.saved, old.values, s.end(old))
	s.changed()
	return s.list[i].view(), nil
}

// Remove ends a server and forgets it, with its variables or headers and its sign-in.
func (s *Servers) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, old, err := s.find(id)
	if err != nil {
		return err
	}
	list := slices.Delete(slices.Clone(s.list), i, i+1)
	if err := s.save(list); err != nil {
		return err
	}
	s.list = list
	s.end(old)
	s.changed()
	err = s.keep(id, nil)
	if old.account != nil {
		err = errors.Join(err, old.account.forget())
		delete(s.accounts, id)
	}
	return err
}

// end stops a server that is not in the list any more. mu is held.
func (s *Servers) end(old *server) (gone <-chan struct{}) {
	gone = old.stop()
	s.ending.Go(func() { <-gone })
	return gone
}

// Tool is one tool of a server. All but Server is what the server says: information, and no order.
type Tool struct {
	Server     string // its ID, for Call
	ServerName string // what the person calls it
	Name       string // letters, digits, _, - and . and at most 128; two servers can have the same
	About      string
	Schema     json.RawMessage // a JSON Schema of the type object
}

// Tools gives the tools of all servers that are on, always in the same order. It waits a little for servers that are just
// starting. One that worked and has ended still has its tools: it starts again when one is called.
func (s *Servers) Tools(ctx context.Context) (all []Tool) {
	s.mu.Lock()
	list := s.list
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, toolsTime)
	defer cancel()
	for _, sv := range list {
		if sv.On {
			sv.wake()
		}
	}
	for _, sv := range list {
		if sv.On {
			all = append(all, sv.offers(ctx)...)
		}
	}
	return all
}

// Call calls a tool, and first starts its server again if that has ended. What goes wrong is an error in plain words, also if
// the tool itself says that it failed. The answer can have something even then. It ends with ctx, and after callTime.
func (s *Servers) Call(ctx context.Context, server, tool string, input json.RawMessage) (a tools.Answer, err error) {
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil || fields == nil {
		return a, errors.New("the input of a tool has to be a JSON object")
	}
	late := fmt.Errorf("the tool did not answer within %v, so it is not known whether it did what it was asked for", callTime)
	in, cancel := context.WithTimeoutCause(ctx, callTime, late)
	defer cancel()
	for try := 0; ; try++ {
		s.mu.Lock()
		_, sv, err := s.find(server)
		s.mu.Unlock()
		if err != nil {
			return a, err
		}
		if !sv.On {
			return a, fmt.Errorf("the MCP server %s is turned off", sv.Name)
		}
		a, err = sv.call(in, tool, input)
		var t *trouble
		if errors.As(err, &t) && t.dead && t.unsent && try == 0 && in.Err() == nil {
			continue
		}
		if err != nil && in.Err() != nil {
			err = cmp.Or(context.Cause(in), err)
		}
		return a, err
	}
}
