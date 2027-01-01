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
	Word int64  `json:"word"` // the number of the person's message that it does this for
	// Seen is the last event of this Swarm that had arrived over there when they said that. What they did here
	// later they did not know of yet.
	Seen int64 `json:"seen"`
	// Number is that of the joining: see Join. News is the packet that began its turn, if the person did not: then Word is what
	// they said to it before that.
	Number int64 `json:"number"`
	News   int64 `json:"news,omitempty"`
}

// AfarThread begins a thread, and AfarMessage writes to one. The same key does it once.
type AfarThread struct {
	Afar
	Key     string `json:"key"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text"`
	Goal    string `json:"goal,omitempty"` // on that computer
	Minutes int    `json:"minutes,omitempty"`
	// Words are what the person said to the companion in this turn, if they began it. Only for a Swarm that takes them: see Joined.
	Words string `json:"words,omitempty"`
}

type AfarMessage struct {
	Afar
	Key   string `json:"key"`
	Text  string `json:"text"`
	Words string `json:"words,omitempty"` // as in AfarThread
}

// AfarGoal adds a goal, and AfarGoalChange changes one, finishes it or opens it again.
type AfarGoal struct {
	Afar
	Goal NewGoal `json:"goal"`
}

type AfarGoalChange struct {
	Afar
	Change GoalChange `json:"change"`
}

// Join is the companion of another computer asking to work for this Swarm, in place of the one here.
type Join struct {
	By     string `json:"by"`
	Name   string `json:"name,omitempty"`   // what the person calls it. It asks again when they change that
	Number int64  `json:"number,omitempty"` // of the joining that it knows of; 0: of none
	New    bool   `json:"new,omitempty"`    // it never asked here before, since the person put this Swarm on their list
}

// Joined is the answer. Number is that of the joining, and Packet that of the last news that were saved over there. Without
// a number it does not work here: Why says which of these it is.
type Joined struct {
	Number int64  `json:"number,omitempty"`
	Packet int64  `json:"packet,omitempty"`
	Why    string `json:"why,omitempty"`
	Words  bool   `json:"words,omitempty"` // it takes Words with a message. An older Swarm refuses a message that has them
}

const (
	JoinedTo  = "other" // another one works here, or the one here works for others. That can change
	JoinedOwn = "own"   // it is the one here: the list has this Swarm itself
	JoinedNot = "ended" // the person ended it here. It stays so until they put this Swarm on the list anew
)

// NewsAsked says which news were saved over there last, and with Next it asks for those after them.
type NewsAsked struct {
	By     string `json:"by"`
	Number int64  `json:"number"`
	Saved  int64  `json:"saved"`
	Next   bool   `json:"next,omitempty"`
}

// AfarNews is what happened here in the threads of that companion. Without a packet there is nothing new.
type AfarNews struct {
	Packet int64  `json:"packet,omitempty"`
	Text   string `json:"text,omitempty"`
	Wake   bool   `json:"wake,omitempty"` // it can have something to do
}

// AfarAnswer answers a question that is with that companion.
type AfarAnswer struct {
	Afar
	Answer NewAnswer `json:"answer"`
	Words  string    `json:"words,omitempty"` // as in AfarThread. Each Swarm that takes answers takes them
}

// AfarArrange archives, unarchives, pins or unpins threads. To do it twice is to do it once.
type AfarArrange struct {
	Afar
	Do      string   `json:"do"`
	Threads []string `json:"threads"`
}
