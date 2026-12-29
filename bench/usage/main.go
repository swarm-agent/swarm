// Command usage checks tokens and cost: is the cost of a step right, are the totals that a
// client keeps by itself the same as Swarm's, and how fast is it all.
//
// The agents run on a scripted model, not on an AI. What it says it used is made up, so
// nothing here says what real work costs.
//
// How fast it is, is measured by hand and is not in cmd/check: time is live once more, and
// history with a million steps, both with their limits.
//
//	go run ./bench/usage         every part, about a minute
//	go run ./bench/usage cost    one part: cost, live, history or time
package main

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	. "swarm/bench/kit"
	"swarm/wire"
)

var bg = context.Background()

func main() {
	Main("usage", Part{Name: "cost", Run: costs}, Part{Name: "live", Run: live}, Part{Name: "history", Run: func() { history(200) }},
		Part{Name: "time", Run: func() { live(); history(2000) }, ByHand: true})
}

func sessions(s *Swarm, n int, name, script string) []string {
	ids := make([]string, n)
	Each(n, func(i int) {
		ids[i] = Must(s.C.Create(bg, wire.NewSession{Title: fmt.Sprint(name, " ", i), Model: script})).ID
	})
	return ids
}

// costs holds what Swarm makes of a step against sums done by hand from the
// price pages of 24 December 2026, in billionths of a dollar.
func costs() {
	fmt.Println("what a step costs")
	s := Begin()
	defer s.Finish()
	cases := []struct {
		script string
		nanos  int64 // -1: not known
	}{
		// 1,000 plain at $2, 5,000 from the cache at $0.10, 3,000 kept for 5 minutes at
		// $2.50 and 1,000 for an hour at $4, 200 written at $10
		{"as=anthropic/claude-sonnet-5-6&in=10000&cached=5000&stored=4000&long=1000&out=200", 2_000_000 + 500_000 + 7_500_000 + 4_000_000 + 2_000_000},
		{"as=anthropic/claude-haiku-4-5-20251001&in=1000&out=100", 1_000_000 + 500_000},       // a name with a day in it
		{"as=anthropic/claude-haiku-5-5&in=100000&out=1000", 10_000_000 + 500_000},            // $0.10 and $0.50
		{"as=anthropic/claude-haiku-5-5&in=100001&out=1000", 50_000_500 + 2_500_000},          // one more: $0.50 and $2.50
		{"as=anthropic/claude-haiku-5-5&in=60000&out=1000&redo=1", 2 * (6_000_000 + 500_000)}, // two short ones, not a long one
		{"as=openai/gpt-6.2-sol&in=272000&cached=200000&out=1000", 144_000_000 + 20_000_000 + 10_000_000},
		{"as=openai/gpt-6.2-sol&in=272001&cached=200000&out=1000", 288_004_000 + 40_000_000 + 15_000_000},
		{"as=openai/gpt-5.5-pro&in=1000&cached=500&out=10", 30_000_000 + 1_800_000}, // no own price for the cache
		{"as=anthropic/claude-nobody-knows&in=1000&out=10", -1},
		{"as=nobody/claude-opus-5-6&in=1000&out=10", -1},
	}
	want, unknown := int64(0), int64(0)
	for i, k := range cases {
		paid := []string{wire.Plan, wire.Money, ""}[i%3]
		id := sessions(s, 1, fmt.Sprint("cost", i), "script/tokens=1&rate=1000&paid="+paid+"&"+k.script)[0]
		Must(s.C.Send(bg, id, "", "x"))
		s.WaitIdle(time.Minute)
		list := Must(s.C.Steps(bg, id, 0, 10))
		if len(list) != 1 || list[0].Paid != paid {
			Wrong("cost: %s gave the steps %+v", k.script, list)
			continue
		}
		got := int64(-1)
		if list[0].Cost != nil {
			got = *list[0].Cost
		}
		if got != k.nanos {
			Wrong("cost: %s costs %d, not %d", k.script, got, k.nanos)
		}
		if k.nanos < 0 {
			unknown++
		} else {
			want += k.nanos
		}
	}
	all := Must(s.C.Usage(bg, ""))
	if len(all) != 1 || all[0].Cost != want || all[0].Unpriced != unknown {
		Wrong("cost: the total is %+v, not %d with %d unknown", all, want, unknown)
	}
}

type key [3]string

// live has 300 agents that end steps all the time. Clients load the totals at some
// moment and add each step they hear of after that. All must end with Swarm's numbers.
func live() {
	const agents, clients, secs = 300, 10, 8
	fmt.Printf("%d agents, %d clients that add up by themselves\n", agents, clients)
	s := Begin()
	defer s.Finish()
	models := []string{"anthropic/claude-sonnet-5-6", "anthropic/claude-haiku-5-5", "openai/gpt-6.2-sol", "nobody/unknown"}
	var ids []string
	for i, m := range models {
		ids = append(ids, sessions(s, agents/len(models), fmt.Sprint("live", i),
			fmt.Sprintf("script/tokens=20&rate=40&steps=100000&as=%s&paid=%s&in=%d&cached=9000&stored=700&long=300&out=321", m, []string{"plan", "money"}[i%2], 10007+i))...)
	}
	Each(len(ids), func(i int) { Must(s.C.Send(bg, ids[i], "", "go")) })
	ctx, stop := context.WithCancel(bg)
	defer stop()
	by := []string{"session", "served", "paid"}
	load := func() (map[key]wire.Usage, int64) {
		list, seq, err := s.C.Totals(bg, wire.UsageQuery{By: by})
		Must(0, err)
		sums := map[key]wire.Usage{}
		for _, u := range list {
			k := key{u.Group["session"], u.Group["served"], u.Group["paid"]}
			u.Group = nil
			sums[k] = u
		}
		return sums, seq
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var delay, took []float64
	sums := make([]map[key]wire.Usage, clients)
	upTo := make([]int64, clients)
	for i := range clients {
		wg.Go(func() {
			time.Sleep(time.Duration(i) * 700 * time.Millisecond) // each comes at another moment
			var mine []float64
			sums[i], upTo[i] = load()
			err := s.C.Follow(ctx, upTo[i], "none", func(f wire.Frame, at int64) error {
				now := time.Now().UnixMilli()
				mu.Lock()
				defer mu.Unlock()
				for _, e := range f.Events {
					if e.Step == nil {
						continue
					}
					mine = append(mine, float64(now-e.Step.Ended))
					k := key{e.Step.Session, e.Step.Served, e.Step.Paid}
					u := sums[i][k]
					u.Steps++
					u.Input += e.Step.Input
					u.CacheRead += e.Step.CacheRead
					u.CacheWrite += e.Step.CacheWrite
					u.Output += e.Step.Output
					if e.Step.Cost == nil {
						u.Unpriced++
					} else if u.Cost += *e.Step.Cost; e.Step.Paid == wire.Plan {
						u.Plan += *e.Step.Cost
					}
					sums[i][k] = u
				}
				upTo[i] = at
				return nil
			})
			if ctx.Err() == nil {
				Wrong("live: a client lost its connection: %v", err)
			}
			mu.Lock()
			delay = append(delay, mine[min(len(mine), 300):]...) // the first ones happened before it came
			mu.Unlock()
		})
	}
	wg.Go(func() {
		for ctx.Err() == nil {
			t := time.Now()
			Must(s.C.Usage(bg, "day,provider,served"))
			took = append(took, MS(t))
			time.Sleep(50 * time.Millisecond)
		}
	})
	c0, t0 := s.CPU(), time.Now()
	time.Sleep(secs * time.Second) // the last client comes after 6.3
	cpu := (s.CPU() - c0) / time.Since(t0).Seconds()
	Each(len(ids), func(i int) { Must(s.C.Stop(bg, ids[i])) })
	truth, seq := load()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		mu.Lock()
		all := true
		for _, n := range upTo {
			all = all && n >= seq
		}
		mu.Unlock()
		if all {
			break
		}
	}
	stop()
	wg.Wait()
	steps := int64(0)
	for _, u := range truth {
		steps += u.Steps
	}
	for i := range sums {
		if !maps.EqualFunc(sums[i], truth, func(a, b wire.Usage) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
			Wrong("live: client %d has other totals than Swarm", i)
		}
	}
	Number("live steps a second", float64(steps)/secs, 0)
	if steps < agents {
		Wrong("live: only %d steps ended, so nothing was tested", steps)
	}
	Number("live cpu cores", cpu, 2)
	Number("live step to client p99 ms", P99(delay), 100)
	Number("live totals p99 ms", P99(took), 50)
}

// history is a database with made-up steps, 500 in each of some sessions: 2000 of them are a
// million steps of 90 days. It says how long totals take, not what any model would use.
func history(sessions int) {
	total := int64(sessions) * 500
	fmt.Printf("%d steps of %d days, made up for this\n", total, sessions*9/200)
	s := Begin()
	defer s.Finish()
	s.End(syscall.SIGTERM)
	db := Must(sql.Open("sqlite3", "file:"+filepath.Join(s.Dir, "swarm.db")))
	db.SetMaxOpenConns(1)
	now := time.Now().UnixMilli()
	run := func(q string, args ...any) { Must(db.Exec(q, args...)) }
	run("begin")
	run(`with recursive n(i) as (select 0 union all select i+1 from n where i<?2-1)
		insert into sessions(id,title,model,status,steps,created,updated,kind,chat,project)
		select printf('s%d',i),'made up','claude/m'||(i%2),'idle',500,?1,?1,case when i%20=0 then 'chat' else 'task' end,case when i%20=0 then '' else printf('s%d',i/20*20) end,printf('p%d',i%12) from n`, now, sessions)
	// Each session works for some hours, on its own day. Two of a thousand steps have no
	// cost yet, as if the price came with a newer Swarm.
	run(`with recursive n(i) as (select 0 union all select i+1 from n where i<?2-1)
		insert into steps(id,session,n,try,model,place,result,started,ended,input,cache_read,cache_write,output,served,cache_write_long,seller,cost,paid)
		select printf('t%07d',i),printf('s%d',i/500),i%500+1,1,'claude/m'||(i/500%2),'here',case when i%50=0 then 'failed' else 'ok' end,0,
			?1-(i/500)*3888000-(499-i%500)*20000,20000,18000,1000,300,case i/500%2 when 0 then 'claude-haiku-5-5' else 'claude-sonnet-5-6' end,1000,'anthropic',
			case when i%500=7 then null when i/500%2=0 then 630000 else 10800000 end,'plan' from n`, now, total)
	run(`delete from usage`)
	run(`update sessions set (cost,unpriced)=(select coalesce(sum(cost),0), count(*)-count(cost) from steps where session=sessions.id)`)
	run(`insert into usage select ended/900000*900000, session, model, served, place, result, paid, count(*), sum(input), sum(cache_read), sum(cache_write), sum(output),
		coalesce(sum(cost),0), count(*)-count(cost) from steps group by 1,2,3,4,5,6,7`)
	run("commit")
	Must(0, db.Close())
	t := time.Now()
	s.Start()
	Number("start with it ms", MS(t), 1500)
	const day = 86_400_000
	for _, q := range []struct {
		name string
		q    wire.UsageQuery
	}{
		{"today by hour", wire.UsageQuery{Since: now - day, By: []string{"hour"}}},
		{"month by day, model", wire.UsageQuery{Since: now - 30*day, By: []string{"day", "served"}}},
		{"month by project", wire.UsageQuery{Since: now - 30*day, By: []string{"project"}}},
		{"all by day, model", wire.UsageQuery{By: []string{"day", "served"}}},
		{"all by chat", wire.UsageQuery{By: []string{"chat"}}},
		{"one session", wire.UsageQuery{Session: "s77"}},
	} {
		var took []float64
		for range 15 {
			t := time.Now()
			list, _, err := s.C.Totals(bg, q.q)
			Must(0, err)
			if len(list) == 0 {
				Wrong("history: nothing for %s", q.name)
			}
			took = append(took, MS(t))
		}
		Number(q.name+" p99 ms", P99(took), 250)
	}
	all := Must(s.C.Usage(bg, ""))
	// $0.10, $0.01, $0.20 and $0.50 for one half; $2, $0.10, $4 and $10 for the other
	if want := total / 2 * (630_000 + 10_800_000); len(all) != 1 || all[0].Steps != total || all[0].Unpriced != 0 || all[0].Cost != want || all[0].Plan != want {
		Wrong("history: the total is %+v, not %d", all, want)
	}
	// Every way to split gives all steps, and every way to choose only the right ones.
	count := func(q wire.UsageQuery) (n int64) {
		list, _, err := s.C.Totals(bg, q)
		Must(0, err)
		for _, u := range list {
			n += u.Steps
		}
		return
	}
	for _, by := range []string{"day", "hour", "project", "chat", "kind", "session", "provider", "model", "served", "place", "result", "paid"} {
		if n := count(wire.UsageQuery{By: []string{by}}); n != total {
			Wrong("history: split by %s there are %d steps", by, n)
		}
	}
	since, after := now-int64(sessions)/2*3_888_000+1, int64(0) // in the middle of a quarter
	for i := range total {
		if now-(i/500)*3_888_000-(499-i%500)*20_000 >= since {
			after++
		}
	}
	for want, q := range map[int64]wire.UsageQuery{after: {Since: since}, 20 * 500: {Chat: "s20"}, int64(sessions+8) / 12 * 500: {Project: "p3"}, 500: {Session: "s77"}} {
		if n := count(q); n != want {
			Wrong("history: %+v has %d steps, not %d", q, n, want)
		}
	}
}
