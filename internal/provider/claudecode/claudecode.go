// Package claudecode lets agents think with the Claude Code program that the
// person has installed and signed in to. Swarm runs that program unchanged, never
// sees a password or a key, and never switches to one that costs extra.
//
// Claude Code brings its own agent loop, tools, rules and memory. All but the
// loop are off here, so an agent is the same whichever provider it uses. The
// loop is cut into steps: Claude Code waits for the answers to its tool calls
// while Swarm saves the step and runs the tools.
//
// Two things it adds to every prompt cannot be turned off: the email address of
// the account, and a note that names Provider.dir as the working folder. So the
// system prompt has to name the folder an agent really works in.
package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// Provider is Claude Code on this computer.
type Provider struct {
	dir string // where the program runs; it finds its saved conversations by it

	mu      sync.Mutex
	status  provider.Status
	checked time.Time
}

// New makes the provider. dir is an empty folder that only Swarm uses.
func New(dir string) *Provider { return &Provider{dir: dir} }

const seller = "anthropic" // whose prices count

const (
	recheckReady  = 5 * time.Minute
	recheckBroken = 2 * time.Second // so a new sign-in is noticed at once
	checkTime     = 15 * time.Second
)

func (p *Provider) Status(ctx context.Context) provider.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	keep := recheckBroken
	if p.status.Ready {
		keep = recheckReady
	}
	if time.Since(p.checked) < keep {
		return p.status
	}
	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	models, err := p.check(ctx)
	if ctx.Err() == context.Canceled {
		return about(provider.Status{Problem: "the check was cut off"}) // says nothing about Claude Code
	}
	p.status, p.checked = about(provider.Status{Ready: err == nil, Models: models}), time.Now()
	if err != nil {
		p.status.Problem = err.Error()
		switch {
		case errors.Is(err, notHere):
			p.status.Fix = &wire.Fix{Label: "Get Claude Code", Link: "https://claude.com/claude-code"}
		case errors.Is(err, signedOut):
			p.status.Fix = &wire.Fix{Label: "Sign in to Claude", Command: []string{"claude", "auth", "login"}}
		}
	}
	return p.status
}

func about(s provider.Status) provider.Status {
	s.Connect, s.Connected = wire.Program, s.Ready
	s.Name, s.About = "Claude", "Uses your Claude plan through Claude Code. No key needed."
	s.Recommended = prices.List()[seller].Recommended
	return s
}

func (p *Provider) check(ctx context.Context) ([]provider.Model, error) {
	path, err := find()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, "auth", "status")
	cmd.Env = environment()
	out, err := cmd.Output()
	var auth struct{ LoggedIn bool }
	if json.Unmarshal(out, &auth) != nil {
		return nil, fmt.Errorf("Claude Code did not say whether it is signed in: %v", err)
	}
	if !auth.LoggedIn {
		return nil, signedOut
	}
	proc, err := p.start(provider.Setup{}, state{})
	if err != nil {
		return nil, err
	}
	defer proc.close()
	select {
	case hello := <-proc.hello:
		return hello.models(), hello.err
	case <-proc.ended:
		return nil, proc.why()
	case <-ctx.Done():
		return nil, errors.New("Claude Code did not answer in time")
	}
}

// models turns Claude Code's own list into Swarm's. "default" is left out: it
// may mean another model tomorrow. An older Claude Code does not name the newest models,
// but takes them: those that the price list has are put before the one they follow.
func (h hello) models() (list []provider.Model) {
	known := map[string]bool{}
	for i, m := range h.Models {
		if m.ResolvedModel == "" && strings.HasPrefix(m.Value, "claude-") {
			h.Models[i].ResolvedModel = m.Value
		}
		known[plain(h.Models[i].ResolvedModel)] = true
	}
	var full []string // what each in the list stands for
	for _, m := range h.Models {
		if m.Value != "default" {
			it := provider.Model{ID: m.Value, Name: m.DisplayName, Efforts: m.SupportedEffortLevels}
			if name := plain(m.ResolvedModel); name != "" {
				it.Price = seller + "/" + name
				if family(name) == m.Value { // a short name is the newest one that Claude Code knows
					for _, id := range newer(name) {
						if !known[id] {
							list = append(list, provider.Model{ID: id, Name: strings.TrimPrefix(prices.List()[seller].Models[id].Name, "Claude "), Efforts: m.SupportedEffortLevels, Price: seller + "/" + id})
							full = append(full, id)
						}
					}
				}
			}
			list, full = append(list, it), append(full, m.ResolvedModel)
		}
	}
	alias(list, full)
	for i := range list {
		list[i].Pictures = pictures
		list[i].Takes = prices.Takes(seller, strings.TrimPrefix(list[i].Price, seller+"/"), pictures, nil)
	}
	return
}

// pictures of tools are taken by every model of Claude Code: https://code.claude.com/docs/en/mcp#images-in-tool-results. The
// count is that of the newest, by https://platform.claude.com/docs/en/build-with-claude/vision.
var pictures = &wire.Pictures{Side: 28, Most: 4784}

// alias says which other names Claude Code takes for the models of its list: sessions and
// settings have them from another version of it, and the price list has the full ones.
func alias(list []provider.Model, full []string) {
	taken := map[string]bool{"": true}
	for _, m := range list {
		taken[m.ID] = true
	}
	also := func(i int, name string) {
		if !taken[name] {
			taken[name] = true
			list[i].Also = append(list[i].Also, name)
		}
	}
	for i := range list { // the one of this very size comes before the others
		also(i, full[i])
	}
	for i := range list {
		name, _, _ := strings.Cut(full[i], "[")
		also(i, name)
		also(i, plain(full[i]))
	}
	for i := range list { // a short name that is not in the list is the newest one
		if name := plain(full[i]); !slices.ContainsFunc(newer(name), func(id string) bool {
			return slices.ContainsFunc(list, func(m provider.Model) bool { return m.Price == seller+"/"+id })
		}) {
			also(i, family(name))
		}
	}
}

// plain is the name in the price list for one that can end in a day and a size, such as
// "claude-haiku-4-5-20251001" or "claude-opus-5-6[1m]".
func plain(model string) string {
	name, _, _ := strings.Cut(model, "[")
	return prices.Undated(name)
}

// family is "opus" for "claude-opus-5-6".
func family(model string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(model, "claude-"), "-")
	return name
}

// newer has the models of the same family with a higher number, the newest first.
func newer(model string) (list []string) {
	number := func(id string) (n []int) {
		for _, s := range strings.Split(strings.TrimPrefix(prices.Undated(id), "claude-"+family(id)+"-"), "-") {
			i, err := strconv.Atoi(s)
			if err != nil {
				return nil
			}
			n = append(n, i)
		}
		return n
	}
	if number(model) == nil {
		return nil
	}
	for id := range prices.List()[seller].Models {
		if family(id) == family(model) && slices.Compare(number(id), number(model)) > 0 {
			list = append(list, id)
		}
	}
	slices.SortFunc(list, func(a, b string) int { return slices.Compare(number(b), number(a)) })
	return list
}

var (
	notHere   = &provider.Error{Kind: provider.SignIn, Text: "Claude Code is not installed, or its folder is not in Swarm's PATH. See https://claude.com/claude-code"}
	signedOut = &provider.Error{Kind: provider.SignIn, Text: "Claude Code is not signed in. Run: claude auth login"}
)

func find() (string, error) {
	path, err := exec.LookPath("claude")
	if err != nil {
		return "", notHere
	}
	return path, nil
}

// environment is all that Claude Code gets to see of Swarm's surroundings. Keys
// such as ANTHROPIC_API_KEY are not in it, so only the person's sign-in is used.
func environment() []string {
	env := []string{
		// Swarm decides how long a tool may take.
		"MCP_TOOL_TIMEOUT=2000000000", "CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=2000000000",
		"MAX_MCP_OUTPUT_TOKENS=500000",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
		"CLAUDE_CODE_DISABLE_NONSTREAMING_FALLBACK=1", // it would write everything at the end
		"DISABLE_AUTOUPDATER=1",                       // not from hundreds of agents at once
	}
	for _, k := range []string{
		"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TZ", "TMPDIR", "CLAUDE_CONFIG_DIR",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR",
		"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy",
		"NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "SSL_CERT_DIR",
	} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, optedOut()...)
}
