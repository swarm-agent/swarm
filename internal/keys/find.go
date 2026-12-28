package keys

import (
	"regexp"
	"strings"
)

// secret finds what is surely a key. What people write is sent to models and shown.
var secret = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY|\b(sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,}|xox[abprs]-[A-Za-z0-9-]{10,}|sk_live_[A-Za-z0-9]{10,}|glpat-[A-Za-z0-9_-]{16,})`)

// login finds an address with a password in it.
var login = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/:@]*:([^\s/@]+)@(\[[^\]\s]*\]|[^\s/:?#]*)`)

// harmless says whether a login opens nothing: a stand-in for a password, or one for
// a program on the same computer or in the same test setup.
func harmless(password, host string) bool {
	return strings.ContainsAny(password, "$<{*") || !strings.ContainsAny(host, ".:") || host == "127.0.0.1" || host == "[::1]"
}

// Hide leaves out what is surely a key or a password.
func Hide(s string) string {
	const gone = "(a key, left out)"
	s = secret.ReplaceAllString(s, gone)
	return login.ReplaceAllStringFunc(s, func(l string) string {
		if m := login.FindStringSubmatch(l); harmless(m[1], m[2]) {
			return l
		}
		return gone
	})
}
