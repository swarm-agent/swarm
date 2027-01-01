// Package permit judges the commands of agents before they run. What is clearly
// harmless runs at once: see Harmless. Everything else is looked at by a small, quick
// question to a model: see Judge. What that finds risky waits for the person.
//
// This is a judgement and no wall. A command runs as the person, and one that looks
// harmless can do harm all the same.
package permit

// Command is what an agent wants to run.
type Command struct {
	Line  string // of shell
	Title string // of the task it is for
	Repo  string // the person's folder that the agent has a copy of
	Copy  string // the agent's own folder, where the line starts
	Tmp   string // the agent's folder for scratch files
	Files string // the folder for files that agents and chats make, where every version is kept; $SWARM_FILES
	Base  string // the commit that the copy began from; $SWARM_BASE

	// Apart are the lines in Line that each get a shell of their own, if there is more than one.
	Apart []string

	// Call is set if this is no shell but a tool of an MCP server, or an address to look at. Line then says it for the person, and no rule for shell counts.
	Call *Call
}

// Risk is what a judge says about a command.
type Risk struct {
	High bool
	Why  string // in a few words, for the person
}
