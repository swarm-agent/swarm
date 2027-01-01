package core

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"swarm/internal/files"
	"swarm/wire"
)

// Agents and chats keep files in one folder, and Swarm keeps every version: see docs/files.md. They are ordinary files that anybody
// can change in any way, so Swarm looks what changed. What it writes itself, for a tool, it knows for certain.

const (
	tagsEnd  = ".tags" // stands behind the name of a file for the one with its tags
	mostTags = 20
	longTag  = 40   // letters
	tagsSize = 2000 // bytes; a larger file with that end is an ordinary one

	lookEvery   = 30 * time.Second // at all files, for what the system does not tell
	lookAlone   = 5 * time.Second  // the same where it tells nothing
	halfWritten = 2 * time.Second  // a file that changed so lately can be half-written, if nobody said that it is done
	goneAfter   = time.Second      // editors replace a file by deleting it first
	takenAtOnce = 64               // files that are saved together
	readAtOnce  = 8                // of these: each waits for the disk
	heldMost    = time.Second      // that a command waits for a look
	large       = 64 << 20         // bytes of a file that is not read again without need
)

// fileRow is a file with its newest version.
type fileRow struct {
	ID, Path, Hash, By string
	N                  int
	At, Modified, Size int64
	Maybe              []string // sessions
	Stamp              string
	Turn               string   // in which it came up; empty: no later state replaces it
	Aside              int      // states in between that are kept beside it
	Tags               []string // that it says, if it is one for tags
}

// tagged gives the path of the file that this one has the tags of, if it is for that.
func (f fileRow) tagged() (string, bool) {
	of, is := strings.CutSuffix(f.Path, tagsEnd)
	return of, is && f.Size <= tagsSize
}

type shelf struct {
	*files.Folder
	ctx     context.Context
	end     context.CancelFunc
	loop    sync.WaitGroup
	watcher *files.Watcher // nil if the system tells nothing
	deaf    bool           // it does not tell of every folder, which was logged
	asks    chan chan struct{}
	wake    chan struct{}

	dmu   sync.Mutex
	dirty map[string]bool
	all   bool // look at everything

	mu      sync.Mutex // whoever saves versions
	known   map[string]fileRow
	missing map[string]away
	uses    map[string]using   // by session
	writing map[string]writing // by path: what is not saved yet
	wrong   string
}

// away is a file that is not there any more, and perhaps comes back at once.
type away struct {
	since time.Time
	maybe []string
	turn  string
}

// using is a session with commands that run now and name the folder.
type using struct {
	commands int
	turn     string // of the last one
}

// writing is what Swarm writes into a file for a session.
type writing struct{ hash, by, turn string }

// turn names what a session works on now, from the moment it began, or last ended a turn, until it ends this one. It is the same
// after Swarm was killed in between, and while messages come that it reads on the way.
func (c *Core) turn(session string) (turn string, err error) {
	err = c.r.QueryRow(`select id||' '||since||' '||coalesce((select step from messages where session=s.id and role='assistant' and calls='' order by n desc limit 1),0)
		from sessions s where id=?`, session).Scan(&turn)
	return
}

func (c *Core) openShelf(dir string) error {
	f, err := files.Open(dir)
	if err != nil {
		return err
	}
	s := &shelf{Folder: f, asks: make(chan chan struct{}), wake: make(chan struct{}, 1), dirty: map[string]bool{}, all: true,
		known: map[string]fileRow{}, missing: map[string]away{}, uses: map[string]using{}, writing: map[string]writing{}}
	s.ctx, s.end = context.WithCancel(context.Background())
	c.shelf = s
	rows, err := c.r.Query("select f.id,f.path,f.stamp,f.tags,v.n,v.at,v.modified,v.size,v.hash,v.by,v.maybe,v.turn," + asideCount + " from files f join versions v on v.file=f.id and v.n=f.n")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r fileRow
		var tags, maybe string
		if err := rows.Scan(&r.ID, &r.Path, &r.Stamp, &tags, &r.N, &r.At, &r.Modified, &r.Size, &r.Hash, &r.By, &maybe, &r.Turn, &r.Aside); err != nil {
			return err
		}
		if err := errors.Join(json.Unmarshal([]byte(tags), &r.Tags), json.Unmarshal([]byte(maybe), &r.Maybe)); err != nil {
			return err
		}
		s.known[r.Path] = r
	}
	if err := rows.Err(); err != nil {
		return err
	}
	left, err := c.r.Query("select path,hash,by,turn from writing")
	if err != nil {
		return err
	}
	defer left.Close()
	for left.Next() {
		var p string
		var w writing
		if err := left.Scan(&p, &w.hash, &w.by, &w.turn); err != nil {
			return err
		}
		s.writing[p] = w
	}
	return left.Err()
}

func (s *shelf) close() {
	s.end()
	s.loop.Wait()
	s.Folder.Close()
}

// changed notes a path to look at, or with an empty one everything.
func (s *shelf) changed(p string) {
	s.dmu.Lock()
	if p == "" {
		s.all = true
	} else {
		s.dirty[p] = true
	}
	s.dmu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// keepFiles looks at the folder until Swarm ends.
func (c *Core) keepFiles() {
	s := c.shelf
	defer s.loop.Done()
	var err error
	every := lookEvery
	if s.watcher, err = s.Watch(s.changed); err != nil {
		every = lookAlone
		log.Printf("changes of files are only seen every %v: %v", every, err)
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	again := time.NewTimer(0)
	for {
		var asked []chan struct{}
		select {
		case <-s.wake:
		case <-again.C:
		case <-tick.C:
			s.changed("")
		case a := <-s.asks:
			asked = append(asked, a)
			s.changed("")
		case <-s.ctx.Done():
			return
		}
		for more := true; more; {
			select {
			case a := <-s.asks:
				asked = append(asked, a)
				s.changed("")
			default:
				more = false
			}
		}
		if wait := c.lookAtFiles(); wait > 0 {
			again.Reset(wait)
		}
		for _, a := range asked {
			close(a)
		}
	}
}

// change is what became of a file.
type change struct {
	path string
	files.Taken
	by    string
	maybe []string
	turn  string // of the one session that made it or can have
}

// lookAtFiles keeps what changed. If it has to look again before something happens, it says when.
func (c *Core) lookAtFiles() (again time.Duration) {
	s := c.shelf
	later := func(d time.Duration) {
		if again == 0 || d < again {
			again = d
		}
	}
	if s.watcher != nil {
		s.watcher.Drain()
	}
	s.dmu.Lock()
	look, all := s.dirty, s.all
	s.dirty, s.all = map[string]bool{}, false
	s.dmu.Unlock()
	s.mu.Lock()
	known := maps.Clone(s.known)
	for p := range look { // Swarm wrote it itself: a large file is not read once more for that
		if k := known[p]; k.Size >= large {
			if i, err := s.Look(p); err == nil && files.Stamp(i) == k.Stamp {
				delete(look, p)
			}
		}
	}
	for p := range s.missing {
		look[p] = true
	}
	s.mu.Unlock()

	var wrong error
	if all {
		seen := map[string]bool{}
		wrong = s.Walk(s.ctx, func(dir string) {
			if s.watcher != nil {
				if err := s.watcher.Add(dir); err != nil && !errors.Is(err, fs.ErrNotExist) && !s.deaf {
					s.deaf = true
					log.Printf("changes in a folder for files are only seen every %v: %v", lookEvery, err)
				}
			}
		}, func(p string, i fs.FileInfo) {
			seen[p] = true
			if k, ok := known[p]; ok && k.Hash != "" && k.Stamp == files.Stamp(i) {
				return
			}
			if age := time.Since(i.ModTime()); age >= 0 && age < halfWritten && !look[p] {
				s.dmu.Lock()
				s.all = true
				s.dmu.Unlock()
				later(halfWritten)
				return
			}
			look[p] = true
		})
		for p, k := range known {
			if k.Hash != "" && !seen[p] {
				look[p] = true
			}
		}
	}
	var changes []change
	save := func() {
		if len(changes) == 0 {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		now := slices.DeleteFunc(changes, func(ch change) bool {
			is, was := s.known[ch.path], known[ch.path]
			newer := is.N != was.N || is.Hash != was.Hash || is.Stamp != was.Stamp // Swarm wrote there since
			if !newer && ch.Hash != "" {
				_, err := os.Stat(s.Content(ch.Hash)) // it can have been that of a state that was replaced since
				newer = err != nil
			}
			if newer {
				s.changed(ch.path)
			}
			return newer
		})
		for i := range now {
			if now[i].Hash != "" {
				s.whose(&now[i])
			}
		}
		if err := c.saveFiles(now); err != nil && !errors.Is(err, ErrClosed) {
			wrong = err
			s.changed("")
		}
		changes = nil
	}
	handle := func(p string, t files.Taken, err error) {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			s.mu.Lock()
			m, was := s.missing[p]
			if !was {
				m.since = time.Now()
				m.maybe, m.turn = s.users()
			}
			if k := s.known[p]; k.Hash == "" {
				delete(s.missing, p)
			} else if age := time.Since(m.since); age < goneAfter {
				s.missing[p] = m
				later(goneAfter - age + time.Millisecond)
			} else {
				delete(s.missing, p)
				changes = append(changes, change{path: p, maybe: m.maybe, turn: m.turn})
			}
			s.mu.Unlock()
			return
		case errors.Is(err, files.ErrMoving):
			s.dmu.Lock()
			s.all = true // it is taken when it is closed, or when nothing came for a while
			s.dmu.Unlock()
			later(halfWritten)
			return
		case err != nil:
			wrong = fmt.Errorf("%s: %w", p, err)
			return
		}
		s.mu.Lock()
		delete(s.missing, p)
		s.mu.Unlock()
		changes = append(changes, change{path: p, Taken: t})
	}
	for some := range slices.Chunk(slices.Sorted(maps.Keys(look)), takenAtOnce) {
		taken, errs := make([]files.Taken, len(some)), make([]error, len(some))
		var reads sync.WaitGroup
		lanes := make(chan struct{}, readAtOnce)
		for i, p := range some {
			lanes <- struct{}{}
			reads.Go(func() { taken[i], errs[i] = s.Take(s.ctx, p); <-lanes })
		}
		reads.Wait()
		if s.ctx.Err() != nil {
			return 0
		}
		for i, p := range some {
			handle(p, taken[i], errs[i])
		}
		save()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ctx.Err() != nil:
	case wrong != nil:
		if s.wrong != wrong.Error() {
			log.Printf("not every change of the files is kept: %v", wrong)
		}
		s.wrong = wrong.Error()
	case all:
		s.wrong = ""
		if again == 0 && len(s.writing) > 0 { // it was killed before it wrote them
			var drop []string
			if err := c.write(context.Background(), nil, func(t *Tx) (err error) {
				hashes := map[string]bool{}
				for _, w := range s.writing {
					hashes[w.hash] = true
				}
				if drop, err = unused(t, hashes); err == nil {
					_, err = t.exec("delete from writing")
				}
				return err
			}); err == nil {
				clear(s.writing)
				for _, h := range drop {
					s.Drop(h)
				}
			}
		}
	}
	return again
}

// users are the sessions with a command that runs now and names the folder. If it is only one, turn is what it works on.
func (s *shelf) users() (all []string, turn string) { // mu is held
	if all = slices.Sorted(maps.Keys(s.uses)); len(all) == 1 {
		turn = s.uses[all[0]].turn
	}
	return
}

// whose says who made a change that Swarm found, or can have.
func (s *shelf) whose(ch *change) { // mu is held
	if w, ok := s.writing[ch.path]; ok && w.hash == ch.Hash {
		ch.by, ch.turn = w.by, w.turn
	} else {
		ch.maybe, ch.turn = s.users()
	}
}

// saveFiles makes versions of what changed, one after the other. What has the content that is known already is none, and what the
// newest version was made in the same turn as replaces that.
func (c *Core) saveFiles(changes []change) error { // mu of the shelf is held
	s := c.shelf
	next := map[string]fileRow{}
	now := func(p string) (fileRow, bool) {
		if r, ok := next[p]; ok {
			return r, true
		}
		r, ok := s.known[p]
		return r, ok
	}
	type save struct {
		fileRow
		was *fileRow // that it replaces
	}
	var rows []save
	var wrote []string // by Swarm itself
	for _, ch := range changes {
		if ch.by != "" {
			wrote = append(wrote, ch.path)
		}
		r, there := now(ch.path)
		if ch.Hash == r.Hash {
			if there && ch.Hash != "" && ch.Stamp != r.Stamp {
				r.Stamp = ch.Stamp
				next[ch.path] = r
			}
			continue
		}
		if !there {
			r = fileRow{ID: newID("f"), Path: ch.path}
		}
		var was *fileRow
		if ch.turn != "" && ch.turn == r.Turn {
			last := r
			was = &last
		} else {
			r.N, r.Aside, r.Turn = r.N+1, 0, ch.turn
		}
		r.Hash, r.Size, r.Modified, r.Stamp, r.By, r.Maybe, r.Tags = ch.Hash, ch.Size, ch.Modified, ch.Stamp, ch.by, ch.maybe, nil
		if _, is := r.tagged(); is && r.Hash != "" {
			if text, err := os.ReadFile(s.Content(r.Hash)); err != nil {
				return err
			} else {
				r.Tags = tagsIn(string(text))
			}
		}
		next[ch.path] = r
		rows = append(rows, save{r, was})
	}
	if len(next) == 0 && len(wrote) == 0 {
		return nil
	}
	var drop []string
	err := c.write(context.Background(), nil, func(t *Tx) error {
		tell, gone := map[string]bool{}, map[string]bool{}
		for _, r := range rows {
			maybe, err := json.Marshal(r.Maybe)
			if err != nil {
				return err
			}
			if _, err := t.exec("insert into versions(file,n,at,modified,size,hash,by,maybe,turn) values(?,?,?,?,?,?,?,?,?) on conflict(file,n) do update set at=excluded.at, modified=excluded.modified, size=excluded.size, hash=excluded.hash, by=excluded.by, maybe=excluded.maybe", r.ID, r.N, t.now, r.Modified, r.Size, r.Hash, r.By, string(maybe), r.Turn); err != nil {
				return err
			}
			last := next[r.Path]
			last.At = t.now
			if was := r.was; was != nil && was.Hash != "" && was.By != "" {
				gone[was.Hash] = true
			} else if was != nil && was.Hash != "" { // it can have been the person's
				maybe, err := json.Marshal(was.Maybe)
				if err != nil {
					return err
				}
				if _, err := t.exec("insert or ignore into aside(file,n,at,modified,size,hash,maybe) select ?1,?2,?3,?4,?5,?6,?7 where not exists(select 1 from versions where file=?1 and hash=?6)",
					was.ID, was.N, cmp.Or(was.At, t.now), was.Modified, was.Size, was.Hash, string(maybe)); err != nil {
					return err
				}
				if err := t.row("select count(*) from aside where file=? and n=?", was.ID, was.N).Scan(&last.Aside); err != nil {
					return err
				}
			}
			about, is := r.tagged()
			if !is {
				about = r.Path
			}
			tell[about] = true
			next[r.Path] = last
		}
		var err error
		if drop, err = unused(t, gone); err != nil {
			return err
		}
		for _, p := range wrote {
			if _, err := t.exec("delete from writing where path=?", p); err != nil {
				return err
			}
		}
		for _, r := range next {
			tags, err := json.Marshal(r.Tags)
			if err != nil {
				return err
			}
			if _, err := t.exec("insert into files(id,path,n,stamp,tags) values(?,?,?,?,?) on conflict(id) do update set n=excluded.n, stamp=excluded.stamp, tags=excluded.tags", r.ID, r.Path, r.N, r.Stamp, string(tags)); err != nil {
				return err
			}
		}
		for _, p := range slices.Sorted(maps.Keys(tell)) {
			r, ok := now(p)
			if !ok { // tags for a file that is not there
				continue
			}
			who, err := makers(t.conn, r)
			if err != nil {
				return err
			}
			f := r.wire(who, now)
			if err := t.event(wire.Event{File: &f}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		maps.Copy(s.known, next)
		for _, p := range wrote {
			delete(s.writing, p)
		}
		for _, h := range drop { // what is read at the same time is looked at again: see lookAtFiles
			s.Drop(h)
		}
	}
	return err
}

// unused gives those contents that no version has, nor what is kept beside one.
func unused(t *Tx, hashes map[string]bool) (none []string, err error) {
	for h := range hashes {
		var used bool
		if err := t.row("select exists(select 1 from versions where hash=?1) or exists(select 1 from aside where hash=?1)", h).Scan(&used); err != nil {
			return nil, err
		}
		if !used {
			none = append(none, h)
		}
	}
	return none, nil
}

// tagsIn reads the tags in a text: words, with spaces, commas or lines between them.
func tagsIn(text string) (tags []string) {
	if !utf8.ValidString(text) {
		return nil
	}
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n,;", r) }) {
		if w = tagOf(w); w != "" && utf8.RuneCountInString(w) <= longTag && !slices.Contains(tags, w) && len(tags) < mostTags {
			tags = append(tags, w)
		}
	}
	return
}

// tagOf is a tag as it is compared and shown.
func tagOf(w string) string { return strings.ToLower(strings.TrimLeft(strings.TrimSpace(w), "#")) }

type asker interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

// makers finds all that these files name.
func makers(db asker, rows ...fileRow) (map[string]wire.Maker, error) {
	who := map[string]wire.Maker{}
	for _, r := range rows {
		for _, id := range append([]string{r.By}, r.Maybe...) {
			if id != "" {
				who[id] = wire.Maker{Session: id}
			}
		}
	}
	if len(who) == 0 {
		return who, nil
	}
	ids, err := json.Marshal(slices.Collect(maps.Keys(who)))
	if err != nil {
		return nil, err
	}
	list, err := db.QueryContext(context.Background(), "select id,kind,title,case kind when 'task' then chat else '' end from sessions where id in (select value from json_each(?))", string(ids))
	if err != nil {
		return nil, err
	}
	defer list.Close()
	for list.Next() {
		var m wire.Maker
		if err := list.Scan(&m.Session, &m.Kind, &m.Title, &m.Chat); err != nil {
			return nil, err
		}
		who[m.Session] = m
	}
	return who, list.Err()
}

func (f fileRow) version(who map[string]wire.Maker) wire.FileVersion {
	v := wire.FileVersion{N: f.N, At: f.At, Modified: f.Modified, Size: f.Size, Hash: f.Hash, Deleted: f.Hash == "", Aside: f.Aside}
	if m, ok := who[f.By]; ok {
		v.By = &m
	}
	for _, id := range f.Maybe {
		v.Maybe = append(v.Maybe, who[id])
	}
	return v
}

func (f fileRow) wire(who map[string]wire.Maker, get func(p string) (fileRow, bool)) wire.File {
	w := wire.File{ID: f.ID, Path: f.Path, FileVersion: f.version(who)}
	if t, ok := get(f.Path + tagsEnd); ok {
		w.Tags = t.Tags
	}
	return w
}

// its finds the versions that a session or one of its tasks made or can have, by file.
func (c *Core) its(ctx context.Context, session string) (map[string]*wire.Its, error) {
	var there bool
	if err := c.r.QueryRowContext(ctx, "select exists(select 1 from sessions where id=?)", session).Scan(&there); err != nil {
		return nil, err
	} else if !there {
		return nil, notThere{fmt.Errorf("there is no session %s", session)}
	}
	rows, err := c.r.QueryContext(ctx, `with own as materialized (select id from sessions where id=?1 union select id from sessions where chat=?1 and kind='task')
		select file,n,0 from versions where by<>'' and by in own
		union all select file,n,1 from versions where maybe<>'null' and exists(select 1 from json_each(maybe) where value in own)
		order by 1,2`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := map[string]*wire.Its{}
	for rows.Next() {
		var file string
		var n int
		var maybe bool
		if err := rows.Scan(&file, &n, &maybe); err != nil {
			return nil, err
		}
		i := all[file]
		if i == nil {
			i = &wire.Its{}
			all[file] = i
		}
		if maybe {
			i.Maybe = append(i.Maybe, n)
		} else {
			i.By = append(i.By, n)
		}
	}
	return all, rows.Err()
}

// at says whether a file is one of these paths, or directly in one of them that ends with a slash. "/" is the folder for files itself.
func at(paths []string, p string) bool {
	dir, _ := path.Split(p)
	return slices.Contains(paths, p) || slices.Contains(paths, cmp.Or(dir, "/"))
}

// Files lists the files, those that changed last first.
func (c *Core) Files(ctx context.Context, q wire.FilesQuery) (out wire.Files, err error) {
	c.hub.mu.Lock()
	out.Seq = c.hub.head // before the rest, as in Sessions
	c.hub.mu.Unlock()
	s := c.shelf
	out.Folder, out.Files, out.Tags = s.Dir, []wire.File{}, []wire.TagUse{}
	s.mu.Lock()
	known := maps.Clone(s.known)
	out.Wrong = s.wrong
	s.mu.Unlock()
	get := func(p string) (fileRow, bool) { r, ok := known[p]; return r, ok }
	var its map[string]*wire.Its
	if q.Session != "" {
		if its, err = c.its(ctx, q.Session); err != nil {
			return out, err
		}
	}
	used := map[string]int{}
	var want []string
	for _, t := range q.Tags {
		want = append(want, tagOf(t))
	}
	var list []fileRow
	for _, r := range known {
		if _, is := r.tagged(); is || r.Hash == "" && !q.Deleted || q.Session != "" && its[r.ID] == nil || len(q.Paths) > 0 && !at(q.Paths, r.Path) {
			continue
		}
		tags := known[r.Path+tagsEnd].Tags
		for _, t := range tags {
			used[t]++
		}
		if slices.ContainsFunc(want, func(t string) bool { return !slices.Contains(tags, t) }) ||
			q.Before > 0 && (r.At > q.Before || r.At == q.Before && r.ID <= q.BeforeID) {
			continue
		}
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b fileRow) int { return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID)) })
	list = list[:min(len(list), q.Limit)]
	who, err := makers(c.r, list...)
	if err != nil {
		return out, err
	}
	for _, r := range list {
		f := r.wire(who, get)
		f.Its = its[r.ID]
		out.Files = append(out.Files, f)
	}
	for _, t := range slices.Sorted(maps.Keys(used)) {
		out.Tags = append(out.Tags, wire.TagUse{Tag: t, Files: used[t]})
	}
	return out, ctx.Err()
}

func (c *Core) file(id string) (r fileRow, get func(p string) (fileRow, bool), err error) {
	s := c.shelf
	s.mu.Lock()
	known := maps.Clone(s.known)
	s.mu.Unlock()
	for _, r := range known {
		if r.ID == id {
			return r, func(p string) (fileRow, bool) { r, ok := known[p]; return r, ok }, nil
		}
	}
	return r, nil, notThere{fmt.Errorf("there is no file %s", id)}
}

const (
	asideCount  = "(select count(*) from aside a where a.file=v.file and a.n=v.n)"
	versionCols = "select n,at,modified,size,hash,by,maybe," + asideCount + " from versions v where file=?"
)

func scanVersion(row scanner) (r fileRow, err error) {
	var maybe string
	if err = row.Scan(&r.N, &r.At, &r.Modified, &r.Size, &r.Hash, &r.By, &maybe, &r.Aside); err == nil {
		err = json.Unmarshal([]byte(maybe), &r.Maybe)
	}
	return
}

// FileVersions gives a file with its versions, the newest first. before is a number, or 0 for the newest.
func (c *Core) FileVersions(ctx context.Context, id string, before int64, limit int) (out wire.FileVersions, err error) {
	f, get, err := c.file(id)
	if err != nil {
		return out, err
	}
	rows, err := c.r.QueryContext(ctx, versionCols+" and (?=0 or n<?) order by n desc limit ?", id, before, before, limit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	list := []fileRow{f}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return out, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	who, err := makers(c.r, list...)
	if err != nil {
		return out, err
	}
	out.File, out.Versions = f.wire(who, get), []wire.FileVersion{}
	for _, v := range list[1:] {
		out.Versions = append(out.Versions, v.version(who))
	}
	return out, nil
}

// FileContent opens a version of a file, or with aside, from 1, a state in between that is kept beside it. stays says that this
// content never changes: that of the newest version can.
func (c *Core) FileContent(ctx context.Context, id string, n, aside int64) (name string, v wire.FileVersion, stays bool, content *os.File, err error) {
	f, _, err := c.file(id)
	if err != nil {
		return "", v, false, nil, err
	}
	stays = aside > 0 || n < int64(f.N)
	last := ""
	for {
		row := c.r.QueryRowContext(ctx, versionCols+" and n=?", id, n)
		if aside > 0 {
			row = c.r.QueryRowContext(ctx, "select n,at,modified,size,hash,'',maybe,0 from aside where file=? and n=? order by rowid limit 1 offset ?", id, n, aside-1)
		}
		r, err := scanVersion(row)
		if errors.Is(err, sql.ErrNoRows) || err == nil && r.Hash == "" {
			err = notThere{fmt.Errorf("%s has no content under the number %d", f.Path, n)}
		}
		if err != nil {
			return "", v, false, nil, err
		}
		content, err = os.Open(c.shelf.Content(r.Hash))
		if errors.Is(err, fs.ErrNotExist) {
			if r.Hash != last { // it can have been replaced in this moment
				last = r.Hash
				continue
			}
			err = notThere{fmt.Errorf("version %d of %s is no longer on the disk: somebody else than Swarm deleted it", n, f.Path)}
		}
		return path.Base(f.Path), r.version(nil), stays, content, err
	}
}

// contents are all that has to be in the folder versions.
const contents = "select hash,size from versions where hash<>'' union select hash,size from aside"

// checkFiles finds versions whose content is not whole.
func checkFiles(dir string, r *sql.DB) (bad []string, err error) {
	f, err := files.Open(dir)
	if err != nil {
		return nil, err
	}
	rows, err := r.Query(contents)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		var size int64
		if err := rows.Scan(&hash, &size); err != nil {
			return nil, err
		}
		if s, err := os.Stat(f.Content(hash)); err != nil {
			bad = append(bad, fmt.Sprintf("a version of a file is not there: %v", err))
		} else if s.Size() != size {
			bad = append(bad, fmt.Sprintf("a version of a file, %s, has %d bytes and not %d", hash, s.Size(), size))
		}
	}
	return bad, rows.Err()
}

// Shelf is the folder for files as one session reaches it. Paths begin with Dir.
type Shelf struct {
	c       *Core
	session string
}

func (c *Core) Shelf(session string) *Shelf { return &Shelf{c, session} }

func (s *Shelf) Dir() string { return s.c.shelf.Dir }

// Has says whether a path is in the folder, or the folder itself.
func (s *Shelf) Has(p string) bool { _, ok := s.c.shelf.Inside(p); return ok }

func (s *Shelf) in(p string) (string, error) {
	rel, ok := s.c.shelf.Inside(p)
	if !ok {
		return "", refuse("%s is not in the folder for files, %s", p, s.Dir())
	}
	if files.Hidden(rel) {
		return "", refuse("Swarm keeps no file here whose name, or that of its folder, begins with a dot or ends with ~: %s", rel)
	}
	return rel, nil
}

func (s *Shelf) Read(p string) (string, error) {
	p, err := s.in(p)
	if err != nil {
		return "", err
	}
	return s.c.shelf.Read(p)
}

func (s *Shelf) IsDir(p string) bool {
	p, err := s.in(p)
	return err == nil && s.c.shelf.IsDir(p)
}

func (s *Shelf) List(p string) ([]string, error) {
	p, err := s.in(p)
	if err != nil {
		return nil, err
	}
	return s.c.shelf.List(p)
}

func (s *Shelf) Search(ctx context.Context, pattern, p, names string) ([]string, error) {
	p, err := s.in(p)
	if err != nil {
		return nil, err
	}
	return s.c.shelf.Search(ctx, pattern, p, names)
}

// Write makes a new version of a file, and it is known who did.
func (s *Shelf) Write(p, text string) error {
	_, err := s.Save(p, strings.NewReader(text), int64(len(text)))
	return err
}

// Fits says why there can be no file with this path.
func (s *Shelf) Fits(p string) error {
	p, err := s.in(p)
	if err != nil {
		return err
	}
	if p == "." {
		return refuse("give the file a name")
	}
	return s.c.shelf.Fits(p)
}

// Save is Write for what is read bit by bit, however large, and gives the number of the version. If it cannot be read to its end,
// nothing has changed. size is what is expected, or -1.
func (s *Shelf) Save(p string, from io.Reader, size int64) (n int, err error) {
	if err := s.Fits(p); err != nil {
		return 0, err
	}
	p, err = s.in(p)
	if err != nil {
		return 0, err
	}
	f := s.c.shelf
	d, err := f.Draft(from, size)
	if err != nil {
		return 0, err
	}
	defer d.Drop()
	f.mu.Lock()
	defer f.mu.Unlock()
	turn, err := s.c.turn(s.session)
	if err != nil {
		return 0, err
	}
	// What somebody else wrote and Swarm has not seen yet is a version of its own.
	if i, err := f.Look(p); err == nil && files.Stamp(i) != f.known[p].Stamp {
		t, err := f.Take(f.ctx, p)
		if err == nil {
			ch := change{path: p, Taken: t}
			f.whose(&ch)
			err = s.c.saveFiles([]change{ch})
		}
		if err != nil {
			return 0, fmt.Errorf("nothing was written, because what is in %s now could not be kept: %w", p, err)
		}
	}
	w := writing{d.Hash, s.session, turn}
	if err := s.c.write(context.Background(), nil, func(t *Tx) error {
		_, err := t.exec("insert or replace into writing(path,hash,by,turn) values(?,?,?,?)", p, w.hash, w.by, w.turn)
		return err
	}); err != nil {
		return 0, err
	}
	f.writing[p] = w
	t, err := f.Put(p, d)
	if err != nil {
		delete(f.writing, p)
		s.c.unwrite(p, d.Hash)
		return 0, err
	}
	delete(f.missing, p)
	err = s.c.saveFiles([]change{{path: p, Taken: t, by: s.session, turn: turn}})
	return f.known[p].N, err
}

// unwrite takes back what was noted before a file was to be written, and its content, which can be large.
func (c *Core) unwrite(p, hash string) { // mu of the shelf is held
	var drop []string
	if err := c.write(context.Background(), nil, func(t *Tx) (err error) {
		if _, err = t.exec("delete from writing where path=?", p); err == nil {
			drop, err = unused(t, map[string]bool{hash: true})
		}
		return err
	}); err != nil {
		return // the next start does it
	}
	for _, h := range drop {
		c.shelf.Drop(h)
	}
}

// Named says whether a line of shell names the folder.
func (s *Shelf) Named(line string) bool {
	dir := s.Dir()
	return strings.Contains(line, "SWARM_FILES") || strings.Contains(line, dir) || strings.Contains(line, path.Join(filepath.Base(filepath.Dir(dir)), files.Name))
}

// Uses is called before a command that names the folder, and done after it. Swarm looks at the folder both times, so what changed
// in between can be from this command. It is not certain: others can change files at the same time.
func (s *Shelf) Uses() (done func()) {
	f := s.c.shelf
	look := func(then func()) {
		seen, over := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(over)
			select {
			case f.asks <- seen:
				select {
				case <-seen:
				case <-f.ctx.Done():
				}
			case <-f.ctx.Done():
			}
			then()
		}()
		select {
		case <-over:
		case <-time.After(heldMost): // it reads a large file
		}
	}
	look(func() {})
	turn, err := s.c.turn(s.session)
	if err != nil {
		log.Printf("what a command does to files is not seen as one turn: %v", err)
	}
	f.mu.Lock()
	f.uses[s.session] = using{f.uses[s.session].commands + 1, turn}
	f.mu.Unlock()
	return func() {
		look(func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			if u := f.uses[s.session]; u.commands > 1 {
				f.uses[s.session] = using{u.commands - 1, u.turn}
			} else {
				delete(f.uses, s.session)
			}
		})
	}
}
