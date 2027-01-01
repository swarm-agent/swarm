// Package terminal runs a command in the terminal that the person sees, and keeps what it shows there.
package terminal

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Result is how a command ended.
type Result struct {
	Code   int
	Signal string // the system or somebody ended it with this one, and Code says nothing
	Closed bool   // the terminal was closed before it ended
	Output string // what the terminal showed. What is typed is not in here, unless the command itself writes it
}

// mostEnd is how much is kept of the beginning, and of the end.
const mostEnd = 32 << 10

// shown keeps the beginning and the end of what a terminal showed, without what the terminal itself repeats of what is typed.
// Somebody can type a password before the command asks for it, or while it thinks about a wrong one: then it stands there.
type shown struct {
	mu         sync.Mutex
	head, tail []byte
	gone       bool

	lines int       // that were typed, and whose end the terminal has not repeated yet
	open  bool      // something was typed since the last of them
	last  time.Time // then
}

// repeats is how long the terminal has to repeat a key.
const repeats = 50 * time.Millisecond

// typed is called before the command gets what was typed, if the terminal will repeat it.
func (s *shown) typed(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	end := bytes.LastIndexAny(b, "\r\n") + 1
	key := b[0] != 0x1b && bytes.ContainsFunc(b[end:], func(r rune) bool { return r >= ' ' })
	if (key || end > 1) && !s.open && s.lines == 0 {
		s.keep([]byte("(typed)"))
	}
	if end > 0 {
		s.lines += bytes.Count(b, []byte("\r")) + bytes.Count(b, []byte("\n"))
		s.open = false
	}
	if key {
		s.open, s.last = true, time.Now()
	}
}

func (s *shown) add(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for (s.open || s.lines > 0) && len(b) > 0 {
		end := bytes.IndexByte(b, '\n')
		if end < 0 {
			return
		}
		b = b[end+1:]
		if s.lines > 0 {
			s.lines--
		} else if time.Since(s.last) > repeats {
			s.open = false
		}
		if !s.open && s.lines == 0 {
			s.keep([]byte("\n"))
		}
	}
	s.keep(b)
}

func (s *shown) keep(b []byte) {
	n := min(len(b), mostEnd-len(s.head))
	s.head, b = append(s.head, b[:n]...), b[n:]
	if s.tail = append(s.tail, b...); len(s.tail) > 2*mostEnd {
		s.tail, s.gone = append([]byte(nil), s.tail[len(s.tail)-mostEnd:]...), true
	}
}

func (s *shown) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.gone {
		return plain(string(s.head) + string(s.tail))
	}
	return plain(string(s.head)) + "\n(a part is left out here)\n" + plain(string(s.tail))
}

// orders are what tells a terminal about colours, its title and where to write.
var orders = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|[\\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\\\)?|[ -/]*[0-~])")

// plain gives the text as it stood there in the end: a line that was written over counts once.
func plain(s string) string {
	s = orders.ReplaceAllString(strings.ToValidUTF8(s, "?"), "")
	var lines []string
	for l := range strings.SplitSeq(s, "\n") {
		l = strings.TrimRight(l, "\r")
		l = l[strings.LastIndexByte(l, '\r')+1:]
		var line []rune
		for _, r := range l {
			switch {
			case r == '\b':
				line = line[:max(len(line)-1, 0)]
			case r == '\t' || !unicode.IsControl(r):
				line = append(line, r)
			}
		}
		lines = append(lines, string(line))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
