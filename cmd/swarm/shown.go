package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"swarm/client"
	"swarm/internal/terminal"
	"swarm/wire"
)

// blanks have a place in letters or drawings, but nobody sees them. The app has the same ones: see visible in app/src/given.rs.
const blanks = "\u115f\u1160\u2800\u3164\uffa0\ufffc\U00013441\U00013442\U00016910\U0001d159\U0001da7f\U0001da80"

// fromRight are the letters that are read from the right. A terminal can put what is beside them in another order.
var fromRight = &unicode.RangeTable{
	R16: []unicode.Range16{{Lo: 0x590, Hi: 0x8ff, Stride: 1}, {Lo: 0xfb1d, Hi: 0xfdff, Stride: 1}, {Lo: 0xfe70, Hi: 0xfefc, Stride: 1}},
	R32: []unicode.Range32{{Lo: 0x10800, Hi: 0x10fff, Stride: 1}, {Lo: 0x1e800, Hi: 0x1efff, Stride: 1}},
}

func isHidden(r rune) bool {
	return !unicode.IsPrint(r) || strings.ContainsRune(blanks, r) || unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// clean is a text that Swarm did not write, for the terminal: what would steer it, or what nobody could see, is written out.
func clean(text string) string {
	var b strings.Builder
	last := ' '
	for _, r := range text {
		switch {
		case r == '\n', r == '\ufe0f' && unicode.Is(unicode.So, last): // the second only gives a picture its color
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case isHidden(r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

// exact is a line of a command: all in it that could look like something else is written out.
func exact(line string) string {
	text := strings.TrimRight(line, " ")
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\t':
			b.WriteString("<tab>")
		case isHidden(r), unicode.In(r, unicode.Mn, unicode.Me, fromRight):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String() + strings.Repeat("·", len(line)-len(text))
}

// rows cuts a line into what fits into so many columns, so that the terminal never begins a row by itself.
func rows(line string, wide int) (all []string) {
	from, now := 0, 0
	for i, r := range line {
		w := 1
		if r > 0x7e { // it can be wide
			w = 2
		}
		if now += w; now > wide && i > from {
			all = append(all, line[from:i])
			from, now = i, w
		}
	}
	return append(all, line[from:])
}

func columns() int { return max(cmp.Or(terminal.Columns(), 80)-1, 12) }

// indented is a text in one line, each row of it behind so much room. A row ends between two words if it can.
func indented(text, room string) string {
	var all []string
	for text = clean(text); ; {
		row := rows(text, columns()-len(room))[0]
		if at := strings.LastIndex(row, " "); len(row) < len(text) && at > len(row)/2 {
			row = row[:at+1]
		}
		all = append(all, room+row)
		if text = text[len(row):]; text == "" {
			return strings.Join(all, "\n")
		}
	}
}

// entry is one of a list: all but its first row stands further in, so that none of them looks like the next one.
func entry(text, room string) string {
	in := room + "    "
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = indented(line, in)
	}
	return room + strings.TrimPrefix(strings.Join(lines, "\n"), in)
}

// numbered is all of a command, how much that is, and how many rows it has here. Each row of the command is behind a line, and
// what Swarm says never is.
func numbered(command string) (all, how string, n int) {
	lines := strings.Split(strings.Trim(command, "\n"), "\n")
	digits := len(fmt.Sprint(len(lines)))
	var b strings.Builder
	for i, line := range lines {
		number := fmt.Sprint(i + 1)
		for _, row := range rows(exact(line), columns()-digits-5) {
			fmt.Fprintf(&b, "  %*s | %s\n", digits, number, row)
			number = ""
			n++
		}
	}
	how = "This is all of the command: 1 line"
	if len(lines) > 1 {
		how = fmt.Sprintf("The command has %d lines", len(lines))
	}
	if n > len(lines) {
		how += fmt.Sprintf(", in %d rows here", n)
	}
	return b.String(), how + ".", n
}

// present is what waits says of the command that a session waits with now, and that command. It is nil if there is none any more.
func present(ctx context.Context, c *client.Client, dir string, s wire.Session) (*wire.Ask, string, error) {
	for s.Asks != nil {
		code, err := c.Shown(ctx, s.ID, *s.Asks)
		if err == nil {
			return s.Asks, waits(s.Asks, s.ID, code, option(dir)), nil
		}
		now, failed := c.Session(ctx, s.ID)
		if failed != nil || now.Asks != nil && *now.Asks == *s.Asks {
			return nil, "", err
		}
		s = now // it waits with another one by now
	}
	return nil, "", nil
}

// option is what a command needs after its name to reach the Swarm in this folder.
func option(dir string) string {
	if home, _ := os.UserHomeDir(); dir == filepath.Join(home, ".swarm") {
		return ""
	}
	return " --dir '" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
}

// waits says all of a command that waits, and below it how much that is and what to type.
func waits(a *wire.Ask, id, code, option string) string {
	all, how, n := numbered(a.Command)
	if n > 1 {
		how += " Read all of it from line 1 on before you allow it."
	}
	if n > 20 {
		how += " If its beginning is out of reach: swarm allow" + option + " | less"
	}
	return fmt.Sprintf("%s\n%s\n\n  swarm allow%s %s %s\n  swarm refuse%[3]s %[4]s\n", all, indented(how, "  "), option, id, code)
}
