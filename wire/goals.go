package wire

// Goal is something that the person wants to get done. The companion keeps it, and so can they.
type Goal struct {
	ID       string       `json:"id"`
	Want     string       `json:"want"`            // in their words
	DoneWhen string       `json:"done_when"`       // what counts as done; empty: nobody said
	Stands   string       `json:"stands"`          // where it stands, in one sentence
	Waits    string       `json:"waits,omitempty"` // what waits on the person
	Threads  []GoalThread `json:"threads"`         // those that were put on it, the first one first
	Status   string       `json:"status"`          // GoalOpen or GoalDone
	Created  int64        `json:"created"`
	Updated  int64        `json:"updated"`
	Ended    int64        `json:"ended,omitempty"` // when it was done
}

// The states of a goal.
const (
	GoalOpen = "open"
	GoalDone = "done"
)

// GoalThread is a chat on a goal. Own says that it was the person's own when it was put there: then the companion
// may write to it while the goal is open.
type GoalThread struct {
	ID  string `json:"id"`
	Own bool   `json:"own,omitempty"`
}

// NewGoal makes an open goal. The same key gives back the same one.
type NewGoal struct {
	Key      string   `json:"key,omitempty"`
	Want     string   `json:"want"`
	DoneWhen string   `json:"done_when,omitempty"`
	Stands   string   `json:"stands,omitempty"`
	Waits    string   `json:"waits,omitempty"`
	Threads  []string `json:"threads,omitempty"`
}

// GoalChange changes only what it has.
type GoalChange struct {
	Want          *string  `json:"want,omitempty"`
	DoneWhen      *string  `json:"done_when,omitempty"`
	Stands        *string  `json:"stands,omitempty"`
	Waits         *string  `json:"waits,omitempty"`
	Status        *string  `json:"status,omitempty"` // GoalDone finishes it, and GoalOpen opens it again
	AddThreads    []string `json:"add_threads,omitempty"`
	RemoveThreads []string `json:"remove_threads,omitempty"`
}
