// Package provider is the one way Swarm talks to an AI. Each provider lives in
// its own package below this one and nothing else in Swarm knows its name:
// docs/providers.md says how to add one.
package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/wire"
)

// Provider connects Swarm to one AI service or program. It is used by many
// agents at the same time.
type Provider interface {
	// Status says whether the provider can work now, and with which models. It
	// costs nothing: no text is made.
	Status(ctx context.Context) Status

	// Open starts or continues a conversation. The caller closes it.
	Open(ctx context.Context, s Setup) (Chat, error)
}

// Chat is one agent's conversation. It is used by one goroutine at a time.
type Chat interface {
	// Step hands over what is new and lets the model write once. A step ends
	// when the model wants tools or has finished. If the reply has calls, the
	// next step's news starts with a result for each of them.
	//
	// A reply that comes with an error still has the usage: it was paid for.
	//
	// When ctx ends, Step returns soon, and the chat can only be closed.
	Step(ctx context.Context, news []Message, out Out) (Reply, error)

	Close()
}

// Keyed is a provider that a person connects with a key.
type Keyed interface {
	// SetKey tries a key and keeps it. If the service does not take it, the old one stays.
	// An empty one is forgotten. The key is never in the error.
	SetKey(ctx context.Context, key string) error
}

// Paged is a provider that a person connects on a page in the browser.
type Paged interface {
	// SignIn begins one and gives the page. It leads back to that port of 127.0.0.1 on
	// the computer with the browser, where the app waits. A new one ends the one before.
	SignIn(ctx context.Context, port int) (wire.SignIn, error)
	// Answer takes the address that the browser was sent back to, from its path on.
	Answer(ctx context.Context, address string) error
	SignOut(ctx context.Context) error
}

// Out takes what the model writes, the moment it arrives. It never waits for a
// disk or a client.
type Out interface {
	Text(s string)
	Think(s string)
	// Restart says that the provider is making the step again from the start:
	// everything written in it so far is void.
	Restart()
}

// Setup is all a provider needs to know about a conversation.
type Setup struct {
	Model  string // without the provider's name
	Effort string // one of the model's efforts; empty leaves it to the provider
	System string
	Tools  []Tool
	// History is what was said before, oldest first. Within a chat it only ever grows, so
	// what a provider has cached stays valid. A long one is made shorter between two chats:
	// then it begins with a message about what is left out.
	// Every call in it has a result in the next message: Swarm fills in those
	// that a stop or a crash left open.
	History []Message
	Shorter int // how often the history was made shorter; 0 if it is whole
	// Anew is another number each time that files left the conversation of which a provider with its own copy still has too many. It
	// must not go on from a copy that was made under another number.
	Anew int
	// Reads hears what the service made of a PDF for money, by its ID, to have it again in Picture.Read. Nil says that it was made, but
	// did not come back: the next request would cost it again. It is called within Step, and can be nil.
	Reads func(id string, as json.RawMessage)
	// Again gives, in at most so many bytes, what the model has to know anew after the provider itself made
	// the conversation shorter. Such a provider calls it right then, from any goroutine, and the model has to
	// get it before it goes on. It is nil if there is nothing.
	Again func(most int) string
	// Shortens hears when the provider itself makes the conversation shorter. It is called within Step, and can be nil.
	Shortens func(Shortening)
}

// Shortening is news of that. After one with Goes always comes one without, also if it failed.
type Shortening struct {
	Goes   bool
	Done   bool  // the model has the shorter one from now on
	Tokens int64 // with Done: what the conversation had before; 0 if not known
}

// StateEnds is the last line of what the companion is told of how things are. A message that ends
// with it asks for nothing.
const StateEnds = "[End of how things are.]"

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
	Tools     Role = "tools" // what the tools answered
)

type Message struct {
	Role    Role
	Text    string
	Calls   []Call          // tools the assistant asked for
	Results []Result        // what they answered
	State   json.RawMessage // Reply.State of this step, if this provider made it
	// Pictures are those that the person sent with the text, which says which they are. They come right after it, and
	// stay with it wherever it goes. A provider only gets some for a model whose Takes.Picture says so. PDFs, sound and video
	// are among them, by the others in Takes.
	Pictures []Picture
}

type Tool struct {
	Name, Description string
	Schema            json.RawMessage // JSON Schema of the input
}

type Call struct {
	ID, Name string
	Input    json.RawMessage
}

type Result struct {
	ID, Name string // of the call
	Text     string
	Failed   bool
	Afar     bool // it has something from another computer: see internal/core/afar.go
	// Pictures come after the text, as a part of the answer and never as a word of the person. A provider only gets
	// some for a model that has Model.Pictures.
	Pictures []Picture
}

// Picture is one that a tool answered with or that the person sent. A tool only gives the PNG; the core does the rest. It can also
// be a PDF, sound or a video of the person, which have no width and height.
type Picture struct {
	wire.Picture
	PNG     []byte // or all of the file
	PDF     bool
	Pages   int             // of a PDF; 0 if not known
	Media   string          // the type of sound or video, such as audio/mpeg; empty for all others
	Seconds int             // how long that is; 0 if not known
	Text    bool            // the model gets a PDF as the text that the service reads from it, for money, and
	Read    json.RawMessage // that is what it read before: see Setup.Reads
	Name    string          // of the file, if the person sent it
	Message int             // that it is in
	Tokens  int64           // that the model counts for it
}

// IsFile says that it is no picture, but another file of the person.
func (p Picture) IsFile() bool { return p.PDF || p.Media != "" }

// Base64 is how all services want it.
func (p Picture) Base64() string { return base64.StdEncoding.EncodeToString(p.PNG) }

// URL has all of it in an address.
func (p Picture) URL() string {
	kind := "image/png"
	if p.PDF {
		kind = "application/pdf"
	} else if p.Media != "" {
		kind = p.Media
	}
	return "data:" + kind + ";base64," + p.Base64()
}

type Reply struct {
	Calls []Call
	More  bool // no calls, but the model has more to say: do another step
	Usage Usage
	// Requests is the same usage for each time the service was asked, if that was
	// more than once: what a request costs can depend on how long it was.
	Requests []Request
	// Seller is whose price list counts, by its name in internal/prices. Empty if
	// nobody's does: then the cost is not known.
	Seller string
	// Paid is wire.Plan or wire.Money, or empty if it is not known.
	Paid string
	// Used is how many tokens of what the model holds the conversation takes after this step,
	// see Model.Context. Usage can be more: it also has what was asked again. 0 if not known.
	Used int64
	// Holds and Shortens are for a provider that makes room by itself, so that a person can see them: how many tokens the
	// model holds, and from how many on the provider makes the conversation shorter. 0 if not known, and then what an
	// earlier step said still counts. Swarm does nothing because of them: that is Model.Context.
	Holds, Shortens int64
	// Model is the one that answered, by the name its maker gives it. A short name
	// like "opus" can mean another one tomorrow. Empty if it is not known.
	Model string
	// State is the provider's own note about this step, such as signed thinking
	// or where to continue. Swarm saves it and hands it back in Setup.History. If Used is
	// given, it is only about this step: the ones before may no longer count.
	State json.RawMessage
}

// Usage counts tokens. Input holds everything the model read, including what
// came from a cache and what was put in one. CacheWriteLong is the part of CacheWrite
// that is kept for longer than usual, which can cost more.
type Usage struct {
	Input, CacheRead, CacheWrite, CacheWriteLong, Output int64
	// Audio and Video are parts of Input, and AudioRead of Audio and CacheRead. They can have a price of their own. 0 also if the service
	// does not say it.
	Audio, AudioRead, Video int64
}

// Request is one time a service was asked.
type Request struct {
	Model string // that answered
	Usage Usage
	// Charged is what the service says that it took, in billionths of a dollar, if there was more to pay than tokens. With 0 the
	// list price counts.
	Charged int64
}

// MostPicture is how many bytes a picture can have that the person sends, and PictureTypes are the kinds that Swarm can read.
// The model gets a PNG that is made of it.
const MostPicture = 20_000_000

var PictureTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// MostFiles is how many bytes one PDF, sound or video can have, and all pictures and files of one request together. As text they are a third more, so
// 4 MB are left for the words of a request with 20 MB, which is what Google surely takes. Claude Code takes about 22 MB as text, and drops
// what is more without an error.
const MostFiles = 12_000_000

var PDFTypes = []string{"application/pdf"}

// NoMedia takes sound and video away from what a model takes, if its provider passes on none.
func NoMedia(t wire.Takes) *wire.Takes {
	t.Audio, t.Video = Media(nil).Takes(wire.KindAudio, nil), Media(nil).Takes(wire.KindVideo, nil)
	return &t
}

// Status and Model are what clients see too. A provider names its models without
// its own name in front.
type (
	Status = wire.Provider
	Model  = wire.Model
)

// Kind sorts errors by what can be done about them.
type Kind string

const (
	SignIn Kind = "sign_in" // the person has to sign in or pay
	Limit  Kind = "limit"   // the plan or rate limit is used up; see Error.Until
	Busy   Kind = "busy"    // the service or the network has trouble; later works
	Bad    Kind = "bad"     // asking again gives the same error

	Full    Kind = "full"    // the conversation no longer fits into the model
	Cut     Kind = "cut"     // the answer was cut at the length limit; its text so far is there
	Refused Kind = "refused" // the model or a filter of the service does not want to answer
)

// Error is a failure whose kind the provider knows.
type Error struct {
	Kind  Kind
	Text  string
	Until time.Time // when a limit ends, if known
	Said  []byte    // all that the service answered, for the provider that asked
}

func (e *Error) Error() string { return e.Text }

// Set holds the connected providers by name. "claude/opus" is the model "opus"
// of the provider "claude".
type Set map[string]Provider

func (s Set) find(model string) (Provider, string, error) {
	name, rest, _ := strings.Cut(model, "/")
	p := s[name]
	if p == nil {
		return nil, "", fmt.Errorf("the model %q needs a provider called %q, and none is connected", model, name)
	}
	if rest == "" {
		return nil, "", fmt.Errorf("%q is a provider: name one of its models too", name)
	}
	return p, rest, nil
}

// Check says whether a model's name leads to a provider.
func (s Set) Check(model string) error {
	_, _, err := s.find(model)
	return err
}

// Open is Provider.Open with the provider's name in front of the model's.
func (s Set) Open(ctx context.Context, set Setup) (Chat, error) {
	p, model, err := s.find(set.Model)
	if err != nil {
		return nil, err
	}
	set.Model = model
	for _, t := range set.Tools {
		if t.Name == "" || !json.Valid(t.Schema) { // most providers would only leave it out
			return nil, fmt.Errorf("the tool %q has no valid schema", t.Name)
		}
	}
	return p.Open(ctx, set)
}

// Same says whether two models belong to one provider, which can then read the
// state the other left.
func Same(a, b string) bool {
	a, _, _ = strings.Cut(a, "/")
	b, _, _ = strings.Cut(b, "/")
	return a == b
}

// Model gives what a provider says about one of its models, without asking the others.
func (s Set) Model(ctx context.Context, id string) (Model, bool) {
	name, _, _ := strings.Cut(id, "/")
	if s[name] == nil {
		return Model{}, false
	}
	return named(s.status(ctx, name).Models, id)
}

// named finds a model in the list of its provider, by its ID or by another name it has.
func named(list []Model, id string) (Model, bool) {
	i := slices.IndexFunc(list, func(m Model) bool { return m.ID == id })
	if i < 0 {
		i = slices.IndexFunc(list, func(m Model) bool { return slices.Contains(m.Also, id) })
	}
	if i < 0 {
		return Model{}, false
	}
	return list[i], true
}

// Names has every name of a model, with this one first. It is the same model if the provider
// and the price are the same. Whoever compares models asks here; for the app it is same in
// app/src/state.rs.
func (s Set) Names(ctx context.Context, id string) []string {
	names := []string{id}
	name, _, _ := strings.Cut(id, "/")
	if s[name] == nil {
		return names
	}
	list := s.status(ctx, name).Models
	is, ok := named(list, id)
	if !ok {
		return names
	}
	for _, m := range list {
		if m.ID == is.ID || m.Price != "" && m.Price == is.Price {
			names = append(append(names, m.ID), m.Also...)
		}
	}
	return names
}

// One is the status of one provider that is there.
func (s Set) One(ctx context.Context, name string) Status { return s.status(ctx, name) }

func (s Set) status(ctx context.Context, name string) Status {
	st := s[name].Status(ctx)
	models := make([]Model, len(st.Models)) // never nil, and the provider's own list stays as it is
	for i, m := range st.Models {
		m.ID = name + "/" + m.ID
		m.Also = slices.Clone(m.Also)
		for j := range m.Also {
			m.Also[j] = name + "/" + m.Also[j]
		}
		if m.Takes == nil { // a client would take it for that of an older Swarm
			m.Takes = NoMedia(wire.Takes{})
		}
		models[i] = m
	}
	st.Models = models
	best := map[string]wire.Agent{}
	for what, a := range st.Recommended {
		a.Model = name + "/" + a.Model
		if m, ok := named(models, a.Model); ok {
			a.Model = m.ID
		}
		best[what] = a
	}
	st.Recommended = best
	if _, ok := s[name].(Hearer); ok {
		st.Can = append(st.Can, wire.Hear)
	}
	if _, ok := s[name].(Speaker); ok {
		st.Can = append(st.Can, wire.Speak)
	}
	return st
}

// Status asks every provider at once.
func (s Set) Status(ctx context.Context) map[string]Status {
	all := map[string]Status{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name := range s {
		wg.Go(func() {
			st := s.status(ctx, name)
			mu.Lock()
			all[name] = st
			mu.Unlock()
		})
	}
	wg.Wait()
	return all
}
