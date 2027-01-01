package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// update looks for a newer release and goes over to it, for a computer without the app.
func update(dir string) error {
	c, ctx := client.New(dir), context.Background()
	s, err := c.Status(ctx)
	if err != nil {
		return fmt.Errorf("Swarm is not running in %s. Start it first: it updates itself", dir)
	}
	if err := c.Update(ctx, ""); err != nil {
		return err
	}
	said := ""
	say := func(text string) {
		if text != said {
			fmt.Println(text)
			said = text
		}
	}
	var r wire.Release
	for {
		if s, err = c.Status(ctx); err != nil {
			return err
		}
		if s.Release == nil {
			return errors.New("dev mode was turned on meanwhile")
		}
		if r = *s.Release; r.State != wire.DevLooks && r.State != wire.ReleaseLoads {
			break
		}
		say(releaseState(r))
		time.Sleep(200 * time.Millisecond)
	}
	if r.State != wire.ReleaseReady && r.State != wire.DevFailed {
		fmt.Println(releaseState(r))
		if r.State == wire.DevStuck || r.Why != "" {
			return errors.New("nothing has changed")
		}
		return nil
	}
	to, began := r.Newer, time.Now().UnixMilli()
	if err := c.Update(ctx, to); err != nil {
		return err
	}
	fmt.Printf("Swarm goes over from %s to %s. Agents go on afterwards where they were.\n", r.Runs, to)
	// While one takes the place of the other, nobody answers. Ending the old one can take long.
	for end := time.Now().Add(15 * time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		s, err := c.Status(ctx)
		if err != nil || s.Release == nil || s.Release.State == wire.DevRestarts || s.Release.State == wire.ReleaseLoads {
			continue
		}
		r := *s.Release
		if r.Runs == to {
			fmt.Printf("Swarm %s runs.\n", to)
			return nil
		}
		if r.Failed != nil && r.Failed.Commit == to && r.Failed.At >= began {
			return fmt.Errorf("Swarm %s was not taken, and %s runs on: %s", to, r.Runs, r.Failed.Why)
		}
		if r.Why != "" {
			return fmt.Errorf("Swarm %s runs on: %s", r.Runs, r.Why)
		}
	}
	return errors.New("Swarm does not answer. Look at its log, and start it again")
}

func releaseState(r wire.Release) string {
	text, why := "Swarm "+r.Runs+" was installed ready-built. ", strings.TrimSuffix(r.Why, ".")
	switch r.State {
	case wire.DevNewest:
		if text += "There is no newer release."; why != "" {
			text = "Swarm " + r.Runs + " was installed ready-built. Whether there is a newer release is not known: " + why + "."
		}
	case wire.ReleaseLoads:
		text += "Swarm " + r.Newer + " is being loaded and tried."
	case wire.ReleaseReady:
		if text += "Swarm " + r.Newer + " is ready: \"swarm update\" goes over to it."; why != "" {
			text += " The last try did not work: " + why + "."
		}
	case wire.DevRestarts:
		text += "Swarm " + r.Newer + " takes over now."
	case wire.DevFailed:
		text += "Swarm " + r.Newer + " is there, but did not work here. \"swarm update\" tries it again."
	case wire.DevStuck:
		text += "Swarm " + r.Newer + " is there, but cannot be taken: " + why + "."
	default:
		text += "It looks for a newer release."
	}
	if f := r.Failed; f != nil {
		text += fmt.Sprintf("\nSwarm %s was not taken on %s: %s", f.Commit, time.UnixMilli(f.At).Format("2006-01-02 15:04"), f.Why)
	}
	return text
}
