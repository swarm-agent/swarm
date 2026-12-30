package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"
	"unicode"

	"swarm/client"
	"swarm/wire"
)

// do gives an agent a task in the folder the person is in, and shows what it
// does. With a session, it is a message to the agent that worked there before.
func do(dir, model, effort, session, text string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if strings.TrimSpace(text) == "" {
		return errors.New("say what to do, such as: swarm do \"fix the failing test\"")
	}
	c := client.New(dir)
	if _, err := c.Status(ctx); err != nil {
		return fmt.Errorf("Swarm is not running in %s. Start it with: swarm daemon", dir)
	}
	if session == "" {
		here, err := os.Getwd()
		if err != nil {
			return err
		}
		title, _, _ := strings.Cut(text, "\n")
		if r := []rune(title); len(r) > 60 {
			title = string(r[:60])
		}
		s, err := c.Create(ctx, wire.NewSession{Title: title, Model: model, Effort: effort, Repo: here})
		if err != nil {
			return fmt.Errorf("%w. Or name a model with --model. %s", err, known(ctx, c))
		}
		session = s.ID
	}
	before, err := c.Session(ctx, session)
	if err != nil {
		return err
	}
	_, seq, err := c.Sessions(ctx, 1)
	if err != nil {
		return err
	}
	if _, err := c.Send(ctx, session, "", text); err != nil {
		return err
	}
	return show(ctx, c, session, before.Messages, seq)
}

func known(ctx context.Context, c *client.Client) string {
	all, _ := c.Providers(ctx)
	var ids []string
	for _, p := range all {
		for _, m := range p.Models {
			ids = append(ids, m.ID)
		}
		if p.Problem != "" {
			ids = append(ids, "("+p.Problem+")")
		}
	}
	return "There are: " + strings.Join(ids, ", ")
}

// show prints what an agent writes and does until it is done. Closing it changes
// nothing for the agent.
func show(ctx context.Context, c *client.Client, id string, n int, seq int64) error {
	done := errors.New("done")
	var last wire.Session
	asked := ""
	for {
		err := c.Follow(ctx, seq, "none", func(f wire.Frame, at int64) error {
			ended := false
			for _, e := range f.Events {
				switch {
				case e.Session != nil && e.Session.ID == id:
					last, ended = *e.Session, e.Session.Status != wire.Running
					if a := last.Asks; a != nil && a.Call != asked {
						asked = a.Call
						fmt.Printf("\n  It waits for you, because this command is risky: %s\n    %s\n  swarm allow %s\n  swarm refuse %[3]s\n", a.Why, whole(a.Command, "    "), id)
					}
				case e.Message != nil && e.Message.Session == id && e.Message.N > n:
					list, err := c.Messages(ctx, id, e.Message.N-1, 1)
					if err != nil {
						return err
					}
					n = e.Message.N
					for _, m := range list {
						print1(m)
					}
				}
			}
			seq = at
			if ended {
				return done
			}
			return nil
		})
		if ctx.Err() != nil {
			fmt.Printf("\nThe agent goes on. Its session is %s\n", id)
			return nil
		}
		if err == done {
			break
		}
		time.Sleep(200 * time.Millisecond) // Swarm restarts, or was too quick for this window
	}
	fmt.Printf("\nsession %s: %s\n", id, last.Status)
	if all, _, err := c.Totals(ctx, wire.UsageQuery{Session: id}); err == nil && len(all) == 1 {
		fmt.Println("so far: " + spent(all[0]))
	}
	if last.Branch != "" {
		fmt.Printf("its work is on the branch %s\n", last.Branch)
	}
	if last.Error != "" {
		return errors.New(last.Error)
	}
	return nil
}

// answer says yes or no to the command that an agent waits with. With "all" it says it
// to every agent that waits. Without an ID it only shows what waits.
func answer(dir, id string, allow bool) error {
	ctx := context.Background()
	c := client.New(dir)
	if strings.HasPrefix(id, "q") && !allow { // what swarm run would run
		_, err := c.AnswerQuestion(ctx, id, wire.NewAnswer{Choice: 2})
		return err
	}
	list, _, err := c.Sessions(ctx, 1000)
	if err != nil {
		return err
	}
	if o, err := c.Companion(ctx); err == nil { // an older Swarm has none
		list = append(list, o.Session)
	}
	n := 0
	for _, s := range list {
		if s.Asks == nil || id != "" && id != "all" && s.ID != id {
			continue
		}
		n++
		if id != "" {
			if _, err := c.Answer(ctx, s.ID, s.Asks.Call, allow); err != nil {
				return err
			}
			continue
		}
		fmt.Printf("%s  %s\n  %s:\n    %s\n", s.ID, s.Title, s.Asks.Why, whole(s.Asks.Command, "    "))
	}
	if n == 0 {
		return errors.New("no such command waits")
	}
	return nil
}

func print1(m wire.Message) {
	switch m.Role {
	case wire.Update:
		fmt.Printf("\n  * %s\n", short(m.Text, 160))
	case wire.Companion:
		fmt.Printf("\n  The companion: %s\n", short(m.Text, 300))
	case "assistant":
		if t := strings.TrimSpace(m.Text); t != "" {
			fmt.Printf("\n%s\n", t)
		}
		for _, k := range m.Calls {
			fmt.Printf("  > %s %s\n", k.Name, short(string(k.Input), 160))
		}
	case "tools":
		for _, k := range m.Calls {
			if k.Failed {
				fmt.Printf("    %s failed: %s\n", k.Name, short(m.Text, 300))
			}
		}
	}
}

// whole is all of a command, with its line breaks, each line after the first behind so much room. What nobody could see
// in it is written out as in the app: see visible in app/src/given.rs.
func whole(command, room string) string {
	lines := strings.Split(strings.Trim(command, "\n"), "\n")
	for i, line := range lines {
		text := strings.TrimRight(line, " ")
		var b strings.Builder
		for _, r := range text {
			switch {
			case r == '\t':
				b.WriteString("<tab>")
			case !unicode.IsPrint(r), unicode.In(r, unicode.Mn, unicode.Me), strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r):
				fmt.Fprintf(&b, "<U+%04X>", r)
			default:
				b.WriteRune(r)
			}
		}
		lines[i] = b.String() + strings.Repeat("·", len(line)-len(text))
	}
	return strings.Join(lines, "\n"+room)
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
