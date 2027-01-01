package wire

// Question is something that an agent, an Orchestrator or the companion wants to know, or with Offer two next steps after
// something is done. It goes up one step at a time until somebody answers it, and the answer goes to the one who asked.
type Question struct {
	ID     string `json:"id"`
	Thread string `json:"thread"` // the chat that it comes from: of a task its chat, or the one who asked if there is none
	Title  string `json:"title"`  // of that chat, when it was asked
	Place  string `json:"place"`  // the computer it was asked on, by its own name, as in Step
	Text   string `json:"text"`   // one short sentence
	// Choices are the two answers that the one who asked thought of, the one that it recommends first. Own words are always possible too.
	Choices []string `json:"choices"`
	// Files are what somebody has to look at to answer: paths in the folder for files of the computer that it was asked on, with slashes.
	// Each was there then, and can be gone since. Only in a question of the companion one can be on another computer: see FarFile.
	Files  []string `json:"files,omitempty"`
	Waits  bool     `json:"waits,omitempty"` // the one who asked cannot go on without the answer
	Offer  bool     `json:"offer,omitempty"` // what to do next: nobody waits, and it goes when the person writes something else there
	With   string   `json:"with,omitempty"`  // who has it now: the last one of Way. Empty once it is not open any more
	Way    []Hand   `json:"way"`             // who asked, and then everybody who got it, one after the other
	Run    *Run     `json:"run,omitempty"`   // it is no question, but a command that only the person can run, and Text says why
	Status string   `json:"status"`          // QuestionOpen, QuestionAnswered or QuestionWithdrawn
	Why    string   `json:"why,omitempty"`   // it was withdrawn, for the person

	Answer  *QuestionAnswer `json:"answer,omitempty"`
	Created int64           `json:"created"`
	Updated int64           `json:"updated"`
	Ended   int64           `json:"ended,omitempty"` // when it was answered or withdrawn
}

// IsWith says whether the companion with this ID has it now.
func (q *Question) IsWith(companion string) bool {
	return q.With == Companion && q.Way[len(q.Way)-1].Session == companion
}

// The states of a question.
const (
	QuestionOpen      = "open"
	QuestionAnswered  = "answered"
	QuestionWithdrawn = "withdrawn"
)

// Hand is somebody who asked a question or got it.
type Hand struct {
	Who     string `json:"who"`
	Session string `json:"session,omitempty"` // missing for the person. The companion can be that of another computer
	Title   string `json:"title,omitempty"`   // of the session then
	At      int64  `json:"at"`
}

// Who can have a question. An agent only asks. The companion is Companion, as the kind of its session.
const (
	ByAgent        = "agent"
	ByOrchestrator = "orchestrator"
	ByPerson       = "person"
)

// QuestionAnswer is what was answered, and that the one who asked was told.
type QuestionAnswer struct {
	By      string `json:"by"`                // ByPerson, ByOrchestrator or Companion
	Session string `json:"session,omitempty"` // of that one; missing for the person
	Choice  int    `json:"choice,omitempty"`  // 1 or 2; missing for own words
	Text    string `json:"text"`              // the choice, or the own words
	Message int    `json:"message"`           // the number of the message with it in the session of the one who asked, saved in the same change
	At      int64  `json:"at"`
}

// NewQuestion asks something. The same key gives back the same question.
type NewQuestion struct {
	Key     string   `json:"key,omitempty"`
	From    string   `json:"from"` // the session that asks
	Text    string   `json:"text"`
	Choices []string `json:"choices"`         // two
	Files   []string `json:"files,omitempty"` // as in Question, or full paths below that folder. An older Swarm refuses them
	Waits   bool     `json:"waits,omitempty"`
	Offer   bool     `json:"offer,omitempty"`
	Command string   `json:"command,omitempty"` // for the person to run in a terminal; then Text says why, and there are no choices
}

// NewAnswer has one of the choices or own words, not both.
type NewAnswer struct {
	Key    string `json:"key,omitempty"`
	Choice int    `json:"choice,omitempty"` // 1 or 2
	Text   string `json:"text,omitempty"`
	Spoken bool   `json:"spoken,omitempty"` // the person said it, as in NewMessage
}

// From is the session that does something with a question: the one that has it, or that asked.
type From struct {
	From string `json:"from,omitempty"`
	Why  string `json:"why,omitempty"` // of taking it back
}
