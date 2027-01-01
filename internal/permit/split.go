package permit

import "strings"

// part is one simple command of a line.
type part struct {
	words []string
	files []string // that it reads from or writes to with < and >
	wild  []string // those of both in which the shell puts names of files for * ? [
}

// split cuts a line of shell into its simple commands. It gives up on everything whose
// meaning it does not know for sure: programs inside of others, unknown variables,
// text that follows below, loops.
func split(line string, vars map[string]string) (parts []part, ok bool) {
	var p part
	var word strings.Builder
	in, file := false, false // a word has begun; the next word is a file
	quoted := false          // a part of the word was in quotes or a variable
	wild := false            // and one with a wildcard was not
	endWord := func() bool {
		if !in {
			return true
		}
		w := word.String()
		word.Reset()
		if wild {
			p.wild, wild = append(p.wild, w), false
		}
		if file {
			p.files, file = append(p.files, w), false
		} else {
			if len(p.words) == 0 && !quoted && (strings.Contains(w, "=") || w == "!" || w == "time") {
				return false // it changes how the next one runs
			}
			p.words = append(p.words, w)
		}
		in, quoted = false, false
		return true
	}
	endPart := func() bool {
		if !endWord() || file {
			return false
		}
		if len(p.words)+len(p.files) > 0 {
			parts = append(parts, p)
		}
		p = part{}
		return true
	}
	// value reads a variable that begins at i, and gives the place behind it.
	value := func(i int) (int, bool) {
		rest := line[i+1:]
		for name, v := range vars {
			for _, form := range []string{name, "{" + name + "}"} {
				if after, ok := strings.CutPrefix(rest, form); ok && (form != name || after == "" || !isName(after[0]) || name == "?") {
					word.WriteString(v)
					return i + 1 + len(form), true
				}
			}
		}
		return 0, false
	}
	for i := 0; i < len(line); {
		c := line[i]
		next := byte(0)
		if i+1 < len(line) {
			next = line[i+1]
		}
		switch {
		case c == 0 || c == '\r' || c == '`' || c == '(' || c == ')' || c == '{' || c == '}':
			return nil, false
		case c == '\'':
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			word.WriteString(line[i+1 : i+1+end])
			in, quoted = true, true
			i += end + 2
		case c == '"':
			in, quoted = true, true
			for i++; ; {
				if i >= len(line) {
					return nil, false
				}
				if line[i] == '"' {
					i++
					break
				}
				switch {
				case line[i] == '`' || strings.HasPrefix(line[i:], "$\\\n"):
					return nil, false
				case line[i] == '$' && i+1 < len(line) && strings.IndexByte(dollar, line[i+1]) < 0:
					to, ok := value(i)
					if !ok {
						return nil, false
					}
					i = to
					continue
				case line[i] == '\\' && i+1 < len(line) && strings.IndexByte("$`\"\\\n", line[i+1]) >= 0:
					i++
					if line[i] == '\n' {
						i++
						continue
					}
				}
				word.WriteByte(line[i])
				i++
			}
		case c == '\\':
			if next == 0 {
				return nil, false
			}
			if next != '\n' {
				word.WriteByte(next)
				in, quoted = true, true
			}
			i += 2
		case c == '$':
			before := word.Len()
			to, ok := value(i)
			if !ok || strings.ContainsAny(word.String()[before:], " \t\n*?[\\") {
				return nil, false
			}
			in, quoted, i = true, true, to
		case c == ' ' || c == '\t':
			if !endWord() {
				return nil, false
			}
			i++
		case c == '#' && !in:
			for i < len(line) && line[i] != '\n' {
				i++
			}
		case c == '\n' || c == ';' || c == '|' || c == '&' && next != '>':
			if c == ';' && next == ';' || !endPart() {
				return nil, false
			}
			if next == c && c != '\n' || c == '|' && next == '&' {
				i++
			}
			i++
		case c == '>' || c == '<' || c == '&':
			if c == '<' && (next == '<' || next == '(' || next == '>' || next == '&') || c == '>' && next == '(' {
				return nil, false
			}
			if c == '&' { // &> file
				i++
			} else if in && !quoted && strings.Trim(word.String(), "0123456789") == "" {
				if word.Len() > 9 { // too long for a number of a file
					return nil, false
				}
				word.Reset() // 2> file
				in = false
			}
			if !endWord() || file {
				return nil, false
			}
			i++
			if i < len(line) && c != '<' && (line[i] == '>' || line[i] == '|') {
				i++
			}
			if i < len(line) && line[i] == '&' { // 2>&1
				for i++; i < len(line) && line[i] >= '0' && line[i] <= '9'; i++ {
				}
				if line[i-1] == '&' || i < len(line) && strings.IndexByte(" \t\n;|&<>", line[i]) < 0 {
					return nil, false
				}
				continue
			}
			file = true
		case c == '~' && (strings.HasSuffix(word.String(), "=") || strings.HasSuffix(word.String(), ":")):
			return nil, false // the shell can put the home folder there
		default:
			word.WriteByte(c)
			in, wild = true, wild || c == '*' || c == '?' || c == '['
			i++
		}
	}
	return parts, endPart()
}

// dollar are the characters before which a $ in double quotes is only text.
const dollar = "\" \t\n%&')+,./:;<=>\\]^|}~"

func isName(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
