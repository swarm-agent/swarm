package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// The structure of the database is what the steps in schema make, and nothing else: a trigger, a view, an index, a column
// or a table that is not from there is taken away, and what is missing or different is made again with the rows that are
// there. It is looked at when Swarm starts, before an update, and whenever another program wrote: see own.go.

// thing is one thing in that structure.
type thing struct{ kind, name, table, sql string }

// structure is all of it, and the page where each begins.
type structure map[thing]int64

type tableCols struct {
	table string
	cols  []string
}

// ownOf has the structure of a version, and the columns of its tables, as SQLite itself writes them down.
var ownOf = struct {
	sync.Mutex
	parts map[int]structure
	cols  map[int][]tableCols
}{parts: map[int]structure{}, cols: map[int][]tableCols{}}

func ownStructure(version int) (structure, []tableCols, error) {
	ownOf.Lock()
	defer ownOf.Unlock()
	if s, ok := ownOf.parts[version]; ok {
		return s, ownOf.cols[version], nil
	}
	db, err := sql.Open("sqlite3", "file::memory:")
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	ctx := context.Background()
	c, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer c.Close()
	for _, step := range schema[:version] {
		if _, err := c.ExecContext(ctx, step); err != nil {
			return nil, nil, err
		}
	}
	s, err := structureOf(c)
	if err != nil {
		return nil, nil, err
	}
	var cols []tableCols
	for p := range s {
		if p.kind == "table" && !strings.HasPrefix(p.name, "sqlite_") {
			list, err := columnsOf(c, p.name)
			if err != nil {
				return nil, nil, err
			}
			cols = append(cols, tableCols{p.name, list})
		}
	}
	ownOf.parts[version], ownOf.cols[version] = s, cols
	return s, cols, nil
}

func structureOf(c *sql.Conn) (structure, error) {
	rows, err := c.QueryContext(context.Background(), "select type,name,tbl_name,coalesce(sql,''),coalesce(rootpage,0) from sqlite_master")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	s := structure{}
	for rows.Next() {
		var p thing
		var page int64
		if err := rows.Scan(&p.kind, &p.name, &p.table, &p.sql, &page); err != nil {
			return nil, err
		}
		s[p] = page
	}
	return s, rows.Err()
}

func columnsOf(c *sql.Conn, table string) (list []string, err error) {
	rows, err := c.QueryContext(context.Background(), "select name from pragma_table_xinfo(?) order by cid", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		list = append(list, name)
	}
	return list, rows.Err()
}

func (s structure) same(as structure) bool {
	for p := range s {
		if _, ok := as[p]; !ok {
			return false
		}
	}
	return len(s) == len(as)
}

// table finds a table by its name, however that is written.
func (s structure) table(name string) (thing, bool) {
	for p := range s {
		if p.kind == "table" && strings.EqualFold(p.name, name) {
			return p, true
		}
	}
	return thing{}, false
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// righter puts a structure right in the change that has begun on a connection.
type righter struct {
	c     *sql.Conn
	want  structure
	cols  []tableCols
	have  structure
	was   structure        // when Swarm last looked, or nil
	stray map[string]thing // see strays
}

// putRight makes the structure that of a version of Swarm, and says whether it was another one. If that does not work, the change
// has to be taken back, and nothing may be saved.
func putRight(c *sql.Conn, version int, was structure) (now structure, changed bool, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("the structure of the database is not that of Swarm, and cannot be put right: %w", err)
		}
	}()
	r := righter{c: c, was: was}
	if r.want, r.cols, err = ownStructure(version); err != nil {
		return nil, false, err
	}
	if r.have, err = structureOf(c); err != nil {
		return nil, false, err
	}
	var v int
	if err := c.QueryRowContext(context.Background(), "pragma user_version").Scan(&v); err != nil {
		return nil, false, err
	}
	if v == version && r.have.same(r.want) {
		return r.have, false, nil
	}
	if err := r.notLater(version); err != nil {
		return nil, false, err
	}
	if err := r.right(); err != nil {
		return nil, false, err
	}
	if err := r.exec(fmt.Sprintf("pragma user_version=%d", version)); err != nil {
		return nil, false, err
	}
	if r.have, err = structureOf(c); err == nil && !r.have.same(r.want) {
		err = errors.New("something else is still there")
	}
	return r.have, true, err
}

func (r *righter) exec(q string, args ...any) error {
	_, err := r.c.ExecContext(context.Background(), q, args...)
	return err
}

func (r *righter) look() (err error) {
	r.have, err = structureOf(r.c)
	return err
}

// notLater refuses a database that has something of a later version than it says, so that nothing of that is taken away.
func (r *righter) notLater(version int) error {
	if version == len(schema) {
		return nil
	}
	_, later, err := ownStructure(len(schema))
	if err != nil {
		return err
	}
	for _, l := range later {
		p, there := r.have.table(l.table)
		if !there {
			continue
		}
		i := slices.IndexFunc(r.cols, func(t tableCols) bool { return t.table == l.table })
		if i < 0 {
			return fmt.Errorf("it says that it has version %d, but has the table %s of a later one", version, l.table)
		}
		cols, err := columnsOf(r.c, p.name)
		if err != nil {
			return err
		}
		for _, name := range cols {
			if !slices.Contains(r.cols[i].cols, name) && slices.Contains(l.cols, name) {
				return fmt.Errorf("it says that it has version %d, but has the column %s.%s of a later one", version, l.table, name)
			}
		}
	}
	return nil
}

func (r *righter) right() error {
	// These have no pages of their own. They go first, as the rest would start them, and without reading what they say.
	const loose = "type in ('trigger','view') or coalesce(rootpage,0)=0 and lower(sql) not like 'create table%'"
	var n, cookie int64
	if err := r.c.QueryRowContext(context.Background(), "select count(*) from sqlite_master where "+loose).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		if err := r.c.QueryRowContext(context.Background(), "pragma schema_version").Scan(&cookie); err != nil {
			return err
		}
		if err := r.exec("pragma writable_schema=on"); err != nil {
			return err
		}
		err := r.exec("delete from sqlite_master where " + loose)
		if err == nil {
			err = r.exec(fmt.Sprintf("pragma schema_version=%d", cookie+1)) // or other connections go on with what they know
		}
		if err := errors.Join(err, r.exec("pragma writable_schema=reset")); err != nil {
			return err
		}
	}
	if err := r.look(); err != nil {
		return err
	}
	for p := range r.have {
		if _, ok := r.want[p]; !ok && p.kind == "index" && p.sql != "" {
			if err := r.exec("drop index " + quoted(p.name)); err != nil {
				return err
			}
		}
	}
	var err error
	if r.stray, err = r.strays(); err != nil {
		return err
	}
	for _, t := range r.cols {
		if err := r.table(t, r.stray[t.table]); err != nil {
			return fmt.Errorf("table %s: %w", t.table, err)
		}
	}
	if err := r.look(); err != nil {
		return err
	}
	for p := range r.have {
		if _, ok := r.want[p]; !ok && p.kind == "table" {
			if err := r.exec("drop table if exists " + quoted(p.name)); err != nil {
				return err
			}
		}
	}
	if err := r.look(); err != nil {
		return err
	}
	for _, kind := range []string{"index", "view", "trigger"} {
		for p := range r.want {
			if _, ok := r.have[p]; !ok && p.kind == kind && p.sql != "" {
				if err := r.exec(p.sql); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *righter) some(rows string) (yes bool, err error) {
	err = r.c.QueryRowContext(context.Background(), "select exists("+rows+")").Scan(&yes)
	return yes, err
}

// strays finds tables of Swarm that have another name now, by the name that they had. Such a table begins where Swarm's did
// when it last looked. If that is not known, it has the same columns, and there is none or only an empty one under the name. If both
// have rows of their own, none may be lost, so nothing is changed.
func (r *righter) strays() (map[string]thing, error) {
	list := map[string]thing{}
	for p, page := range r.have {
		if p.kind != "table" || page == 0 || strings.HasPrefix(p.name, "sqlite_") || slices.ContainsFunc(r.cols, func(t tableCols) bool { return strings.EqualFold(t.table, p.name) }) {
			continue
		}
		cols, err := columnsOf(r.c, p.name)
		if err != nil {
			return nil, err
		}
		for _, t := range r.cols {
			at, there := r.have.table(t.table)
			before, known := r.was.table(t.table)
			if known && r.was[before] == page && len(cols) >= len(t.cols) {
				list[t.table] = p
				break
			}
			if len(cols) < len(t.cols) || !slices.Equal(cols[:len(t.cols)], t.cols) {
				continue
			}
			if there && known && r.was[before] == r.have[at] { // it is only like that one
				continue
			}
			away, err := r.some("select 1 from " + quoted(p.name))
			if err != nil {
				return nil, err
			}
			here := false
			if there {
				if here, err = r.some("select 1 from " + quoted(at.name)); err != nil {
					return nil, err
				}
			}
			if !away {
				continue
			}
			if _, taken := list[t.table]; !here && !taken {
				list[t.table] = p
				break
			}
			names := make([]string, len(t.cols))
			for i, name := range t.cols {
				names[i] = quoted(name)
			}
			columns := strings.Join(names, ",")
			more, err := r.some("select " + columns + " from " + quoted(p.name) + " except select " + columns + " from " + quoted(at.name))
			if err != nil {
				return nil, err
			}
			if more {
				return nil, fmt.Errorf("the tables %s and %s both have rows, and it is not known which are those of Swarm", at.name, p.name)
			}
		}
	}
	return list, nil
}

// gone looks at a table that is missing. If its rows can be in one that Swarm does not know, that one may not be lost.
func (r *righter) gone(table string) error {
	if before, ok := r.was.table(table); ok {
		there := false
		for _, page := range r.have {
			there = there || page == r.was[before]
		}
		if !there {
			return nil
		}
	}
	for p, page := range r.have {
		found := false
		for _, s := range r.stray {
			found = found || s == p
		}
		if found || p.kind != "table" || page == 0 || strings.HasPrefix(p.name, "sqlite_") || slices.ContainsFunc(r.cols, func(t tableCols) bool { return strings.EqualFold(t.table, p.name) }) {
			continue
		}
		if rows, err := r.some("select 1 from " + quoted(p.name)); err != nil {
			return err
		} else if rows {
			return fmt.Errorf("it is missing, and its rows can be in the table %s", p.name)
		}
	}
	return nil
}

// table makes a table of Swarm again if it is not as it was, with all of its rows. from is where they are, if not in the table of that name.
func (r *righter) table(t tableCols, from thing) error {
	var want thing
	for p := range r.want {
		if p.kind == "table" && p.name == t.table {
			want = p
		}
	}
	at, there := r.have.table(t.table)
	if from.name == "" && !there {
		if err := r.gone(t.table); err != nil {
			return err
		}
	}
	if from.name == "" {
		if there && at == want {
			return nil
		}
		from = at
	}
	aside := ""
	var cols []string
	var last sql.NullInt64 // the highest number that it gave
	if from.name != "" {
		var err error
		if cols, err = columnsOf(r.c, from.name); err != nil {
			return err
		}
		if err := r.c.QueryRowContext(context.Background(), "select max(seq) from sqlite_sequence where name in (?,?)", from.name, t.table).Scan(&last); err != nil {
			return err
		}
		aside = newID("aside")
		if err := r.exec("alter table " + quoted(from.name) + " rename to " + aside); err != nil {
			return err
		}
	}
	if there && at != from {
		if err := r.exec("drop table " + quoted(at.name)); err != nil {
			return err
		}
	}
	if err := r.exec(want.sql); err != nil {
		return err
	}
	if aside == "" {
		return nil
	}
	var into, out []string
	for i, name := range t.cols {
		source := name
		if n := slices.Index(cols, name); n < 0 || n >= len(t.cols) { // it can have another name now, but it has its place
			if i < len(cols) && !slices.Contains(t.cols, cols[i]) {
				source = cols[i]
			} else if n < 0 {
				continue
			}
		}
		into, out = append(into, quoted(name)), append(out, quoted(source))
	}
	if len(into) > 0 {
		if err := r.exec("insert into " + quoted(t.table) + "(" + strings.Join(into, ",") + ") select " + strings.Join(out, ",") + " from " + aside); err != nil {
			return err
		}
	}
	if err := r.exec("drop table " + aside); err != nil {
		return err
	}
	if last.Valid && strings.Contains(strings.ToLower(want.sql), "autoincrement") {
		if err := r.exec("delete from sqlite_sequence where name=?", t.table); err != nil {
			return err
		}
		return r.exec("insert into sqlite_sequence(name,seq) values(?,?)", t.table, last.Int64)
	}
	return nil
}

// righted does that in a change of its own.
func righted(w *sql.Conn) (err error) {
	ctx := context.Background()
	if _, err = w.ExecContext(ctx, "begin immediate"); err != nil {
		return err
	}
	if _, _, err = putRight(w, len(schema), nil); err == nil {
		_, err = w.ExecContext(ctx, "commit")
	}
	if err != nil {
		w.ExecContext(ctx, "rollback")
	}
	return err
}
