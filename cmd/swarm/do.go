package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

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
	return show(ctx, c, dir, session, before.Messages, seq)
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
func show(ctx context.Context, c *client.Client, dir, id string, n int, seq int64) error {
	done := errors.New("done")
	var last wire.Session
	var asked wire.Ask
	for {
		err := c.Follow(ctx, seq, "none", func(f wire.Frame, at int64) error {
			ended := false
			for _, e := range f.Events {
				switch {
				case e.Session != nil && e.Session.ID == id:
					last, ended = *e.Session, e.Session.Status != wire.Running
					if last.Asks != nil && *last.Asks != asked {
						a, text, err := present(ctx, c, dir, last)
						if err != nil {
							return err
						}
						if a != nil && *a != asked {
							asked = *a
							fmt.Printf("\n%s\n\n%s", indented("It waits for you, because this command is risky: "+short(a.Why, 300), "  "), text)
						}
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
		fmt.Printf("its work is on the branch %s\n", clean(last.Branch))
	}
	if last.Error != "" {
		return errors.New(last.Error)
	}
	return nil
}

// answer says yes or no to the command that an agent waits with. A yes needs the code that stands below the command where it was
// shown, and counts only for that one. Otherwise it allows nothing and shows what waits now. A no counts for what waits, with
// "all" of every agent. Without an ID it only shows what waits.
func answer(dir, id, code string, allow bool) error {
	ctx := context.Background()
	c := client.New(dir)
	if strings.HasPrefix(id, "q") && !allow { // what swarm run would run
		_, err := c.AnswerQuestion(ctx, id, wire.NewAnswer{Choice: 2})
		return err
	}
	var not error // why nothing was allowed
	if allow && id != "" {
		not = errors.New("nothing was allowed. To allow a command, type the line below it, with its code")
		if code != "" {
			err := c.AllowShown(ctx, id, code)
			var refused *client.Refused
			if err == nil || !errors.As(err, &refused) {
				return err
			}
			not = fmt.Errorf("nothing was allowed: %w", err)
		}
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
		if id != "" && !allow {
			if _, err := c.Answer(ctx, s.ID, s.Asks.Call, false); err != nil {
				return err
			}
			n++
			continue
		}
		a, text, err := present(ctx, c, dir, s)
		if err != nil {
			return err
		}
		if a == nil {
			continue
		}
		n++
		fmt.Printf("%s\n%s\n\n%s\n", indented(s.ID+"  "+short(s.Title, 200), ""), indented("It is risky: "+short(a.Why, 300), "  "), text)
	}
	if n == 0 {
		return errors.New("no such command waits")
	}
	return not
}

func print1(m wire.Message) {
	switch m.Role {
	case wire.Update:
		fmt.Printf("\n%s\n", indented("* "+short(m.Text, 160), "  "))
	case wire.Companion:
		fmt.Printf("\n%s\n", indented("The companion: "+short(m.Text, 300), "  "))
	case "assistant":
		if t := strings.TrimSpace(m.Text); t != "" {
			fmt.Printf("\n%s\n", clean(t))
		}
		for _, k := range m.Calls {
			fmt.Println(indented("> "+k.Name+" "+short(string(k.Input), 160), "  "))
		}
	case "tools":
		for _, k := range m.Calls {
			if k.Failed {
				fmt.Println(indented(k.Name+" failed: "+short(m.Text, 300), "    "))
			}
		}
	}
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
