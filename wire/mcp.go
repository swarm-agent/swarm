package wire

// How an MCP server is.
const (
	MCPOff      = "off"
	MCPStarting = "starting"
	MCPWorks    = "works"
	MCPWrong    = "wrong" // Why says what, and what to do
)

// MCPServer is a server with tools that the person connected: a program on this computer, or an address. The values
// of its variables or headers are never in it, only their names.
type MCPServer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Command   string    `json:"command,omitempty"` // a line of shell
	Variables []string  `json:"variables,omitempty"`
	Address   string    `json:"address,omitempty"`
	Headers   []string  `json:"headers,omitempty"`
	On        bool      `json:"on"`
	State     string    `json:"state"`
	Why       string    `json:"why,omitempty"`
	WantsKey  bool      `json:"wants_key,omitempty"` // it wants a sign-in or another key
	SignIn    bool      `json:"sign_in,omitempty"`   // the person can sign in there in the browser, and has to
	SignedIn  bool      `json:"signed_in,omitempty"`
	Tools     []MCPTool `json:"tools,omitempty"`    // since it last worked
	LeftOut   int       `json:"left_out,omitempty"` // tools that Swarm does not take
}

// MCPTool is what a server says of a tool. It can be from anybody.
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type MCPServers struct {
	Seq     int64       `json:"seq"` // follow from here
	Servers []MCPServer `json:"servers"`
}

// NewMCPServer has a command or an address.
type NewMCPServer struct {
	Name      string            `json:"name"`
	Command   string            `json:"command,omitempty"`
	Variables map[string]string `json:"variables,omitempty"`
	Address   string            `json:"address,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Off       bool              `json:"off,omitempty"` // it is not turned on yet
}

// MCPChange changes only what it has.
type MCPChange struct {
	Name            *string           `json:"name,omitempty"`
	Command         *string           `json:"command,omitempty"`
	Address         *string           `json:"address,omitempty"`
	On              *bool             `json:"on,omitempty"`
	SetVariables    map[string]string `json:"set_variables,omitempty"`
	RemoveVariables []string          `json:"remove_variables,omitempty"`
	SetHeaders      map[string]string `json:"set_headers,omitempty"`
	RemoveHeaders   []string          `json:"remove_headers,omitempty"`
}
