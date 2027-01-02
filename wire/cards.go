package wire

// Project is a short card: what the person calls it, what it is, and where.
type Project struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Nicknames []string `json:"nicknames,omitempty"` // what else the person calls it
	About     string   `json:"about"`               // one sentence
	Folders   []string `json:"folders"`             // the top folder of each of its repositories
	Notes     []string `json:"notes,omitempty"`     // what an agent has to know and cannot see in the code
	Into      string   `json:"into,omitempty"`      // the branch that finished work goes into; empty: the one that is open in the folder
	ByHand    bool     `json:"by_hand,omitempty"`   // finished work stays on its own branch until the person asks for it
	Created   int64    `json:"created"`
	Updated   int64    `json:"updated"`
}

// Folder is a repository on this computer that could become a project.
type Folder struct {
	Path string `json:"path"`
	Name string `json:"name"` // the path as people write it, such as ~/code/shop
	Used int64  `json:"used"` // when Git last did something in it
	Git  bool   `json:"git"`  // false for a plain folder
}

// Folders is what was found, used last first.
type Folders struct {
	Folders []Folder `json:"folders"`
	Cut     bool     `json:"cut,omitempty"` // it took too long, so some can be missing
}

// ProjectChange changes only what is in it.
type ProjectChange struct {
	Name            *string  `json:"name,omitempty"`
	About           *string  `json:"about,omitempty"`
	Into            *string  `json:"into,omitempty"`
	ByHand          *bool    `json:"by_hand,omitempty"`
	AddNicknames    []string `json:"add_nicknames,omitempty"`
	RemoveNicknames []string `json:"remove_nicknames,omitempty"`
	AddFolders      []string `json:"add_folders,omitempty"`
	RemoveFolders   []string `json:"remove_folders,omitempty"`
	AddNotes        []string `json:"add_notes,omitempty"`
	RemoveNotes     []string `json:"remove_notes,omitempty"`
}

// Environment is what a project needs to run: how a fresh copy of the code is made
// ready, and what its commands find in their environment. Every task that uses it
// gets its own.
type Environment struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	About     string            `json:"about"`
	Projects  []string          `json:"projects"`            // their IDs
	Setup     string            `json:"setup,omitempty"`     // shell, run once in each new copy before the first command
	Check     string            `json:"check,omitempty"`     // shell that proves that it works
	Variables map[string]string `json:"variables,omitempty"` // never a secret
	Server    string            `json:"server,omitempty"`    // where it is, if not on this computer; tasks cannot run there yet
	Created   int64             `json:"created"`
	Updated   int64             `json:"updated"`
}

// EnvironmentChange changes only what is in it. An empty text clears a field.
type EnvironmentChange struct {
	Name            *string           `json:"name,omitempty"`
	About           *string           `json:"about,omitempty"`
	Setup           *string           `json:"setup,omitempty"`
	Check           *string           `json:"check,omitempty"`
	Server          *string           `json:"server,omitempty"`
	AddProjects     []string          `json:"add_projects,omitempty"`
	RemoveProjects  []string          `json:"remove_projects,omitempty"`
	SetVariables    map[string]string `json:"set_variables,omitempty"`
	RemoveVariables []string          `json:"remove_variables,omitempty"`
}

// NewTask asks an agent to do something in a project. The same Key gives back the
// same task.
type NewTask struct {
	Key         string `json:"key,omitempty"`
	Chat        string `json:"chat,omitempty"`        // hears when the task ends
	Project     string `json:"project"`               // ID, name or nickname
	Folder      string `json:"folder,omitempty"`      // which repository, if the project has several
	Environment string `json:"environment,omitempty"` // ID or name
	Title       string `json:"title"`
	Brief       string `json:"brief"`
	Model       string `json:"model,omitempty"` // empty: the setting "tasks"
	Effort      string `json:"effort,omitempty"`
	Minutes     int    `json:"minutes,omitempty"` // the chat is told when it works for longer; 0: 30
	// Asked says that the brief has what the person said in this turn of Chat, so the task gets their files too. Only Swarm sets it.
	Asked bool `json:"-"`
}

// Agent is the value of the settings "orchestrator", for the companion and all chats, and "tasks", for all agents.
type Agent struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// Automation starts work by itself when it is time, or with After when work went into a
// project's branch. All runs go on in its Chat: each is a turn there, which can start tasks, or
// with a project a task of that chat.
type Automation struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Note        string   `json:"note"`           // what to do
	Chat        string   `json:"chat,omitempty"` // the thread that it runs in, where it was made. Without one its first run makes one, for all runs
	Project     string   `json:"project,omitempty"`
	Folder      string   `json:"folder,omitempty"` // needed if the project has several
	Environment string   `json:"environment,omitempty"`
	After       string   `json:"after,omitempty"` // the project whose work starts it, in place of the clock; then Every, Days and Until are empty
	Wait        int64    `json:"wait,omitempty"`  // with After: a run begins when no more work went in for so many milliseconds
	New         int      `json:"new,omitempty"`   // with After: pieces of work that went in and that no run was told of yet
	At          int64    `json:"at"`              // the next time; 0 if there is none. With After one that is over means: as soon as what Why says is gone
	Every       int64    `json:"every,omitempty"` // milliseconds; 0 is only once
	Days        []string `json:"days,omitempty"`  // only on these: sun, mon, tue, wed, thu, fri, sat
	Until       int64    `json:"until,omitempty"` // it ends then
	Most        int      `json:"most"`            // runs in a day
	Paused      bool     `json:"paused,omitempty"`
	Soon        bool     `json:"soon,omitempty"` // the person wants a run, and it begins once the chat is idle
	Why         string   `json:"why,omitempty"`  // why it paused itself, left out its last turn, or why the next run waits
	Runs        int      `json:"runs"`           // so far
	Today       int      `json:"today"`          // runs on Day
	Day         string   `json:"day,omitempty"`
	Failed      int      `json:"failed,omitempty"`  // runs in a row
	Last        string   `json:"last,omitempty"`    // the task of the last run; empty if that was a turn of the chat. Of an older run it can be a chat
	LastAt      int64    `json:"last_at,omitempty"` // when it began
	State       string   `json:"state,omitempty"`   // of the last run: running, failed, stopped, quiet, news or question
	Said        string   `json:"said,omitempty"`    // what the last run ended with
	Created     int64    `json:"created,omitempty"`
	// Look is there if this is no work but a wait of Chat for something outside Swarm. At is then the next look, Until the end,
	// and Every the time between two looks. Once it changed or ended, and Chat was told, the wait is gone.
	Look *Awaited `json:"look,omitempty"`
	// Made is there if a thread made it because the companion wrote there for the person, and Changed if one changed it so last.
	Made    *Through `json:"made,omitempty"`
	Changed *Through `json:"changed,omitempty"`
}

// Awaited is what a thread waits for: that an address says something else than at first.
type Awaited struct {
	URL   string   `json:"url"`
	Part  string   `json:"part,omitempty"`  // a regular expression: only its first match counts
	Saw   string   `json:"saw"`             // what was there first, without keys and cut; empty if nothing was
	Seen  int64    `json:"seen"`            // when Swarm looked last
	Error string   `json:"error,omitempty"` // why the last look failed
	Mark  string   `json:"mark"`            // of all that was there first, to compare
	Led   []string `json:"led,omitempty"`   // the automations that led to the turn which began to wait
}

// Through is how the person had something done through the companion. Swarm notes it itself: nobody can send it.
type Through struct {
	Name  string `json:"name"`  // what the person calls that companion
	Words string `json:"words"` // what they had said to it in the turn in which it wrote to the thread. A long text is cut
	At    int64  `json:"at"`
}

// How the run of an automation ended, besides Failed and Stopped.
const (
	Quiet       = "quiet"    // there is nothing the person has to know
	News        = "news"     // there is
	NeedsPerson = "question" // it cannot finish without the person
)

// AutomationChange changes only what it holds. Paused also forgets why it paused.
type AutomationChange struct {
	Name        *string   `json:"name,omitempty"`
	Note        *string   `json:"note,omitempty"`
	Project     *string   `json:"project,omitempty"`
	Folder      *string   `json:"folder,omitempty"`
	Environment *string   `json:"environment,omitempty"`
	After       *string   `json:"after,omitempty"` // it no longer goes by the clock; an At does the opposite
	Wait        *int64    `json:"wait,omitempty"`
	At          *int64    `json:"at,omitempty"`
	Every       *int64    `json:"every,omitempty"`
	Days        *[]string `json:"days,omitempty"`
	Until       *int64    `json:"until,omitempty"`
	Most        *int      `json:"most,omitempty"`
	Paused      *bool     `json:"paused,omitempty"`
}
