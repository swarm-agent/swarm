package permit

import (
	"regexp"
	"slices"
	"strings"
)

// term is one word of a line as rough reads it. What the shell puts in for a variable or a program stands in it as open,
// its name, shut; without a name nothing is known about it.
type term struct {
	text string
	wild bool // it has a wildcard outside of quotes
}

const (
	open = "\x01"
	shut = "\x02"

	mostNested = 20 // programs in programs
)

// piece is roughly one simple command.
type piece struct {
	words []term
	below string // the text that follows below it, after <<
}

var (
	assigns = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\+?=(?s:(.*))$`)
	below   = regexp.MustCompile(`^<<-?[ \t]*(?:'([^'\n]+)'|"([^"\n]+)"|\\?([A-Za-z0-9_.-]+))`)
	filler  = strings.Fields("do then else elif if while until ! time { } done fi")
)

// rough cuts any line of shell into words, also what split gives up on. It finds rather too many than too few, and nothing
// may be called harmless because of it: it only tells where to look.
func rough(line string, deep int) (pieces []piece) {
	if deep > mostNested {
		return nil // what stands around it is open
	}
	var p piece
	var word strings.Builder
	in, wild, double := false, false, false
	var ends []string // of the texts that follow below
	var owners []int  // the pieces that they are for
	endWord := func() {
		if in {
			p.words = append(p.words, term{word.String(), wild && word.String() != "["})
			word.Reset()
			in, wild = false, false
		}
	}
	endPiece := func() {
		endWord()
		for len(p.words) > 0 && slices.Contains(filler, p.words[0].text) {
			p.words = p.words[1:]
		}
		if len(p.words) > 0 {
			pieces = append(pieces, p)
		}
		p = piece{}
	}
	put := func(s string) { word.WriteString(s); in = true }
	for i := 0; i < len(line); i++ {
		c, rest := line[i], line[i+1:]
		switch {
		case c == '\\' && rest != "":
			i++
			if rest[0] != '\n' {
				if double && strings.IndexByte("$`\"\\", rest[0]) < 0 {
					put(`\`)
				}
				put(rest[:1])
			}
		case c == '"':
			if double || strings.Contains(rest, `"`) {
				double = !double
				in = true
			}
		case c == '`':
			inner, _, _ := strings.Cut(rest, "`")
			pieces = append(pieces, rough(inner, deep+1)...)
			put(open + shut)
			i += min(len(inner)+1, len(rest))
		case c == '$' && strings.HasPrefix(rest, "("):
			inner := nested(rest, '(', ')')
			i += min(len(inner)+2, len(rest))
			switch code := strings.Join(strings.Fields(inner), " "); {
			case strings.HasPrefix(inner, "("): // it computes a number
				put("0")
			case code == "pwd":
				put(open + "PWD" + shut)
			case code == "git rev-parse --show-toplevel":
				put(open + top + shut)
			default:
				pieces = append(pieces, rough(inner, deep+1)...)
				put(open + shut)
			}
		case c == '$' && strings.HasPrefix(rest, "{"):
			inner := nested(rest, '{', '}')
			i += min(len(inner)+2, len(rest))
			if name := inner; name != "" && strings.TrimFunc(name, func(r rune) bool { return r < 128 && isName(byte(r)) }) == "" {
				put(open + name + shut)
			} else {
				if at := strings.IndexAny(inner, "-=+"); at >= 0 { // what it is without a value
					pieces = append(pieces, rough(inner[at+1:], deep+1)...)
				}
				put(open + shut)
			}
		case c == '$' && rest != "" && isName(rest[0]):
			n := 1
			for n < len(rest) && isName(rest[n]) && (rest[0] < '0' || rest[0] > '9') {
				n++
			}
			put(open + rest[:n] + shut)
			i += n
		case c == '$' && strings.HasPrefix(rest, "?"):
			put(open + "?" + shut)
			i++
		case c == '$' && rest != "" && strings.IndexByte("!$#", rest[0]) >= 0: // numbers
			put("0")
			i++
		case c == '$' && rest != "" && strings.IndexByte("@*'", rest[0]) >= 0:
			put(open + shut)
			if rest[0] != '\'' {
				i++
			}
		case double:
			put(line[i : i+1])
		case c == '\'':
			if inner, _, ok := strings.Cut(rest, "'"); ok {
				put(inner)
				i += len(inner) + 1
			}
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		case c == '#' && !in:
			i += max(0, strings.IndexByte(rest+"\n", '\n'))
		case c == '<' && below.MatchString(line[i:]) && !strings.HasPrefix(rest, "<<"):
			endWord()
			m := below.FindStringSubmatch(line[i:])
			ends, owners = append(ends, m[1]+m[2]+m[3]), append(owners, len(pieces))
			i += len(m[0]) - 1
		case c == '<' || c == '>' || c == '&' && strings.HasPrefix(rest, ">"):
			endWord()
			if c == '>' && rest != "" && (rest[0] == '&' || rest[0] == '|') {
				i++
			}
		case c == '{' || c == '}' || c == ',' && in: // words that differ in one part
			if c == ',' {
				put(",")
				continue
			}
			endWord()
			put(line[i : i+1])
			endWord()
		case strings.IndexByte("\n;|&()", c) >= 0:
			endPiece()
			for ; c == '\n' && len(ends) > 0; ends, owners = ends[1:], owners[1:] {
				from := i + 1
				to, next := len(line), len(line)
				for at := from; at < len(line); {
					l, _, _ := strings.Cut(line[at:], "\n")
					if strings.TrimLeft(l, "\t") == ends[0] {
						to, next = at, at+len(l)
						break
					}
					at += len(l) + 1
				}
				if owners[0] < len(pieces) && from < to {
					pieces[owners[0]].below += line[from:to]
				}
				i = max(i, next-1)
				if next == len(line) {
					i = next
				}
			}
		default:
			put(line[i : i+1])
			wild = wild || c == '*' || c == '?' || c == '['
		}
	}
	endPiece()
	return pieces
}

// top stands for the top folder of the copy.
const top = "/"

// nested is what stands between the first bracket and the one that fits it, or else all.
func nested(s string, from, to byte) string {
	deep := 0
	for i := range len(s) {
		switch s[i] {
		case from:
			deep++
		case to:
			if deep--; deep == 0 {
				return s[1:i]
			}
		}
	}
	return s[1:]
}
