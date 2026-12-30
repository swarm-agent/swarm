package core

import (
	"database/sql"
	"slices"
)

// Trial updates a copy of the database, which lies there alone, and gives what the update broke in it. What was damaged
// before is not named: a newer Swarm can be the one that repairs it. The contents of files are not looked for, as they are
// in the folder of the real one.
func Trial(dir string) ([]string, error) {
	questions := append(slices.Clone(damage), "select 'a version of a file has no right content: '||hash from ("+contents+") where length(hash)<>64 or size<0")
	type answer struct {
		bad []string
		err error // such as a column that only the update makes: then nobody can say what was damaged before
	}
	was := make([]answer, len(questions))
	old, err := sql.Open("sqlite3", fileOf(dir)+"?_pragma=query_only(1)")
	if err != nil {
		return nil, err
	}
	for i, q := range questions {
		was[i].bad, was[i].err = ask(old, q)
	}
	if err := old.Close(); err != nil {
		return nil, err
	}
	w, wdb, r, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	defer wdb.Close()
	defer w.Close()
	defer r.Close()
	if err := righted(w); err != nil {
		return nil, err
	}
	var bad []string
	broken := was[0].err != nil || len(was[0].bad) > 0 // the file itself was, so some of it can be unreadable for any Swarm
	for i, q := range questions {
		now, err := ask(r, q)
		switch was := was[i]; {
		case err != nil && !(broken && was.err != nil && was.err.Error() == err.Error()):
			return nil, err
		case was.err != nil:
		case i == 0 && broken: // it names pages, which are others after an update
		default:
			bad = append(bad, slices.DeleteFunc(now, func(b string) bool { return slices.Contains(was.bad, b) })...)
		}
	}
	return bad, nil
}
