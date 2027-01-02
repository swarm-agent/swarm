package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"maps"
	"slices"

	"swarm/wire"
)

// While Swarm runs, only Swarm writes to its database. Commands of agents run as the same user and
// can open the file, so the writer always holds the one place there is for who writes: another
// program that wants it hears that the database is locked. One that tries again and again can get in
// between two changes. The writer sees that at once, and undoes what would speak or decide as the
// person. The settings say what agents may do, so they are not even read from the file again.

// unsure stands for seen after a change of Swarm failed: taking it back looks like a change of others, and there can have been one.
const unsure = -1

const newest = "select coalesce(max(id),0) from messages"

// begin takes that place, and looks whether another program had it since the last change.
func (c *Core) begin(t *Tx) error {
	for {
		if _, err := t.exec("begin immediate"); err != nil {
			return err
		}
		var seen int64
		err := t.row("pragma data_version").Scan(&seen) // changes only when others write
		first, others := c.seen == 0, c.seen != 0 && seen != c.seen
		now, changed := c.structure, false
		if err == nil && (first || others) { // before anything else is changed, as that is saved as the structure says
			now, changed, err = putRight(t.conn, len(schema), c.structure)
		}
		if err == nil && others {
			err = c.undo(t, c.seen != unsure)
		}
		if err == nil && (changed || others) {
			_, err = t.exec("commit")
		} else if err == nil {
			err = t.row(newest).Scan(&c.last)
		}
		if err != nil {
			t.evs = nil
			t.exec("rollback")
			if (first || others) && err.Error() != c.fault {
				c.fault = err.Error()
				log.Printf("undo what another program wrote to the database: %v", err)
				go c.tell("Swarm cannot save anything", "Another program changed its database, and that cannot be undone. Until it can, no command runs that needs your OK.")
			}
			return err
		}
		if changed {
			log.Print("the structure of the database was not that of Swarm, and is put right")
		}
		if others {
			t.undone = t.undone || c.seen != unsure
			c.hub.publish(t.evs, nil)
			t.evs = nil
		}
		if c.seen, c.structure, c.fault = seen, now, ""; !changed && !others {
			return nil
		}
	}
}

// hold is begin ahead of the next change. If it does not work now, that one tries again.
func (c *Core) hold(st map[string]*sql.Stmt) bool {
	return c.begin(&Tx{conn: c.w, st: st}) == nil
}

// undo puts the settings, the goals, the open questions, the designs, what was learned and the joinings back, removes messages that Swarm did not write, and lets every command
// that waited or was just answered wait for the person, as Swarm showed it. If it is not sure that another program wrote, answers stay
// as Swarm saved them, and nobody is told.
func (c *Core) undo(t *Tx, sure bool) error {
	if sure {
		log.Print("another program wrote to the database of Swarm: messages, commands that wait, answers, settings, goals, questions, designs and joinings from it are undone")
	}
	if _, err := t.exec("delete from messages where id>?", c.last); err != nil {
		return err
	}
	for _, q := range []string{
		"update sessions set messages=(select count(*) from messages where session=sessions.id) where messages<>(select count(*) from messages where session=sessions.id)",
		"delete from settings",
	} {
		if _, err := t.exec(q); err != nil {
			return err
		}
	}
	c.mu.Lock()
	set, learned := maps.Clone(c.set), c.learned
	c.mu.Unlock()
	for k, v := range set {
		if _, err := t.exec("insert into settings values(?,?)", k, v); err != nil {
			return err
		}
	}
	name := unnamed
	if v, ok := set[wire.CompanionName]; ok {
		if err := json.Unmarshal([]byte(v), &name); err != nil {
			return err
		}
	}
	if _, err := t.exec("update sessions set title=? where kind='companion'", name); err != nil {
		return err
	}
	if err := c.returnAsks(t, sure); err != nil {
		return err
	}
	if err := c.returnGoals(t); err != nil {
		return err
	}
	if err := c.returnQuestions(t); err != nil {
		return err
	}
	if err := t.putDesigns(c.designs); err != nil {
		return err
	}
	if err := c.returnBonds(t); err != nil {
		return err
	}
	if _, err := t.exec("insert or replace into learned values(1,?)", learned); err != nil {
		return err
	}
	if sure {
		go c.tell("Something changed Swarm's database", "It was not Swarm, and could be a command of an agent. Messages, commands that wait for you, answers, settings, goals, questions, the companion's character, what it learned and whom it works for are undone.")
	}
	return nil
}

func (c *Core) readSettings() error {
	rows, err := c.r.QueryContext(context.Background(), "select key,value from settings")
	if err != nil {
		return err
	}
	defer rows.Close()
	c.set = map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		c.set[k] = v
	}
	return rows.Err()
}

// keep notes settings, goals, open questions, commands that wait, designs, joinings and what was learned, once that is saved.
func (c *Core) keep(set []wire.Setting, goals []goalRow, questions []questionRow, asks []askRow, designs []wire.Design, b *bonds, learned string) {
	for _, g := range goals {
		c.kept[g.ID] = g
	}
	for _, q := range questions {
		if delete(c.open, q.ID); q.Ended == 0 {
			c.open[q.ID] = q
		}
	}
	for _, a := range asks {
		if delete(c.asks, a.id); a.asking != nil {
			c.asks[a.id] = *a.asking
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range set {
		c.set[s.Key] = string(s.Value)
	}
	if designs != nil {
		c.designs = designs
	}
	if b != nil {
		c.bonds = *b
	}
	if learned != "" {
		c.learned, c.learnt = learned, learning{}
		json.Unmarshal([]byte(learned), &c.learnt) // Swarm wrote it
	}
}

func (c *Core) Settings(ctx context.Context) ([]wire.Setting, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := []wire.Setting{}
	for _, k := range slices.Sorted(maps.Keys(c.set)) {
		if k == appearance || k == madeVoices || k == companionModel {
			continue // see look.go, voices.go and models.go
		}
		list = append(list, wire.Setting{Key: k, Value: json.RawMessage(c.set[k])})
	}
	return list, ctx.Err()
}
