package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"swarm/wire"
)

type sessionRow struct {
	wire.Session
	try     int
	base    string
	pending int       // calls of the last step that have no answer yet
	landing bool      // the agent has ended, and its work goes into the branch Into
	clashes int       // times in a row that it did not fit
	given   string    // what the agent got to settle
	settles []string  // the files in question
	knows   bool      // not saved: the chat of this task stopped it itself
	ledTo   bool      // not saved: the companion stopped it
	halted  int64     // of a chat: the newest message when the person stopped it, until they say otherwise
	asking  *asking   // the command that the person has to allow
	browse  *browsing // what it has to do with the person's Chrome; see browser.go
	queued  bool      // its command waits for its turn
	counted int64     // up to when Spent counts
}

// waits is what clients see of it.
func (a *asking) waits() *wire.Ask {
	if a == nil || a.Answer != "" {
		return nil
	}
	return &a.Ask
}

const (
	sessionCols = "select id,kind,chat,project,environment,title,model,effort,repo,branch,status,error,messages,steps,try,base,pending,created,updated,target,merged,landing,waits,unfinished,clashes,given,settles,rests,tries,automation,asks,cost,unpriced,since,thinking,commands,waiting,minutes,late,counted,queued,own,lead,news,halted,context,browser,agents from sessions"
	messageCols = "select session,n,step,try,role,model,text,think,calls,cut,spoken,goes_on,cut_at,quiet,failed,answers,at,files from messages"
)

// reads are what clients ask for all the time. To compile one takes SQLite longer than to run it,
// so each is compiled only once for each connection.
type reads struct{ session, messages *sql.Stmt }

func (s *reads) prepare(r *sql.DB) (err error) {
	if s.session, err = r.Prepare(sessionCols + " where id=?"); err != nil {
		return err
	}
	// With only "limit ?" SQLite looks at the number to plan, and compiles again for each one.
	s.messages, err = r.Prepare(messageCols + " where session=? and n>? order by n limit ?+0")
	return err
}

func scanSession(r scanner) (s sessionRow, err error) {
	var settles, asks, lead, context, browser, agents string
	err = r.Scan(&s.ID, &s.Kind, &s.Chat, &s.Project, &s.Environment, &s.Title, &s.Model, &s.Effort, &s.Repo, &s.Branch, &s.Status, &s.Error, &s.Messages, &s.Steps, &s.try, &s.base, &s.pending, &s.Created, &s.Updated,
		&s.Into, &s.Merged, &s.landing, &s.Waits, &s.Unfinished, &s.clashes, &s.given, &settles, &s.Rests, &s.Tries, &s.Automation, &asks, &s.Cost, &s.Unpriced, &s.Since,
		&s.Spent.Thinking, &s.Spent.Commands, &s.Spent.Waiting, &s.Minutes, &s.Late, &s.counted, &s.queued, &s.Own, &lead, &s.News, &s.halted, &context, &browser, &agents)
	s.Merging = s.landing
	if err == nil && settles != "" {
		err = json.Unmarshal([]byte(settles), &s.settles)
	}
	if err == nil && asks != "" {
		err = json.Unmarshal([]byte(asks), &s.asking)
		s.Asks = s.asking.waits()
	}
	if err == nil && browser != "" {
		err = json.Unmarshal([]byte(browser), &s.browse)
		s.Browser = s.browse.shown()
	}
	if err == nil && lead != "" {
		err = json.Unmarshal([]byte(lead), &s.Lead)
	}
	if err == nil && context != "" {
		err = json.Unmarshal([]byte(context), &s.Context)
	}
	if err == nil && agents != "" {
		err = json.Unmarshal([]byte(agents), &s.Agents)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func scanMessage(r scanner) (m wire.Message, err error) {
	var calls, files string
	err = r.Scan(&m.Session, &m.N, &m.Step, &m.Try, &m.Role, &m.Model, &m.Text, &m.Think, &calls, &m.Cut, &m.Spoken, &m.GoesOn, &m.CutAt, &m.Quiet, &m.Failed, &m.Answers, &m.At, &files)
	if err == nil && calls != "" {
		err = json.Unmarshal([]byte(calls), &m.Calls)
	}
	if err == nil {
		m.Files, err = sentIn(files)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	m.TextBytes, m.ThinkBytes = len(m.Text), len(m.Think)
	return
}

// holds says whether others have to wait for the files that it settles.
func (s sessionRow) holds() bool { return s.Status == wire.Running && len(s.settles) > 0 }

type querier interface {
	QueryRow(string, ...any) *sql.Row
}

// head is the number of the newest event, even if old events were forgotten.
func head(q querier) (n int64, err error) {
	err = q.QueryRow("select coalesce((select seq from sqlite_sequence where name='events'),0)").Scan(&n)
	return
}

// Sessions lists all sessions but the companion, newest first, with the event number the list matches.
func (c *Core) Sessions(ctx context.Context, limit int, before int64, beforeID string) (list []wire.Session, seq int64, err error) {
	// The number comes first and is one that clients were already sent. Getting a
	// change twice is harmless; a number from the future is not.
	c.hub.mu.Lock()
	seq = c.hub.head
	c.hub.mu.Unlock()
	q, args := sessionCols+" where kind<>'companion'", []any{}
	if before > 0 {
		q, args = q+" and updated<=? and (updated<? or id>?)", append(args, before, before, beforeID)
	}
	list, err = c.sessions(ctx, q+" order by updated desc,id limit ?", append(args, limit)...)
	return list, seq, err
}

// Awake lists all sessions but the companion that work, or whose finished work cannot go in yet. One that waits for the
// person can be older than all that Sessions lists.
func (c *Core) Awake(ctx context.Context) ([]wire.Session, error) {
	return c.sessions(ctx, sessionCols+" where (status='running' or waits<>'') and kind<>'companion' order by updated desc,id")
}

// Threads lists the chats in which something happened since then, newest first, and the IDs of all older ones, so that a
// client knows of each without reading them. Those that were runs of automations are left out: see Runs.
func (c *Core) Threads(ctx context.Context, since int64) (list []wire.Session, older []string, err error) {
	const threads = " where kind='chat' and automation='' and updated"
	if list, err = c.sessions(ctx, sessionCols+threads+">=? order by updated desc,id", since); err != nil {
		return nil, nil, err
	}
	rows, err := c.r.QueryContext(ctx, "select id from sessions"+threads+"<?", since)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	older = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		older = append(older, id)
	}
	return list, older, rows.Err()
}

func (c *Core) sessions(ctx context.Context, q string, args ...any) ([]wire.Session, error) {
	rows, err := c.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		s.spend(time.Now().UnixMilli())
		list = append(list, s.Session)
	}
	return list, rows.Err()
}

func (c *Core) session(ctx context.Context, id string) (sessionRow, error) {
	s, err := scanSession(c.reads.session.QueryRowContext(context.WithoutCancel(ctx), id))
	s.spend(time.Now().UnixMilli())
	return s, err
}

func (c *Core) Session(ctx context.Context, id string) (wire.Session, error) {
	s, err := c.session(ctx, id)
	return s.Session, err
}

// Messages reads a session's messages after a number, oldest first.
func (c *Core) Messages(ctx context.Context, id string, after, limit int) ([]wire.Message, error) {
	rows, err := c.reads.messages.QueryContext(ctx, id, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil || len(list) > 0 {
		return list, err
	}
	_, err = c.session(ctx, id) // nothing there, or no such session
	return list, err
}

// Events reads saved changes with after < number <= to. known is false when
// some of them were already forgotten, or never existed.
func (c *Core) Events(ctx context.Context, after, to int64, limit int) (list []wire.Event, known bool, err error) {
	if after > to {
		return nil, false, nil
	}
	rows, err := c.r.QueryContext(ctx, "select seq,data from events where seq>? and seq<=? order by seq limit ?", after, to, limit)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int64
		var data string
		var e wire.Event
		if err := rows.Scan(&seq, &data); err != nil {
			return nil, false, err
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			return nil, false, err
		}
		e.Seq = seq
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	known = after == to || len(list) > 0 && list[0].Seq == after+1
	return list, known, nil
}
