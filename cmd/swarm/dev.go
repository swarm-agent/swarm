package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// devMode turns dev mode on or off, or says how it is.
func devMode(dir, want string) error {
	c, ctx := client.New(dir), context.Background()
	if _, err := c.Status(ctx); err != nil {
		return fmt.Errorf("Swarm is not running in %s", dir)
	}
	switch want {
	case "on", "off":
		var list []struct {
			Key   string
			Value any
		}
		if err := c.Settings(ctx, &list); err != nil {
			return err
		}
		set := map[string]any{} // it can have a folder and an address, which stay
		for _, s := range list {
			if v, ok := s.Value.(map[string]any); ok && s.Key == wire.DevMode {
				set = v
			}
		}
		set["on"] = want == "on"
		if err := c.Set(ctx, wire.DevMode, set); err != nil {
			return err
		}
	case "":
	default:
		return fmt.Errorf("dev mode is on or off, not %q", want)
	}
	// The first look takes a moment.
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		s, err := c.Status(ctx)
		if err != nil {
			return err
		}
		settled := s.Dev.State != "" && s.Dev.State != wire.DevLooks
		if want == "off" {
			settled = !s.Dev.On
		} else if want == "" {
			settled = settled || !s.Dev.On
		}
		if settled || time.Now().After(end) {
			fmt.Println(commit(s))
			fmt.Println(devState(s))
			return nil
		}
	}
}

func commit(s wire.Status) string {
	switch {
	case s.Commit == "":
		return "It does not know which commit it was built from."
	case s.Changed:
		return "Commit " + commitName(s.Commit) + " runs, with changes that were in no commit."
	}
	return "Commit " + commitName(s.Commit) + " runs."
}

func commitName(commit string) string { return commit[:min(len(commit), 9)] }

func devState(s wire.Status) string {
	d := s.Dev
	if !d.On {
		return "Dev mode is off."
	}
	text := "Dev mode is on: "
	why := strings.TrimSuffix(d.Why, ".")
	switch d.State {
	case wire.DevNewest:
		text += "nothing newer is in dev."
		if why != "" {
			text = "Dev mode is on: nothing newer is known. " + why + "."
		}
	case wire.DevWaits:
		text += fmt.Sprintf("the newer commit %s waits, because %s.", commitName(d.Newer), why)
	case wire.DevBuilds:
		text += fmt.Sprintf("the newer commit %s is being built and tried.", commitName(d.Newer))
	case wire.DevRestarts:
		text += fmt.Sprintf("commit %s takes over now.", commitName(d.Newer))
	case wire.DevFailed:
		text += fmt.Sprintf("the newest commit %s was not taken, and is not tried again.", commitName(d.Newer))
	case wire.DevStuck:
		text += "it cannot go on: " + why + "."
	default:
		text += "it looks for a newer commit."
	}
	if f := d.Failed; f != nil {
		text += fmt.Sprintf("\nCommit %s was not taken on %s: %s", commitName(f.Commit), time.UnixMilli(f.At).Format("2006-01-02 15:04"), f.Why)
	}
	return text
}
