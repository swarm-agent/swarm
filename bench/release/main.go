// Command release says whether a release is safe to publish. From the top folder, on Ubuntu 24.04:
//
//	go run ./bench/release swarm-linux-x86_64.tar.gz
//
// It takes the file that people will download, with its .sha256 beside it, builds neither of the programs in it, and runs
// every test in the list once. The code is 0 only if each of them ran and passed. A new test is one more line in the list.
// On a fresh computer, "bash bench/release/ready.sh" puts all there that it needs.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var tests = []struct {
	name string
	run  func(*release, context.Context) error
}{
	{"no keys and nothing private in the files", (*release).private},
	{"the app works", (*release).works},
	{"install.sh installs it on a fresh Ubuntu 24.04", (*release).installs},
	{"an update from the release before keeps everything", (*release).over},
	{"after a newer one that does not start it comes back", (*release).back},
	{"install.sh refuses broken downloads", (*release).declines},
	{"an update refuses broken downloads", (*release).broken},
	{"removing leaves the person's data", (*release).removes},
}

// notRun is why a test could say nothing about the release. Any other error is something wrong with it.
type notRun struct{ error }

func unknown(f string, a ...any) error { return notRun{fmt.Errorf(f, a...)} }

func main() {
	if len(os.Args) != 2 || strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintln(os.Stderr, "usage: go run ./bench/release swarm-linux-x86_64.tar.gz")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	r, err := unpack(os.Args[1])
	if err == nil {
		fmt.Printf("%s\nsha256 %s\n", os.Args[1], r.sum)
		err = here()
	}
	passed := 0
	var said []string
	for _, t := range tests {
		began, why := time.Now(), err
		if why == nil && ctx.Err() == nil {
			fmt.Printf("\n%s:\n", t.name)
			why = t.run(r, ctx)
		}
		if ctx.Err() != nil {
			why = unknown("it was interrupted")
		}
		word := "PASSED"
		switch {
		case why == nil:
			passed++
		case errors.As(why, new(notRun)):
			word = "NOT RUN"
		default:
			word = "FAILED"
		}
		line := fmt.Sprintf("%-8s %s, %.0f s", word, t.name, time.Since(began).Seconds())
		if why != nil {
			line += "\n         " + strings.ReplaceAll(why.Error(), "\n", "\n         ")
		}
		said = append(said, line)
	}
	if r != nil {
		os.RemoveAll(r.dir)
	}
	fmt.Println("\n" + strings.Join(said, "\n"))
	if passed < len(tests) {
		fmt.Printf("\nDO NOT PUBLISH: only %d of %d tests passed\n", passed, len(tests))
		os.Exit(1)
	}
	fmt.Printf("\nSAFE TO PUBLISH, as far as these %d tests can tell\n", passed)
}

// here says whether this computer is the one that the release is for. What works on another one proves nothing.
func here() error {
	b, err := os.ReadFile("/etc/os-release")
	if text := "\n" + string(b); err != nil || !strings.Contains(text, "\nID=ubuntu\n") || !strings.Contains(text, "\nVERSION_ID=\"24.04\"\n") {
		return unknown("this computer does not have Ubuntu 24.04")
	}
	return nil
}
