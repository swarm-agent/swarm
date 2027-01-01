// Package wire holds the JSON that travels between Swarm and every client.
package wire

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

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
	// Companion is the one session that runs chats for the person. A message with this role is from it.
	Companion = "companion"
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
	Model       string `json:"model"` // of its last step. The next one takes that of its setting, "orchestrator" or "tasks", unless Own
	Effort      string `json:"effort,omitempty"`
	Own         bool   `json:"own"`                  // a program gave it this model, which holds until the person chooses one for all of its kind
	Agents      *Agent `json:"agents,omitempty"`     // of a chat: the model that only its agents have, until the person chooses one for all agents
	Repo        string `json:"repo,omitempty"`       // the repository it works in; without one it has no tools
	Branch      string `json:"branch,omitempty"`     // where its work is while it is not merged, once it has saved some
	Into        string `json:"into,omitempty"`       // of a task: the branch of the person that finished work goes into; empty if it stays on its own
	Merging     bool   `json:"merging,omitempty"`    // the agent has ended and its work is going into that branch
	Merged      string `json:"merged,omitempty"`     // the commit there with its work
	Waits       string `json:"waits,omitempty"`      // why finished work cannot go in yet; Swarm goes on trying
	Unfinished  bool   `json:"unfinished,omitempty"` // the agent ended without finishing, for example with a question
	Automation  string `json:"automation,omitempty"` // whose run this is, or belongs to
	Lead        *Lead  `json:"lead,omitempty"`       // of a chat: what the companion has to do with it, if anything
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	Rests       int64  `json:"rests,omitempty"` // until when a running agent waits, because the plan is used up or the service is too busy; error says why
	Tries       bool   `json:"tries,omitempty"` // with Rests: nobody said when there is room again, so Swarm only tries it then
	Asks        *Ask   `json:"asks,omitempty"`  // a command that a running agent waits with until the person allows it
	// Browser is there while a chat, or a task without one, asks for the person's Chrome or has it: also for its tasks.
	Browser  *Browsing `json:"browser,omitempty"`
	Messages int       `json:"messages"`           // number of the newest message
	Steps    int       `json:"steps"`              // finished steps
	Cost     int64     `json:"cost_nanos"`         // list price of its steps so far, in billionths of a dollar; of a chat without its tasks
	Unpriced int       `json:"unpriced,omitempty"` // steps that are missing in it, because their price is not known
	Since    int64     `json:"since"`              // when it came into its status
	Spent    Spent     `json:"spent"`              // where its time went while it was running, in every turn
	Minutes  int       `json:"minutes,omitempty"`  // of a task, or a chat that the companion began: who began it is told when it works for longer
	Late     bool      `json:"late,omitempty"`     // that was done
	News     int       `json:"news,omitempty"`     // of the companion: the number of its last message that is for the person
	// Context is how full its model is. It is missing while nothing of that is known, also right after a change of the model.
	Context *Context `json:"context,omitempty"`
	Created int64    `json:"created"` // milliseconds since 1970, like every time here
	Updated int64    `json:"updated"`
}

// Context is how full the model of a session is, in tokens. What is not known is missing.
type Context struct {
	Used       int64  `json:"used,omitempty"`       // what the conversation took after the last answer
	Holds      int64  `json:"holds,omitempty"`      // what the model holds
	Shortens   int64  `json:"shortens,omitempty"`   // from how many on the conversation is made shorter; certain only if By is BySwarm
	By         string `json:"by,omitempty"`         // who named Shortens and does it: BySwarm, or a provider such as "claude", which can do it earlier or later
	Shortening bool   `json:"shortening,omitempty"` // that happens now
}

// Shortened says that the model got the beginning of a conversation in short from a step on. There is one for each such step.
type Shortened struct {
	Session string `json:"session"`
	Step    int    `json:"step"` // the first answer after it
	At      int64  `json:"at"`
	By      string `json:"by"`               // BySwarm, or the provider that did it by itself, such as "claude"
	Tokens  int64  `json:"tokens,omitempty"` // that the conversation had before; missing if that is not known
}

// BySwarm is who made a conversation shorter if no provider did.
const BySwarm = "swarm"

// Lead says what the companion has to do with a chat.
type Lead struct {
	Started bool `json:"started,omitempty"` // it began the chat
	Asked   bool `json:"asked,omitempty"`   // the person had it write there, and it hears when that has ended
	Stopped bool `json:"stopped,omitempty"` // the person stopped the chat, so it does not go on there by itself
	// Taken is the number of the message with which the person took over a chat that it began. While it
	// is there, the companion only reads the chat.
	Taken int `json:"taken,omitempty"`
	// Afar is the companion of another computer that has the chat, by its ID. In the companion's own session it works for this
	// Swarm, and the one here rests.
	Afar string `json:"afar,omitempty"`
	Name string `json:"name,omitempty"` // only there: what the person calls that one. A thread with Afar has this name too
}

// Spent is the time that a session was running, in milliseconds. Together the parts are all
// of it. In an event it counts up to that event, otherwise up to the answer.
type Spent struct {
	Thinking int64 `json:"thinking"` // the model, and what it writes
	Commands int64 `json:"commands"` // these and all other tools
	Waiting  int64 `json:"waiting"`  // for the person, the plan, a turn for a command, its work to go in, or Swarm to be there again
}

func (s Spent) All() int64 { return s.Thinking + s.Commands + s.Waiting }

// String shows whole seconds that add up too.
func (s Spent) String() string {
	at := func(ms int64) time.Duration { return time.Duration(ms/1000) * time.Second }
	a, b, all := at(s.Thinking), at(s.Thinking+s.Commands), at(s.All())
	return fmt.Sprintf("%v in all, %v thinking, %v commands, %v waiting", all, a, b-a, all-b)
}

// NewSession asks for a session. The same Key gives back the same session.
type NewSession struct {
	Key    string `json:"key,omitempty"`
	Kind   string `json:"kind,omitempty"` // empty or "chat"; for tasks see NewTask
	Title  string `json:"title"`
	Model  string `json:"model"`            // provider and model, such as "claude/opus"; empty: that of the setting, "orchestrator" for a chat or else "tasks"
	Effort string `json:"effort,omitempty"` // how hard it thinks; empty leaves it to the provider
	Repo   string `json:"repo,omitempty"`   // a folder in the repository to work in
}

// Provider is a connection to an AI and what it can do now.
type Provider struct {
	Name    string `json:"name"`  // as people know it, such as "Claude"
	About   string `json:"about"` // one sentence: what a person needs for it
	Ready   bool   `json:"ready"`
	Problem string `json:"problem,omitempty"` // what is wrong and how to fix it
	Fix     *Fix   `json:"fix,omitempty"`     // the same as something an app can offer
	// Connect is how a person connects it: Program, Key or Page. Connected says that there is
	// a key or a sign-in, which does not mean that it works or may be used: that is Ready.
	Connect   string `json:"connect"`
	Connected bool   `json:"connected"`
	KeyPage   string `json:"key_page,omitempty"` // where to get a key
	Account   string `json:"account,omitempty"`  // who is signed in, if the service says so
	Use       *Use   `json:"use,omitempty"`      // only while it is ready
	// Recommended says which model to use for what: "orchestrator" and "tasks",
	// like the settings.
	Recommended map[string]Agent `json:"recommended,omitempty"`
	Models      []Model          `json:"models"`
	// Can says whether it can Hear and Speak at all, also before it is connected. Which models
	// there are for that, and which voices, is known once it is ready.
	Can    []string     `json:"can,omitempty"`
	Hears  []VoiceModel `json:"hears,omitempty"`
	Speaks []VoiceModel `json:"speaks,omitempty"`
	Voices []Voice      `json:"voices,omitempty"`
	// VoiceOnly says that it has no models for agents, so it can never be the one in use.
	VoiceOnly bool `json:"voice_only,omitempty"`
}

// Use is what a person has to be told while their agents use a provider, such as whose plan that
// is. An app shows Text with the link beside the model, and Title with About once, after the
// first sign-in.
type Use struct {
	Text  string `json:"text"`
	Label string `json:"label"` // of the link
	Link  string `json:"link"`
	Title string `json:"title"`
	About string `json:"about"`
}

// How a person connects a provider.
const (
	Program = "program" // it has a sign-in of its own, see Fix.Command
	Key     = "key"     // PUT /v1/providers/{name}/key
	Page    = "page"    // POST /v1/providers/{name}/signin
)

// SignIn is a page that is to be opened in the browser. It leads back to Back, on the same
// computer as the browser.
type SignIn struct {
	Link string `json:"link"`
	Back string `json:"back"`
}

// Fix is what makes a provider ready. It has a page to open or a command to run, on
// the computer of the person and as that person. With Do it is a key to paste or a page to
// sign in on, and Link is only where to get the key.
type Fix struct {
	Do      string   `json:"do,omitempty"` // Key or Page
	Label   string   `json:"label"`        // for a button
	Command []string `json:"command,omitempty"`
	Link    string   `json:"link,omitempty"`
}

type Model struct {
	ID      string   `json:"id"` // what NewSession.Model takes
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"` // lowest first
	Context int64    `json:"context,omitempty"` // tokens it holds; missing if that is not known or the provider makes room by itself
	Also    []string `json:"also,omitempty"`    // other IDs of it, which a session, a setting or a client can have
	Price   string   `json:"price,omitempty"`   // its seller and name in the price list, such as "anthropic/claude-opus-5-6"
	// Pictures says how it counts the pictures that tools answer with. Without it, it gets none.
	Pictures *Pictures `json:"pictures,omitempty"`
	// Takes says what of a file in a message of the person it gets itself.
	Takes *Takes `json:"takes,omitempty"`
}

// Takes has each kind of file that a model could get itself.
type Takes struct {
	Picture Take `json:"picture"`
	PDF     Take `json:"pdf"`
	Audio   Take `json:"audio"`
	Video   Take `json:"video"`
}

// Take is what really arrives: the model takes the kind, and Swarm can pass it on with this provider.
type Take struct {
	Can   *bool     `json:"can,omitempty"` // nil: nobody knows it, which counts as no
	Types []string  `json:"types,omitempty"`
	Most  int64     `json:"most,omitempty"` // bytes of one file
	Paid  string    `json:"paid,omitempty"` // what a paid service takes that reads the file for the model, in words with the price; empty: none does
	Count *Pictures `json:"-"`              // how it counts a picture
	Page  int64     `json:"-"`              // tokens of one page of a PDF
	Long  int       `json:"-"`              // seconds of sound that one file, and all of a request together, can have; 0: no such limit
	Text  bool      `json:"-"`              // it gets a PDF as the text that the service reads from it, for money
}

// Pictures is how a model counts one: By tokens for each square of Side pixels that is needed to cover it,
// and at most Most. Without Side it is always Most.
type Pictures struct {
	Side int     `json:"side,omitempty"`
	By   float64 `json:"by,omitempty"` // 0 is 1
	Most int64   `json:"most"`
}

// Tokens is what one picture takes.
func (p Pictures) Tokens(width, height int) int64 {
	if p.Side == 0 {
		return p.Most
	}
	n := float64((width+p.Side-1)/p.Side) * float64((height+p.Side-1)/p.Side)
	if p.By > 0 {
		n *= p.By
	}
	return min(int64(math.Ceil(n)), p.Most)
}

// Picture is one that a tool answered with or that the person sent, always a PNG: see GET /v1/pictures/{id}.
type Picture struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
}

// Seller is one maker or shop of models and what it charges. The prices are the
// normal ones that it shows in public.
type Seller struct {
	Source  string            `json:"source"`          // the page they are from
	Checked string            `json:"checked"`         // the day they were read
	Hear    *VoiceList        `json:"hear,omitempty"`  // models that turn sound into words
	Speak   *VoiceList        `json:"speak,omitempty"` // and text into sound
	Models  map[string]Priced `json:"models"`          // by the name that the service uses
	// Recommended has a model of this seller for "orchestrator" and for "tasks".
	Recommended map[string]Agent `json:"recommended,omitempty"`
}

type Priced struct {
	Name    string `json:"name"`
	Context int64  `json:"context,omitempty"` // tokens it can hold, if the page says so
	Output  int64  `json:"output,omitempty"`  // the most it writes in one answer
	// Pictures says that it can look at them.
	Pictures bool `json:"pictures,omitempty"`
	// PDF says that it reads them itself, and PDFText that the seller turns them into text first, for money.
	PDF     bool `json:"pdf,omitempty"`
	PDFText bool `json:"pdf_text,omitempty"`
	// Audio and Video say that it can listen to sound and watch videos.
	Audio bool `json:"audio,omitempty"`
	Video bool `json:"video,omitempty"`
	// Unknown has the kinds of files, such as KindPicture, of which nobody knows whether it takes them.
	Unknown []string `json:"unknown,omitempty"`
	Rates   []Rate   `json:"rates"` // the normal one first
}

// Rate is in dollars for a million tokens. A price that is left out is the same as
// the one for Input, and for CacheWriteLong the same as for CacheWrite. Without Audio and Video these cost what all other input does.
type Rate struct {
	From           string   `json:"from,omitempty"`  // the first day it counts, if it is not there yet
	Above          int64    `json:"above,omitempty"` // only for requests that read more tokens than this
	Input          float64  `json:"input"`
	CacheRead      *float64 `json:"cache_read,omitempty"`
	CacheWrite     *float64 `json:"cache_write,omitempty"`
	CacheWriteLong *float64 `json:"cache_write_long,omitempty"` // kept for longer than usual: an hour at Anthropic, 12 at OpenAI
	Audio          *float64 `json:"audio,omitempty"`            // sound that it reads, and
	AudioRead      *float64 `json:"audio_read,omitempty"`       // from the cache; without it as Audio
	Video          *float64 `json:"video,omitempty"`            // also from the cache
	Output         float64  `json:"output"`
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
	Role       string `json:"role"`            // user, assistant, tools, update or companion
	Model      string `json:"model,omitempty"` // who wrote it, if a model did
	Text       string `json:"text,omitempty"`
	Think      string `json:"think,omitempty"`
	TextBytes  int    `json:"text_bytes"`
	ThinkBytes int    `json:"think_bytes,omitempty"`
	// Calls are what the assistant asks its tools to do. A message of the tools
	// holds one: the call that its text answers.
	Calls []Call `json:"calls,omitempty"`
	Cut   bool   `json:"cut,omitempty"` // stopped or failed before the end
	// Spoken is a message that the person said and did not type, so the answer is read aloud.
	Spoken bool `json:"spoken,omitempty"`
	// Quiet is the end of a turn of the companion in which nothing was for the person.
	Quiet bool `json:"quiet,omitempty"`
	// Failed is why a turn of the companion failed. It stays when the next one begins.
	Failed string `json:"failed,omitempty"`
	// Answers is the ID of the question that this is the answer to. Whose answer it is, the question says.
	Answers string `json:"answers,omitempty"`
	// GoesOn and CutAt are as they were sent, see NewMessage.
	GoesOn bool    `json:"goes_on,omitempty"`
	CutAt  *string `json:"cut_at,omitempty"`
	// Files are those that the person sent with it. A task has those of the message that it was started for.
	Files []Sent `json:"files,omitempty"`
	At    int64  `json:"at"`
}

// NewMessage is what the person says to a session. Spoken and what follows is for a chat.
type NewMessage struct {
	Key    string    `json:"key,omitempty"`
	Text   string    `json:"text"`            // can be empty if there are files
	Files  []NewFile `json:"files,omitempty"` // at most 20
	Spoken bool      `json:"spoken,omitempty"`
	// GoesOn says that the person had not finished with their message before: both are one.
	GoesOn bool `json:"goes_on,omitempty"`
	// CutAt has the last few words that the person heard of an answer that was cut off while it was read
	// aloud. It is empty if they heard none, and nil if nothing was cut off.
	CutAt *string `json:"cut_at,omitempty"`
}

// Call is one use of a tool. In an event, a long Input is left out.
type Call struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input,omitempty"`
	Failed bool            `json:"failed,omitempty"` // the answer says what went wrong
	// Pictures belong to the answer, beside its text.
	Pictures []Picture `json:"pictures,omitempty"`
}

// Ask is a command that is risky, so the person decides. It can also be a tool of an MCP server: then Command says in
// words which server, which tool and with what.
type Ask struct {
	Call    string `json:"call"` // the ID of this question; if the same command has to be asked about again, it has another
	Command string `json:"command"`
	Why     string `json:"why"` // what could happen, in a few words
	At      int64  `json:"at"`  // since when it waits
}

// Answer is what the person says to an Ask.
type Answer struct {
	Call  string `json:"call"`
	Allow bool   `json:"allow"`
	// Code is what Swarm gave for a command that was shown, in place of Call: the answer counts for just that one.
	Code string `json:"code,omitempty"`
}

// Shown is the command of an Ask that the person is about to see.
type Shown struct {
	Call    string `json:"call"`
	Command string `json:"command"`
}

// The setting that says what happens before a command of an agent runs.
const (
	Permissions = "permissions"
	Auto        = "auto"   // risky ones wait for the person; also when nothing is set
	Bypass      = "bypass" // nothing is checked
)

// InUse is the setting with the name of the provider whose recommended models new work and the
// checks of commands use.
const InUse = "provider"

// CompanionName is the setting with the name of the companion, one text. The title of its session is always the same.
const CompanionName = "companion_name"

type Setting struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// Event is a change that is already saved. Seq goes up by one each time.
type Event struct {
	Seq         int64        `json:"seq"`
	Session     *Session     `json:"session,omitempty"`
	Message     *Message     `json:"message,omitempty"`
	Step        *Step        `json:"step,omitempty"`
	Shortened   *Shortened   `json:"shortened,omitempty"`
	Setting     *Setting     `json:"setting,omitempty"`
	Project     *Project     `json:"project,omitempty"`
	Environment *Environment `json:"environment,omitempty"`
	Automation  *Automation  `json:"automation,omitempty"`
	Goal        *Goal        `json:"goal,omitempty"`
	Question    *Question    `json:"question,omitempty"`
	Design      *Design      `json:"design,omitempty"` // the companion wears it now
	Look        *Look        `json:"look,omitempty"`   // how the app looks now
	File        *File        `json:"file,omitempty"`   // it has a new version or other tags
	Counts      *Counts      `json:"counts,omitempty"`
	Learned     bool         `json:"learned,omitempty"` // what the companion learned has changed: only that, as events go to everybody
	MCP         bool         `json:"mcp,omitempty"`     // an MCP server of the person has changed, or how it is
	Gone        *Gone        `json:"gone,omitempty"`
}

// Gone says that something was deleted.
type Gone struct {
	Kind string `json:"kind"` // project, environment or automation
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
	Reset  bool     `json:"reset,omitempty"` // the client is too far behind: load everything again
	At     int64    `json:"at,omitempty"`    // when the oldest text in it was made, in microseconds
	Text   []Delta  `json:"text,omitempty"`
	Events []Event  `json:"events,omitempty"`
	Draw   *Drawing `json:"draw,omitempty"` // only for a client that said it can draw
}

// How a step is paid for.
const (
	Plan  = "plan"  // it is part of a subscription
	Money = "money" // it is on a bill
)

// Shorter is the result of what it took to make a conversation shorter.
const Shorter = "shorter"

// Tokens counts what a model read and wrote.
type Tokens struct {
	Input      int64 `json:"input"` // all tokens read, with the next two
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
	Output     int64 `json:"output"`
}

// Step is one finished step of an agent: one answer of a model. Every total is a sum
// of these. What is asked beside them counts as one too: a check of a command with the result
// "check", and the notes that make a long conversation shorter with Shorter, and learning about the person with Learn.
type Step struct {
	Session string `json:"session"`
	N       int    `json:"n"` // below zero for what was asked beside the steps
	Try     int    `json:"try"`
	Model   string `json:"model"`            // what was asked for
	Served  string `json:"served,omitempty"` // the one that answered, if the provider says so
	Place   string `json:"place"`            // the computer it ran on
	Result  string `json:"result"`           // ok, failed, stopped, check, shorter, learn, hear or speak
	Paid    string `json:"paid,omitempty"`   // plan or money; empty if it is not known
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"`
	Tokens
	Sound      int64  `json:"sound_ms,omitempty"`   // of hearing and speaking, which belong to no session: how long the sound was
	Characters int64  `json:"characters,omitempty"` // and of the text to speak
	Cost       *int64 `json:"cost_nanos"`           // list price in billionths of a dollar; null if it is not known
}

// UsageQuery says which steps to add up and how to split them.
type UsageQuery struct {
	Since                  int64
	By                     []string // day, hour, project, chat, kind, session, provider, model, served, place, result, paid, automation
	Session, Project, Chat string   // only these; a chat is there with its tasks
}

// Usage is a total over agent steps.
type Usage struct {
	Group map[string]string `json:"group,omitempty"`
	Steps int64             `json:"steps"`
	Tokens
	Cost     int64 `json:"cost_nanos"` // list price of all steps whose price is known, in billionths of a dollar
	Plan     int64 `json:"plan_nanos"` // the part of it that a plan covers
	Unpriced int64 `json:"unpriced"`   // steps that are not in the cost, because their price is not known
}

type Status struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`  // it was built from; empty if it does not know
	Changed bool   `json:"changed,omitempty"` // with changes that were in no commit
	Dev     Dev    `json:"dev"`
	// Release is only there for a Swarm that was installed ready-built, while dev mode is off.
	Release *Release `json:"release,omitempty"`
	// Deliveries are of the projects for which that was ever set up; see DeliverySetting.
	Deliveries []Delivery `json:"deliveries,omitempty"`
	PID        int        `json:"pid"`
	Seq        int64      `json:"seq"`
	Running    int        `json:"running"`
	Clients    int        `json:"clients"`
	Dropped    int64      `json:"dropped"` // clients cut off for being too slow
}

// DevMode is the setting that keeps Swarm at the newest commit of the branch dev.
const DevMode = "dev"

// DevSetting is its value.
type DevSetting struct {
	On     bool   `json:"on"`
	Folder string `json:"folder,omitempty"` // the repository on this computer; empty for the one that the program is in
	Remote string `json:"remote,omitempty"` // empty for the one on GitHub
}

// What dev mode does. It is empty while that is off.
const (
	DevLooks    = "looks"    // for the first time
	DevNewest   = "newest"   // the newest commit runs
	DevBuilds   = "builds"   // it is built and tried
	DevRestarts = "restarts" // the new one takes over, and is not trusted yet
	DevFailed   = "failed"   // the newest commit is in Failed, so the one from before runs on
	DevStuck    = "stuck"    // it cannot tell or do anything, and why says what is in the way
)

// Dev says how dev mode is.
type Dev struct {
	On     bool      `json:"on"`
	State  string    `json:"state,omitempty"`
	Newer  string    `json:"newer,omitempty"` // the commit that is to run
	Why    string    `json:"why,omitempty"`
	Looked int64     `json:"looked,omitempty"` // the last look for a newer commit
	Failed *NotTaken `json:"failed,omitempty"` // the last commit that was not taken, until a newer one is
}

// What a release does besides DevLooks, DevNewest, DevRestarts, DevFailed and DevStuck, which are the same for it.
const (
	ReleaseLoads = "loads" // it is loaded and tried
	ReleaseReady = "ready" // it waits for the person
)

// Release says how it is with newer releases.
type Release struct {
	Runs   string    `json:"runs"` // the version of now, such as 0.2.0
	State  string    `json:"state"`
	Newer  string    `json:"newer,omitempty"`
	Why    string    `json:"why,omitempty"`    // what is in the way
	Looked int64     `json:"looked,omitempty"` // the last look that got an answer
	Failed *NotTaken `json:"failed,omitempty"` // the last one that was not taken
}

// ReleaseWanted is the version that the person wants. Without one, Swarm only looks for a newer one at once.
type ReleaseWanted struct {
	Version string `json:"version,omitempty"`
}

// NotTaken is a commit that dev mode does not try again, or a release that is not offered again.
type NotTaken struct {
	Commit string `json:"commit"` // or the version
	Why    string `json:"why"`
	At     int64  `json:"at"`
}

// Computer is the one that Swarm runs on. What its system does not tell is null.
type Computer struct {
	Name       string   `json:"name"`
	System     string   `json:"system"` // linux or darwin
	Cores      int      `json:"cores"`
	CPU        *float64 `json:"cpu"`         // how busy it was since the last look, from 0 to 1
	Memory     *int64   `json:"memory"`      // bytes
	MemoryUsed *int64   `json:"memory_used"` // without what the system can free at once
}
