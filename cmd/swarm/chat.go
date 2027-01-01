package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// chat talks to the Orchestrator. With a message it waits for the answer and ends.
// Without one it is a conversation, where news about tasks also shows up.
func chat(dir, model, effort, session, text string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c := client.New(dir)
	if _, err := c.Status(ctx); err != nil {
		return fmt.Errorf("Swarm is not running in %s. Start it with: swarm daemon", dir)
	}
	if session == "" {
		title, _, _ := strings.Cut(text, "\n")
		if title == "" {
			title = "Chat of " + time.Now().Format("2 January, 15:04")
		}
		if r := []rune(title); len(r) > 60 {
			title = string(r[:60])
		}
		s, err := c.Create(ctx, wire.NewSession{Kind: wire.Chat, Title: title, Model: model, Effort: effort})
		if err != nil {
			return fmt.Errorf("%w. Name a model with --model. %s", err, known(ctx, c))
		}
		session = s.ID
	}
	now, err := c.Session(ctx, session)
	if err != nil {
		return err
	}
	_, seq, err := c.Sessions(ctx, 1)
	if err != nil {
		return err
	}
	if text != "" {
		if _, err := c.Send(ctx, session, "", text); err != nil {
			return err
		}
		return show(ctx, c, dir, session, now.Messages, seq)
	}
	fmt.Printf("chat %s. Ctrl+D ends this window; the work goes on.\n\n> ", session)
	go watch(ctx, c, session, now.Messages, seq)
	lines := make(chan string)
	go func() {
		defer close(lines)
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(nil, 1<<20)
		for in.Scan() {
			lines <- in.Text()
		}
	}()
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return nil
			}
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			if _, err := c.Send(ctx, session, "", l); err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

// watch prints everything new in a chat until the window closes.
func watch(ctx context.Context, c *client.Client, id string, n int, seq int64) {
	for ctx.Err() == nil {
		c.Follow(ctx, seq, "none", func(f wire.Frame, at int64) error {
			for _, e := range f.Events {
				switch {
				case e.Message != nil && e.Message.Session == id && e.Message.N > n:
					list, err := c.Messages(ctx, id, e.Message.N-1, 1)
					if err != nil {
						return err
					}
					n = e.Message.N
					for _, m := range list {
						print1(m)
					}
				case e.Session != nil && e.Session.ID == id && e.Session.Status != wire.Running:
					if e.Session.Error != "" {
						fmt.Printf("\n(%s)\n", clean(e.Session.Error))
					}
					fmt.Print("\n> ")
				}
			}
			seq = at
			return nil
		})
		time.Sleep(200 * time.Millisecond)
	}
}
