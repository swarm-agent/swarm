package wire

// Asks is a header. With ByCompanion the request comes from the companion of another computer: Swarm lets that
// look, and do what is below /v1/afar/, and refuses all else, whatever it says.
const (
	Asks        = "Swarm-Asks"
	ByCompanion = "companion"
)

// Afar is who asks for something below /v1/afar/, and what the person said to them.
type Afar struct {
	By   string `json:"by"`   // the ID of that companion
	Word int64  `json:"word"` // the number of the person's message that it does this for; 0: they did not begin the turn
	// Seen is the last event of this Swarm that had arrived over there when they said that. What they did here
	// later they did not know of yet.
	Seen int64 `json:"seen"`
}

// AfarThread begins a thread, and AfarMessage writes to one. The same key does it once.
type AfarThread struct {
	Afar
	Key     string `json:"key"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text"`
	Minutes int    `json:"minutes,omitempty"`
}

type AfarMessage struct {
	Afar
	Key  string `json:"key"`
	Text string `json:"text"`
}
