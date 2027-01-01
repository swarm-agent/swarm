// Command release says whether a release is safe to publish. From the top folder, on Ubuntu 24.04:
//
//	go run ./bench/release swarm-linux-x86_64.tar.gz [providers|chatgpt|claude|google|openai|openrouter|fireworks|elevenlabs|real-claude]...
//
// It takes the file that people will download, with its .sha256 beside it, builds neither of the programs in it, and runs
// every test in the list once, all at the same time. The code is 0 only if each of them ran and passed. Only then there
// is also a file beside the archive, with .tested behind its name: the first line is that of sha256sum for the archive,
// and then comes the name of each test. A new test is one more line in the list.
// With words behind it only the tests with these providers run, and "providers" is all of them. That never says that a release is safe.
// The word real-claude is a test of its own that neither of these runs: the real Claude Code of this computer, once a person has signed in for it: see claude.go.
// Each of these needs a key for its provider, such as SWARM_RELEASE_GOOGLE_KEY: see keys.go. Only those with a sign-in need none,
// as a stand-in plays it.
// On a fresh computer, "bash bench/release/ready.sh" puts all there that it needs.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type test struct {
	name     string
	run      func(*try, context.Context) error
	provider string // that it is about, if it is about one
}

var tests = []test{
	{"no keys and nothing private in the files", (*try).private, ""},
	{"the app works", (*try).works, ""},
	{"somebody new gets a change made with a real Google model", (*try).newcomer, "google"},
	{"somebody new gets a change made with a real OpenAI model", (*try).newcomer, "openai"},
	{"somebody new gets a change made with a real OpenRouter model", (*try).newcomer, "openrouter"},
	{"somebody new gets a change made with a real Fireworks model", (*try).newcomer, "fireworks"},
	{"somebody new signs in to a STAND-IN for ChatGPT, not the real one, and gets a change made", (*try).signsIn, "chatgpt"},
	{"somebody new signs in to a STAND-IN for Claude Code, not the real one, and gets a change made", (*try).signsIn, "claude"},
	{"the real ElevenLabs is connected, speaks and hears", (*try).voices, "elevenlabs"},
	{"install.sh installs it on a fresh Ubuntu 24.04", (*try).installs, ""},
	{"an update from the release before keeps everything", (*try).over, ""},
	{"after a newer one that does not start it comes back", (*try).back, ""},
	{"install.sh refuses broken downloads", (*try).declines, ""},
	{"an update refuses broken downloads", (*try).broken, ""},
	{"removing leaves the person's data", (*try).removes, ""},
}

// byName needs the sign-in of a person, which is only on their own computer. So it runs only if its word is there, and no other run speaks of it as passed.
var byName = test{"somebody new gets a change made with the REAL Claude Code, signed in before", (*try).realClaude, "real-claude"}

// chosen are the tests with these providers, or all tests without a word. It is nil if a word is not known.
func chosen(words []string) (list []test) {
	if len(words) == 0 {
		return tests
	}
	for _, w := range words {
		if w == byName.provider {
			continue
		}
		if !slices.ContainsFunc(tests, func(t test) bool { return t.provider != "" && (w == "providers" || w == t.provider) }) {
			return nil
		}
	}
	for _, t := range tests {
		if t.provider != "" && (slices.Contains(words, "providers") || slices.Contains(words, t.provider)) {
			list = append(list, t)
		}
	}
	if slices.Contains(words, byName.provider) {
		list = append(list, byName)
	}
	return
}

// notRun is why a test could say nothing about the release. Any other error is something wrong with it.
type notRun struct{ error }

func unknown(f string, a ...any) error { return notRun{fmt.Errorf(f, a...)} }

func main() {
	takeKeys()
	var tests []test
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		tests = chosen(os.Args[2:])
	}
	if tests == nil {
		fmt.Fprintln(os.Stderr, "usage: go run ./bench/release swarm-linux-x86_64.tar.gz [providers|chatgpt|claude|google|openai|openrouter|fireworks|elevenlabs|real-claude]...")
		os.Exit(2)
	}
	some := len(os.Args) > 2
	file := os.Args[1]
	tested := file + ".tested"
	if err := os.RemoveAll(file + pictures); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Remove(tested); err != nil && !errors.Is(err, fs.ErrNotExist) { // one from before says nothing about this run
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, stop := interrupted()
	defer stop()
	r, err := unpack(file)
	if err == nil {
		fmt.Printf("%s\nsha256 %s\n", file, r.sum)
		err = here()
	}
	said := make([]string, len(tests))
	passed := make([]bool, len(tests))
	if err == nil {
		fmt.Printf("\nTests: %d, all at the same time. What one of them says comes when it has ended. Folders that it names are gone by then.\n", len(tests))
	}
	var all sync.WaitGroup
	var mu sync.Mutex // what one test says stays together
	for i, t := range tests {
		all.Go(func() {
			began, why, out := time.Now(), err, ""
			if why == nil {
				out, why = r.try(ctx, t)
				out = hidden(out)
			}
			if ctx.Err() != nil {
				why = unknown("it was interrupted")
			}
			mu.Lock()
			defer mu.Unlock()
			word := "PASSED"
			switch {
			case why == nil:
				passed[i] = true
			case errors.As(why, new(notRun)):
				word = "NOT RUN"
			default:
				word = "FAILED"
			}
			said[i] = fmt.Sprintf("%-8s %s, %.0f s", word, t.name, time.Since(began).Seconds())
			if err == nil {
				fmt.Printf("\n%s:\n%s%s\n", t.name, out, said[i])
			}
			if why != nil {
				said[i] += "\n         " + strings.ReplaceAll(hidden(why.Error()), "\n", "\n         ")
			}
		})
	}
	all.Wait()
	if r != nil {
		clean(r.dir)
	}
	fmt.Println("\n" + strings.Join(said, "\n"))
	if !some {
		fmt.Printf("\nNOT PART OF THIS RUN: %s. Its word is %s\n", byName.name, byName.provider)
	}
	names := []string{}
	for i, t := range tests {
		if passed[i] {
			names = append(names, t.name)
		}
	}
	if some {
		fmt.Printf("\n%d of the %d chosen tests passed. This run left other tests out, so it does not say whether the release is safe\n", len(names), len(tests))
		if len(names) < len(tests) {
			os.Exit(1)
		}
		return
	}
	if len(names) < len(tests) {
		fmt.Printf("\nDO NOT PUBLISH: only %d of %d tests passed\n", len(names), len(tests))
		os.Exit(1)
	}
	if err := note(tested, fmt.Sprintf("%s  %s\n%s\n", r.sum, filepath.Base(file), strings.Join(names, "\n"))); err != nil {
		fmt.Printf("\nDO NOT PUBLISH: all tests passed, but that cannot be noted: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("\nSAFE TO PUBLISH, as far as these %d tests can tell\n", len(names))
}

// note writes a file that is either whole or not there.
func note(file, text string) error {
	err := os.WriteFile(file+".new", []byte(text), 0o644)
	if err == nil {
		err = os.Rename(file+".new", file)
	}
	if err != nil {
		os.Remove(file + ".new")
	}
	return err
}

// interrupted is over when somebody ends this program, or the "go run" that started it, which does not pass that on.
func interrupted() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	ctx, cancel := context.WithCancel(ctx)
	parent := os.Getppid()
	go func() {
		for range time.Tick(200 * time.Millisecond) {
			if os.Getppid() != parent {
				cancel()
				return
			}
		}
	}()
	return ctx, func() { cancel(); stop() }
}

// here says whether this computer is the one that the release is for. What works on another one proves nothing.
func here() error {
	b, err := os.ReadFile("/etc/os-release")
	if text := "\n" + string(b); err != nil || !strings.Contains(text, "\nID=ubuntu\n") || !strings.Contains(text, "\nVERSION_ID=\"24.04\"\n") {
		return unknown("this computer does not have Ubuntu 24.04")
	}
	return nil
}
