package wire

// DeliverySetting says where the checked work of a project goes. Only a person changes it, and
// it holds no key: only the path of one.
type DeliverySetting struct {
	On      bool   `json:"on"`
	Check   string `json:"check"`             // a line of shell that says whether a commit is good: only the code 0 is
	Quick   string `json:"quick,omitempty"`   // a line of shell for what no later commit can repair, before work goes in; may be empty
	Remote  string `json:"remote"`            // the address of the repository that good commits go to
	Branch  string `json:"branch"`            // the branch there
	Key     string `json:"key,omitempty"`     // the path of the SSH key to push with; empty for what ssh takes by itself
	Folder  string `json:"folder"`            // the repository on this computer
	From    string `json:"from"`              // the branch in it whose newest commit is checked
	Minutes int    `json:"minutes,omitempty"` // the most that a check may take; empty for an hour
}

// DeliveryChange changes only what it holds. One without a change lets it go on after it
// gave up.
type DeliveryChange struct {
	On      *bool   `json:"on,omitempty"`
	Check   *string `json:"check,omitempty"`
	Quick   *string `json:"quick,omitempty"`
	Remote  *string `json:"remote,omitempty"`
	Branch  *string `json:"branch,omitempty"`
	Key     *string `json:"key,omitempty"`
	Folder  *string `json:"folder,omitempty"` // needed if the project has several
	From    *string `json:"from,omitempty"`   // empty for the branch that finished work goes into, or else the one with the name of that of the remote
	Minutes *int    `json:"minutes,omitempty"`
}

// What the delivering of a project does.
const (
	DeliverOff    = "off"
	DeliverWaits  = "waits"  // for what Why says, and then goes on by itself
	DeliverChecks = "checks" // Commit, since Since
	DeliverPushes = "pushes" // Commit, which is good
	DeliverDone   = "done"   // all that is here is on the branch of the remote, up to Done
	DeliverBad    = "bad"    // Commit is not good, and Why says how the check ended and what is done about it
	DeliverBehind = "behind" // the remote has something that is not here, so nothing is pushed
	DeliverStuck  = "stuck"  // Commit got no answer or was refused. It goes on with a newer one, or when the person says so
)

// Delivery is how it is with one project.
type Delivery struct {
	Project string `json:"project"` // its ID
	DeliverySetting
	State  string `json:"state"`
	Commit string `json:"commit,omitempty"` // the one that the state is about
	Since  int64  `json:"since,omitempty"`  // when that state began
	Why    string `json:"why,omitempty"`
	Said   string `json:"said,omitempty"`    // the end of what the last check wrote that was not good
	Failed int    `json:"failed,omitempty"`  // commits in a row that were not good
	Done   string `json:"done,omitempty"`    // the last commit that is on the branch of the remote
	DoneAt int64  `json:"done_at,omitempty"` // when that was seen
}
