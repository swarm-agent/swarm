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
	Name    string `json:"name"`    // in short, and no other one in the list has it: what the companion calls it, see FarFile
	State   string `json:"state"`
	Why     string `json:"why,omitempty"`  // it is lost, in words for the person
	Home    string `json:"home,omitempty"` // the person's home folder there
	Zone    string `json:"zone,omitempty"` // its time zone, such as "+0530"
}

// FarFile begins the address of a file on another computer, "swarm://box/site/logo.svg": the Name of that one, and the path in the
// folder for files there. No path in a folder can look like that. It counts only in what the companion writes, in its answers and
// in the files of its questions, and for the computers in the list here. The app asks the Swarm there for the file.
const FarFile = "swarm://"

type Servers struct {
	Computers []Server `json:"computers"`
}

// NewServer is a computer for the list. Known: it has answered before, so it is kept at once.
type NewServer struct {
	Address string `json:"address"`
	Known   bool   `json:"known,omitempty"`
}
