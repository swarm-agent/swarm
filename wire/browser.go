package wire

// Browsing says what a thread, or a task without one, has to do with the person's own Chrome.
type Browsing struct {
	State   string `json:"state"` // one of these
	Why     string `json:"why"`   // as who asked said it
	Since   int64  `json:"since"`
	Browser string `json:"browser,omitempty"` // the name of the Chrome that it is on in
	Doing   string `json:"doing,omitempty"`   // the last thing done there, with at most the site: never text of a page
}

const (
	BrowserAsked = "asked" // the person has not answered yet
	BrowserOn    = "on"    // they allowed it
	BrowserWaits = "waits" // and a step waits for their OK, in Chrome
)

// BrowserWork is how a Chrome connects.
type BrowserWork struct {
	Browser string `json:"browser"` // a random ID of this Chrome
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// ToBrowser is one line for a Chrome. It has one of these, or nothing, which only says that Swarm is still there.
type ToBrowser struct {
	Ask    *BrowserAsk  `json:"ask,omitempty"`
	Over   *BrowserOver `json:"over,omitempty"`
	Step   *BrowserStep `json:"step,omitempty"`
	Cancel *BrowserID   `json:"cancel,omitempty"`
}

// BrowserAsk is a thread that asks for the browser.
type BrowserAsk struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Title  string `json:"title"`
	Why    string `json:"why"`
}

// BrowserOver takes back a request, or the permission of a thread.
type BrowserOver struct {
	Thread string `json:"thread"`
	ID     string `json:"id,omitempty"`
}

type BrowserID struct {
	ID string `json:"id"`
}

// BrowserStep is one thing to do. What changes something comes twice, first with Try: see docs/chrome.md.
type BrowserStep struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Agent  string `json:"agent"` // the title of who does it
	Do     string `json:"do"`
	Try    bool   `json:"try,omitempty"`
	Tab    int64  `json:"tab,omitempty"`
	Ref    int64  `json:"ref,omitempty"`
	URL    string `json:"url,omitempty"`
	Text   string `json:"text,omitempty"`
	Enter  bool   `json:"enter,omitempty"`
	From   int64  `json:"from,omitempty"`
	Seen   string `json:"seen,omitempty"` // from the answer to the try
	Ask    string `json:"ask,omitempty"`  // why the person has to allow this step
}

// What the person chose in their Chrome, for all threads. Only they change it, there. Swarm hears it and passes it on.
const (
	BrowserAuto   = "auto"   // only the most critical steps ask them
	BrowserBypass = "bypass" // none does
)

// FromBrowser is what a Chrome says. It has one of these, and can have Mode beside it.
type FromBrowser struct {
	Browser string         `json:"browser"`
	Answer  *BrowserAnswer `json:"answer,omitempty"`
	Ended   *BrowserEnded  `json:"ended,omitempty"`
	Has     *[]string      `json:"has,omitempty"` // the threads that have the permission there, right after it connected
	Waits   *BrowserID     `json:"waits,omitempty"`
	Did     *BrowserDid    `json:"did,omitempty"`
	Mode    string         `json:"mode,omitempty"` // BrowserAuto or BrowserBypass: with has, and after each change
}

type BrowserAnswer struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Allow  bool   `json:"allow"`
}

type BrowserEnded struct {
	Thread string `json:"thread"`
	Why    string `json:"why"` // person, idle or closed
}

// BrowserDid is what became of a step.
type BrowserDid struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"` // in plain words, or BrowserRefused
	Text  string `json:"text,omitempty"`
	Tab   int64  `json:"tab,omitempty"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	What  string `json:"what,omitempty"`  // of a try: what the step is about, in plain words
	Needs string `json:"needs,omitempty"` // of a try: why the plugin itself asks the person
	Seen  string `json:"seen,omitempty"`  // of a try: a mark of that thing
	After string `json:"after,omitempty"` // of a try in a box that came up after a step that the person allowed: that step
	Free  bool   `json:"free,omitempty"`  // of a try: the person chose that no step is judged
	More  int64  `json:"more,omitempty"`  // where the next part of a page begins
}

// BrowserRefused is the error of a step that the person did not allow.
const BrowserRefused = "refused"

// Browsers is the answer to GET /v1/browser.
type Browsers struct {
	Connected []Browser `json:"connected"`
}

// Browser is a Chrome that is connected.
type Browser struct {
	Browser string `json:"browser"`
	Name    string `json:"name"`
	Since   int64  `json:"since"`
	Mode    string `json:"mode,omitempty"` // BrowserAuto or BrowserBypass; empty: its plugin is older
}
