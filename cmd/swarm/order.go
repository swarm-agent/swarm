package main

import (
	"flag"
	"fmt"
	"slices"
	"strings"
)

// misplaced refuses options that stand after the first word, where the options end: they would do nothing, and Swarm would
// act on another folder than the one that was named. args is what came after the command, and f has read it.
func misplaced(f *flag.FlagSet, command string, args []string) error {
	rest := f.Args()
	before := args[:len(args)-len(rest)]
	marked := len(before) > 0 && before[len(before)-1] == "--"
	message := command == "chat" || command == "do"
	if marked {
		if message || command == "run-marked" { // so it is text, whatever it looks like
			return nil
		}
		before = before[:len(before)-1]
	}
	right, words, first := slices.Clone(before), []string{}, ""
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		name, _, whole := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-"), "=")
		o := f.Lookup(name)
		switch {
		case len(a) < 2 || a[0] != '-' || o == nil && message: // a message can have the options of other programs in it
			words = append(words, a)
			continue
		case o == nil && a != "--":
			return fmt.Errorf("%s does not belong there, so nothing was done. swarm --help shows what does", a)
		case o == nil:
			continue
		}
		if first == "" {
			first, _, _ = strings.Cut(a, "=")
		}
		right = append(right, a)
		if b, ok := o.Value.(interface{ IsBoolFlag() bool }); whole || ok && b.IsBoolFlag() {
			continue
		}
		if i++; i < len(rest) {
			right = append(right, rest[i])
		} else {
			right = append(right, "VALUE")
		}
	}
	if first == "" {
		return nil
	}
	for i, a := range right {
		right[i] = typed(a)
	}
	for i, w := range words {
		words[i] = typed(w)
	}
	if message {
		return fmt.Errorf("%s has to stand before the message, so nothing was sent: swarm %s %s \"MESSAGE\". If it belongs to the message, put -- before the message", first, command, strings.Join(right, " "))
	}
	return fmt.Errorf("%s has to stand right after %s, so nothing was done. The right order is: swarm %s", first, command, strings.Join(slices.Concat([]string{command}, right, words), " "))
}

// typed is a word as a person types it in a shell.
func typed(word string) string {
	if word != "" && !strings.ContainsAny(word, " \t\n\"'\\$`&|;<>()*?[]{}#~!") {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
