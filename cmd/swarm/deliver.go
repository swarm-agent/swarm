package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"swarm/client"
	"swarm/wire"
)

// deliverWork turns delivering on or off for a project, or says how it is.
func deliverWork(dir string, args []string) error {
	// The word can stand before the options and after them.
	f := flag.NewFlagSet("swarm deliver", flag.ExitOnError)
	f.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	f.StringVar(&dir, "dir", dir, "")
	project := f.String("project", "", "")
	var in wire.DeliveryChange
	for name, to := range map[string]**string{"check": &in.Check, "remote": &in.Remote, "branch": &in.Branch, "key": &in.Key, "folder": &in.Folder, "from": &in.From} {
		f.Func(name, "", func(s string) error { *to = &s; return nil })
	}
	minutes := f.Int("minutes", -1, "")
	f.Parse(args)
	want := f.Arg(0)
	if f.NArg() > 0 {
		f.Parse(f.Args()[1:])
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q is one word too many. A check command with spaces needs quotes", f.Arg(0))
	}
	if *minutes >= 0 {
		in.Minutes = minutes
	}
	for _, p := range []*string{in.Key, in.Folder} { // the shell of the person knows this folder, Swarm does not
		if p != nil && *p != "" && !strings.HasPrefix(*p, "~") {
			full, err := filepath.Abs(*p)
			if err != nil {
				return err
			}
			*p = full
		}
	}
	c, ctx := client.New(dir), context.Background()
	s, err := c.Status(ctx)
	if err != nil {
		return fmt.Errorf("Swarm is not running in %s", dir)
	}
	switch want {
	case "on", "off":
	case "":
		if in != (wire.DeliveryChange{}) {
			return errors.New("say on or off with that: swarm deliver on")
		}
		if len(s.Deliveries) == 0 {
			fmt.Println("Swarm delivers no work: it was never turned on.")
		}
		return deliveries(c, s.Deliveries)
	default:
		return fmt.Errorf("delivering is on or off, not %q", want)
	}
	on := want == "on"
	in.On = &on
	if *project == "" { // it is clear if there is only one, or only one that was set up
		list, err := c.Projects(ctx)
		if err != nil {
			return err
		}
		switch {
		case len(s.Deliveries) == 1:
			*project = s.Deliveries[0].Project
		case len(list) == 1:
			*project = list[0].ID
		default:
			return errors.New("say which project, with --project NAME")
		}
	}
	d, err := c.SetDelivery(ctx, *project, in)
	if err != nil {
		return err
	}
	return deliveries(c, []wire.Delivery{d})
}

// deliveries prints one line for each project, and what belongs to it.
func deliveries(c *client.Client, all []wire.Delivery) error {
	if len(all) == 0 {
		return nil
	}
	list, err := c.Projects(context.Background())
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, p := range list {
		names[p.ID] = p.Name
	}
	for _, d := range all {
		fmt.Printf("Delivering %s: %s\n", names[d.Project], deliverState(d))
		if d.On {
			fmt.Printf("  %s in %s, checked with %q, goes to %s of %s\n", d.From, d.Folder, d.Check, d.Branch, d.Remote)
		}
	}
	return nil
}

func deliverState(d wire.Delivery) string {
	why := strings.TrimSuffix(d.Why, ".")
	since := time.UnixMilli(d.Since).Format("15:04")
	text := ""
	switch d.State {
	case wire.DeliverOff:
		return "off"
	case wire.DeliverWaits:
		text = "waits"
		if why != "" {
			text += ", " + why
		}
	case wire.DeliverChecks:
		text = fmt.Sprintf("checks %s since %s", commitName(d.Commit), since)
		if why != "" {
			text += ", " + why
		}
	case wire.DeliverPushes:
		text = fmt.Sprintf("%s is good and is pushed", commitName(d.Commit))
	case wire.DeliverDone:
		return fmt.Sprintf("on %s up to %s", d.Branch, commitName(d.Done))
	case wire.DeliverBad:
		text = fmt.Sprintf("%s is not good: %s", commitName(d.Commit), why)
	case wire.DeliverBehind:
		text = "waits: " + why
	case wire.DeliverStuck:
		text = fmt.Sprintf("%s was not delivered: %s", commitName(d.Commit), why)
	case wire.DeliverStopped:
		text = fmt.Sprintf("stopped after %d commits that were not good, the last one %s: %s. \"swarm deliver on\" lets it go on", d.Failed, commitName(d.Commit), why)
	default:
		text = d.State
	}
	if d.Done != "" {
		text += fmt.Sprintf(" (on %s up to %s)", d.Branch, commitName(d.Done))
	}
	return text
}
