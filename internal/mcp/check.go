package mcp

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"swarm/internal/keys"
)

const (
	mostServers = 50
	mostName    = 40    // letters
	mostLine    = 2000  // bytes of a command or an address
	mostValues  = 50    // of one server
	mostValue   = 16000 // bytes
)

var (
	variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	header   = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

	// given is a key that a command says by its name, and random what looks like one. The number of a commit or of an
	// image, behind # @ or :, is none.
	given  = regexp.MustCompile(`(?i)(-[\w-]*(key|token|secret|password|passwd|credentials?)["']?[ =]\s*|\b\w*(key|token|secret|password|passwd)["']?\s*[=:]\s*|\bbearer\s+)["']?[^\s"'$/.~-][^\s"']{5,}|authorization["']?\s*[=:]\s*["']?\w+\s+[^\s"'$][^\s"']{5,}`)
	random = regexp.MustCompile(`(?:^|[^A-Za-z0-9#@:])([A-Za-z0-9]{20,})`)
	// named is what an address calls a key.
	named = regexp.MustCompile(`(?i)(key|token|secret|passw|auth|credential|signature|^sig$|^code$|^pat$)`)
)

// ours are headers that Swarm sets itself.
var ours = []string{"host", "accept", "content-type", "content-length", "connection", "transfer-encoding", "mcp-session-id", "mcp-protocol-version"}

func looksRandom(text string) bool {
	return slices.ContainsFunc(random.FindAllStringSubmatch(text, -1), func(m []string) bool {
		digits := 0
		for _, r := range m[1] {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		return digits >= 3 && digits < len(m[1])
	})
}

// check tidies a server and says what is wrong with it. An error never repeats what may be a key. s.mu is held.
func (s *Servers) check(c saved, values map[string]string) (saved, map[string]string, error) {
	no := func(f string, a ...any) (saved, map[string]string, error) { return c, nil, refuse(f, a...) }
	c.Name, c.Command, c.Address = strings.Join(strings.Fields(c.Name), " "), strings.TrimSpace(c.Command), strings.TrimSpace(c.Address)
	switch {
	case c.Name == "":
		return no("the MCP server needs a name")
	case utf8.RuneCountInString(c.Name) > mostName || strings.ContainsFunc(c.Name, unicode.IsControl):
		return no("the name can have at most %d letters", mostName)
	case keys.Hide(c.Name) != c.Name:
		return no("the name holds a key: give it another name")
	case (c.Command == "") == (c.Address == ""):
		return no("give a command, for a program on this computer, or an address")
	case len(c.Command)+len(c.Address) > mostLine:
		return no("the command or address is too long: %d bytes are the most", mostLine)
	case strings.ContainsFunc(c.Command+c.Address, unicode.IsControl):
		return no("the command or address has to be one line")
	case len(values) > mostValues:
		return no("one MCP server can have at most %d variables or headers", mostValues)
	}
	for _, o := range s.list {
		if o.ID != c.ID && strings.EqualFold(o.Name, c.Name) {
			return no("there is an MCP server with this name already")
		}
	}

	const inCommand = "the command holds a key. Take it out and add it as a variable, such as API_KEY: Swarm keeps those apart. If the program does not read the variable by itself, write $API_KEY in the command where the key was"
	const inAddress = "the address holds a key. Take it out and add it as a header, such as Authorization with the value Bearer and the key: Swarm keeps those apart. A service that takes its key only in the address cannot be used"
	hidden := inCommand
	if c.Command != "" {
		if keys.Hide(c.Command) != c.Command || given.MatchString(c.Command) || looksRandom(c.Command) {
			return no(inCommand)
		}
	} else {
		hidden = inAddress
		u, err := url.Parse(c.Address)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" {
			return no("this is no address of an MCP server: it has to begin with https:// or http://")
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return no("what stands behind the ? in the address cannot be read")
		}
		for k := range q {
			if named.MatchString(k) {
				return no(inAddress)
			}
		}
		if plain := u.Path + " " + u.RawQuery + " " + u.Fragment; u.User != nil || keys.Hide(plain) != plain || looksRandom(plain) {
			return no(inAddress)
		}
		u.Fragment = ""
		c.Address = u.String()
	}

	clean := map[string]string{}
	for k, v := range values {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case len(k) > 200 || c.Command != "" && !variable.MatchString(k):
			return no("the name of a variable can only have letters, digits and _, such as API_KEY")
		case c.Address != "" && !header.MatchString(k):
			return no("the name of a header can have no spaces and no :, such as Authorization")
		case c.Address != "" && slices.Contains(ours, strings.ToLower(k)):
			return no("Swarm sets the header %s itself", strings.ToLower(k))
		case looksRandom(k) || keys.Hide(k) != k:
			return no("one of the names is a key: the name comes first, and then the key as its value")
		case v == "":
			return no("%s has no value: remove it if it is not needed", k)
		case len(v) > mostValue:
			return no("the value of %s is too long: %d bytes are the most", k, mostValue)
		case strings.Contains(v, "\x00") || c.Address != "" && strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }):
			return no("the value of %s has signs in it that cannot be there, such as a new line", k)
		case len(v) >= leastPart && strings.Contains(c.Name+"\n"+c.Command+"\n"+c.Address, v):
			return no("%s", strings.ReplaceAll(hidden, "API_KEY", k))
		}
		if _, twice := clean[k]; twice {
			return no("%s is there twice", k)
		}
		clean[k] = v
	}
	return c, clean, nil
}
