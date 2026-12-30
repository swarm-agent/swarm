package keys

import (
	"slices"
	"strings"
)

// Hide leaves out what is surely a key or a password. What people write is sent to models and shown.
func Hide(s string) string {
	_, s = find(s, true, "(a key, left out)")
	return s
}

// Unpublishable finds what must not be published in a text, and gives the text without it. That
// is also what tells who somebody is, such as a mail address.
func Unpublishable(s string) (found []string, rest string) { return find(s, false, "[hidden]") }

func find(text string, chat bool, gone string) (found []string, rest string) {
	for _, k := range kinds {
		if !k.signIn(text) {
			continue
		}
		var b strings.Builder
		end := 0
		for _, m := range k.is.FindAllStringSubmatchIndex(text, -1) {
			from, to := value(m)
			if from < end { // it is in what is left out already
				continue
			}
			if k.passes != nil && k.passes(text[from:to], chat) {
				continue
			}
			if chat && k.what == privateKey { // the others look at one line, or for a place
				to = wholeKey(text, from, to)
			}
			b.WriteString(text[end:from] + gone)
			end = to
			if !slices.Contains(found, k.what) {
				found = append(found, k.what)
			}
		}
		if end > 0 {
			text = b.String() + text[end:]
		}
	}
	return found, text
}

// signIn is a quick look whether a value of this kind can be in a text at all.
func (k kind) signIn(text string) bool {
	return k.sign == "" || slices.ContainsFunc(strings.Fields(k.sign), func(s string) bool { return strings.Contains(text, s) })
}

// value is where the value is in a match: the group that matched, or all of it.
func value(m []int) (from, to int) {
	from, to = m[0], m[1]
	for i := 2; i < len(m); i += 2 {
		if m[i] >= 0 {
			from, to = m[i], m[i+1]
		}
	}
	return
}
