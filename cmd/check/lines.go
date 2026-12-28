package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// before is what can stand in front of a value, so that it is not the end of a longer word. In
// code that can be the n of a \n.
const before = `(?:^|[^\p{L}\p{N}]|\\[nrt])`

// secret is a kind of value that must not be published.
type secret struct {
	what    string
	is      *regexp.Regexp                 // its group, if one matches, is the value
	example func(value, match string) bool // says whether it is only a stand-in; may be nil
}

var secrets = []secret{
	{"a private key", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|PuTTY-User-Key-File-[0-9]`), nil},
	{"a GitHub token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{30,}|github_pat_[A-Za-z0-9_]{30,}`), nil},
	{"an Anthropic key", regexp.MustCompile(before + `(sk-ant-[A-Za-z0-9_-]{20,})`), nil},
	{"an OpenAI key", regexp.MustCompile(before + `(sk-(?:(?:proj|svcacct|admin|None)-[A-Za-z0-9_-]{20,}|[A-Za-z0-9]{32,}))`), nil},
	{"a Google key", regexp.MustCompile(before + `(AIza[A-Za-z0-9_-]{35}|AQ\.[A-Za-z0-9_-]{40,}|GOCSPX-[A-Za-z0-9_-]{20,}|ya29\.[A-Za-z0-9_-]{20,}|1//0[A-Za-z0-9_-]{40,})`), nil},
	{"an AWS key", regexp.MustCompile(before + `(A[KS]IA[A-Z0-9]{16})|(?i:aws_?secret_?(?:access_?)?key)["']?\s*[:=]+\s*["']?([A-Za-z0-9/+]{40})`), nil},
	{"a Slack token", regexp.MustCompile(before + `(xox[a-z][.-][A-Za-z0-9.-]{10,}|xapp-[0-9]-[A-Za-z0-9-]{10,})|hooks\.slack\.com/(?:services|workflows)/T[A-Za-z0-9]+/[A-Za-z0-9/]{10,}`), nil},
	{"an OpenRouter key", regexp.MustCompile(before + `(sk-or-v1-[0-9a-f]{64})`), nil},
	{"a Fireworks key", regexp.MustCompile(before + `(fw_[A-Za-z0-9]{20,})`), nil},
	{"an ElevenLabs key", regexp.MustCompile(before + `(sk_[0-9a-f]{48})`), nil},
	{"a Stripe key", regexp.MustCompile(before + `([sr]k_(?:live|test)_[A-Za-z0-9]{16,}|whsec_[A-Za-z0-9+/]{20,})`), nil},
	{"a Tailscale key", regexp.MustCompile(before + `(tskey-(?:[A-Za-z0-9]+-)*[A-Za-z0-9]{16,})`), nil},
	{"an npm token", regexp.MustCompile(before + `(npm_[A-Za-z0-9]{36})`), nil},
	// In the addresses of Telegram the word bot stands right in front of it.
	{"a Telegram bot token", regexp.MustCompile(`(?:` + before + `|bot)([0-9]{8,10}:AA[A-Za-z0-9_-]{33})`), nil},
	{"a password in an address", regexp.MustCompile("[A-Za-z][A-Za-z0-9+.-]*://[^\\s/:@\"`]*:([^\\s/@\"`]+)@(?:\\[[^\\]\\s]*\\]|[^\\s/:?#,;\"'`<>()\\\\]*)"), opensNothing},
	{"a private mail address", regexp.MustCompile(`(?i)(?:\\[nrt])?([\p{L}\p{N}._%+-]+@(?:` + mailHosts + `))\b`), func(value, _ string) bool {
		name, _, _ := strings.Cut(value, "@")
		return isNobody(name)
	}},
	{"the name of a tailnet", regexp.MustCompile(before + `(tail[0-9a-f]{6}\.ts\.net)`), nil},
	{"the home folder of a user", homes, func(value, _ string) bool { return isNobody(value) }},
}

// mailHosts are where people have a mail address of their own, not one of a company or a project.
const mailHosts = `(?:gmail|googlemail|icloud|me|mac|msn|aol|ymail|rocketmail|fastmail|hey|zoho|mail|tutanota|tuta|qq|163|126)\.com|` +
	`(?:outlook|hotmail|live|yahoo|gmx|yandex)\.(?:com?\.[a-z]{2}|com|[a-z]{2}|net)|` +
	`(?:proton|pm)\.me|protonmail\.(?:com|ch)|(?:web|t-online|freenet|posteo|tutanota)\.de|mailbox\.org|fastmail\.fm|tuta\.io|mail\.ru`

// homes leaves out folders with the name home that are inside of others, as in app/src/home,
// but not where Fedora and Windows keep the homes for Linux.
var homes = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.~})\]]|\\[nrt])(?:/var|/mnt/[a-z])?/(?:home|Users)/([\p{L}\p{N}_][\p{L}\p{N}_.-]*)`)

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
func opensNothing(password, address string) bool {
	_, login, _ := strings.Cut(address, "://")
	user, _, _ := strings.Cut(login, ":")
	host := strings.TrimRight(login[len(user)+1+len(password)+1:], ".")
	switch {
	case standIn.MatchString(password), exampleHost.MatchString(host):
		return true
	case host == "sha256": // the version of a container: docker://name:1.2@sha256:...
		return true
	}
	// A test setup on the same computer, such as app:app@localhost.
	return password == user && (host == "localhost" || host == "127.0.0.1" || host == "[::1]")
}

// hide finds what must not be published in a text, and gives the text without it.
func hide(text string) (found []string, rest string) {
	for _, s := range secrets {
		var b strings.Builder
		end := 0
		for _, m := range s.is.FindAllStringSubmatchIndex(text, -1) {
			from, to := m[0], m[1]
			for i := 2; i < len(m); i += 2 {
				if m[i] >= 0 {
					from, to = m[i], m[i+1]
				}
			}
			if s.example != nil && s.example(text[from:to], text[m[0]:m[1]]) {
				continue
			}
			b.WriteString(text[end:from] + "[hidden]")
			end = to
			if !slices.Contains(found, s.what) {
				found = append(found, s.what)
			}
		}
		text = b.String() + text[end:]
	}
	return found, text
}

// lines says whether the new lines can be published. It looks at every new commit, because all
// of them are pushed, also what a later one removes. It never shows a value.
func (c *check) lines(ctx context.Context) (bool, error) {
	commits, merges := []string{c.commit}, "first-parent"
	if up, err := git(ctx, c.repo, "rev-parse", "--verify", "--quiet", "@{upstream}^{commit}"); err == nil {
		list, err := git(ctx, c.repo, "rev-list", "--reverse", up+".."+c.commit)
		if err != nil {
			return false, err
		}
		// What a merge brings in is in commits of its own. Only what it changes itself is new.
		commits, merges = strings.Fields(list), "combined"
		say("new lines: those of the commits that the upstream does not have, %d", len(commits))
	} else {
		say("new lines: those of this commit, because this folder has no upstream")
	}
	var bad []string
	for _, id := range commits {
		look := func(text, place string, line int) {
			found, _ := hide(text)
			for _, what := range found {
				bad = append(bad, fmt.Sprintf("%s in %s, line %d, in commit %.12s", what, place, line, id))
			}
		}
		message, err := git(ctx, c.repo, "log", "-1", "--no-show-signature", "--format=%B", id)
		if err != nil {
			return false, err
		}
		for i, l := range strings.Split(message, "\n") {
			look(l, "the message", i+1)
		}
		diff, err := git(ctx, c.repo, "-c", "core.quotePath=false", "diff-tree", "-r", "--root", "--no-commit-id", "--patch", "--unified=0", "--text", "--find-renames",
			"--diff-merges="+merges, "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", id)
		if err != nil {
			return false, err
		}
		added(diff, look)
	}
	const most = 20
	for _, b := range bad[:min(most, len(bad))] {
		c.wrong("%s", b)
	}
	if len(bad) > most {
		c.wrong("and %d more like these", len(bad)-most)
	}
	if len(bad) > 0 {
		c.wrong("nothing was built because of that. Every new commit is published, so it does not help to remove a value in a later one: change the commit that adds it")
	}
	return len(bad) == 0, nil
}

// added goes through the lines that a diff of Git adds. In that of a merge every line has a
// sign for each parent, and is new if no parent has it.
func added(diff string, look func(text, place string, line int)) {
	file, parents, at := "", 0, 0 // no parents: not yet at the lines of the file
	for l := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "diff "):
			parents = 0
		case strings.HasPrefix(l, "@@"):
			parents = len(l) - len(strings.TrimLeft(l, "@")) - 1
			_, to, _ := strings.Cut(l, " +")
			at, _ = strconv.Atoi(to[:max(0, strings.IndexAny(to, ", "))])
		case parents == 0:
			if name, ok := strings.CutPrefix(l, "+++ "); ok {
				_, file = hide(strings.TrimPrefix(strings.TrimRight(name, "\t"), "b/"))
			}
		case len(l) < parents || l[0] == '\\' || strings.Contains(l[:parents], "-"):
		default:
			if l[:parents] == strings.Repeat("+", parents) {
				look(l[parents:], file, at)
			}
			at++
		}
	}
}
