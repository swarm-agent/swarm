package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"swarm/client"
	"swarm/wire"
)

func dollars(nanos int64) string { return fmt.Sprintf("$%.4f", float64(nanos)/1e9) }

// cost never shows a price that is not known as nothing.
func cost(u wire.Usage) string {
	s := dollars(u.Cost)
	if u.Unpriced == u.Steps && u.Steps > 0 {
		return "not known"
	}
	if u.Unpriced > 0 {
		s += fmt.Sprintf(" + %d steps without a known price", u.Unpriced)
	}
	return s
}

func spent(u wire.Usage) string {
	s := fmt.Sprintf("%d steps, %d tokens read, %d written, list price %s", u.Steps, u.Input, u.Output, cost(u))
	switch {
	case u.Cost > 0 && u.Plan == u.Cost:
		s += ", all of it on your plan"
	case u.Plan > 0:
		s += ", " + dollars(u.Plan) + " of it on your plan"
	}
	return s
}

// totals prints what all agents used.
func totals(dir, by string, days int) error {
	ctx := context.Background()
	c := client.New(dir)
	if _, err := c.Status(ctx); err != nil {
		return fmt.Errorf("Swarm is not running in %s. Start it with: swarm daemon", dir)
	}
	y, m, d := time.Now().Date()
	q := wire.UsageQuery{Since: time.Date(y, m, d-days+1, 0, 0, 0, 0, time.Local).UnixMilli(), By: strings.Split(by, ",")}
	list, _, err := c.Totals(ctx, q)
	if err != nil {
		return err
	}
	names := map[string]string{}
	if slices.Contains(q.By, "project") {
		all, err := c.Projects(ctx)
		if err != nil {
			return err
		}
		for _, p := range all {
			names[p.ID] = p.Name
		}
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintf(w, "%s\tsteps\tread\tfrom cache\twritten\tlist price\ton your plan\n", strings.Join(q.By, "\t"))
	var sum wire.Usage
	row := func(u wire.Usage, first []string) {
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\t%s\t%s\n", strings.Join(first, "\t"), u.Steps, u.Input, u.CacheRead, u.Output, cost(u), dollars(u.Plan))
	}
	for _, u := range list {
		var first []string
		for _, b := range q.By {
			v := u.Group[b]
			if n := names[v]; b == "project" && n != "" {
				v = n
			}
			if v == "" {
				v = "-"
			}
			first = append(first, v)
		}
		row(u, first)
		add(&sum, u)
	}
	row(sum, append([]string{"all"}, make([]string, len(q.By)-1)...))
	return w.Flush()
}

func add(sum *wire.Usage, u wire.Usage) {
	sum.Steps += u.Steps
	sum.Input += u.Input
	sum.CacheRead += u.CacheRead
	sum.CacheWrite += u.CacheWrite
	sum.Output += u.Output
	sum.Cost += u.Cost
	sum.Plan += u.Plan
	sum.Unpriced += u.Unpriced
}

// turns prints what each message to an agent led to. A turn begins with a message and
// has every step until the next one.
func turns(dir, session string) error {
	ctx := context.Background()
	c := client.New(dir)
	if _, err := c.Session(ctx, session); err != nil {
		return err
	}
	begins := map[int]string{}
	for n := 0; ; {
		page, err := c.Messages(ctx, session, n, 1000)
		if err != nil {
			return err
		}
		for _, m := range page {
			if n = m.N; m.Role == "user" || m.Role == wire.Update || m.Role == wire.Companion {
				begins[m.Step] = short(m.Text, 100)
			}
		}
		if len(page) < 1000 {
			break
		}
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "step\tmodel\ttime\tread\tfrom cache\twritten\tlist price\tpaid by")
	var turn, all wire.Usage
	count := 0
	end := func() {
		if turn.Steps > 0 {
			fmt.Fprintf(w, "turn %d\t\t\t%d\t%d\t%d\t%s\t\n\n", count, turn.Input, turn.CacheRead, turn.Output, cost(turn))
		}
		turn = wire.Usage{}
	}
	for n := 0; ; {
		page, err := c.Steps(ctx, session, n, 1000)
		if err != nil {
			return err
		}
		for _, s := range page {
			n = s.N
			if text, ok := begins[n]; ok {
				end()
				count++
				w.Flush() // the long line must not make the columns wide
				fmt.Printf("%d. %s\n", count, text)
			}
			u := wire.Usage{Steps: 1, Tokens: s.Tokens}
			if s.Cost == nil {
				u.Unpriced = 1
			} else if u.Cost = *s.Cost; s.Paid == wire.Plan {
				u.Plan = u.Cost
			}
			model, paid := s.Served, map[string]string{wire.Plan: "your plan", wire.Money: "money"}[s.Paid]
			if model == "" {
				model = s.Model
			}
			if paid == "" {
				paid = "not known"
			}
			fmt.Fprintf(w, "%d\t%s\t%.1f s\t%d\t%d\t%d\t%s\t%s\n", n, model, float64(s.Ended-s.Started)/1000, s.Input, s.CacheRead, s.Output, cost(u), paid)
			add(&turn, u)
			add(&all, u)
		}
		if len(page) < 1000 {
			break
		}
	}
	end()
	w.Flush()
	fmt.Println("all: " + spent(all))
	return nil
}
