package wire

// Design is a character for the companion: one text, see docs/avatar.md. Swarm cannot draw, so whoever draws it
// checks it first.
type Design struct {
	ID   string `json:"id"`
	Name string `json:"name"` // as the text says it
	Text string `json:"text"`
	At   int64  `json:"at"` // when it was put on last
}

// Designs is what the companion wears, and what it wore before.
type Designs struct {
	Seq    int64    `json:"seq"`    // follow from here
	Worn   *Design  `json:"worn"`   // null: none was chosen yet, which means Pip
	Before []Design `json:"before"` // the last one first, each only once
}

// Wear puts on a new text, or with ID one from before. It has one of the two.
type Wear struct {
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
}

// Drawing is a design that one client is asked to draw. It answers with Drawn.
type Drawing struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Drawn has a picture of the nine states of a design, or what is wrong with it.
type Drawn struct {
	PNG   []byte `json:"png,omitempty"`
	Wrong string `json:"wrong,omitempty"`
}
