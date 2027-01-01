package desktop

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What the app shows as Markdown is only text in a notification, so plain takes the signs away.
// Where it is not sure that something is a sign, it leaves it as it was written.

type kind int

const (
	words kind = iota
	heading
	point // of a list
	row   // of a table
	shown // a file or picture, alone in its line
	code
)

type block struct {
	kind   kind
	text   string
	quoted bool
}

// plain is a text without the signs of Markdown, in one line.
func plain(text string) string {
	out, last := "", words
	for _, b := range blocks(text) {
		s := b.text
		if b.kind != code && b.kind != row { // those are done already
			s = inline(s)
		}
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if out != "" {
			out += between(out, last, b.kind)
		}
		out, last = out+s, b.kind
	}
	if out == "" { // nothing but signs
		return strings.Join(strings.Fields(text), " ")
	}
	return out
}

// between is what stands in one line for the end of a line or block, if that has no mark of its own.
func between(before string, last, next kind) string {
	r, _ := utf8.DecodeLastRuneInString(before)
	switch {
	case !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(")]}\"'”“’»%", r):
		return " "
	case last == code || last == next && (last == point || last == row || last == shown):
		return "; "
	case last == heading || last == words && next != words && next != heading:
		return ": "
	}
	return ". "
}

func blocks(text string) []block {
	var all []block
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	apart := true // the next line does not go on with the one before
	for i := 0; i < len(lines); i++ {
		l, quoted := unquoted(lines[i])
		if quoted {
			l = withoutNote(l)
		}
		if fence := fenceOf(l); fence != "" {
			var s string
			for i++; i < len(lines); i++ {
				c := strings.TrimSpace(lines[i])
				if quoted {
					if !strings.HasPrefix(c, ">") {
						i-- // the quote ends, and the block with it
						break
					}
					c = strings.TrimSpace(c[1:])
				}
				if len(c) >= len(fence) && strings.Trim(c, fence[:1]) == "" {
					break
				}
				if c != "" && s != "" {
					s += between(s, code, code)
				}
				s += c
			}
			all, apart = append(all, block{code, s, quoted}), true
			continue
		}
		if l == "" || isRule(l) {
			apart = true
			continue
		}
		n := len(all) - 1
		goesOn := !apart && all[n].quoted == quoted && (all[n].kind == words || all[n].kind == point)
		if goesOn && len(l) >= 3 && strings.Trim(l, "=") == "" { // the line below a heading
			all[n].kind, apart = heading, true
			continue
		}
		if i+1 < len(lines) && strings.Contains(l, "|") {
			if below, _ := unquoted(lines[i+1]); isBelowHead(below, len(cells(l))) {
				all = append(all, block{row, rowOf(l), quoted})
				for i += 2; i < len(lines); i++ {
					r, _ := unquoted(lines[i])
					if !strings.Contains(r, "|") {
						break
					}
					all = append(all, block{row, rowOf(r), quoted})
				}
				i--
				apart = true
				continue
			}
		}
		k, s := kindOf(l)
		if k == words && goesOn {
			all[n].text += " " + s
			continue
		}
		all, apart = append(all, block{k, s, quoted}), k == heading || k == shown
	}
	return all
}

// unquoted is a line without the signs of a quote. ">=3" is none, and neither is the ">>>" of a Python shell.
func unquoted(l string) (string, bool) {
	l = strings.TrimSpace(l)
	quoted := false
	for !strings.HasPrefix(l, ">>>") && (l == ">" || strings.HasPrefix(l, "> ") || strings.HasPrefix(l, ">>") || quoted && strings.HasPrefix(l, ">")) {
		l, quoted = strings.TrimSpace(l[1:]), true
	}
	return l, quoted
}

func withoutNote(l string) string {
	for _, sign := range []string{"[!NOTE]", "[!TIP]", "[!IMPORTANT]", "[!WARNING]", "[!CAUTION]"} {
		if len(l) >= len(sign) && strings.EqualFold(l[:len(sign)], sign) {
			return strings.TrimSpace(l[len(sign):])
		}
	}
	return l
}

// fenceOf is the sign that begins a block of code, or nothing. ```this``` is code in a line.
func fenceOf(l string) string {
	if !strings.HasPrefix(l, "```") && !strings.HasPrefix(l, "~~~") {
		return ""
	}
	name := strings.TrimLeft(l, l[:1])
	if strings.Contains(name, l[:1]) {
		return ""
	}
	return l[:len(l)-len(name)]
}

// isRule says whether a line is only drawn, such as --- or * * *.
func isRule(l string) bool {
	l = strings.ReplaceAll(l, " ", "")
	return len(l) >= 3 && strings.Contains("-*_", l[:1]) && strings.Trim(l, l[:1]) == ""
}

func kindOf(l string) (kind, string) {
	if t := strings.TrimLeft(l, "#"); len(l)-len(t) <= 6 && len(t) < len(l) && strings.HasPrefix(t, " ") {
		if s := strings.TrimRight(t, "#"); strings.HasSuffix(s, " ") {
			t = s
		}
		return heading, t
	}
	for _, sign := range []string{"- ", "* ", "+ "} {
		if t, is := strings.CutPrefix(l, sign); is {
			for _, box := range []string{"[ ] ", "[x] ", "[X] "} {
				t = strings.TrimPrefix(t, box)
			}
			return point, t
		}
	}
	if t := strings.TrimLeft(l, "0123456789"); len(t) < len(l) && len(l)-len(t) <= 3 && (strings.HasPrefix(t, ". ") || strings.HasPrefix(t, ") ")) {
		return point, l // the number says something
	}
	if strings.HasPrefix(l, "![") && strings.HasSuffix(l, ")") {
		return shown, l
	}
	return words, l
}

// isBelowHead says whether a line is the |---|:-:| that makes the one above it the head of a table.
func isBelowHead(l string, n int) bool {
	if !strings.Contains(l, "|") {
		return false
	}
	all := cells(l)
	for _, c := range all {
		if c = strings.TrimSuffix(strings.TrimPrefix(c, ":"), ":"); c == "" || strings.Trim(c, "-") != "" {
			return false
		}
	}
	return len(all) == n
}

func cells(l string) []string {
	l = strings.TrimPrefix(l, "|")
	var all []string
	from := 0
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '\\':
			i++
		case '`': // in code it is no end of a cell
			if end := strings.IndexByte(l[i+1:], '`'); end >= 0 {
				i += end + 1
			}
		case '|':
			all = append(all, strings.TrimSpace(l[from:i]))
			from = i + 1
		}
	}
	if rest := strings.TrimSpace(l[from:]); rest != "" || len(all) == 0 {
		all = append(all, rest)
	}
	return all
}

func rowOf(l string) string {
	var all []string
	for _, c := range cells(l) {
		if c = inline(strings.ReplaceAll(c, `\|`, "|")); c != "" {
			all = append(all, c)
		}
	}
	return strings.Join(all, ", ")
}

// A piece of a line: text, or signs that are taken away once their other end is found.
type piece struct {
	text  string
	signs int
	at    int // where the text after the signs begins
}

// inline takes the signs in a line away: links, code, bold, italic and what is crossed out.
func inline(s string) string {
	var all []piece
	var open []int // the signs in all without an end yet
	from := 0      // what is before it is in all
	add := func(to int, text string, next int) {
		all = append(all, piece{text: s[from:to]}, piece{text: text})
		from = next
	}
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_~[]", s[i+1]) >= 0:
			i += 2
		case c == '`':
			n := run(s[i:])
			end := closing(s[i+n:], n)
			if end < 0 {
				i += n
				continue
			}
			inside := s[i+n : i+n+end]
			if t := strings.TrimSpace(inside); t != "" {
				inside = t
			}
			next := i + n + end + n
			add(i, inside, next)
			i = next
		case c == '[' || c == '!' && strings.HasPrefix(s[i+1:], "["):
			name, size := link(s[i:], i > 0 && isWord(s[i-1]))
			if size == 0 {
				i++
				continue
			}
			add(i, name, i+size)
			i += size
		case c == '<' && isPage(s[i+1:]):
			end := strings.IndexAny(s[i:], "> ")
			if end < 0 || s[i+end] != '>' {
				i++
				continue
			}
			add(i, s[i+1:i+end], i+end+1)
			i += end + 1
		case c == 'h' && isPage(s[i:]): // signs in an address belong to it
			end := strings.IndexAny(s[i:], " <>\"`|])")
			if end < 0 {
				end = len(s) - i
			}
			i += len(strings.TrimRight(s[i:i+end], "*_~.,:;!?"))
		case c == '*' || c == '_' || c == '~':
			n := run(s[i:])
			opens, closes := sides(s, i, n)
			if closes && end(s, i, n, all, &open) {
				add(i, "", i+n)
			} else if opens {
				all = append(all, piece{text: s[from:i]}, piece{text: s[i : i+n], signs: n, at: i + n})
				open = append(open, len(all)-1)
				from = i + n
			}
			i += n
		default:
			i++
		}
	}
	var out strings.Builder
	for _, p := range all {
		out.WriteString(p.text)
	}
	return out.String() + s[from:]
}

// run is how often the first sign is repeated.
func run(s string) int { return len(s) - len(strings.TrimLeft(s, s[:1])) }

// closing is where exactly n backticks are, or -1.
func closing(s string, n int) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			m := run(s[i:])
			if m == n {
				return i
			}
			i += m
		}
	}
	return -1
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isPage(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// sides says whether the n signs at i can begin or end bold or italic text. That is stricter than Markdown,
// because of names, sums and patterns such as my_file.go, 2*3*4, src/**/*.go and __init__.py.
func sides(s string, i, n int) (opens, closes bool) {
	c := s[i]
	if c == '~' && n != 2 || n > 3 {
		return false, false
	}
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	rest := s[i+n:]
	after, size := utf8.DecodeRuneInString(rest)
	begins, ends := i == 0, rest == ""
	// Chinese and Japanese have no space beside the signs.
	foreign := func(r rune) bool { return r > 127 && (c != '_' || !unicode.IsLetter(r)) }
	bold := c == '*' && n > 1

	opens = !ends && !unicode.IsSpace(after) && !strings.ContainsRune("/\\,;:)]}>=&|%?", after) && (n > 1 || after != '.') &&
		(begins || unicode.IsSpace(before) || foreign(before) || strings.ContainsRune("([{-|*_~", before) ||
			n > 1 && strings.ContainsRune("\"'", before) || bold && before == '/' && unicode.IsLetter(after))

	closes = !begins && !unicode.IsSpace(before) && !strings.ContainsRune("/\\([{=$", before) &&
		(ends || unicode.IsSpace(after) || foreign(after) || strings.ContainsRune(".,;:!?)]}\"'|*_~", after) ||
			n > 1 && after == '-' || bold && after == '/')
	if closes && after == '.' && len(rest) > size && isWord(rest[size]) { // *name*.go
		closes = false
	}
	return opens, closes
}

// end finds where the n signs at i were begun, and takes those away. False if they were not.
func end(s string, i, n int, all []piece, open *[]int) bool {
	c, left := s[i], n
	at := len(*open)
	for left > 0 {
		if at--; at < 0 {
			return false
		}
		if p := all[(*open)[at]]; p.text[0] == c {
			left -= min(left, p.signs)
		}
	}
	first := &all[(*open)[at]]
	inside := s[first.at:i]
	before, after := s[:first.at-first.signs], s[i+n:]
	pattern := strings.HasSuffix(before, "*") && !strings.HasSuffix(before, "**") && !strings.HasPrefix(after, "*") // *_test.go
	letters := strings.IndexFunc(inside, unicode.IsLetter) >= 0
	switch {
	case strings.Trim(inside, "*_~ ") == "",
		c == '_' && pattern,
		c == '*' && n == 1 && !letters, // 2 *3* 4
		c == '*' && strings.HasPrefix(inside, "_") && !strings.HasSuffix(inside, "_"),            // *_old*
		c == '_' && !strings.Contains(inside, " ") && strings.Contains(inside, "_"),              // _my_name_
		c == '_' && n == 2 && strings.Trim(inside, "abcdefghijklmnopqrstuvwxyz0123456789") == "": // __init__
		return false
	}
	left = n
	for j := len(*open) - 1; j >= at; j-- {
		if p := &all[(*open)[j]]; p.text[0] == c {
			took := min(left, p.signs)
			p.signs -= took
			p.text, left = p.text[took:], left-took
		}
	}
	if first.signs == 0 {
		*open = (*open)[:at]
	} else {
		*open = (*open)[:at+1]
	}
	return true
}

const longestName = 1000 // of a link, in bytes

// link is what to show of the link or picture that a text begins with, and how long that is written. The size is 0 if it is none.
// After a letter it can be code, such as list[0](x).
func link(s string, inside bool) (string, int) {
	from := strings.IndexByte(s, '[') + 1
	to, deep := from, 1
	for ; to < len(s) && to-from < longestName; to++ {
		if s[to] == '\\' {
			to++
		} else if s[to] == '`' {
			n := run(s[to:])
			if end := closing(s[to+n:], n); end >= 0 {
				n += end + n
			}
			to += n - 1
		} else if s[to] == '[' {
			deep++
		} else if s[to] == ']' {
			if deep--; deep == 0 {
				break
			}
		}
	}
	if to >= len(s) || deep > 0 || !strings.HasPrefix(s[to:], "](") {
		return "", 0
	}
	name := strings.TrimSpace(s[from:to])
	address, size := target(s[to+2:], from == 2)
	if size == 0 || inside && !strings.Contains(address, "/") {
		return "", 0
	}
	if name == "" {
		return path.Base(address), to + 2 + size
	}
	return inline(name), to + 2 + size
}

// target is the address that a text begins with, and how long it is with all up to its bracket. The size is 0 if it is none.
func target(s string, picture bool) (string, int) {
	var address, rest string
	if t, is := strings.CutPrefix(s, "<"); is {
		if address, rest, is = strings.Cut(t, ">"); !is {
			return "", 0
		}
	} else {
		end, deep := 0, 0
		for ; end < len(s) && s[end] != ' '; end++ {
			if s[end] == '(' {
				deep++
			} else if s[end] == ')' {
				if deep--; deep < 0 {
					break
				}
			}
		}
		address, rest = s[:end], s[end:]
		// Who called Tell can have cut the text in the middle of an address.
		if cut := rest == "" || strings.HasPrefix(rest, " (Swarm left out ") || strings.HasSuffix(address, "…"); cut && strings.Contains(address, "/") {
			return address, end
		}
	}
	after := strings.TrimLeft(rest, " ")
	if after != "" && after != rest && strings.IndexByte("\"'", after[0]) >= 0 { // its title
		if end := strings.IndexByte(after[1:], after[0]); end >= 0 {
			after = strings.TrimLeft(after[end+2:], " ")
		}
	}
	if address != "" && strings.HasPrefix(after, ")") {
		return address, len(s) - len(after) + 1
	}
	// The path of a picture can have spaces.
	if all, _, is := strings.Cut(s, ")"); picture && is && strings.Contains(all, ".") && !strings.ContainsAny(all, "(<>\"[") {
		return all, len(all) + 1
	}
	return "", 0
}

const mostLetters = 200

// short cuts a text after so many letters, and where it can between two words, as half an address says nothing.
func short(text string) string {
	r := []rune(text)
	if len(r) <= mostLetters {
		return text
	}
	cut := string(r[:mostLetters])
	if !unicode.IsSpace(r[mostLetters]) {
		// Chinese and Japanese have few spaces, so there it can be far away.
		if at := strings.LastIndexByte(cut, ' '); at > 0 && (isPage(cut[at+1:]) || utf8.RuneCountInString(cut[at:]) <= 40) {
			cut = cut[:at]
		}
	}
	return strings.TrimRight(cut, " ,;:([") + "…"
}
