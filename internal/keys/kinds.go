package keys

import (
	"regexp"
	"slices"
	"strings"
)

// before is what can stand in front of a value, so that it is not the end of a longer word. In
// code that can be the n of a \n, and in Chinese a letter, as there are no spaces.
const before = `(?:^|[^A-Za-z0-9]|\\[nrt])`

// kind is a kind of value that Hide leaves out and that must not be published. A new one is
// added here, and counts for both.
type kind struct {
	what string
	sign string         // words of which every value has one. To look for them first makes it ten times as fast
	is   *regexp.Regexp // its group, if one matches, is the value
	// passes says whether a value may stay: a stand-in, or what is an ordinary word in a chat,
	// where nothing is published. It may be nil.
	passes func(value string, chat bool) bool
}

// What one of the two finds alone is in a line of its own, with onlyChat or onlyPublished.
var kinds = []kind{
	{"the name of a tailnet", ".ts.net", regexp.MustCompile(before + `(tail[0-9a-f]{6}\.ts\.net)`), onlyPublished}, // before the addresses: they can hold one
	// The addresses are before the keys: with only a key in it left out, the rest could no longer be found.
	// With a quote in the password it is mostly code, where the text ends there. That must not stop a push.
	{"a password in an address", "://", regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/:@]*:[^\s/@]+@(?:\[[^\]\s]*\]|[^\s/:?#]*)`), func(address string, chat bool) bool {
		_, host, _ := strings.Cut(address, "@")
		return !chat || !strings.ContainsAny(host, ".:") || host == "127.0.0.1" || host == "[::1]" || opensNothing(address, chat)
	}},
	{"a password in an address", "://", regexp.MustCompile("[A-Za-z][A-Za-z0-9+.-]*://[^\\s/:@\"`]*:[^\\s/@\"`]+@(?:\\[[^\\]\\s]*\\]|[^\\s/:?#,;\"'`<>()\\\\]*)"), opensNothing},
	{"a private key", "PRIVATE PuTTY", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK-----|-----)?|PuTTY-User-Key-File-[0-9]`), nil},
	{"a GitHub token", "ghp_ gho_ ghu_ ghs_ ghr_ github_pat_", regexp.MustCompile(before + `(gh[pousr]_(?:[A-Za-z0-9]{20,}|[A-Za-z0-9_]{30,})|github_pat_[A-Za-z0-9_]{20,})`), nil},
	// Inside of a word it can also be a name, such as one that begins with highs_.
	{"a GitHub token", "ghp_ gho_ ghu_ ghs_ ghr_ github_pat_", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{30,}|github_pat_[A-Za-z0-9_]{30,}`), onlyPublished},
	{"a GitLab token", "glpat-", regexp.MustCompile(before + `(glpat-[A-Za-z0-9_-]{16,})`), nil},
	{"an Anthropic key", "sk-ant-", regexp.MustCompile(before + `(sk-ant-[A-Za-z0-9_-]{20,})`), nil},
	{"an OpenRouter key", "sk-or-", regexp.MustCompile(before + `(sk-or-v1-[0-9a-f]{64})`), nil},
	{"an OpenAI key", "sk-", regexp.MustCompile(before + `(sk-(?:(?:proj|svcacct|admin|None)-[A-Za-z0-9_-]{20,}|[A-Za-z0-9]{32,}))`), nil},
	// Many services have such keys. The name of a style can look the same, and must not stop a push.
	{"a key", "sk-", regexp.MustCompile(before + `(sk-[A-Za-z0-9_-]{16,})`), onlyChat},
	{"a Google key", "AIza AQ. GOCSPX- ya29. 1//0", regexp.MustCompile(before + `(AIza[A-Za-z0-9_-]{30,}|AQ\.[A-Za-z0-9_-]{40,}|GOCSPX-[A-Za-z0-9_-]{20,}|ya29\.[A-Za-z0-9_-]{20,}|1//0[A-Za-z0-9_-]{40,})`), nil},
	{"an AWS key", "AKIA", regexp.MustCompile(before + `(AKIA[A-Z0-9]{16})`), nil},
	{"an AWS key", "", regexp.MustCompile(`(?i:aws_?secret_?(?:access_?)?key)["']?\s*[:=]+\s*["']?([A-Za-z0-9/+]{40})`), nil}, // in any case, so without a sign
	{"an AWS key", "ASIA", regexp.MustCompile(before + `(ASIA[A-Z0-9]{16})`), aName},
	{"a Slack token", "xox xapp- hooks.slack.com", regexp.MustCompile(before + `(xox[a-z][.-][A-Za-z0-9.-]{10,}|xapp-[0-9]-[A-Za-z0-9-]{10,})|hooks\.slack\.com/(?:services|workflows)/T[A-Za-z0-9]+/[A-Za-z0-9/]{10,}`), nil},
	{"a Fireworks key", "fw_", regexp.MustCompile(before + `(fw_[A-Za-z0-9]{20,})`), aName},
	{"an ElevenLabs key", "sk_", regexp.MustCompile(before + `(sk_[0-9a-f]{48})`), nil},
	{"a Stripe key", "sk_ rk_ whsec_", regexp.MustCompile(before + `(sk_live_[A-Za-z0-9]{10,}|[sr]k_(?:live|test)_[A-Za-z0-9]{16,}|whsec_[A-Za-z0-9+/]{20,})`), nil},
	{"a Tailscale key", "tskey-", regexp.MustCompile(before + `(tskey-(?:[A-Za-z0-9]+-)*[A-Za-z0-9]{16,})`), nil},
	{"an npm token", "npm_", regexp.MustCompile(before + `(npm_[A-Za-z0-9]{36})`), nil},
	// In the addresses of Telegram the word bot stands right in front of it.
	{"a Telegram bot token", ":AA", regexp.MustCompile(`(?:` + before + `|bot)([0-9]{8,10}:AA[A-Za-z0-9_-]{33})`), nil},
	{"a private mail address", "@", regexp.MustCompile(`(?i)(?:\\[nrt])?([\p{L}\p{N}._%+-]+@(?:` + mailHosts + `))\b`), func(value string, chat bool) bool {
		name, _, _ := strings.Cut(value, "@")
		return chat || isNobody(name)
	}},
	{"the home folder of a user", "/home/ /Users/", homes, func(value string, chat bool) bool { return chat || isNobody(value) }},
}

func onlyChat(_ string, chat bool) bool      { return !chat }
func onlyPublished(_ string, chat bool) bool { return chat }

// aName leaves names in code alone in a chat, such as fw_ and then words, or ASIAPACIFIC and more.
func aName(value string, chat bool) bool { return chat && !strings.ContainsAny(value, "0123456789") }

// mailHosts are where people have a mail address of their own, not one of a company or a project.
const mailHosts = `(?:gmail|googlemail|icloud|me|mac|msn|aol|ymail|rocketmail|fastmail|hey|zoho|mail|tutanota|tuta|qq|163|126)\.com|` +
	`(?:outlook|hotmail|live|yahoo|gmx|yandex)\.(?:com?\.[a-z]{2}|com|[a-z]{2}|net)|` +
	`(?:proton|pm)\.me|protonmail\.(?:com|ch)|(?:web|t-online|freenet|posteo|tutanota)\.de|mailbox\.org|fastmail\.fm|tuta\.io|mail\.ru`

const beforeHome = `(?:^|[^\p{L}\p{N}_.~})\]]|\\[nrt])`

// homes leaves out folders with the name home that are inside of others, as in app/src/home,
// but not where Fedora and Windows keep the homes for Linux.
var homes = regexp.MustCompile(beforeHome + `(?:/var|/mnt/[a-z])?/(?:home|Users)/([\p{L}\p{N}_][\p{L}\p{N}_.-]*)`)

// nobody are names in examples, and folders there that belong to no person.
var nobody = []string{"me", "you", "user", "username", "name", "yourname", "your-name", "someone", "example", "ann", "linuxbrew", "runner", "shared"}

func isNobody(name string) bool {
	return slices.Contains(nobody, strings.ToLower(strings.TrimRight(name, ".-_")))
}

// standIn is what examples have in place of a password: a word for it, dots, or what a program
// fills in, such as %s, $PASSWORD, ${PASSWORD}, {password} and <password>.
var standIn = regexp.MustCompile(`^(?:(?i:(?:your[-_]?)?(?:password|passwd|pass|pw|secret|token)|hunter2|changeme)|[.*xX…]+|%[a-z]|\$(?:[A-Z_]+|[a-z_]+)|[$#]?\{[^{}]*\}|<[^<>]*>|\[hidden\])$`)

// exampleHost is a name that is kept free for examples. Nobody can have a computer there.
var exampleHost = regexp.MustCompile(`(?i)^(?:.*\.)?(?:example(?:\.(?:com|net|org))?|test|invalid)$`)

// opensNothing says whether an address with a password is only an example.
func opensNothing(address string, chat bool) bool {
	_, login, _ := strings.Cut(address, "://")
	user, login, _ := strings.Cut(login, ":")
	password, host, _ := strings.Cut(login, "@")
	if end := strings.IndexAny(host, ",;\"'`<>()\\"); end >= 0 {
		host = host[:end]
	}
	host = strings.TrimRight(host, ".")
	switch {
	case standIn.MatchString(password), exampleHost.MatchString(host):
		return true
	case chat && strings.ContainsAny(password, "$<{*"): // a program fills in a part of it
		return true
	case host == "sha256": // the version of a container: docker://name:1.2@sha256:...
		return true
	}
	// A test setup on the same computer, such as app:app@localhost.
	return password == user && (host == "localhost" || host == "127.0.0.1" || host == "[::1]")
}
