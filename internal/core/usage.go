package core

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

const quarter = int64(15 * time.Minute / time.Millisecond) // every time zone begins its days on one

// count saves what a step used and cost, adds it to the totals and tells clients.
func (t *Tx) count(s wire.Step, r provider.Reply) error {
	s.Paid, s.Cost = r.Paid, price(r, t.now)
	s.Tokens = wire.Tokens{Input: r.Usage.Input, CacheRead: r.Usage.CacheRead, CacheWrite: r.Usage.CacheWrite, Output: r.Usage.Output}
	return t.add(s, r.Usage.CacheWriteLong, r.Seller, r.Used, 0)
}

// add saves a step whose cost is known.
func (t *Tx) add(s wire.Step, long int64, seller string, used, soundTokens int64) error {
	s.Ended = t.now
	if _, err := t.exec(`insert into steps(id,session,n,try,model,served,place,result,started,ended,input,cache_read,cache_write,cache_write_long,output,seller,cost,paid,used,sound,characters,sound_tokens)
		values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, newID("t"), s.Session, s.N, s.Try, s.Model, s.Served, s.Place, s.Result, s.Started, s.Ended,
		s.Input, s.CacheRead, s.CacheWrite, long, s.Output, seller, s.Cost, s.Paid, used, s.Sound, s.Characters, soundTokens); err != nil {
		return err
	}
	cost, unpriced := int64(0), 1
	if s.Cost != nil {
		cost, unpriced = *s.Cost, 0
	}
	if _, err := t.exec(`insert into usage values(?,?,?,?,?,?,?,1,?,?,?,?,?,?) on conflict do update set steps=steps+1, input=input+excluded.input,
		cache_read=cache_read+excluded.cache_read, cache_write=cache_write+excluded.cache_write, output=output+excluded.output,
		cost=cost+excluded.cost, unpriced=unpriced+excluded.unpriced`, s.Ended/quarter*quarter, s.Session, s.Model, s.Served, s.Place, s.Result, s.Paid,
		s.Input, s.CacheRead, s.CacheWrite, s.Output, cost, unpriced); err != nil {
		return err
	}
	if _, err := t.exec("update sessions set cost=cost+?, unpriced=unpriced+? where id=?", cost, unpriced, s.Session); err != nil {
		return err
	}
	return t.event(wire.Event{Step: &s})
}

// price adds up the list price of every request of a step. If one of them is not
// known, neither is the sum.
func price(r provider.Reply, at int64) *int64 {
	all := r.Requests
	if len(all) == 0 {
		all = []provider.Request{{Model: r.Model, Usage: r.Usage}}
	}
	var sum int64
	for _, q := range all {
		if q.Charged > 0 {
			sum += q.Charged
			continue
		}
		if q.Usage == (provider.Usage{}) {
			continue // it failed before it began
		}
		n, known := prices.Cost(r.Seller, q.Model, time.UnixMilli(at), q.Usage)
		if !known {
			return nil
		}
		sum += n
	}
	return &sum
}

// priceOld gives a cost to steps that were made before this Swarm knew the price of
// their model.
func (c *Core) priceOld() error {
	return c.write(context.Background(), nil, func(t *Tx) error {
		type step struct {
			id, seller string
			wire.Step
			long        sql.NullInt64
			soundTokens int64
		}
		rows, err := t.conn.QueryContext(context.Background(), `select id,seller,session,model,served,place,result,paid,ended,input,cache_read,cache_write,cache_write_long,output,sound,characters,sound_tokens
			from steps where cost is null and seller<>''`)
		if err != nil {
			return err
		}
		defer rows.Close()
		var list []step
		for rows.Next() {
			var s step
			if err := rows.Scan(&s.id, &s.seller, &s.Session, &s.Model, &s.Served, &s.Place, &s.Result, &s.Paid, &s.Ended, &s.Input, &s.CacheRead, &s.CacheWrite, &s.long, &s.Output, &s.Sound, &s.Characters, &s.soundTokens); err != nil {
				return err
			}
			if s.long.Valid || s.CacheWrite == 0 {
				list = append(list, s)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, s := range list {
			n, known := prices.Total(s.seller, s.Served, time.UnixMilli(s.Ended), provider.Usage{Input: s.Input, CacheRead: s.CacheRead, CacheWrite: s.CacheWrite, CacheWriteLong: s.long.Int64, Output: s.Output})
			if s.Result == wire.Hear || s.Result == wire.Speak {
				n, known = prices.VoiceCost(s.Result, s.seller, s.Served, time.UnixMilli(s.Ended), voiceUsage(s.Step, s.soundTokens))
			}
			if !known {
				continue
			}
			if _, err := t.exec("update steps set cost=? where id=?", n, s.id); err != nil {
				return err
			}
			if _, err := t.exec("update usage set cost=cost+?, unpriced=unpriced-1 where at=? and session=? and model=? and served=? and place=? and result=? and paid=?",
				n, s.Ended/quarter*quarter, s.Session, s.Model, s.Served, s.Place, s.Result, s.Paid); err != nil {
				return err
			}
			if _, err := t.exec("update sessions set cost=cost+?, unpriced=unpriced-1 where id=?", n, s.Session); err != nil {
				return err
			}
		}
		return nil
	})
}

// Steps lists the finished steps of a session after a number, oldest first.
func (c *Core) Steps(ctx context.Context, session string, after, limit int) ([]wire.Step, error) {
	if _, err := c.session(ctx, session); err != nil {
		return nil, err
	}
	rows, err := c.r.QueryContext(ctx, `select session,n,try,model,served,place,result,paid,started,ended,input,cache_read,cache_write,output,cost
		from steps where session=? and n>? order by n limit ?`, session, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Step{}
	for rows.Next() {
		var s wire.Step
		if err := rows.Scan(&s.Session, &s.N, &s.Try, &s.Model, &s.Served, &s.Place, &s.Result, &s.Paid, &s.Started, &s.Ended, &s.Input, &s.CacheRead, &s.CacheWrite, &s.Output, &s.Cost); err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
}

// usageBy is how totals can be split. Those with an s. are about the session.
var usageBy = map[string]string{
	"day": "date(u.at/1000,'unixepoch','localtime')", "hour": "strftime('%Y-%m-%d %H:00',u.at/1000,'unixepoch','localtime')",
	"session": "u.session", "provider": "substr(u.model,1,instr(u.model,'/')-1)", "model": "u.model", "served": "u.served",
	"place": "u.place", "result": "u.result", "paid": "u.paid",
	"kind": "case when u.result in ('" + wire.Hear + "','" + wire.Speak + "') then '" + wire.Voiced + "' else coalesce(s.kind,'') end", "project": "coalesce(s.project,'')", "chat": usageChat, "automation": "coalesce(s.automation,'')",
}

const usageChat = "case when s.kind in ('chat','companion') then s.id else coalesce(s.chat,'') end"

// Usage adds up finished steps, and says which event the totals go up to.
func (c *Core) Usage(ctx context.Context, q wire.UsageQuery) (list []wire.Usage, seq int64, err error) {
	var cols []string
	for _, b := range q.By {
		if usageBy[b] == "" {
			return nil, 0, Refused{fmt.Errorf("usage cannot be split by %q", b)}
		}
		cols = append(cols, usageBy[b])
	}
	// The steps before the first whole quarter are added one by one.
	first := (q.Since + quarter - 1) / quarter * quarter
	from, args := "select at,session,model,served,place,result,paid,steps,input,cache_read,cache_write,output,cost,unpriced from usage where at>=?", []any{first}
	single := " select ended at,session,model,served,place,result,paid,1 steps,input,cache_read,cache_write,output,coalesce(cost,0) cost,cost is null unpriced from steps where ended>=?"
	switch {
	case q.Session != "":
		from, args = single+" and session=?", []any{q.Since, q.Session}
	case first > q.Since:
		from, args = from+" union all"+single+" and ended<?", append(args, q.Since, first)
	}
	text := "select " + strings.Join(append(cols, "coalesce(sum(u.steps),0)", "coalesce(sum(u.input),0)", "coalesce(sum(u.cache_read),0)", "coalesce(sum(u.cache_write),0)", "coalesce(sum(u.output),0)",
		"coalesce(sum(u.cost),0)", "coalesce(sum(case u.paid when 'plan' then u.cost end),0)", "coalesce(sum(u.unpriced),0)"), ",") + " from (" + from + ") u"
	var only []string
	if q.Project != "" {
		only, args = append(only, "s.project=?"), append(args, q.Project)
	}
	if q.Chat != "" {
		only, args = append(only, usageChat+"=?"), append(args, q.Chat)
	}
	if strings.Contains(strings.Join(append(cols, only...), " "), "s.") {
		text += " left join sessions s on s.id=u.session"
	}
	if len(only) > 0 {
		text += " where " + strings.Join(only, " and ")
	}
	if n := len(q.By); n > 0 {
		var places []string
		for i := range n {
			places = append(places, fmt.Sprint(i+1))
		}
		text += " group by " + strings.Join(places, ",") + " order by " + strings.Join(places, ",")
	}
	// Both from one moment, or a client that goes on from there would count a step
	// twice or not at all.
	tx, err := c.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	if seq, err = head(tx); err != nil {
		return nil, 0, err
	}
	rows, err := tx.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list = []wire.Usage{}
	for rows.Next() {
		var u wire.Usage
		vals := make([]string, len(q.By))
		var into []any
		for i := range vals {
			into = append(into, &vals[i])
		}
		if err := rows.Scan(append(into, &u.Steps, &u.Input, &u.CacheRead, &u.CacheWrite, &u.Output, &u.Cost, &u.Plan, &u.Unpriced)...); err != nil {
			return nil, 0, err
		}
		if len(q.By) > 0 {
			u.Group = map[string]string{}
			for i, b := range q.By {
				u.Group[b] = vals[i]
			}
		}
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return list, seq, c.hub.reached(ctx, seq)
}

// reached waits until clients were sent an event that is already saved. It takes no
// longer than the writer needs to hand it over.
func (h *hub) reached(ctx context.Context, seq int64) error {
	for {
		h.mu.Lock()
		there := h.head >= seq
		h.mu.Unlock()
		if there {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-h.c.written:
			return ErrClosed
		case <-time.After(time.Millisecond):
		}
	}
}
