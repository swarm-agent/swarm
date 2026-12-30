package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"swarm/client"
	"swarm/internal/run"
	"swarm/internal/terminal"
	"swarm/wire"
)

// tellTime is how long a terminal tries to tell how its command ended, while Swarm starts again.
const tellTime = time.Minute

// runGiven runs a command that an agent gave to the person, in this terminal, and tells the agent how it ended.
func runGiven(dir, id string, stay bool) (code int, err error) {
	c, ctx := client.New(dir), context.Background()
	if id == "" {
		return 0, given(ctx, c)
	}
	if !terminal.Is() {
		return 0, errors.New("this needs a terminal in which you can type, on Linux. Over ssh, use ssh -t")
	}
	if stay {
		defer func() {
			if err != nil {
				fmt.Fprintln(os.Stderr, "swarm:", clean(err.Error()))
				code, err = 1, nil
			}
			fmt.Print("\nPress Enter to close this. ")
			fmt.Scanln()
		}()
	}
	key, begun, no := rand.Text(), make(chan wire.Question, 1), make(chan error, 1)
	go func() { // Swarm sees by this connection that the terminal is there
		for may := false; ; time.Sleep(300 * time.Millisecond) {
			err := c.RunCommand(ctx, id, key, func(q wire.Question) {
				if !may {
					may = true
					begun <- q
				}
			})
			if !may {
				no <- err
				return
			}
		}
	}()
	var q wire.Question
	select {
	case q = <-begun:
	case err := <-no:
		var refused *client.Refused
		if !errors.As(err, &refused) {
			err = fmt.Errorf("Swarm does not answer in %s: %w", dir, err)
		}
		return 0, err
	}
	who := q.Way[0].Title
	if who == "" {
		who = q.Title
	}
	all, how, n := numbered(q.Run.Command)
	if n > 20 {
		how += " Its beginning is further up."
	}
	fmt.Printf("%s\n\n%s\n%s\n\n%s\n\n", indented(fmt.Sprintf("\"%s\" wants you to run this on %s: %s", short(who, 200), short(q.Place, 200), short(q.Text, 300)), ""), all, indented(how, "  "),
		indented("The AI also gets what is shown here, but nothing that you type at a hidden prompt.", ""))

	cmd := exec.Command("/proc/self/exe", "run-marked", "--dir", dir, "--", q.Run.Command)
	cmd.Env = run.Environ()
	cmd.Dir, _ = os.UserHomeDir()
	r, err := terminal.Run(cmd)
	out := wire.Ran{Key: key, State: wire.RunEnded, Code: r.Code, Output: r.Output}
	switch {
	case err != nil:
		out.State, out.Output = wire.RunKilled, "swarm: it did not run: "+err.Error()
	case r.Closed:
		out.State = wire.RunClosed
	case r.Signal != "":
		out.State, out.Output = wire.RunKilled, r.Output+"\n("+r.Signal+")"
	}
	code = max(r.Code, 0)
	if out.State != wire.RunEnded {
		code = 1
	}
	var told error
	for end := time.Now().Add(tellTime); ; time.Sleep(300 * time.Millisecond) {
		var refused *client.Refused
		if q, told = c.Ran(ctx, id, out); told == nil || errors.As(told, &refused) || time.Now().After(end) {
			break
		}
	}
	how = "It was ended."
	if out.State == wire.RunEnded {
		how = fmt.Sprintf("It ended with exit code %d.", r.Code)
	}
	switch {
	case err != nil:
		return 0, err
	case told != nil:
		return 0, fmt.Errorf("%s The AI was not told: %w", how, told)
	case q.Status == wire.QuestionWithdrawn:
		fmt.Printf("\n%s The AI had stopped waiting for it. It was told, and reads that when it goes on.\n", how)
	default:
		fmt.Printf("\n%s The AI was told.\n", how)
	}
	return code, nil
}

// given shows the commands that wait for the person.
func given(ctx context.Context, c *client.Client) error {
	list, _, err := c.Questions(ctx)
	if err != nil {
		return err
	}
	n := 0
	for _, q := range list {
		if q.Status == wire.QuestionOpen && q.Run != nil && q.Run.State == wire.RunWaits {
			n++
			all, how, rows := numbered(q.Run.Command)
			if rows > 1 {
				how += " Read all of it from line 1 on before you run it."
			}
			if rows > 20 {
				how += " If its beginning is out of reach: swarm run | less"
			}
			fmt.Printf("%s\n%s\n\n%s\n%s\n\n  swarm run %s\n  swarm refuse %[5]s\n\n", entry(q.ID+"  "+short(q.Title, 200), ""), indented(short(q.Text, 300), "  "), all, indented(how, "  "), q.ID)
		}
	}
	if n == 0 {
		return errors.New("no such command waits")
	}
	return nil
}

// runMarked becomes the command, with the mark of what agents run: they wrote it, so it must not speak as the person.
func runMarked(dir, line string) error {
	lock, err := os.Open(filepath.Join(dir, "lock"))
	if err != nil {
		return err
	}
	if err := run.Mark(lock); err != nil {
		return err
	}
	// Swarm itself has to see the mark, or nothing runs.
	var refused *client.Refused
	if _, _, err := client.New(dir).Questions(context.Background()); !errors.As(err, &refused) {
		return errors.New("Swarm could not tell this command from you, so it did not run")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		return err
	}
	return syscall.Exec(bash, []string{"bash", "-lc", line}, os.Environ())
}
