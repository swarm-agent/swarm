package wire

import "strings"

// These stand before the ID of a thread in the keys of settings of its Swarm. true is archived or pinned. false
// is taken out of the archive, so that clients list the thread even if it is old, or no longer pinned. With Unlearned the companion
// learns nothing about the person from the thread, and what it learned there is forgotten: for one in which somebody else writes in their place.
const (
	Archived  = "archived:"
	Pinned    = "pinned:"
	Unlearned = "unlearned:"
)

// Mark says whether a setting is one of these, and whether it is on.
func (s Setting) Mark() (is, on bool) {
	return strings.HasPrefix(s.Key, Archived) || strings.HasPrefix(s.Key, Pinned) || strings.HasPrefix(s.Key, Unlearned), string(s.Value) == "true"
}

// What can be done with threads in the list of the person.
const (
	Archive   = "archive"
	Unarchive = "unarchive"
	Pin       = "pin"
	Unpin     = "unpin"
)

// Found is what a search in the threads of one Swarm gave: those with it in the title first, then those that changed last.
type Found struct {
	Threads []Hit `json:"threads"`
	Left    int   `json:"left,omitempty"` // threads that were not looked through any more, as there were enough or it took too long
}

type Hit struct {
	Thread   Session `json:"thread"`
	Archived bool    `json:"archived,omitempty"`
	Pinned   bool    `json:"pinned,omitempty"`
	InTitle  bool    `json:"in_title,omitempty"`
	Places   []Place `json:"places,omitempty"` // the newest first; there can be more
}

// Place is a message with what was looked for.
type Place struct {
	N    int    `json:"n"`
	Role string `json:"role"`
	At   int64  `json:"at"`
	Text string `json:"text"` // the part around it, in one line
}

// Arranged is what became of one thread.
type Arranged struct {
	Thread string `json:"thread"`
	Title  string `json:"title,omitempty"`
	Was    bool   `json:"was,omitempty"` // it was so already
	Not    string `json:"not,omitempty"` // why nothing was done
}
