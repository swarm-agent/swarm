package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/internal/tools"
)

// No command holds up its agent for long. One that only looks or edits runs at once. The
// others run one after another, each when the setup is done and it has its turn. If that or
// the command itself takes long, the agent is told and goes on, and what the command wrote
// comes with a later answer. What the agent has to hear is in a file beside its copy until
// the answer with it is saved, so it hears it also if Swarm is killed.

const (
	setupTime = 20 * time.Minute
	noteWait  = time.Second     // after which a wait is worth to be noted
	holdWait  = 5 * time.Second // the most that an agent is held by something that can take long
	holdMost  = time.Minute     // and by a command that runs or waits for room
	waitMost  = 2 * time.Minute // and by the tool wait, before it says how far the command is
)

// commands are those of one agent, with the setup of its environment.
type commands struct {
	cmu   sync.Mutex
	list  []*command // that have not ended, or whose agent has gone on and has to hear of it
	last  *command   // the newest that is not light
	setup *setup     // while it waits or runs
	asked bool       // a command that brings the setup with it was judged, so it begins with that
	early bool       // a light command ran, so the setup can begin beside the agent
	tried bool       // that was looked at
	told  bool       // the agent knows that the setup goes on
	outs  int        // outputs that were kept in full

	ctx    context.Context // of all that runs; nil if nothing did
	end    context.CancelCauseFunc
	run    sync.WaitGroup
	halted bool // nothing begins until the agent does something again

	moved chan struct{} // closed when a command begins, ends or waits for something else, and then made new
	// From the question to the person until the command has ended, the agent changes nothing:
	// a shell reads a script while it runs, and the next one only when it comes to it.
	hold bool
	held *command // the one that was allowed, as soon as it is there

	keep  kept
	given int // the first of the news are in the last answer, which may not be saved yet
}

// kept is what is in the file.
type kept struct {
	Last int // number of a command
	Open []open
	News []news
	// The setup that has begun in this copy. It does not begin twice, also if it was cut off.
	Setup string
	Runs  bool // it has not ended
}

// open is a command that goes on by itself.
type open struct {
	N     int
	Line  string
	Begun bool
	Asked int64  // since when it waits for its turn, in milliseconds; 0 if it does not yet
	Held  bool   // the person allowed it for the files as they are
	Led   string // as in command
	Set   string
	Setup string // what Set is the mark of
}

// news is what the agent has to hear.
type news struct {
	Text  string
	Setup bool // it is about the setup, which matters only to an agent that goes on
	Here  bool // it is only about this copy
}

type command struct {
	n      int // 0 as long as the agent waits for it
	line   string
	led    string // the mark that it got when it was judged; empty if nobody has to look again
	set    string // the same of the setup, if it begins with that or waits for it
	ctx    context.Context
	stop   context.CancelCauseFunc
	ended  chan struct{}
	text   string
	err    error
	begun  bool
	asked  time.Time // when it first waited for its turn
	over   bool
	warned bool // the agent wanted to end and heard that this one goes on

	waits func() (what string, long bool) // what it waits for; nil when it runs

	progress
}

type setup struct {
	led  string // the mark that it got when it was judged
	done chan struct{}
	err  error // it could not even be tried

	progress
}

// progress is how far something is that runs.
type progress struct {
	since time.Time // when it began, or the setup got its turn
	out   *output   // nil until it can write
	told  bool      // the agent waited for it and heard how far it was
	size  int       // of what it had written then
}

var (
	errHalted = errors.New("your turn has ended")
	errEnded  = errors.New("(stopped, as you wanted)")
	errAstray = errors.New("(it did not begin: since it was checked, files or links that it could use were changed. Run it again if you still need it: then it is checked again)")
)

// Command runs a line of shell in the whole copy.
func (b *bench) Command(ctx context.Context, line string, limit time.Duration) (string, error) {
	light := permit.Light(line)
	b.cmu.Lock()
	if b.held != nil && !permit.Reads(line) && (light || permit.Light(b.held.line)) { // others come after it anyway
		defer b.cmu.Unlock()
		return "", b.stays()
	}
	c := &command{line: line, led: b.led}
	if !light && b.led != "" && b.saw.Apart == nil && b.setup == nil && !b.isSetUp() { // the setup would begin with it, and was not judged with it
		b.astray = true
		b.cmu.Unlock()
		return "", errAstray
	}
	if b.led == permit.Ruled {
		c.set = b.led
	} else if b.led != "" && b.saw.Line != line { // the setup was judged with it, and begins first
		c.led, c.set = b.judged(line).Led(), b.judged(b.env.Setup).Led()
		if b.saw.Led() != b.led {
			b.astray = true
			b.cmu.Unlock()
			return "", errAstray
		}
	}
	b.launch(ctx, c, light, limit)
	b.cmu.Unlock()
	ended, instead := b.await(true, nil, c)
	if ended == nil {
		return instead, nil
	}
	b.astray = errors.Is(c.err, errAstray)
	text := c.text
	if light && ctx.Err() == nil {
		text = strings.TrimPrefix(text+b.remark(), "\n")
	}
	return text, c.err
}

// launch lets a command go its way beside the agent.
func (b *bench) launch(ctx context.Context, c *command, light bool, limit time.Duration) { // cmu is held
	c.ended = make(chan struct{})
	c.ctx, c.stop = context.WithCancelCause(b.live(ctx))
	var before *command
	if !light {
		before, b.last = b.last, c
		b.begin(ctx, c.set)
	}
	if b.hold && b.held == nil {
		b.held = c
	}
	s := b.setup
	if s != nil {
		c.set = s.led // so it is looked at also if it begins only in the next Swarm
	}
	b.list = append(b.list, c)
	b.run.Add(1)
	go func() {
		defer b.run.Done()
		if light {
			var done func()
			if done, c.err = b.w.look(c.ctx, b); c.err == nil {
				c.text, c.err = b.inside(c.ctx, func() (string, error) {
					time.AfterFunc(lookTime, done)
					return b.shell(c.ctx, c.line, c.led, limit, &c.progress)
				})
				done()
			}
		} else {
			c.text, c.err = b.inTurn(c, before, s, limit)
		}
		c.stop(nil)
		b.over(c)
	}()
}

// Resume keeps the place of each command that had not begun. The file is where the agent could
// change it, so what is in there runs only if the agent got this number for this line.
func (b *bench) Resume(ctx context.Context, said func(text string) ([]provider.Call, error)) error {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if len(b.keep.Open) == 0 || len(b.list) > 0 {
		return nil
	}
	limits := map[int]time.Duration{}
	for _, o := range b.keep.Open {
		calls, err := said(numbered(o.N))
		if err != nil {
			return err
		}
		for _, call := range calls {
			if line, limit, ok := tools.Line(call); ok && line == o.Line {
				limits[o.N] = limit
			}
		}
	}
	var stay []open
	for _, o := range b.keep.Open {
		if limits[o.N] == 0 {
			b.keep.News = append(b.keep.News, o.cut(nil))
			continue
		}
		if o.Led != "" && b.setup == nil && !b.isSetUp() && (o.Set == "" || o.Setup != b.env.Setup) { // as in Command
			b.keep.News = append(b.keep.News, o.ended(errAstray.Error()))
			continue
		}
		stay = append(stay, o)
		c := &command{n: o.N, line: o.Line, led: o.Led, set: o.Set}
		if o.Asked > 0 {
			c.asked = time.UnixMilli(o.Asked)
		}
		b.hold = b.hold || o.Held
		b.launch(ctx, c, false, limits[o.N])
	}
	if len(stay) < len(b.keep.Open) {
		b.keep.Open = stay
		b.write()
	}
	return nil
}

// numbered is how an agent hears the number of a command.
func numbered(n int) string { return fmt.Sprintf("This is your command %d now.", n) }

// inTurn runs a command when nothing is in its way any more. Its limit begins only then.
func (b *bench) inTurn(c, before *command, s *setup, limit time.Duration) (string, error) {
	if before != nil {
		b.move(c, func() (string, bool) { return "your command before it, " + short(before.line), true })
		select {
		case <-before.ended:
		case <-c.ctx.Done():
			return "", context.Cause(c.ctx)
		}
	}
	if s != nil {
		b.move(c, func() (string, bool) { return b.about(s), true })
		select {
		case <-s.done:
		case <-c.ctx.Done():
			return "", context.Cause(c.ctx)
		}
		if s.err != nil {
			return "", s.err
		}
	}
	b.move(c, b.w.turns.why)
	b.cmu.Lock()
	if c.asked.IsZero() {
		c.asked = time.Now()
	}
	b.cmu.Unlock()
	done, err := b.w.turn(c.ctx, c.asked)
	if err != nil {
		return "", err
	}
	defer done()
	if err := b.move(c, nil); err != nil {
		return "", fmt.Errorf("it did not begin: %w", err)
	}
	return b.inside(c.ctx, func() (string, error) { return b.shell(c.ctx, c.line, c.led, limit, &c.progress) })
}

// inside does something in the copy while every file is there.
func (b *bench) inside(ctx context.Context, do func() (string, error)) (string, error) {
	if err := b.w.place(ctx, b); err != nil {
		return "", err
	}
	defer func() {
		b.w.mu.Lock()
		b.uses--
		b.w.mu.Unlock()
	}()
	if err := b.w.room(); err != nil {
		return "", err
	}
	if err := b.fill(ctx); err != nil {
		return "", err
	}
	return do()
}

// Fill leaves every file there also afterwards, until others need the room.
func (b *bench) Fill(ctx context.Context, do func()) error {
	done, err := b.w.look(ctx, b)
	if err != nil {
		return err
	}
	defer done()
	_, err = b.inside(ctx, func() (string, error) { do(); return "", nil })
	return err
}

func (b *bench) fill(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.Fill(ctx)
}

// await waits until one of these commands has ended, and gives it. For one that takes long and
// can go on without the agent, it gives what to tell the agent instead. If the agent only waits,
// it gives nothing after a while, or as soon as came is closed.
func (b *bench) await(goesOn bool, came <-chan struct{}, these ...*command) (ended *command, instead string) {
	began, noted := time.Now(), false
	note := func(waits bool) {
		if waits != noted && b.waits != nil {
			noted = waits
			b.waits(waits)
		}
	}
	defer func() { note(false) }()
	look := time.NewTicker(noteWait)
	defer look.Stop()
	for {
		b.cmu.Lock()
		moved, waiting := b.moved, true
		var waits func() (string, bool)
		for _, c := range these {
			if c.over {
				b.cmu.Unlock()
				return c, ""
			}
			waits = c.waits
			waiting = waiting && waits != nil
		}
		b.cmu.Unlock()
		took := time.Since(began)
		note(waiting && (noted || took >= noteWait))
		if !goesOn && (took >= waitMost || isClosed(came)) {
			return nil, ""
		}
		if goesOn {
			what, long := "", false
			if waiting {
				what, long = waits()
			}
			// Before Swarm ends, what has not begun gets its number, and with that keeps its place.
			if took >= holdMost || long && took >= holdWait || waiting && b.w.pauses() {
				if text := b.letGo(these[0], what); text != "" {
					return nil, text
				}
			}
		}
		select {
		case <-moved:
		case <-came:
		case <-look.C:
		}
	}
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// letGo gives a command its number, unless it has ended just now.
func (b *bench) letGo(c *command, what string) string {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if c.over || c.ctx.Err() != nil {
		return ""
	}
	how, can := "still runs", "read, search, edit, write and commands that only look or edit work meanwhile"
	if b.held == c {
		can = "read and search. The person allowed it for the files as they are, so you can change nothing until it has ended"
	}
	if what != "" && !c.begun {
		how = "has not begun: it waits for " + what + ". It begins by itself, and only then its time counts"
	}
	b.keep.Last++
	b.keep.Open = append(b.keep.Open, open{N: b.keep.Last, Line: c.line, Begun: c.begun, Held: b.held == c, Led: c.led, Set: c.set, Setup: b.setupText()})
	if b.write() != nil { // then the agent stays with it, and this is tried again
		b.keep.Last--
		b.keep.Open = b.keep.Open[:len(b.keep.Open)-1]
		return ""
	}
	c.n = b.keep.Last
	return fmt.Sprintf("(%s It %s. What it wrote comes with a later answer, so go on with something else: %s. If nothing is left to do, call wait.)", numbered(c.n), how, can)
}

// move notes what a command waits for now, or that it runs. If that cannot be noted, it must not:
// after a kill the agent would hear that it had not begun.
func (b *bench) move(c *command, waits func() (string, bool)) (err error) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	c.waits = waits
	if waits == nil {
		c.begun = true
		for i := range b.keep.Open {
			if b.keep.Open[i].N == c.n {
				b.keep.Open[i].Begun = true
				err = b.write()
			}
		}
	}
	b.stir()
	return err
}

func (b *bench) stir() { // cmu is held
	close(b.moved)
	b.moved = make(chan struct{})
}

// over notes that a command has ended.
func (b *bench) over(c *command) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	c.over = true
	if b.held == c {
		b.hold, b.held = false, nil
	}
	close(c.ended)
	b.stir()
	b.list = slices.DeleteFunc(b.list, func(o *command) bool { return o == c })
	if b.last == c {
		b.last = nil
	}
	if c.n == 0 || b.ctx.Err() != nil { // the agent hears it now, or is ended with it: then the file still has it as open
		return
	}
	text := c.text
	if c.err != nil {
		text = strings.TrimPrefix(text+"\n"+c.err.Error(), "\n")
	}
	if text == "" {
		text = "(no output)"
	}
	b.keep.Open = slices.DeleteFunc(b.keep.Open, func(o open) bool { return o.N == c.n })
	b.keep.News = append(b.keep.News, open{N: c.n, Line: c.line}.ended(text))
	b.write()
}

// far says how far these commands are that the agent waited for.
func (b *bench) far(these []*command) string {
	var lines []string
	first := false
	for _, c := range these {
		b.cmu.Lock()
		over, waits, told := c.over, c.waits, c.told
		first = first || !over && !told
		how := ""
		if !over && waits == nil {
			how = "still runs" + c.how()
		}
		c.told = true
		b.cmu.Unlock()
		if over || waits != nil && told && len(lines) > 0 { // over just now: what it wrote comes with this answer
			continue
		}
		if waits != nil {
			what, _ := waits()
			how = "has not begun: it waits for " + what
		}
		lines = append(lines, fmt.Sprintf("Your command %d, %s, %s", c.n, short(c.line), how))
	}
	if first {
		lines = append(lines, "(It goes on. Call wait to wait on, or look what it does, or stop it with wait if it will not end by itself.)")
	}
	return strings.Join(lines, "\n")
}

// how says since when it runs and what it wrote, but nothing twice.
func (p *progress) how() string { // cmu is held
	ago := func(t time.Time) time.Duration { return time.Since(t).Round(time.Second) }
	text := ""
	if !p.since.IsZero() {
		text = fmt.Sprintf(", for %v now", ago(p.since))
	}
	if p.out == nil {
		return text
	}
	size, wrote, lines := p.out.last()
	was := p.size
	p.size = size
	switch {
	case size == 0:
		return text + ", and has written nothing"
	case size == was:
		return fmt.Sprintf("%s, and last wrote something %v ago: nothing new", text, ago(wrote))
	}
	return fmt.Sprintf("%s, and last wrote something %v ago. Its last lines:\n%s", text, ago(wrote), lines)
}

// Wait gives what a command wrote with every answer, like all other tools. If none ends for a while,
// it says how far they are, so that nobody waits for ever for one that does not end. It does so at once
// when there is a message for the agent, which reads it in its next step. Nothing ends because of that.
func (b *bench) Wait(ctx context.Context, n int, stop bool) (string, error) {
	b.cmu.Lock()
	var these []*command
	for _, c := range b.list {
		if c.n > 0 && (n == 0 || c.n == n) {
			these = append(these, c)
		}
	}
	ready, s := len(b.keep.News) > 0, b.setup
	b.cmu.Unlock()
	came, done := b.job.Message()
	defer done()
	switch {
	case len(these) == 0 && !ready && n == 0 && !stop && s != nil:
		if b.waits != nil {
			b.waits(true)
			defer b.waits(false)
		}
		select {
		case <-s.done:
			return "The setup is over.", context.Cause(ctx)
		case <-came:
		case <-time.After(waitMost):
		}
		text := b.about(s)
		b.cmu.Lock()
		defer b.cmu.Unlock()
		if s.out != nil {
			text = "the setup of the environment " + b.env.Name + " still runs" + s.how()
		}
		return cameBack(came) + "Not over yet: " + text, context.Cause(ctx)
	case len(these) == 0 && !ready:
		return "", errors.New("no command of yours goes on, or not the one with this number. They end when you are stopped or Swarm is restarted")
	case len(these) == 0 || n == 0 && ready && !stop:
	case stop:
		for _, c := range these {
			c.stop(errEnded)
		}
		for _, c := range these {
			<-c.ended
		}
	default:
		if ended, _ := b.await(false, came, these...); ended == nil {
			return cameBack(came) + b.far(these), context.Cause(ctx)
		}
	}
	return "", context.Cause(ctx)
}

// cameBack says why wait is over so soon, if it is because of a message.
func cameBack(came <-chan struct{}) string {
	if !isClosed(came) {
		return ""
	}
	return "(There is a message for you, so wait came back. Read it first. Nothing was stopped.)\n"
}

// Judged and Setup share out who begins the setup: a command that needs it and is judged
// together with it, or, if only light ones came so far, whoever asks for Setup.

// brings says whether the setup begins with this line.
func (b *bench) brings(line string) bool {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.setup != nil || b.isSetUp() {
		return false
	}
	if permit.Light(line) {
		b.early = true
		return false
	}
	b.asked = true
	return true
}

func (b *bench) Setup() (permit.Command, bool) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.hold || !b.early || b.asked || b.tried || b.setup != nil || b.isSetUp() {
		return permit.Command{}, false
	}
	b.tried = true
	return b.judged(b.env.Setup), true
}

func (b *bench) Begin(ctx context.Context, led string) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.hold {
		b.tried = false // it is looked at again afterwards
	} else if !b.asked && !b.halted && ctx.Err() == nil {
		b.begin(ctx, led)
	}
}

// Hold makes sure that the person's answer is for the files as they are: the agent stands still
// while it waits for that, and nothing else of its own may run.
func (b *bench) Hold() (why string) {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	switch {
	case len(b.list) > 0:
		why = "your command " + short(b.list[0].line)
	case b.setup != nil:
		why = "the setup of the environment " + b.env.Name
	default:
		b.hold = true
		return ""
	}
	return "This needs the OK of the person, who was not asked yet: " + why + " still goes on and could change what this command uses. Do something else, or call wait, and then run it again."
}

// Unhold is for a command that does not run, or that nobody had to allow after all.
func (b *bench) Unhold() {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.held == nil {
		b.hold = false
	}
}

// stays says why the agent can change nothing now.
func (b *bench) stays() error { // cmu is held
	return fmt.Errorf("nothing was changed: the person allowed %s for the files as they are, and it has not ended yet. Until then you can only read and search. Do this again later, or call wait, which can also stop it", short(b.held.line))
}

// mayChange says why not, if the agent cannot change files now.
func (b *bench) mayChange() error {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.held != nil {
		return b.stays()
	}
	return nil
}

// begin lets the setup of the environment run, once in a new copy. If that fails, the agent
// hears why, together with what its own command did: it may be able to help.
func (b *bench) begin(ctx context.Context, led string) { // cmu is held
	if b.setup != nil || b.isSetUp() {
		return
	}
	s := &setup{led: led, done: make(chan struct{})}
	ctx = b.live(ctx)
	b.setup = s
	b.run.Add(1)
	go func() {
		defer b.run.Done()
		s.err = b.setUp(ctx, s, led)
		b.cmu.Lock()
		defer b.cmu.Unlock()
		b.setup = nil
		close(s.done)
	}()
}

func (b *bench) setUp(ctx context.Context, s *setup, led string) error {
	done, err := b.w.turn(ctx, time.Now())
	if err != nil {
		return err
	}
	defer done()
	b.cmu.Lock()
	s.since = time.Now()
	b.cmu.Unlock()
	_, err = b.inside(ctx, func() (string, error) {
		b.cmu.Lock()
		b.keep.Setup, b.keep.Runs = b.env.Setup, true
		err := b.write()
		if err != nil {
			b.keep.Setup, b.keep.Runs = "", false
		}
		b.cmu.Unlock()
		if err != nil {
			return "", err
		}
		text, failed := b.shell(ctx, b.env.Setup, led, setupTime, &s.progress)
		if errors.Is(failed, errAstray) { // it begins with the next command, which is judged with it
			b.cmu.Lock()
			defer b.cmu.Unlock()
			b.keep.Setup, b.keep.Runs = "", false
			return "", errors.Join(failed, b.write())
		}
		if ctx.Err() != nil {
			return "", context.Cause(ctx) // cut says so
		}
		b.cmu.Lock()
		b.keep.Runs = false
		if failed != nil {
			b.keep.News = append(b.keep.News, news{Setup: true, Text: fmt.Sprintf("(the setup of the environment %s failed: %v)\n%s", b.env.Name, failed, text)})
		}
		b.write()
		b.cmu.Unlock()
		// Older versions know only this.
		return "", os.WriteFile(b.setupMark(), []byte(b.env.Setup), 0o600)
	})
	return err
}

// setupMark is a file beside what the agent works with, gone with the copy.
func (b *bench) setupMark() string { return b.copy.Tmp + ".setup" }

func (b *bench) setupText() string {
	if b.env == nil {
		return ""
	}
	return b.env.Setup
}

func (b *bench) isSetUp() bool {
	if b.env == nil || b.env.Setup == "" || b.keep.Setup == b.env.Setup {
		return true
	}
	done, err := os.ReadFile(b.setupMark())
	return err == nil && string(done) == b.env.Setup
}

// about says how it is with the setup.
func (b *bench) about(s *setup) string {
	b.cmu.Lock()
	since := s.since
	b.cmu.Unlock()
	text := "the setup of the environment " + b.env.Name
	if since.IsZero() {
		what, _ := b.w.turns.why()
		return text + ", which itself waits for " + what
	}
	return fmt.Sprintf("%s, which runs since %v", text, time.Since(since).Round(time.Second))
}

// remark tells an agent once that its copy is not ready yet.
func (b *bench) remark() string {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	if b.setup == nil || b.told {
		return ""
	}
	b.told = true
	return "\n(The setup of the environment " + b.env.Name + " goes on beside you, so what it makes is not all there yet.)"
}

// live is for all that runs beside the agent.
func (b *bench) live(ctx context.Context) context.Context { // cmu is held
	if b.ctx == nil {
		b.ctx, b.end = context.WithCancelCause(ctx)
	}
	return b.ctx
}

// halt ends all of it, and waits until nothing changes the copy any more. If the turn is not over,
// what has not begun can still be resumed.
func (b *bench) halt(over bool) {
	b.cmu.Lock()
	b.halted = true
	var why error
	if b.ctx != nil {
		why = context.Cause(b.ctx)
	}
	for _, c := range b.list {
		for i := range b.keep.Open {
			if b.keep.Open[i].N == c.n && !c.asked.IsZero() {
				b.keep.Open[i].Asked = c.asked.UnixMilli()
			}
		}
	}
	if b.end != nil {
		b.end(errHalted)
	}
	b.cmu.Unlock()
	b.run.Wait()
	b.cmu.Lock()
	defer b.cmu.Unlock()
	b.ctx, b.end = nil, nil
	b.asked, b.tried = false, false
	b.cut(over, why)
}

func (b *bench) Close() { b.halt(false) }

// cut makes news of commands that were ended with their agent: of all, or only of those that had begun.
func (b *bench) cut(all bool, why error) { // cmu is held
	if len(b.keep.Open) == 0 && !b.keep.Runs {
		return
	}
	if b.keep.Runs {
		b.keep.Runs, all = false, true // the others waited for what it makes
		b.keep.News = append(b.keep.News, news{Here: true, Text: fmt.Sprintf("(the setup of the environment was cut off because Swarm was restarted or your turn ended, so it is not known how far it got. In this copy it does not run again by itself. Look at what is there, and do what is missing of it:)\n%s", b.keep.Setup)})
	}
	var stay []open
	for _, o := range b.keep.Open {
		if o.Begun || all {
			b.keep.News = append(b.keep.News, o.cut(why))
		} else {
			stay = append(stay, o)
		}
	}
	b.keep.Open = stay
	b.write()
}

func (o open) cut(why error) news {
	by, how := "was ended with your turn or because Swarm was restarted", "before it began. Run it again if you still need it"
	if errors.Is(why, core.ErrUpdate) {
		by = "was cut off by an update of Swarm"
	}
	if o.Begun {
		how = "while it ran, so it is not known how far it got. Look before you do it again"
	}
	return news{Text: fmt.Sprintf("(your command %d, %s, %s, %s)", o.N, short(o.Line), by, how)}
}

func (o open) ended(text string) news {
	return news{Text: fmt.Sprintf("(your command %d, %s, has ended:)\n%s", o.N, short(o.Line), text)}
}

// heard notes that the last answer is saved, with the news in it.
func (b *bench) heard() {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	b.halted = false
	if b.given > 0 {
		b.keep.News, b.given = b.keep.News[b.given:], 0
		b.write()
	}
}

// WithNews puts what the agent has to hear before an answer.
func (b *bench) WithNews(text string) string {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	b.given = len(b.keep.News)
	if b.given == 0 {
		return text
	}
	if text != "" {
		text = "(the answer to this call:)\n" + text
	}
	for _, n := range slices.Backward(b.keep.News) {
		text = n.Text + "\n" + text
	}
	return strings.TrimSuffix(text, "\n")
}

func (b *bench) Open() string {
	b.heard()
	b.cmu.Lock()
	defer b.cmu.Unlock()
	var parts []string
	for _, n := range b.keep.News {
		if !n.Setup { // that matters only to one that goes on
			parts = append(parts, n.Text)
		}
	}
	on := 0
	for _, c := range b.list {
		if c.n > 0 && !c.warned {
			c.warned = true
			on++
			parts = append(parts, fmt.Sprintf("Your command %d, %s, has not ended.", c.n, short(c.line)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	b.given = len(b.keep.News)
	text := "You wanted to end your turn, but there is something of your commands that you do not know yet.\n\n" + strings.Join(parts, "\n\n") + "\n\n"
	if on > 0 {
		text += "Call wait to get what it wrote, or stop it with wait. If you end your turn once more before it has ended, it is stopped."
	} else {
		text += "Do what follows from it, if anything does, and then end with your whole report."
	}
	return text + " If your task is not finished, call not_done again before you end."
}

// Untold is for an agent whose turn has ended. What is about the setup or this copy says nothing about
// the next one, and what is in the last answer is told.
func (b *bench) Untold() string {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	var parts []string
	for _, n := range b.keep.News[b.given:] {
		if !n.Setup && !n.Here {
			parts = append(parts, n.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// The file is gone with the copy, like the mark of the setup.
func (b *bench) file() string { return b.copy.Tmp + ".commands" }

func (b *bench) write() error { // cmu is held
	text, err := json.Marshal(b.keep)
	if err == nil {
		err = os.WriteFile(b.file()+".new", text, 0o600)
	}
	if err == nil {
		err = os.Rename(b.file()+".new", b.file())
	}
	if err != nil {
		err = fmt.Errorf("note the commands of the agent in %s: %w", b.copy.Dir, err)
		log.Print(err)
	}
	return err
}

// recall reads what the last Swarm left.
func (b *bench) recall() {
	b.moved = make(chan struct{})
	text, err := os.ReadFile(b.file())
	if err == nil {
		err = json.Unmarshal(text, &b.keep)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("what the commands of the agent in %s did is not known: %v", b.copy.Dir, err)
	}
	b.cut(false, nil)
}

func outName(n int) string { return fmt.Sprintf("output-%d.txt", n) }

func (b *bench) nextOut() int {
	b.cmu.Lock()
	defer b.cmu.Unlock()
	for {
		b.outs++
		if _, err := os.Lstat(filepath.Join(b.copy.Tmp, outName(b.outs))); err != nil { // the agent may use one that is there
			return b.outs
		}
	}
}

// short names a command.
func short(line string) string {
	first, _, more := strings.Cut(strings.TrimSpace(line), "\n")
	if r := []rune(first); len(r) > 80 {
		first, more = string(r[:80]), true
	}
	if more {
		first += "..."
	}
	return "`" + first + "`"
}
