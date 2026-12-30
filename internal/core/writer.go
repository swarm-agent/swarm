package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"swarm/wire"
)

var ErrClosed = errors.New("Swarm is shutting down")

// Tx is one change on its way to disk. Only the writer has one.
type telling struct{ title, text string }

type Tx struct {
	conn      *sql.Conn
	st        map[string]*sql.Stmt
	evs       []wire.Event
	wake      []string       // sessions whose agents start once this is saved
	freed     bool           // somebody no longer settles files
	moved     bool           // how many work or wait can be different now
	recount   bool           // it is time to count them
	happened  bool           // the companion can have something to look at
	rouse     bool           // an automation can be due now, or no longer has to wait
	deliver   bool           // there can be something to deliver, or no longer
	tellings  []telling      // what the person hears once this is saved
	set       []wire.Setting // that count once this is saved
	goals     []goalRow      // the same
	questions []questionRow  // the same
	asks      []askRow       // the same
	designs   []wire.Design  // the same: all of them, or nil if they did not change
	bonds     *bonds         // the same, see joined.go
	learned   string         // the same: all that learn.go keeps, or empty if it did not change
	last      int64          // the newest message
	chrome    []forChrome    // what Chromes hear once this is saved; see browser.go
	undone    bool           // right before this, what another program wrote was undone; see own.go
	now       int64
}

func (t *Tx) stmt(q string) (*sql.Stmt, error) {
	if s := t.st[q]; s != nil {
		return s, nil
	}
	s, err := t.conn.PrepareContext(context.Background(), q)
	if err == nil {
		t.st[q] = s
	}
	return s, err
}

func (t *Tx) exec(q string, args ...any) (sql.Result, error) {
	s, err := t.stmt(q)
	if err != nil {
		return nil, err
	}
	return s.Exec(args...)
}

func (t *Tx) row(q string, args ...any) scanner {
	s, err := t.stmt(q)
	if err != nil {
		return badRow{err}
	}
	return s.QueryRow(args...)
}

// calls reads a list of calls from every row of an answer.
func (t *Tx) calls(q string, args ...any) (list []wire.Call, err error) {
	s, err := t.stmt(q + " order by n")
	if err != nil {
		return nil, err
	}
	rows, err := s.Query(args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		if text == "" {
			continue
		}
		var some []wire.Call
		if err := json.Unmarshal([]byte(text), &some); err != nil {
			return nil, err
		}
		list = append(list, some...)
	}
	return list, rows.Err()
}

type scanner interface{ Scan(...any) error }
type badRow struct{ err error }

func (b badRow) Scan(...any) error { return b.err }

// event records a change under the next number. Clients get it after the commit.
func (t *Tx) event(e wire.Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	r, err := t.exec("insert into events(at,data) values(?,?)", t.now, string(data))
	if err != nil {
		return err
	}
	e.Seq, err = r.LastInsertId()
	t.evs = append(t.evs, e)
	return err
}

type op struct {
	do   func(*Tx) error
	live *Live // the step this ends, if it ends one
	err  error
	done chan error
}

// write queues a change and returns once it is on disk and sent to clients.
func (c *Core) write(ctx context.Context, live *Live, do func(*Tx) error) error {
	o := &op{do: do, live: live, done: make(chan error, 1)}
	select {
	case c.ops <- o:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.quit:
		return ErrClosed
	}
	// Once queued it may be saved, so wait to find out.
	select {
	case err := <-o.done:
		return err
	case <-c.written:
		select {
		case err := <-o.done:
			return err
		default:
			return ErrClosed
		}
	}
}

// stepsWait is how long the end of a step waits for others, so that many agents write
// less. Any other change is saved at once and takes the steps along. The text that is saved
// every saveEvery does too, so a crash loses no more. A longer wait makes settings slower.
const stepsWait = 8 * time.Millisecond

// countWait is how late clients can hear how many work. To count looks at all who do, which is
// too much for each of hundreds that begin.
const countWait = 50 * time.Millisecond

// holdAgain is how long the writer waits before it tries again to hold the database.
const holdAgain = 100 * time.Millisecond

// writer is the only code that changes the database. It saves everything that
// is waiting in one go, with one disk sync. It begins with the database held, and the statements for that.
func (c *Core) writer(st map[string]*sql.Stmt) {
	defer close(c.written)
	held := true
	defer func() { // or the database cannot close cleanly
		for _, s := range st {
			s.Close()
		}
	}()
	var count <-chan time.Time // when to count who works
	for {
		var batch []*op
		var again <-chan time.Time
		if !held { // another program can write now, and what it wrote is not to stay until the next change
			again = time.After(holdAgain)
		}
		select {
		case <-again:
			held = c.hold(st)
			continue
		case o := <-c.ops:
			batch = append(batch, o)
		case <-count:
			count = nil
			batch = append(batch, &op{do: func(t *Tx) error { t.recount = true; return nil }, done: make(chan error, 1)})
		case <-c.quit:
			select {
			case o := <-c.ops:
				batch = append(batch, o)
			default:
				if held {
					(&Tx{conn: c.w, st: st}).exec("commit")
				}
				return
			}
		}
		var over <-chan time.Time // while there are only ends of steps
		if batch[0].live != nil {
			over = time.After(stepsWait)
		}
	more:
		for len(batch) < 1000 {
			var o *op
			if over != nil {
				select {
				case o = <-c.ops:
				case <-over:
				case <-c.quit:
				}
			} else {
				select {
				case o = <-c.ops:
				default:
					break more
				}
			}
			if o != nil {
				batch = append(batch, o)
			}
			if o == nil || o.live == nil {
				over = nil
			}
		}
		tx := &Tx{conn: c.w, st: st, now: time.Now().UnixMilli()}
		var counts wire.Counts
		var err error
		if !held {
			err = c.begin(tx)
		}
		if err == nil {
			if counts, err = tx.commit(batch, c.counts); err != nil {
				c.seen = unsure
			}
		}
		if err == nil {
			c.counts = counts
			c.last = tx.last
			c.keep(tx.set, tx.goals, tx.questions, tx.asks, tx.designs, tx.bonds, tx.learned)
		}
		held = c.hold(st)
		if err == nil {
			if tx.happened {
				select {
				case c.happened <- struct{}{}:
				default:
				}
			}
			var ended []*Live
			for _, o := range batch {
				if o.err == nil && o.live != nil {
					ended = append(ended, o.live)
				}
			}
			if len(tx.evs) > 0 || len(ended) > 0 {
				c.hub.publish(tx.evs, ended)
			}
			c.interrupt(tx.evs)
			for _, f := range tx.chrome {
				c.chromes.tell(f)
			}
			if tx.freed {
				c.nowFree()
			}
			if tx.rouse {
				c.rouse()
			}
			if tx.deliver {
				select {
				case c.Deliver <- struct{}{}:
				default:
				}
			}
			for _, l := range tx.tellings {
				go c.tell(l.title, l.text)
			}
			for _, id := range tx.wake {
				c.start(id, nil)
			}
		}
		if count == nil && (tx.moved || tx.recount && err != nil) {
			count = time.After(countWait)
		}
		for _, o := range batch {
			if err != nil {
				o.err = err
			}
			o.done <- o.err
		}
	}
}

// commit saves a batch. A change that fails is undone alone; an error here
// means nothing in the batch was saved. The database is held already, see own.go.
func (t *Tx) commit(batch []*op, was wire.Counts) (counts wire.Counts, err error) {
	counts = was
	defer func() {
		if err != nil {
			t.exec("rollback")
		}
	}()
	for _, o := range batch {
		if _, err = t.exec("savepoint one"); err != nil {
			return
		}
		mark, wakes, tellings, set, goals, questions, asks, designs, bonds, learned, chrome := len(t.evs), len(t.wake), len(t.tellings), len(t.set), len(t.goals), len(t.questions), len(t.asks), t.designs, t.bonds, t.learned, len(t.chrome)
		if o.err = o.do(t); o.err != nil {
			t.evs, t.wake, t.tellings, t.set, t.goals, t.questions, t.asks, t.designs, t.bonds, t.learned, t.chrome = t.evs[:mark], t.wake[:wakes], t.tellings[:tellings], t.set[:set], t.goals[:goals], t.questions[:questions], t.asks[:asks], designs, bonds, learned, t.chrome[:chrome]
			if _, err = t.exec("rollback to one"); err != nil {
				return
			}
		}
		if _, err = t.exec("release one"); err != nil {
			return
		}
	}
	if t.recount {
		if counts, err = t.counts(); err == nil && counts != was {
			err = t.event(wire.Event{Counts: &counts})
		}
		if err != nil {
			return
		}
	}
	if err = t.row(newest).Scan(&t.last); err == nil {
		_, err = t.exec("commit")
	}
	return
}
