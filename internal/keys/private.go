package keys

import (
	"regexp"
	"strings"
)

// privateKey is the one kind that has many lines. Its expression in kinds finds the first.
const privateKey = "a private key"

// newLine is the end of a line, also as it is written in JSON and in code.
const newLine = `(?:\r?\n|(?:\\+r)?\\+n)`

// lead is what can stand in front of a line that is quoted, a comment, in a table or has its number. A + is a letter of a key.
const lead = `(?:[\s>|#*-]|//|[0-9]{1,6}(?:[ \t]*[:|]|[ \t]))*`

// lines are ends of lines up to the next one with something in it. In a diff an empty one has a +.
const lines = newLine + lead + `(?:\+?` + newLine + lead + `)*`

var (
	pemEnd = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK-----|-----)?`)
	// Where something else begins that is no part of a private key: another one, a certificate or a public key.
	pemOther = regexp.MustCompile(`-----BEGIN |\b(?:ssh-[a-z0-9]+|(?:sk-)?ecdsa-sha2-[a-z0-9]+|sk-ssh-[a-z0-9]+)(?:@openssh\.com)? AAAA`)
	pemHead  = regexp.MustCompile(`^[ \t]*` + lines + `(?:Version|Comment|Charset|Hash|MessageID): `)
	// The first line below, if it is one word. Behind it can be the end of a text in quotes, or a word that it was cut.
	pemLine = regexp.MustCompile(`^[ \t]*` + lines + `([A-Za-z0-9+/]+={0,2})[ \t]*(?:[\r\n\\"'\x60,;<(\[…]|\.\.|$)`)
	notWord = regexp.MustCompile(`[0-9]|[a-z][A-Z]`)
	// All up to the last line, if no line has more than one word.
	pemLines = regexp.MustCompile(`^[ \t]*(?:` + newLine + lead + `[A-Za-z0-9+/=]*[ \t]*)+$`)
	pemPart  = regexp.MustCompile(`[A-Za-z0-9+/=]{20,}`)
	// What only a key has below its first line: how it is encrypted, or a text in quotes that was cut.
	pemSure = regexp.MustCompile(`(?:Proc-Type|DEK-Info): ?[A-Z0-9]|["'][A-Za-z0-9+/]*(?:[0-9]|[a-z][A-Z])[A-Za-z0-9+/]*={0,2}$|["']MI[A-Za-z0-9+/]+$`)

	puttyEnd  = regexp.MustCompile(`Private-(?:MAC|Hash):[ \t]*[0-9A-Fa-f]*`)
	puttyHead = regexp.MustCompile(`Encryption:[ \t]*(?:none|aes)|(?:Public|Private)-Lines:[ \t]*[0-9]`)
)

// near is how far below its first line a key has begun, whatever stands around its lines, such as the echo of a script.
const near = 300

// wholeKey says where a private key ends whose first line is from there to there. That is its last line, or the end of the
// text if there is none: then nobody can tell what is still a part of it. If only the line is named, with no key below, it ends there.
func wholeKey(text string, from, to int) int {
	rest := text[to:]
	last := pemEnd
	var is bool
	if strings.HasPrefix(text[from:], "PuTTY") {
		last = puttyEnd
		mine := rest
		if next := strings.Index(rest, "PuTTY-User-Key-File"); next >= 0 {
			mine = rest[:next]
		}
		is = puttyHead.MatchString(mine)
	} else {
		is = begins(rest)
	}
	if !is {
		return to
	}
	if end := last.FindStringIndex(rest); end != nil {
		return to + end[1]
	}
	return len(text)
}

// begins says whether a key follows its first line.
func begins(rest string) bool {
	if pemHead.MatchString(rest) {
		return true
	}
	if m := pemLine.FindStringSubmatchIndex(rest); m != nil {
		if word := rest[m[2]:m[3]]; m[3] == len(rest) || len(word) >= 32 || notWord.MatchString(word) {
			return true
		}
	}
	if other := pemOther.FindStringIndex(rest); other != nil {
		rest = rest[:other[0]]
	}
	if end := pemEnd.FindStringIndex(rest); end != nil {
		if rest = rest[:end[0]]; pemLines.MatchString(rest) {
			return true
		}
	}
	if len(rest) > near {
		rest = rest[:near] + "\n"
	}
	if pemSure.MatchString(rest) {
		return true
	}
	for _, s := range pemPart.FindAllString(rest, -1) {
		if strings.ContainsAny(s, "0123456789") && strings.ToLower(s) != s && strings.ToUpper(s) != s {
			return true
		}
	}
	return false
}
