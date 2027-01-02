package wire

// Counts is how much goes on. A task counts with its chat as one; those of the companion, and
// agents that nobody hears from, count each by itself.
type Counts struct {
	Working int `json:"working"`
	Waits   int `json:"waits"` // a risky command or a question there waits for the person; these are not in Working
}

// Now is the companion and how things are.
type Now struct {
	Seq     int64   `json:"seq"`            // follow from here
	Session Session `json:"session"`        // the companion itself
	Name    string  `json:"name"`           // as the person calls it: see CompanionName
	Held    string  `json:"held,omitempty"` // why it is not told now what happened in its threads
	Counts
}

// Words are what the person said to the companion, word for word.
type Words struct {
	Words string `json:"words"`
}

// NewThread is a chat that the companion begins.
type NewThread struct {
	Key     string `json:"key,omitempty"`
	Title   string `json:"title,omitempty"` // empty: the beginning of the text
	Text    string `json:"text"`
	Goal    string `json:"goal,omitempty"`    // the ID of the goal that it is for
	Minutes int    `json:"minutes,omitempty"` // the companion is told when it works for longer; 0: 60
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Agents is the model that only the agents of this chat have. The person asked the companion for it, so only Swarm sets it.
	Agents *Agent `json:"-"`
}
