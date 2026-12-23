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

// What a session is. An empty kind is an agent that a client uses directly.
const (
	Chat = "chat" // the person talks to the Orchestrator
	Task = "task" // an agent that does one thing in a project
)

// Update is the role of a message from Swarm itself, such as the end of a task.
const Update = "update"

// Session is the small summary row that lists show. It never holds messages.
type Session struct {
	ID          string `json:"id"`
	Kind        string `json:"kind,omitempty"`
	Chat        string `json:"chat,omitempty"`    // of a task: the chat that hears about it
	Project     string `json:"project,omitempty"` // of a task, like the next one: an ID
	Environment string `json:"environment,omitempty"`
	Title       string `json:"title"`
	Model       string `json:"model"`
	Effort      string `json:"effort,omitempty"`
	Repo        string `json:"repo,omitempty"`   // the repository it works in; without one it has no tools
	Branch      string `json:"branch,omitempty"` // where its work is, once it has saved some
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	Messages    int    `json:"messages"` // number of the newest message
	Steps       int    `json:"steps"`    // finished steps
	Created     int64  `json:"created"`  // milliseconds since 1970, like every time here
	Updated     int64  `json:"updated"`
}

// NewSession asks for a session. The same Key gives back the same session.
type NewSession struct {
	Key    string `json:"key,omitempty"`
	Kind   string `json:"kind,omitempty"` // empty or "chat"; for tasks see NewTask
	Title  string `json:"title"`
	Model  string `json:"model"`            // provider and model, such as "claude/opus"; a chat can leave it to the setting "orchestrator"
	Effort string `json:"effort,omitempty"` // how hard it thinks; empty leaves it to the provider
	Repo   string `json:"repo,omitempty"`   // a folder in the repository to work in
}

// Provider is a connection to an AI and what it can do now.
type Provider struct {
	Ready   bool    `json:"ready"`
	Problem string  `json:"problem,omitempty"` // what is wrong and how to fix it
	Models  []Model `json:"models"`
}

type Model struct {
	ID      string   `json:"id"` // what NewSession.Model takes
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"` // lowest first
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
	Role       string `json:"role"`            // user, assistant, tools or update
	Model      string `json:"model,omitempty"` // who wrote it, if a model did
	Text       string `json:"text,omitempty"`
	Think      string `json:"think,omitempty"`
	TextBytes  int    `json:"text_bytes"`
	ThinkBytes int    `json:"think_bytes,omitempty"`
	// Calls are what the assistant asks its tools to do. A message of the tools
	// holds one: the call that its text answers.
	Calls []Call `json:"calls,omitempty"`
	Cut   bool   `json:"cut,omitempty"` // stopped or failed before the end
	At    int64  `json:"at"`
}

// Call is one use of a tool. In an event, a long Input is left out.
type Call struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input,omitempty"`
	Failed bool            `json:"failed,omitempty"` // the answer says what went wrong
}

type Setting struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// Event is a change that is already saved. Seq goes up by one each time.
type Event struct {
	Seq         int64        `json:"seq"`
	Session     *Session     `json:"session,omitempty"`
	Message     *Message     `json:"message,omitempty"`
	Setting     *Setting     `json:"setting,omitempty"`
	Project     *Project     `json:"project,omitempty"`
	Environment *Environment `json:"environment,omitempty"`
	Wakeup      *Wakeup      `json:"wakeup,omitempty"`
	Gone        *Gone        `json:"gone,omitempty"`
}

// Gone says that something was deleted.
type Gone struct {
	Kind string `json:"kind"` // project, environment or wakeup
	ID   string `json:"id"`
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
	Group      map[string]string `json:"group,omitempty"`
	Steps      int64             `json:"steps"`
	Input      int64             `json:"input"` // all tokens read, with the next two
	CacheRead  int64             `json:"cache_read"`
	CacheWrite int64             `json:"cache_write"`
	Output     int64             `json:"output"`
}

type Status struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
	Seq     int64  `json:"seq"`
	Running int    `json:"running"`
	Clients int    `json:"clients"`
	Dropped int64  `json:"dropped"` // clients cut off for being too slow
}
