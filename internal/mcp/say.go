package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"swarm/internal/tools"
)

// What a server can say at most, in bytes if nothing else is said.
const (
	mostMessage  = 10 << 20 // pictures are in there as text
	mostText     = 100_000  // of an answer
	mostPictures = 10       // in one answer
	mostWhy      = 600
	mostTools    = 200
	mostAbout    = 2000    // on one tool
	mostSchema   = 20_000  // of one tool
	mostOffer    = 300_000 // of all tools of a server

	leastValue = 6 // a shorter value is not looked for in what a server says: it would be found in any text
	leastPart  = 8 // the same for a part of a value, such as the key behind "Bearer"
)

const hidden = "[key]"

// hider leaves out the values of a server, and nil nothing.
func hider(values map[string]string) *strings.Replacer {
	var all []string
	for _, v := range values {
		if len(v) >= leastValue {
			all = append(all, v)
		}
		for _, p := range strings.Fields(v) {
			if len(p) >= leastPart {
				all = append(all, p)
			}
		}
	}
	for _, v := range slices.Clone(all) { // as it is in an address, or in JSON inside of a text
		b, _ := json.Marshal(v)
		all = append(all, url.QueryEscape(v), url.PathEscape(v), string(b[1:len(b)-1]))
	}
	if len(all) == 0 {
		return nil
	}
	slices.SortFunc(all, func(a, b string) int { return len(b) - len(a) }) // the whole before its parts
	var pairs []string
	for _, v := range slices.Compact(all) {
		pairs = append(pairs, v, hidden)
	}
	return strings.NewReplacer(pairs...)
}

func (sv *server) hide(text string) string {
	if sv.hides != nil {
		text = sv.hides.Replace(text)
	}
	return sv.account.hide(text)
}

// hideIn does it in all texts of a message.
func (sv *server) hideIn(message json.RawMessage) (json.RawMessage, error) {
	if sv.hides == nil && sv.account == nil || len(message) == 0 {
		return message, nil
	}
	d := json.NewDecoder(bytes.NewReader(message))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(sv.hideAll(v))
}

func (sv *server) hideAll(v any) any {
	switch v := v.(type) {
	case string:
		return sv.hide(v)
	case json.Number:
		if s := sv.hide(v.String()); s != v.String() {
			return s
		}
	case []any:
		for i := range v {
			v[i] = sv.hideAll(v[i])
		}
	case map[string]any:
		all := make(map[string]any, len(v))
		for k, x := range v {
			all[sv.hide(k)] = sv.hideAll(x)
		}
		return all
	}
	return v
}

// clean makes a text of a server fit to be shown, in at most so many bytes.
func (sv *server) clean(text string, most int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))
	text = strings.TrimSpace(sv.hide(text))
	if len(text) > most {
		text = strings.ToValidUTF8(text[:most], "") + " …"
	}
	return text
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// take gives the tools that Swarm can offer, by their names, and says how many it leaves out.
func (sv *server) take(all []listed) (list []Tool, out int) {
	slices.SortStableFunc(all, func(a, b listed) int { return strings.Compare(a.Name, b.Name) })
	size := 0
	for i, t := range all {
		var kind struct{ Type string }
		var schema bytes.Buffer
		if json.Compact(&schema, t.InputSchema) != nil || json.Unmarshal(t.InputSchema, &kind) != nil || kind.Type != "object" ||
			!toolName.MatchString(t.Name) || i > 0 && all[i-1].Name == t.Name || schema.Len() > mostSchema || len(list) >= mostTools {
			out++
			continue
		}
		about := sv.clean(t.Description, mostAbout)
		if n := len(t.Name) + len(about) + schema.Len(); size+n > mostOffer {
			out++
			continue
		} else {
			size += n
		}
		list = append(list, Tool{Server: sv.ID, ServerName: sv.Name, Name: t.Name, About: about, Schema: schema.Bytes()})
	}
	return list, out
}

type listed struct {
	Name, Description string
	InputSchema       json.RawMessage
}

// answer reads the result of a call.
func (sv *server) answer(result json.RawMessage) (a tools.Answer, err error) {
	var r struct {
		Content []struct {
			Type, Text, Data, URI, Name string
			Resource                    struct{ URI, Text string }
		}
		StructuredContent json.RawMessage
		IsError           bool
	}
	if json.Unmarshal(result, &r) != nil {
		return a, errors.New("the MCP server answered with something that Swarm cannot read")
	}
	var texts []string
	for _, c := range r.Content {
		switch c.Type {
		case "text":
			texts = append(texts, c.Text)
		case "image":
			if len(a.Pictures) == mostPictures {
				texts = append(texts, fmt.Sprintf("[Swarm: a picture was left out, as an answer can have %d]", mostPictures))
				continue
			}
			var p tools.Answer
			b, err := base64.StdEncoding.DecodeString(c.Data)
			if err == nil {
				p, err = tools.Picture(string(b))
			}
			if err != nil {
				texts = append(texts, "[Swarm: a picture was left out: it is broken, too large, or no PNG, JPEG, WebP or GIF]")
				continue
			}
			a.Pictures = append(a.Pictures, p.Pictures...)
			if strings.Contains(p.Text, tools.FirstFrame) {
				texts = append(texts, fmt.Sprintf("[Swarm: picture %d is %s]", len(a.Pictures), tools.FirstFrame))
			}
		case "resource":
			if c.Resource.Text == "" {
				texts = append(texts, "[Swarm: a file was left out: "+c.Resource.URI+"]")
			} else {
				texts = append(texts, c.Resource.URI+"\n"+c.Resource.Text)
			}
		case "resource_link":
			texts = append(texts, c.Name+": "+c.URI)
		default:
			texts = append(texts, "[Swarm: a part of the answer was left out, as it is neither text nor a picture]")
		}
	}
	if len(r.Content) == 0 && len(r.StructuredContent) > 0 {
		texts = append(texts, string(r.StructuredContent))
	}
	a.Text = sv.clean(strings.Join(texts, "\n"), mostText)
	if strings.HasSuffix(a.Text, " …") && len(a.Text) > mostText {
		a.Text += fmt.Sprintf("\n[Swarm: the answer was cut after %d bytes]", mostText)
	}
	if r.IsError {
		return a, errors.New("the tool says that it failed")
	}
	return a, nil
}

// tail keeps the end of what a program says beside its answers.
type tail struct {
	mu  sync.Mutex
	b   []byte
	cut bool
}

const mostTail = 64 << 10 // more than the largest value

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if more := len(t.b) - mostTail; more > 0 {
		t.b, t.cut = append([]byte(nil), t.b[more:]...), true
	}
	return len(p), nil
}

// last gives the last few lines, for a person to see why it ended.
func (t *tail) last(sv *server) string {
	t.mu.Lock()
	text, cut := string(t.b), t.cut
	t.mu.Unlock()
	if cut { // it can begin in the middle of a value
		text = text[min(len(text), mostValue):]
	}
	lines := strings.Split(sv.clean(text, mostTail), "\n")
	text = strings.Join(lines[max(0, len(lines)-4):], "\n")
	if len(text) > mostWhy {
		text = "… " + strings.ToValidUTF8(text[len(text)-mostWhy:], "")
	}
	return text
}
