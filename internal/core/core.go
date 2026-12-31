package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/wire"
)

const keepEvents = 7 * 24 * time.Hour // a client away for longer loads everything again

const shortInput = 1000 // bytes; longer inputs of a call are left out of events

// Refused is an error the caller can fix.
type Refused struct{ error }

var (
	ErrNotFound = errors.New("not found")
	errStopped  = errors.New("stopped")
	errDropped  = fmt.Errorf("%w by its chat", errStopped)
	errLed      = fmt.Errorf("%w by the companion", errStopped)
	errClosing  = errors.New("closing")

	// ErrUpdate is why agents and their commands end when Swarm goes over to a newer version.
	ErrUpdate = fmt.Errorf("%w for a newer version", errClosing)
)

type Core struct {
	w         *sql.Conn
	wdb, r    *sql.DB
	reads     reads
	album     *album
	pdfs      *album // that the person sent, as were
	media     *album // sound and videos, and
	pdfTexts  *album // what a service read from them for money
	shelf     *shelf // see files.go
	providers provider.Set
	workshop  Workshop
	desk      Desk
	judge     *permit.Judge
	steps     *permit.Judge // of what is done in the person's Chrome
	calls     *permit.Judge // of tools of MCP servers
	chromes   chromes       // see browser.go
	place     string
	tell      func(title, text string) // shows the person something outside the app
	hub       hub
	ops       chan *op
	quit      chan struct{}      // the writer finishes what is queued and ends
	written   chan struct{}      // the writer has ended
	closed    chan struct{}      // Close has begun: stop trying again
	happened  chan struct{}      // there can be something to tell the companion
	bell      chan struct{}      // a new automation may be the next one
	companion string             // the ID of its session, see companion.go
	counts    wire.Counts        // what clients were told last; only the writer changes it
	seen      int64              // this and the next: see begin in own.go; only the writer uses them
	last      int64              // the newest message that Swarm wrote
	kept      map[string]goalRow // the goals, which only the writer uses; see own.go

	open map[string]questionRow // the open questions, the same
	asks map[string]asking      // the commands that wait, are being checked or were just answered, by their session, the same

	structure structure // of the database, as Swarm left it, see structure.go; only the writer uses this and the next
	fault     string    // why what another program wrote cannot be undone, as the person was told

	opened    time.Time
	terminals map[string]int // how many terminals say that they run a command, by its question; under mu, see handed.go

	mu      sync.Mutex
	runs    map[string]*run
	lanes   map[string]chan struct{} // for each repository: who lands work there now
	free    chan struct{}            // see freed
	asked   map[string]chan struct{} // agents that wait for the person's answer, or rest
	coded   map[string]shown         // the command that a terminal showed last, by its session; see permit.go
	waiting map[string]chan struct{} // agents in the tool wait; see unread.go
	closing bool
	held    chan struct{}     // while no agent may begin; see hold.go
	set     map[string]string // the settings; see own.go
	designs []wire.Design     // the one that the companion wears, then those before it; only the writer changes them
	bonds   bonds             // see joined.go; only the writer changes them
	tried   tried             // see draw.go
	later   map[string]*Live  // who begins after that
	quiet   map[string]bool   // agents that only wait
	voices  sync.WaitGroup    // who is heard or spoken to now
	learned string            // see learn.go; only the writer changes it
	learnt  learning          // what is in it
	learns  sync.WaitGroup    // ends when nothing is learned or made shorter ahead any more

	// Deliver gets something when work went into a branch, or when the delivering of a project
	// was changed; see delivery.go.
	Deliver chan struct{}

	// Free gets something when the companion can perhaps be told what happened on another computer; see Hears.
	Free chan struct{}
}

type run struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// Open starts the core and carries on with every step that was cut off. With held, no agent
// begins before Release.
func Open(dir string, providers provider.Set, workshop Workshop, desk Desk, tell func(title, text string), held bool) (*Core, error) {
	album, err := openAlbum(filepath.Join(dir, "pictures"), ".png", mostStoreIn)
	if err != nil {
		return nil, err
	}
	pdfs, err := openAlbum(filepath.Join(dir, "pdfs"), ".pdf", mostFilesIn)
	if err != nil {
		return nil, err
	}
	media, err := openAlbum(filepath.Join(dir, "media"), mediaEnd, mostFilesIn)
	if err != nil {
		return nil, err
	}
	texts, err := openAlbum(filepath.Join(dir, "pdfs", "read"), ".json", mostStoreIn)
	if err != nil {
		return nil, err
	}
	w, wdb, r, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	place, _ := os.Hostname()
	c := &Core{w: w, wdb: wdb, r: r, album: album, pdfs: pdfs, media: media, pdfTexts: texts, providers: providers, workshop: workshop, desk: desk, tell: tell, place: place, ops: make(chan *op, 1024),
		quit: make(chan struct{}), written: make(chan struct{}), closed: make(chan struct{}), bell: make(chan struct{}, 1), happened: make(chan struct{}, 1), runs: map[string]*run{}, lanes: map[string]chan struct{}{}, free: make(chan struct{}), asked: map[string]chan struct{}{}, coded: map[string]shown{}, waiting: map[string]chan struct{}{},
		opened: time.Now(), terminals: map[string]int{}, later: map[string]*Live{}, quiet: map[string]bool{}, Deliver: make(chan struct{}, 1), Free: make(chan struct{}, 1)}
	if held {
		c.held = make(chan struct{})
	}
	c.judge, c.steps, c.calls = c.newJudge(permit.NewJudge), c.newJudge(permit.NewStepJudge), c.newJudge(permit.NewCallJudge)
	c.chromes = chromes{on: map[string]*Chrome{}, steps: map[string]*browserStep{}, tabs: map[string]int64{}, sites: map[string]string{}, change: make(chan struct{})}
	c.judge.Home, c.calls.Home = dir, dir
	c.hub = hub{c: c, subs: map[*Sub]struct{}{}, drawings: map[string]drawing{}, lives: map[string]*Live{}}
	// From here on the database is held: what is read now is what Swarm keeps.
	st := map[string]*sql.Stmt{}
	if err = c.begin(&Tx{conn: w, st: st}); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	if c.hub.head, err = head(r); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	if err = c.reads.prepare(r); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	if err = errors.Join(c.readSettings(), c.readGoals(), c.readQuestions(), c.readAsks(), c.readDesigns(), c.readBonds(), c.readLearned()); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	if err = c.openShelf(dir); err != nil {
		wdb.Close()
		r.Close()
		return nil, err
	}
	go c.writer(st)
	ids, err := c.ids(running)
	if err == nil && len(ids) > 0 { // before anything else is saved
		err = c.write(context.Background(), nil, func(t *Tx) error { return t.wasOff(ids) })
	}
	if err == nil {
		c.counts.Working = -1 // so that clients that come back hear of them
		err = c.write(context.Background(), nil, func(t *Tx) (err error) {
			t.recount = true
			c.companion, err = t.makeCompanion()
			return err
		})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	if err := c.priceOld(); err != nil {
		c.Close()
		return nil, err
	}
	c.shelf.loop.Add(1)
	go c.keepFiles()
	c.sweep()
	if err := c.resumeBrowsers(); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.resume(); err != nil {
		c.Close()
		return nil, err
	}
	go c.prune()
	go c.ring()
	go c.late()
	go c.again()
	go c.attend()
	c.learns.Go(c.learn)
	c.learns.Go(c.ahead)
	return c, nil
}

// Close stops cleanly. Running steps stay marked as running, so the next start
// carries on with them.
func (c *Core) Close() {
	c.mu.Lock()
	c.closing = true
	close(c.closed)
	why := errClosing
	if c.held != nil {
		why = ErrUpdate
	}
	var wait []*run
	for _, r := range c.runs {
		r.cancel(why)
		wait = append(wait, r)
	}
	c.mu.Unlock()
	for _, r := range wait {
		<-r.done
	}
	c.voices.Wait()
	c.learns.Wait()
	if err := c.hub.savePartials(); err != nil {
		log.Printf("save half-written text: %v", err)
	}
	if err := c.countAll(); err != nil {
		log.Printf("count the time of the agents: %v", err)
	}
	c.hub.closeAll()
	c.judge.Close()
	c.steps.Close()
	c.calls.Close()
	c.shelf.close()
	close(c.quit)
	<-c.written
	c.r.Close()
	c.w.Close()
	c.wdb.Close()
}

func (c *Core) isClosing() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func newID(prefix string) string { return prefix + strings.ToLower(rand.Text()[:16]) }

// change reads a session, lets f change it, saves it and tells every client.
func (t *Tx) change(id string, f func(*sessionRow) error) (wire.Session, error) {
	s, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil {
		return wire.Session{}, err
	}
	was, waits, merged, held, model := s.Status, s.Waits, s.Merged, s.holds(), s.Model
	chat, asked, browses := s.Chat, s.asking.waits() != nil, s.browse.waits()
	stopped, had := false, s.asking != nil
	s.spend(t.now)
	if err := f(&s); err != nil {
		return wire.Session{}, err
	}
	s.Updated, s.Merging = t.now, s.landing
	if s.Status != was {
		s.Since = t.now
	}
	if s.Kind == wire.Chat && was == wire.Running && s.Status == wire.Stopped {
		if !s.ledTo {
			if s.halted == 0 { // another client wrote there since halt
				if err := t.row(newest).Scan(&s.halted); err != nil {
					return wire.Session{}, err
				}
				stopped = true
			}
			if s.Lead != nil {
				s.Lead.Stopped = true
			}
		} else if s.Lead != nil && s.Lead.Taken > 0 && s.halted == 0 { // the person wrote while the companion's stop was on its way: they get their answer
			var waiting bool
			if err := t.row("select exists(select 1 from messages where session=? and role='user' and step>?)", id, s.Steps).Scan(&waiting); err != nil {
				return wire.Session{}, err
			}
			if waiting {
				s.Status = wire.Running
				t.wake = append(t.wake, id)
			}
		}
	}
	if s.Status != wire.Running {
		s.Rests, s.asking, s.queued = 0, nil, false
		s.setShortening(false)
	}
	if s.Model != model { // what the old one counted says nothing of the new one
		s.Context = nil
	}
	s.Asks, s.Browser = s.asking.waits(), s.browse.shown()
	t.moved = t.moved || s.Status != was || s.Chat != chat || (s.Asks != nil) != asked || s.browse.waits() != browses
	t.freed = t.freed || held && !s.holds()
	settles, asks, lead, context, browser := "", "", "", "", ""
	if s.browse != nil {
		browser = asJSON(s.browse)
	}
	if s.Context != nil {
		context = asJSON(s.Context)
	}
	if s.Lead != nil {
		b, err := json.Marshal(s.Lead)
		if err != nil {
			return wire.Session{}, err
		}
		lead = string(b)
	}
	if s.asking != nil {
		b, err := json.Marshal(s.asking)
		if err != nil {
			return wire.Session{}, err
		}
		asks = string(b)
	}
	if had || s.asking != nil {
		t.asks = append(t.asks, askRow{id, s.asking.copied()})
	}
	if len(s.settles) > 0 {
		b, err := json.Marshal(s.settles)
		if err != nil {
			return wire.Session{}, err
		}
		settles = string(b)
	}
	// The cost is what the steps say, also those that f has just counted.
	if err := t.row("update sessions set chat=?,title=?,model=?,effort=?,branch=?,status=?,error=?,messages=?,steps=?,try=?,pending=?,updated=?,base=?,target=?,merged=?,landing=?,waits=?,unfinished=?,clashes=?,given=?,settles=?,rests=?,tries=?,asks=?,since=?,thinking=?,commands=?,waiting=?,counted=?,queued=?,late=?,follows=?,lead=?,news=?,halted=?,context=?,browser=? where id=? returning cost,unpriced",
		s.Chat, s.Title, s.Model, s.Effort, s.Branch, s.Status, s.Error, s.Messages, s.Steps, s.try, s.pending, s.Updated, s.base, s.Into, s.Merged, s.landing, s.Waits, s.Unfinished, s.clashes, s.given, settles, s.Rests, s.Tries && s.Rests > 0, asks, s.Since, s.Spent.Thinking, s.Spent.Commands, s.Spent.Waiting, s.counted, s.queued, s.Late, s.follows, lead, s.News, s.halted, context, browser, id).Scan(&s.Cost, &s.Unpriced); err != nil {
		return wire.Session{}, err
	}
	if err := t.event(wire.Event{Session: &s.Session}); err != nil {
		return wire.Session{}, err
	}
	if stopped {
		if err := t.acts("id=?", id); err != nil {
			return wire.Session{}, err
		}
	}
	if s.Chat != "" && was == wire.Running && s.Status != wire.Running && !s.knows {
		if err = t.tell(s); err != nil {
			return s.Session, err
		}
	}
	if was == wire.Running && s.Status == wire.Stopped && !talks(s.Kind) {
		if err = t.quits("asker=?", id); err != nil {
			return s.Session, err
		}
		if err = t.leavesBrowser(s); err != nil {
			return s.Session, err
		}
	}
	if was == wire.Running && s.Status != wire.Running || waits != s.Waits {
		if err = t.left(s.Session, s.Chat); err != nil {
			return s.Session, err
		}
	}
	if s.Merged != "" && s.Merged != merged {
		t.deliver = true
		if err = t.arrives(s.Session); err != nil {
			return s.Session, err
		}
	}
	if ended, asks := was == wire.Running && s.Status != wire.Running, s.Asks != nil && !asked; ended || asks {
		err = t.happens(s.Session, ended, asks)
		if err == nil && ended && talks(s.Kind) {
			err = t.turnOver(s.Session)
		}
	}
	t.rouse = t.rouse || was == wire.Running && s.Status != wire.Running || waits != s.Waits
	return s.Session, err
}

func (t *Tx) newSession(s wire.Session, key, base string) error {
	s.Status, s.Created, s.Updated, s.Since = wire.Idle, t.now, t.now, t.now
	if _, err := t.exec("insert into sessions(id,key,kind,chat,project,environment,title,model,effort,repo,base,target,automation,status,created,updated,since,minutes) values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		s.ID, nullable(key), s.Kind, s.Chat, s.Project, s.Environment, s.Title, s.Model, s.Effort, s.Repo, base, s.Into, s.Automation, s.Status, s.Created, s.Updated, s.Since, s.Minutes); err != nil {
		return err
	}
	return t.event(wire.Event{Session: &s})
}

// hear adds a message that an agent did not write itself. With wake, the agent
// starts if it is not working. A busy one sees it at its next step.
func (t *Tx) hear(id, role, key, text string, wake bool) (wire.Message, error) {
	return t.hearAs(wire.Message{Session: id, Role: role, Text: text}, key, wake)
}

func (t *Tx) hearAs(m wire.Message, key string, wake bool) (wire.Message, error) {
	id, role, text := m.Session, m.Role, m.Text
	_, err := t.change(id, func(s *sessionRow) error {
		s.Messages++
		step := s.Steps + 1
		if s.Status == wire.Running && s.pending == 0 && !s.landing {
			step++ // the model is writing: it sees this at its next step
		}
		m.N, m.Step = s.Messages, step
		if s.Kind == wire.Chat && s.Title == "" && (role == "user" || role == wire.Companion) {
			if s.Title = heading(text); s.Title == "" && len(m.Files) > 0 {
				s.Title = heading(m.Files[0].Name)
			}
		}
		if role == "user" {
			s.clashes = 0
		}
		if s.Kind == wire.Companion && role != "user" && s.Status == wire.Stopped {
			wake = false // only the person lets it go on
		}
		if role == "user" || role == wire.Companion {
			s.halted = 0
		}
		if s.Lead != nil && (role == "user" || role == wire.Companion) { // its time begins anew
			s.Lead.Stopped, s.Late = false, false
			if role == "user" && s.Lead.Started && s.Lead.Taken == 0 && m.Answers == "" { // an answer takes over nothing
				s.Lead.Taken = m.N
				if err := t.taken(id); err != nil {
					return err
				}
			}
		}
		if wake {
			s.Unfinished = false
		}
		if wake && (s.Status != wire.Running || s.landing) {
			s.Status, s.Error, s.landing, s.Waits = wire.Running, "", false, ""
			t.wake = append(t.wake, id)
			// In a new turn only what begins it counts, unless there is work of the one before.
			if s.Automation == "" && (talks(s.Kind) || s.Merged != "" || s.Branch == "") {
				if _, err := t.exec("update sessions set led='' where id=? and led<>''", id); err != nil {
					return err
				}
			}
		}
		return t.addMessage(&m, key, nil)
	})
	if err == nil && role == "user" {
		err = t.acts("id=?", id)
	}
	if err == nil && (role == "user" || role == wire.Companion) {
		err = t.dropOffers(id, "The conversation went on")
	}
	return m, err
}

// heading is the title of a chat that got none: the beginning of what was said first.
func heading(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	r := []rune(text)
	if len(r) <= 60 {
		return text
	}
	if cut := strings.LastIndex(string(r[:60]), " "); cut > 30 {
		return text[:cut] + "…"
	}
	return string(r[:60]) + "…"
}

// addMessage saves a message once and tells clients about it without its text.
func (t *Tx) addMessage(m *wire.Message, key string, state []byte) error {
	m.At, m.TextBytes, m.ThinkBytes = t.now, len(m.Text), len(m.Think)
	calls := ""
	if len(m.Calls) > 0 {
		b, err := json.Marshal(m.Calls)
		if err != nil {
			return err
		}
		calls = string(b)
	}
	if _, err := t.exec("insert into messages(session,n,step,try,role,model,text,think,calls,cut,spoken,goes_on,cut_at,quiet,failed,answers,at,key,state,files) values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		m.Session, m.N, m.Step, m.Try, m.Role, m.Model, m.Text, m.Think, calls, m.Cut, m.Spoken, m.GoesOn, m.CutAt, m.Quiet, m.Failed, m.Answers, m.At, nullable(key), state, sentJSON(m.Files)); err != nil {
		return err
	}
	e := *m
	e.Text, e.Think, e.Calls = "", "", slices.Clone(m.Calls)
	for i := range e.Calls {
		if len(e.Calls[i].Input) > shortInput {
			e.Calls[i].Input = nil
		}
	}
	return t.event(wire.Event{Message: &e})
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Create makes a session. The same key gives back the same session.
func (c *Core) Create(ctx context.Context, in wire.NewSession) (wire.Session, error) {
	return c.create(ctx, in, nil)
}

// create makes a session. What also does is saved in
// the same go, or nothing is.
func (c *Core) create(ctx context.Context, in wire.NewSession, also func(*Tx, string) error) (s wire.Session, err error) {
	switch in.Kind {
	case "":
	case wire.Chat:
		if in.Repo != "" {
			return s, refuse("a chat works in no folder: its tasks do")
		}
		if in.Model == "" {
			a, err := c.chatModel(ctx)
			if err != nil {
				return s, err
			}
			in.Model = a.Model
			if in.Effort == "" {
				in.Effort = a.Effort
			}
		}
	case wire.Companion:
		return s, refuse("there is one companion, and Swarm made it: see GET /v1/companion")
	default:
		return s, refuse("there is no kind of session called %q", in.Kind)
	}
	if err := c.providers.Check(in.Model); err != nil {
		return s, Refused{err}
	}
	var base string
	if in.Repo != "" {
		if in.Repo, base, _, err = c.workshop.Check(ctx, in.Repo, ""); err != nil {
			return s, Refused{err}
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := scanSession(t.row(sessionCols+" where key=?", in.Key))
			if err != ErrNotFound {
				s = old.Session
				return err
			}
		}
		s = wire.Session{ID: newID("s"), Kind: in.Kind, Title: in.Title, Model: in.Model, Effort: in.Effort, Repo: in.Repo, Status: wire.Idle, Created: t.now, Updated: t.now}
		if err := t.newSession(s, in.Key, base); err != nil || also == nil {
			return err
		}
		return also(t, s.ID)
	})
	return s, err
}

// chatModel is what new chats use.
func (c *Core) chatModel(ctx context.Context) (wire.Agent, error) {
	a, err := c.agent(ctx, "orchestrator")
	if err == nil && a.Model == "" {
		a, err = c.recommended(ctx, "orchestrator")
	}
	return a, err
}

// Send adds a message from the person and starts the agent if it is not
// working. The same key gives back the same message.
func (c *Core) Send(ctx context.Context, session string, in wire.NewMessage) (m wire.Message, err error) {
	if in.CutAt != nil {
		if len(*in.CutAt) > mostHeard {
			return m, refuse("cut_at is only the last few words that were heard, at most %d bytes", mostHeard)
		}
		at := strings.Join(strings.Fields(*in.CutAt), " ")
		in.CutAt = &at
	}
	var files []wire.Sent
	if len(in.Files) > 0 {
		if in.Key != "" { // the files of what is sent once more can be gone
			old, err := scanMessage(c.r.QueryRowContext(ctx, messageCols+" where session=? and key=?", session, in.Key))
			if err != ErrNotFound {
				return old, err
			}
		}
		if _, err := c.session(ctx, session); err != nil {
			return m, err
		}
		if files, err = c.sends(in.Files); err != nil {
			return m, err
		}
	}
	seen := ""
	if session == c.companion {
		seen = c.desk.Seen() // before it is saved: what comes in between they did not know
		if seen == "" && c.learnedAfar() {
			seen = "{}" // it is told of others all the same: see apart
		}
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			old, err := scanMessage(t.row(messageCols+" where session=? and key=?", session, in.Key))
			if err != ErrNotFound {
				m = old
				return err
			}
		}
		if session == c.companion {
			if j, err := t.joined(); err != nil {
				return err
			} else if j.by != "" {
				return refuse(sayRests)
			}
		}
		if in.Spoken || in.GoesOn || in.CutAt != nil {
			if s, err := scanSession(t.row(sessionCols+" where id=?", session)); err != nil {
				return err
			} else if !talks(s.Kind) {
				return refuse("only a chat can be spoken to")
			}
		}
		m, err = t.hearAs(wire.Message{Session: session, Role: string(provider.User), Text: in.Text, Files: files, Spoken: in.Spoken, GoesOn: in.GoesOn, CutAt: in.CutAt}, in.Key, true)
		if err == nil && seen != "" {
			_, err = t.exec("update messages set afar=? where session=? and n=?", seen, session, m.N)
		}
		return err
	})
	return m, err
}

// Stop ends the step that is running and keeps what it wrote so far.
func (c *Core) Stop(ctx context.Context, session string) error {
	noted := c.halt(ctx, "id=?", session) // it stops also if the disk refuses this
	// An agent that waits for an answer does not work. What a chat asked stays: a stop there often only cuts off what it says.
	asked := c.takeBack(ctx, nil, "asker=? and asker in (select id from sessions where kind not in ('chat','companion'))", session)
	if err := errors.Join(noted, asked, c.leavesBrowser(ctx, session), c.stop(ctx, session, errStopped, nil)); err != nil || session != c.companion {
		return err
	}
	return c.rests(ctx)
}

// StopAll stops a chat with all of its tasks, or without a chat everything that
// works, and says how many it were. Then automations are paused too, if there are any, or the next
// one would begin it all again. Finished work that only waits to go in still does.
func (c *Core) StopAll(ctx context.Context, chat string) (stopped int, err error) {
	which, args := "", []any{wire.Running}
	if chat != "" {
		s, err := c.Session(ctx, chat)
		if err != nil {
			return 0, err
		}
		if !talks(s.Kind) {
			return 0, Refused{fmt.Errorf("%s is not a chat", chat)}
		}
		if err := errors.Join(c.takeBack(ctx, nil, "thread=?", chat), c.noBrowser(ctx, nil, endedStopped, "id=?", chat)); err != nil {
			return 0, err
		}
		which, args = " and (id=? or chat=?)", append(args, chat, chat)
	} else {
		if err := c.noBrowser(ctx, nil, endedStopped, "true"); err != nil {
			return 0, err
		}
		var some bool
		if err := c.r.QueryRowContext(ctx, "select exists(select 1 from automations where at>0 or json_extract(body,'$.after')<>'' and json_extract(body,'$.paused') is null)").Scan(&some); err != nil {
			return 0, err
		}
		if some {
			if err := c.SetSetting(ctx, wire.Setting{Key: Pause, Value: json.RawMessage(`{"paused":true}`)}); err != nil {
				return 0, err
			}
			if err := c.forgetWanted(ctx); err != nil {
				return 0, err
			}
		}
	}
	// A task that ends just now wakes its chat, and a chat that is about to stop can
	// still start a task. So it looks again until nothing works.
	if chat == "" || chat == c.companion { // the companion begins nothing by itself either
		defer func() { err = errors.Join(err, c.rests(ctx)) }()
	}
	noted := c.halt(ctx, "?1 in ('',id)", chat)
	stopped, err = c.stopEach(ctx, which, args, errStopped, nil)
	return stopped, errors.Join(noted, err)
}

// stopEach stops what fits until nothing of it works. may is asked before each round, and once more in
// the same change as each stop, so that nothing the person does comes between the two.
func (c *Core) stopEach(ctx context.Context, which string, args []any, why error, may func(*Tx) error) (int, error) {
	seen := map[string]bool{}
	for {
		if may != nil {
			if err := c.write(ctx, nil, may); err != nil {
				return len(seen), err
			}
		}
		var ids []string
		rows, err := c.r.QueryContext(ctx, "select id from sessions where status=?"+which+" order by kind", args...)
		if err != nil {
			return len(seen), err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return len(seen), err
			}
			ids = append(ids, id)
			seen[id] = true
		}
		if err := rows.Err(); err != nil || len(ids) == 0 {
			return len(seen), err
		}
		failed := make(chan error, len(ids))
		for _, id := range ids {
			go func() { failed <- c.stop(ctx, id, why, may) }()
		}
		for range ids {
			err = errors.Join(err, <-failed)
		}
		if err != nil {
			return len(seen), err
		}
	}
}

func (c *Core) stop(ctx context.Context, session string, why error, may func(*Tx) error) error {
	var r *run
	for r == nil {
		s, err := c.Session(ctx, session)
		if err != nil || s.Status != wire.Running {
			return err
		}
		c.mu.Lock()
		r = c.runs[session]
		c.mu.Unlock()
		if r == nil { // it is just starting
			if c.isClosing() {
				return ErrClosed
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if may == nil {
		r.cancel(why)
	} else if err := c.write(ctx, nil, func(t *Tx) error {
		err := may(t)
		if err == nil {
			r.cancel(why)
		}
		return err
	}); err != nil {
		return err
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Core) SetSetting(ctx context.Context, s wire.Setting) error {
	if s.Key == wire.CompanionName {
		var name string
		if err := json.Unmarshal(s.Value, &name); err != nil {
			return refuse("the setting %q cannot have this value: %v", s.Key, err)
		}
		_, err := c.Name(ctx, name)
		return err
	}
	if err := c.checkSetting(ctx, s); err != nil {
		return err
	}
	if s.Key == wire.Learning && c.learnsNow() == (string(s.Value) == "true") {
		return nil // what waits to be read stays
	}
	var free []string
	err := c.write(ctx, nil, func(t *Tx) (err error) {
		if s.Key == wire.Permissions && bypasses(s.Value) {
			if free, err = t.allowAll(); err != nil {
				return err
			}
		}
		if s.Key == wire.InUse {
			return t.use(s)
		}
		return t.setting(s)
	})
	c.nudge(free...)
	if err == nil && (s.Key == "orchestrator" || s.Key == wire.InUse) {
		c.nudge(c.companion) // it can wait for the model from before
	}
	if s.Key == "checks" || s.Key == "tasks" || s.Key == wire.InUse {
		c.judge.Forget()
		c.steps.Forget()
		c.calls.Forget()
	}
	return err
}

// checkSetting refuses a value that Swarm itself could not use later.
func (c *Core) checkSetting(ctx context.Context, s wire.Setting) error {
	into := func(v any) error {
		if err := json.Unmarshal(s.Value, v); err != nil {
			return refuse("the setting %q cannot have this value: %v", s.Key, err)
		}
		return nil
	}
	switch s.Key {
	case appearance:
		return refuse("the setting %q is changed with PUT /v1/look", s.Key)
	case madeVoices:
		return refuse("the setting %q is only for Swarm itself", s.Key)
	case remembered:
		var list []string
		if err := into(&list); err != nil {
			return err
		}
		list, err := add("the memory", nil, list, mostNote)
		if err != nil {
			return err
		}
		return noSecret(list...)
	case wire.Learning:
		var on *bool
		if err := into(&on); err != nil {
			return err
		}
		if on == nil {
			return refuse("the setting %q is true or false", s.Key)
		}
	case wire.Permissions:
		var v string
		if err := into(&v); err != nil {
			return err
		}
		if v != wire.Auto && v != wire.Bypass {
			return refuse("the setting %q is %q or %q", s.Key, wire.Auto, wire.Bypass)
		}
	case wire.DevMode:
		var v wire.DevSetting
		if err := into(&v); err != nil {
			return err
		}
		if v.Folder != "" && !filepath.IsAbs(v.Folder) {
			return refuse("the folder of the setting %q has to be a full path", s.Key)
		}
		if strings.HasPrefix(v.Remote, "-") {
			return refuse("%q is no address of a repository", v.Remote)
		}
	case wire.InUse:
		var name string
		if err := into(&name); err != nil {
			return err
		}
		if c.providers[name] == nil {
			return refuse("there is no provider called %q", name)
		}
		return checkUse(c.providers.One(ctx, name))
	case "orchestrator", "tasks", "checks":
		var a wire.Agent
		if err := into(&a); err != nil || a.Model == "" {
			return err
		}
		return c.checkModel(ctx, a)
	case wire.Hear, wire.Speak:
		var v wire.VoiceSetting
		if err := into(&v); err != nil {
			return err
		}
		return c.checkVoice(ctx, s.Key, v)
	}
	return nil
}

// checkModel is for a model that the person chooses for later.
func (c *Core) checkModel(ctx context.Context, a wire.Agent) error {
	if err := c.providers.Check(a.Model); err != nil {
		return Refused{err}
	}
	if m, ok := c.providers.Model(ctx, a.Model); ok && a.Effort != "" && !slices.Contains(m.Efforts, a.Effort) {
		return refuse("%s does not know the effort %q; it has: %s", m.Name, a.Effort, cmp.Or(strings.Join(m.Efforts, ", "), "none to choose"))
	}
	return nil
}

// SetModel chooses what a session uses from its next step on.
func (c *Core) SetModel(ctx context.Context, id string, a wire.Agent) (s wire.Session, err error) {
	if a.Model == "" && id == c.companion {
		return c.followAgain(ctx)
	}
	if a.Model == "" {
		return s, refuse("choose a model for the session")
	}
	if err := c.checkModel(ctx, a); err != nil {
		return s, err
	}
	name, _, _ := strings.Cut(a.Model, "/")
	if p := c.providers.One(ctx, name); !p.Ready {
		return s, refuse("%s cannot be used now: %s", p.Name, p.Problem)
	}
	names, rested := c.providers.Names(ctx, a.Model), false
	err = c.write(ctx, nil, func(t *Tx) error {
		s, err = t.change(id, func(s *sessionRow) error {
			if rested = !slices.Contains(names, s.Model) && s.Rests > 0; rested { // it waited for the old one
				s.Rests, s.Error = 0, ""
			}
			s.Model, s.Effort, s.follows = a.Model, a.Effort, false
			return nil
		})
		return err
	})
	if err == nil && rested {
		c.nudge(id)
	}
	return s, err
}

func (t *Tx) setting(s wire.Setting) error {
	if _, err := t.exec("insert into settings values(?,?) on conflict(key) do update set value=excluded.value", s.Key, string(s.Value)); err != nil {
		return err
	}
	t.set = append(t.set, s)
	t.rouse = t.rouse || s.Key == Pause
	if err := t.event(wire.Event{Setting: &s}); err != nil {
		return err
	}
	switch s.Key {
	case wire.CompanionName:
		return t.named(s.Value)
	case wire.Learning:
		return t.turned()
	}
	if s.Key != "orchestrator" && s.Key != wire.InUse {
		return nil
	}
	return t.follow()
}

// prune forgets old events, a little at a time.
func (c *Core) prune() {
	for {
		var n int64
		err := c.write(context.Background(), nil, func(t *Tx) error {
			r, err := t.exec("delete from events where seq in (select seq from events order by seq limit 2000) and at < ?", t.now-keepEvents.Milliseconds())
			if err == nil {
				n, err = r.RowsAffected()
			}
			return err
		})
		if err != nil && err != ErrClosed {
			log.Printf("forget old events: %v", err)
		}
		wait := time.Hour
		if err == nil && n == 2000 {
			wait = 50 * time.Millisecond
		}
		select {
		case <-time.After(wait):
		case <-c.quit:
			return
		}
	}
}

// Providers says which providers and models can be used now.
func (c *Core) Providers(ctx context.Context) map[string]provider.Status {
	c.settle(ctx)
	return c.providers.Status(ctx)
}

func (c *Core) Status(version string) wire.Status {
	c.mu.Lock()
	running := len(c.runs)
	for id := range c.later {
		if c.runs[id] == nil {
			running++
		}
	}
	c.mu.Unlock()
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	return wire.Status{Version: version, PID: os.Getpid(), Seq: c.hub.head, Running: running, Clients: len(c.hub.subs), Dropped: c.hub.dropped}
}
