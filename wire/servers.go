package wire

// How the connection to another computer is.
const (
	Connecting = "connecting"
	Up         = "up" // Swarm there answers
	Lost       = "lost"
)

// Server is another computer that this Swarm holds a connection to. Only the person gets to see it: Address and Why
// go into no event, no log and nothing that a model reads.
type Server struct {
	ID      string `json:"id"`
	Address string `json:"address"` // how the person's ssh names it
	State   string `json:"state"`
	Why     string `json:"why,omitempty"`  // it is lost, in words for the person
	Home    string `json:"home,omitempty"` // the person's home folder there
	Zone    string `json:"zone,omitempty"` // its time zone, such as "+0530"
}

type Servers struct {
	Computers []Server `json:"computers"`
}

// NewServer is a computer for the list. Known: it has answered before, so it is kept at once.
type NewServer struct {
	Address string `json:"address"`
	Known   bool   `json:"known,omitempty"`
}
