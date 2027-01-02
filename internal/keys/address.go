package keys

import (
	"net/url"
	"regexp"
	"slices"
	"unicode"
)

var (
	// random is what looks like a key. The number of a commit or of an image, behind # @ or :, is none.
	random = regexp.MustCompile(`(?:^|[^A-Za-z0-9#@:])([A-Za-z0-9]{20,})`)
	// named is what an address calls a key.
	named = regexp.MustCompile(`(?i)(key|token|secret|passw|auth|credential|signature|^sig$|^code$|^pat$)`)
)

// Random says whether a text has something in it that looks like a key of no usual form.
func Random(text string) bool {
	return slices.ContainsFunc(random.FindAllStringSubmatch(text, -1), func(m []string) bool {
		digits := 0
		for _, r := range m[1] {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		return digits >= 3 && digits < len(m[1])
	})
}

// InAddress says whether an address holds a sign-in, or what looks like a key. q is what stands behind the ? in it.
func InAddress(u *url.URL, q url.Values) bool {
	for k := range q {
		if named.MatchString(k) {
			return true
		}
	}
	plain := u.Path + " " + u.RawQuery + " " + u.Fragment
	return u.User != nil || Hide(plain) != plain || Random(plain)
}
