package wire

// Learning is the setting that says whether the companion learns by itself about the person: true or false. Without it, it does.
const Learning = "learning"

// Learn is the result of a step in which it did that.
const Learn = "learn"

// Learned is the picture that the companion has of the person from what they wrote, and how the learning goes. It is no word of theirs.
type Learned struct {
	Seq   int64         `json:"seq"` // follow from here
	On    bool          `json:"on"`
	Items []LearnedItem `json:"items"`          // what matters most first
	Held  string        `json:"held,omitempty"` // why nothing is learned now, whatever they write
	Did   int           `json:"did"`            // how much there is in Did
	Kept  int           `json:"kept"`           // and in what the companion keeps of its own work
	Last  int64         `json:"last,omitempty"` // when it last read something
	// Behind is up to when their old messages are read, while there are more. Until then the picture stays as it was.
	Behind int64 `json:"behind,omitempty"`
	// Failed is why it learned nothing the last time. It is tried again.
	Failed   string `json:"failed,omitempty"`
	Cost     int64  `json:"cost_nanos"`         // list price of all runs so far, in billionths of a dollar
	Unpriced int64  `json:"unpriced,omitempty"` // runs that are missing in it, because their price is not known
}

// LearnedItem is one thing that it learned.
type LearnedItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Where they wrote it last: when, in which thread and message. Computer is its ID in /v1/computers, and Name what it was
	// called. Both are missing for this one.
	At       int64  `json:"at"`
	Thread   string `json:"thread"`
	Message  int    `json:"message"`
	Computer string `json:"computer,omitempty"`
	Name     string `json:"name,omitempty"`
	// Since is when the first was from, if several of what they did or of what the companion keeps became this one.
	Since int64 `json:"since,omitempty"`
	// Corrected is when the person put it right themselves.
	Corrected int64 `json:"corrected,omitempty"`
}

// Did is what they did, as far as it was looked for.
type Did struct {
	Did  []LearnedItem `json:"did"`
	More int           `json:"more,omitempty"` // that fit too
}

// LearnedChange is the person putting an item right.
type LearnedChange struct {
	Text string `json:"text"`
}

// Forgotten is what else went when the person had an item forgotten.
type Forgotten struct {
	Kept    int `json:"kept"`    // so many entries of what the companion keeps of its own work, as they are about the same
	Learned int `json:"learned"` // and of the picture and of what they did
	Changed int `json:"changed"` // of so many of all these only the part about it went
}

// SaidAsked is the companion that works for this Swarm asking what the person wrote here, to learn from it.
type SaidAsked struct {
	By     string `json:"by"`
	Number int64  `json:"number"`
	After  int64  `json:"after"`            // the last message that was read
	Within int64  `json:"within"`           // milliseconds: nothing older counts; 0: all does
	Newest bool   `json:"newest,omitempty"` // only a few, the last ones
}

// Said is what the person wrote in the threads of one Swarm, the oldest first. Messages with a key or a password are left out.
type Said struct {
	Swarm string      `json:"swarm"` // the ID of its own companion, which never changes
	Now   int64       `json:"now"`   // its clock
	Last  int64       `json:"last"`  // up to which message this goes
	End   int64       `json:"end"`   // the last one there is; missing from a Swarm that gives only the last weeks
	List  []SaidWords `json:"list"`
}

type SaidWords struct {
	Thread string `json:"thread"`
	N      int    `json:"n"`
	At     int64  `json:"at"`
	Text   string `json:"text"` // the middle of a long one is left out
}
