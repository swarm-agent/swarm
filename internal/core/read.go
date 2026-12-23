package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"swarm/wire"
)

type sessionRow struct {
	wire.Session
	try     int
	base    string
	pending int  // calls of the last step that have no answer yet
	knows   bool // not saved: the chat of this task stopped it itself
}

const (
	sessionCols = "select id,kind,chat,project,environment,title,model,effort,repo,branch,status,error,messages,steps,try,base,pending,created,updated from sessions"
	messageCols = "select session,n,step,try,role,model,text,think,calls,cut,at from messages"
)

func scanSession(r scanner) (s sessionRow, err error) {
	err = r.Scan(&s.ID, &s.Kind, &s.Chat, &s.Project, &s.Environment, &s.Title, &s.Model, &s.Effort, &s.Repo, &s.Branch, &s.Status, &s.Error, &s.Messages, &s.Steps, &s.try, &s.base, &s.pending, &s.Created, &s.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func scanMessage(r scanner) (m wire.Message, err error) {
	var calls string
	err = r.Scan(&m.Session, &m.N, &m.Step, &m.Try, &m.Role, &m.Model, &m.Text, &m.Think, &calls, &m.Cut, &m.At)
	if err == nil && calls != "" {
		err = json.Unmarshal([]byte(calls), &m.Calls)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	m.TextBytes, m.ThinkBytes = len(m.Text), len(m.Think)
	return
}

type querier interface {
	QueryRow(string, ...any) *sql.Row
}

// head is the number of the newest event, even if old events were forgotten.
func head(q querier) (n int64, err error) {
	err = q.QueryRow("select coalesce((select seq from sqlite_sequence where name='events'),0)").Scan(&n)
	return
}

// Sessions lists sessions, newest first, with the event number the list matches.
func (c *Core) Sessions(ctx context.Context, limit int, before int64, beforeID string) (list []wire.Session, seq int64, err error) {
	// The number comes first and is one that clients were already sent. Getting a
	// change twice is harmless; a number from the future is not.
	c.hub.mu.Lock()
	seq = c.hub.head
	c.hub.mu.Unlock()
	q, args := sessionCols, []any{}
	if before > 0 {
		q, args = q+" where updated<=? and (updated<? or id>?)", append(args, before, before, beforeID)
	}
	rows, err := c.r.QueryContext(ctx, q+" order by updated desc,id limit ?", append(args, limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list = []wire.Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, s.Session)
	}
	return list, seq, rows.Err()
}

func (c *Core) session(ctx context.Context, id string) (sessionRow, error) {
	return scanSession(c.r.QueryRowContext(context.WithoutCancel(ctx), sessionCols+" where id=?", id))
}

func (c *Core) Session(ctx context.Context, id string) (wire.Session, error) {
	s, err := c.session(ctx, id)
	return s.Session, err
}

// Messages reads a session's messages after a number, oldest first.
func (c *Core) Messages(ctx context.Context, id string, after, limit int) ([]wire.Message, error) {
	if _, err := c.session(ctx, id); err != nil {
		return nil, err
	}
	rows, err := c.r.QueryContext(ctx, messageCols+" where session=? and n>? order by n limit ?", id, after, limit)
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
	return list, rows.Err()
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

func (c *Core) Settings(ctx context.Context) ([]wire.Setting, error) {
	rows, err := c.r.QueryContext(ctx, "select key,value from settings order by key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Setting{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		list = append(list, wire.Setting{Key: k, Value: json.RawMessage(v)})
	}
	return list, rows.Err()
}

var usageBy = map[string]string{
	"day": "date(ended/1000,'unixepoch','localtime')", "session": "session", "model": "model", "served": "served", "place": "place", "result": "result",
}

// Usage adds up the finished steps since a time.
func (c *Core) Usage(ctx context.Context, since int64, by []string) ([]wire.Usage, error) {
	var cols []string
	for _, b := range by {
		if usageBy[b] == "" {
			return nil, Refused{fmt.Errorf("usage cannot be split by %q", b)}
		}
		cols = append(cols, usageBy[b])
	}
	q := "select " + strings.Join(append(slices.Clone(cols), "count(*)", "coalesce(sum(input),0)", "coalesce(sum(cache_read),0)", "coalesce(sum(cache_write),0)", "coalesce(sum(output),0)"), ",") + " from steps where ended>=?"
	if len(cols) > 0 {
		q += " group by " + strings.Join(cols, ",") + " order by " + strings.Join(cols, ",")
	}
	rows, err := c.r.QueryContext(ctx, q, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []wire.Usage{}
	for rows.Next() {
		var u wire.Usage
		vals := make([]string, len(by))
		var into []any
		for i := range vals {
			into = append(into, &vals[i])
		}
		if err := rows.Scan(append(into, &u.Steps, &u.Input, &u.CacheRead, &u.CacheWrite, &u.Output)...); err != nil {
			return nil, err
		}
		if len(by) > 0 {
			u.Group = map[string]string{}
			for i, b := range by {
				u.Group[b] = vals[i]
			}
		}
		list = append(list, u)
	}
	return list, rows.Err()
}
