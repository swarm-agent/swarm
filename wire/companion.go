package wire

// Counts is how much goes on. A task counts with its chat as one; those of the companion, and
// agents that nobody hears from, count each by itself.
type Counts struct {
	Working int `json:"working"`
	Waits   int `json:"waits"` // a risky command there waits for the person; these are not in Working
}

// Now is the companion and how things are.
type Now struct {
	Seq     int64   `json:"seq"`     // follow from here
	Session Session `json:"session"` // the companion itself
	Follows bool    `json:"follows"` // it uses the model of the setting "orchestrator"
	Counts
}

// NewThread is a chat that the companion begins.
type NewThread struct {
	Key    string `json:"key,omitempty"`
	Title  string `json:"title,omitempty"` // empty: the beginning of the text
	Text   string `json:"text"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}
