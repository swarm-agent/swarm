// Package wire holds the JSON that travels between Swarm and every client.
package wire

import "encoding/json"

// What a session is doing.
const (
	Idle    = "idle"
	Running = "running"
	Failed  = "failed"
	Stopped = "stopped"
)

// Session is the small summary row that lists show. It never holds messages.
type Session struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Model    string `json:"model"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	Messages int    `json:"messages"` // number of the newest message
	Steps    int    `json:"steps"`    // finished steps
	Created  int64  `json:"created"`  // milliseconds since 1970, like every time here
	Updated  int64  `json:"updated"`
}

// Message is one finished message. In an event, Text and Think are left out
// and their lengths say what the finished message holds.
//
// N is unique in a session and only goes up, so "everything after N" is what a
// client is missing. Show messages ordered by Step, then N: a message sent
// while the agent was working belongs to the step after.
type Message struct {
	Session    string `json:"session"`
	N          int    `json:"n"`
	Step       int    `json:"step"`
	Try        int    `json:"try,omitempty"`
	Role       string `json:"role"` // user or assistant
	Text       string `json:"text,omitempty"`
	Think      string `json:"think,omitempty"`
	TextBytes  int    `json:"text_bytes"`
	ThinkBytes int    `json:"think_bytes,omitempty"`
	Cut        bool   `json:"cut,omitempty"` // stopped or failed before the end
	At         int64  `json:"at"`
}

type Setting struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// Event is a change that is already saved. Seq goes up by one each time.
type Event struct {
	Seq     int64    `json:"seq"`
	Session *Session `json:"session,omitempty"`
	Message *Message `json:"message,omitempty"`
	Setting *Setting `json:"setting,omitempty"`
}

// Delta is new text of the step that is running now. Off is the byte where it
// goes. A higher Try, or a higher Step, starts the text again from nothing.
type Delta struct {
	Session string `json:"session"`
	Step    int    `json:"step"`
	Try     int    `json:"try"`
	Think   bool   `json:"think,omitempty"`
	Off     int    `json:"off"`
	Text    string `json:"text"`
}

// Frame is one update on the event stream. Apply Text first, then Events.
type Frame struct {
	Reset  bool    `json:"reset,omitempty"` // the client is too far behind: load everything again
	At     int64   `json:"at,omitempty"`    // when the oldest text in it was made, in microseconds
	Text   []Delta `json:"text,omitempty"`
	Events []Event `json:"events,omitempty"`
}

// Usage is a total over agent steps.
type Usage struct {
	Group  map[string]string `json:"group,omitempty"`
	Steps  int64             `json:"steps"`
	Input  int64             `json:"input"`
	Output int64             `json:"output"`
}

type Status struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
	Seq     int64  `json:"seq"`
	Running int    `json:"running"`
	Clients int    `json:"clients"`
	Dropped int64  `json:"dropped"` // clients cut off for being too slow
}
