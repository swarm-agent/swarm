// Package standin plays the services with a plain API, on this computer. Each has a place
// of its own, such as /openrouter, where it speaks its protocol as its documentation gives
// it: see completions.go for one. It follows a script, and is no proof for the real ones.
package standin

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"
)

// Turn is one answer of a model, in no protocol.
type Turn struct {
	Think string `json:"think,omitempty"`
	Text  string `json:"text,omitempty"`
	Calls []Call `json:"calls,omitempty"`
	Fault Fault  `json:"fault,omitempty"`
	Times int    `json:"times,omitempty"` // how often the fault comes before the turn is good; 0 is always
}

type Call struct {
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
}

type Fault string

const (
	Unpaid  Fault = "unpaid"  // no money left
	Limit   Fault = "limit"   // too much for now; it ends in 12 seconds
	Busy    Fault = "busy"    // before the answer
	Trouble Fault = "trouble" // an error in the middle of the answer
	Break   Fault = "break"   // the connection is cut in the middle
	Garbled Fault = "garbled" // the input of a call is broken JSON
	Full    Fault = "full"    // the conversation is too long
	Cut     Fault = "cut"     // the answer reaches the length limit
	Refused Fault = "refused" // a filter does not let it through

	LateLimit Fault = "late limit" // a plan is used up in the middle of the answer
)

// LimitTime is when Limit ends.
const LimitTime = 12 * time.Second

// Plan is a message that tells the stand-in what to answer, one turn after the other.
func Plan(turns ...Turn) string {
	b, _ := json.Marshal(turns)
	return "PLAN" + string(b)
}

// Message is what a request has in it, in no protocol.
type Message struct {
	Role, Text string
	Calls      []string // their IDs
	Answers    string   // the call that this is the answer to
	Thinking   string   // that came back
}

// Request is one that was made.
type Request struct {
	Service, Model, Effort, Talk string
	Messages                     []Message
	Tools                        []string
	At                           time.Time
}

type Server struct {
	*httptest.Server
	Account *Account // who can sign in at chatgpt

	mu    sync.Mutex
	keys  map[string]string // the good key of each service
	did   map[string]int    // how often a fault came
	made  map[string]bool   // the turns that each service answered
	asked []Request
	wrong []string
	gave  []string // the answers of Google, that have to come back as they were
}

// places are the services; a new protocol adds its own.
var places = map[string]func(s *Server, service string, w http.ResponseWriter, r *http.Request){
	"openrouter": completions,
	"fireworks":  completions,
	"google":     interactions,
	"openai":     responses,
	"chatgpt":    responses,
}

// Start needs a key for each service that is to be there.
func Start(keys map[string]string) *Server {
	s := &Server{Account: newAccount(), keys: keys, did: map[string]int{}, made: map[string]bool{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		play := places[name]
		if play == nil {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = "/" + rest
		play(s, name, w, r)
	}))
	return s
}

// Key is the one that a service takes now, and Take gives it another.
func (s *Server) Key(service string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys[service]
}

func (s *Server) Take(service, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[service] = key
}

// Wrong notes that Swarm did not keep to the protocol.
func (s *Server) Wrong(f string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong = append(s.wrong, fmt.Sprintf(f, a...))
}

// Seen gives all requests so far, and what was wrong with them.
func (s *Server) Seen() ([]Request, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked), slices.Clone(s.wrong)
}

// Think is what the model thinks before a turn, so that it can be known again.
func Think(n int) string { return fmt.Sprintf("I think about turn %d. ", n) }

// Next says what to answer: the turn of the last plan that is due. It checks what holds
// in every protocol: each call has its answer, and the thinking came back as it was, but not to another service.
func (s *Server) Next(r Request) Turn {
	r.At = time.Now()
	s.mu.Lock()
	s.asked = append(s.asked, r)
	made := maps.Clone(s.made)
	s.mu.Unlock()
	var plan []Turn
	text, n := "", 0
	open := map[string]bool{}
	for _, m := range r.Messages {
		if len(open) > 0 && m.Answers == "" {
			s.Wrong("%s: calls have no answer before the next message", r.Service)
			clear(open)
		}
		if m.Answers != "" {
			if !open[m.Answers] {
				s.Wrong("%s: there is an answer to the call %q, which was not made", r.Service, m.Answers)
			}
			delete(open, m.Answers)
		}
		for _, id := range m.Calls {
			open[id] = true
		}
		if _, p, ok := strings.Cut(m.Text, "PLAN["); ok && m.Role == "user" {
			plan, text, n = nil, p, 0
			json.NewDecoder(strings.NewReader("[" + p)).Decode(&plan)
			continue
		}
		if m.Role == "assistant" {
			if n < len(plan) && plan[n].Think != "" && len(m.Calls) > 0 {
				want := ""
				if made[fmt.Sprint(r.Service, n, text)] {
					want = plan[n].Think
				}
				if m.Thinking != want {
					s.Wrong("%s: the thinking of turn %d came back as %q", r.Service, n, m.Thinking)
				}
			}
			n++
		}
	}
	if len(open) > 0 {
		s.Wrong("%s: calls have no answer at the end", r.Service)
	}
	if n >= len(plan) {
		return Turn{Text: "There is nothing left to do."}
	}
	t := plan[n]
	key := fmt.Sprint(r.Service, n, text)
	s.mu.Lock()
	s.made[key] = true
	s.mu.Unlock()
	if t.Fault != "" && t.Times > 0 {
		s.mu.Lock()
		if s.did[key]++; s.did[key] > t.Times {
			t.Fault = ""
		}
		s.mu.Unlock()
	}
	return t
}

// Read gives the body of a request, and notes a wrong one.
func (s *Server) Read(service string, r *http.Request, into any) bool {
	b, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(b, into)
	}
	if err != nil {
		s.Wrong("%s: a request cannot be read: %v", service, err)
	}
	return err == nil
}

// Hang cuts the connection without an end.
func Hang() { panic(http.ErrAbortHandler) }
