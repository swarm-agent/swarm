package core

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"swarm/wire"
)

// What the companion reads of a risky command that waits for the person. It only reads: the answer is in permit.go.

const (
	mostRisky   = 16_000 // bytes of one command at once
	mostOfRisky = 40_000 // of all in one message, so that news from another computer have room for them: see mostPacket
	leastRisky  = 600    // of each, also when there is no room left
)

// CommandPart is a command that waits, from a byte on, the first being 1. Keys are left out before it is cut, so none is
// split and shown. Every line is marked, and what is missing is named with how to read it.
func CommandPart(s wire.Session, from, most int) (string, error) {
	all := withoutSecrets(s.Asks.Command)
	hidden := all != s.Asks.Command
	from = max(from, 1) - 1
	if from >= len(all) && from > 0 {
		return "", refuse("the command has only %d bytes", len(all))
	}
	for from > 0 && !utf8.RuneStart(all[from]) {
		from--
	}
	to := min(len(all), from+most)
	for to < len(all) && to > from+1 && !utf8.RuneStart(all[to]) {
		to--
	}
	text := quoteAll(all[from:to])
	if from > 0 || to < len(all) {
		text += fmt.Sprintf("\nThis is not all of it, but the bytes %d to %d of %d.", from+1, to, len(all))
		if to < len(all) {
			text += fmt.Sprintf(" The tool read_command shows what follows: thread %q, from %d.", s.ID, to+1)
		}
	} else {
		text += "\nThis is the whole command."
	}
	if hidden {
		text += " Swarm hid a key or a password in this command, where it says \"(a key, left out)\"."
	}
	return text, nil
}

// quoteAll is Quote for a text in which other signs can look like the end of a line too.
func quoteAll(s string) string {
	return "> " + strings.NewReplacer("\r\n", "\r\n> ", "\n", "\n> ", "\r", "\r> ", "\u2028", "\u2028> ", "\u2029", "\u2029> ").Replace(s)
}

// packed is the news of another computer with what is too much left out of the middle. It cuts only between lines, as a part of a
// marked line would have no mark.
func packed(text string) string {
	if len(text) <= mostPacket {
		return text
	}
	head, tail := text[:mostPacket*2/3], text[len(text)-mostPacket/3:]
	head = head[:strings.LastIndexByte(head, '\n')+1]
	_, tail, _ = strings.Cut(tail, "\n")
	return head + fmt.Sprintf("(Swarm left out %d bytes here. read_thread shows how the threads there are, and read_command a command that waits.)\n", len(text)-len(head)-len(tail)) + tail
}
