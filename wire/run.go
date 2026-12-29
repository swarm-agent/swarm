package wire

// Run is the command of a question that the person can run themselves, in a terminal: see NewQuestion.
type Run struct {
	Command string `json:"command"`
	State   string `json:"state"`             // one of these
	Code    int    `json:"code,omitempty"`    // with RunEnded: the exit code; missing for 0
	Started int64  `json:"started,omitempty"` // when it began
}

// The states of such a command. Only RunEnded says that it came to its end by itself, and Code whether it worked.
const (
	RunWaits    = "waits"
	RunGoes     = "running"
	RunEnded    = "ended"
	RunDeclined = "declined" // the person does not run it
	RunClosed   = "closed"   // the terminal was closed while it ran
	RunKilled   = "killed"
	RunLost     = "lost" // Swarm heard nothing more of it
)

// Ran is what the terminal says of a command that is over.
type Ran struct {
	Key    string `json:"key"` // with which it began
	State  string `json:"state"`
	Code   int    `json:"code,omitempty"`
	Output string `json:"output,omitempty"`
}
