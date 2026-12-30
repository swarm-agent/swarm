package orchestrator

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"swarm/internal/afar"
	"swarm/internal/core"
	"swarm/internal/provider"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion sees of the Swarms on other computers, and what it does there.

// At each message all of this is paid for, so it is short: what needs the person or goes on, and what was there lately.
// The numbers are for all computers together, but each gets a few.
const (
	tellThreads = 12
	tellGoals   = 9
	tellNames   = 12 // projects of one computer
	tellTitle   = 60 // bytes
	tellWords   = 120
	thisOne     = "this computer"
)

const whenForm = "Mon 2 Jan 15:04"

func when(at int64) string { return time.UnixMilli(at).Format(whenForm) }

// brief is a text of somebody else in one line.
func brief(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "") + "…"
	}
	return fmt.Sprintf("%q", s)
}

// Elsewhere is told to the companion with each message of the person, and with news from another computer how that one is.
func (d *Desk) Elsewhere(only string) string {
	all := d.far.Computers()
	if only != "" {
		all = slices.DeleteFunc(all, func(c afar.Computer) bool { return c.ID != only })
	}
	if len(all) == 0 {
		return ""
	}
	var s strings.Builder
	s.WriteString("Other computers:\n")
	for _, c := range all {
		tell(&s, c, max(2, tellThreads/len(all)), max(2, tellGoals/len(all)))
	}
	return s.String()
}

func tell(s *strings.Builder, c afar.Computer, mostThreads, mostGoals int) {
	s.WriteString(how(c))
	if len(c.Projects) > 0 {
		var names []string
		for _, p := range c.Projects[:min(len(c.Projects), tellNames)] {
			names = append(names, brief(p.Name, tellTitle))
		}
		if n := len(c.Projects) - len(names); n > 0 {
			names = append(names, fmt.Sprintf("%d more", n))
		}
		s.WriteString(" Projects: " + strings.Join(names, ", ") + ".")
	}
	s.WriteString("\n")
	goals := open(c)
	for _, g := range goals[:min(len(goals), mostGoals)] {
		s.WriteString("- goal " + g.ID + " " + brief(g.Want, tellWords) + ", stands: " + brief(g.Stands, tellWords))
		if g.Waits != "" {
			s.WriteString(", waits on the person: " + brief(g.Waits, tellWords))
		}
		s.WriteString("\n")
	}
	waits := slices.DeleteFunc(slices.Clone(c.Questions), func(q wire.Question) bool { return q.With != wire.ByPerson || q.Offer })
	for _, q := range waits[:min(len(waits), mostGoals)] {
		s.WriteString("- question " + q.ID + " from the thread " + q.Thread + ", not answered by the person yet: " + brief(q.Text, tellWords) + "\n")
	}
	list := now(c)
	told := 0
	for _, t := range list {
		if told < mostThreads && (t.rank < ended || time.Since(time.UnixMilli(t.Since)) < 24*time.Hour) {
			s.WriteString("- thread " + t.line() + "\n")
			told++
		}
	}
	var more []string
	if n := len(goals) - mostGoals; n > 0 {
		more = append(more, fmt.Sprintf("%d open goals", n))
	}
	if n := len(list) - told; n > 0 {
		works := 0
		for _, t := range list[told:] {
			if t.rank < ended && t.rank != failed {
				works++
			}
		}
		more = append(more, fmt.Sprintf("%d threads, of which %d work", n, works))
	}
	if len(more) > 0 {
		s.WriteString("- not listed: " + strings.Join(more, " and ") + "\n")
	}
}

// how says whether a computer can be seen, in the words that begin what is told of it.
func how(c afar.Computer) string {
	switch {
	case c.Old:
		return c.Name + " needs a newer Swarm before you can see what is there: the person has to update it."
	case c.Not == wire.JoinedNot:
		return "On " + c.Name + " its own companion works, as the person wanted it to, so you see nothing of it. If they want you there, they can remove it in the app here and add it again."
	case c.Not == wire.JoinedOwn:
		return c.Name + " is this computer itself, so nothing more is said of it."
	case c.Not != "":
		return c.Name + " belongs to the companion on another computer of the person, so you see nothing of it."
	case c.Answers:
		return c.Name + ":"
	case c.Since.IsZero():
		return c.Name + " has not answered since Swarm started on this computer, so nothing is known of it."
	}
	return c.Name + " does not answer since " + c.Since.Format(whenForm) + ". What follows is old, from then:"
}

// at says of something where it is.
func at(c afar.Computer) string {
	if c.Answers {
		return " on " + c.Name
	}
	return " on " + c.Name + ", which does not answer: as it was " + c.Since.Format(whenForm)
}

func open(c afar.Computer) (list []wire.Goal) {
	for _, g := range c.Goals {
		if g.Status == wire.GoalOpen {
			list = append(list, g)
		}
	}
	return
}

// How much a thread matters to somebody who asks what goes on.
const (
	asks = iota
	works
	failed
	ended
)

// thread is one with its agents.
type thread struct {
	wire.Session
	busy []wire.Session // what works of it
	rank int
	cost wire.Session // the cost of all of it
}

// now gives all threads of a computer, what matters most first.
func now(c afar.Computer) []thread {
	of := map[string][]wire.Session{}
	for _, t := range c.Tasks {
		of[t.Chat] = append(of[t.Chat], t)
	}
	var list []thread
	for _, s := range c.Threads {
		t := thread{Session: s, rank: ended}
		if s.Status == wire.Failed {
			t.rank = failed
		}
		for _, x := range append([]wire.Session{s}, of[s.ID]...) {
			t.cost.Cost += x.Cost
			t.cost.Unpriced += x.Unpriced
			if x.Status == wire.Running {
				t.busy = append(t.busy, x)
				t.rank = min(t.rank, works)
			}
			if x.Asks != nil {
				t.rank = asks
			}
		}
		list = append(list, t)
	}
	slices.SortStableFunc(list, func(a, b thread) int { return cmp.Compare(a.rank, b.rank) })
	return list
}

func (t thread) line() string {
	s := t.ID + " " + brief(t.Title, tellTitle) + ": "
	since, agents := t.Since, 0
	for _, x := range t.busy {
		since = min(since, x.Since)
		if x.Kind == wire.Task {
			agents++
		}
	}
	switch {
	case len(t.busy) > 0:
		s += "working"
		if agents > 0 {
			s += fmt.Sprintf(", %d agents", agents)
		}
	case t.Status == wire.Failed:
		s += "failed (" + brief(t.Error, tellWords) + ")"
	default:
		s += said(t.Session)
	}
	s += ", since " + when(since)
	for _, x := range t.busy {
		if x.Asks != nil {
			s += "; waits until the person allows a risky command there: " + brief(x.Asks.Why, tellWords)
		} else if x.Rests > 0 {
			s += "; rests until " + when(x.Rests) + ": " + brief(x.Error, tellWords)
		}
	}
	return s + "; " + cost(t.cost)
}

var errAsk = errors.New("you see other computers only in a turn in which the person has written to you")

// afar gives the other computers. In a turn that the person did not begin there is only the one that it is about.
func (b *bench) afar(ctx context.Context) ([]afar.Computer, error) {
	if b.chat.Kind != wire.Companion {
		return nil, errAsk
	}
	theirs, news, err := b.core.Begun(ctx, false)
	if err != nil {
		return nil, err
	}
	if !theirs && news.From == "" {
		return nil, errAsk
	}
	all := b.far.Computers()
	if !theirs {
		all = slices.DeleteFunc(all, func(c afar.Computer) bool { return c.ID != news.From })
	}
	b.afield = b.afield || len(all) > 0
	return all, nil
}

func (b *bench) computer(ctx context.Context, name string) (afar.Computer, error) {
	all, err := b.afar(ctx)
	var names []string
	for _, c := range all {
		if strings.EqualFold(c.Name, strings.TrimSpace(name)) {
			return c, nil
		}
		names = append(names, c.Name)
	}
	return afar.Computer{}, cmp.Or(err, fmt.Errorf("there is no other computer %q. There are: %s", name, cmp.Or(strings.Join(names, ", "), "none")))
}

// where finds the computer on which something is to be made. far is false for this one.
func (b *bench) where(ctx context.Context, name string) (c afar.Computer, far bool, err error) {
	if name == "" || strings.EqualFold(name, thisOne) {
		return c, false, nil
	}
	c, err = b.computer(ctx, name)
	b.afield = false // the answer has nothing from there
	return c, true, err
}

// there finds the first of these IDs that is on another computer, also in a turn in which nothing can be done there.
func (b *bench) there(ids ...string) (afar.Computer, string, bool) {
	for _, c := range b.far.Computers() {
		has := func(id string) bool {
			is := func(s wire.Session) bool { return s.ID == id }
			return slices.ContainsFunc(c.Threads, is) || slices.ContainsFunc(c.Tasks, is) || slices.ContainsFunc(c.Goals, func(g wire.Goal) bool { return g.ID == id })
		}
		if i := slices.IndexFunc(ids, has); i >= 0 {
			if b.own(ids[i]) {
				continue
			}
			return c, ids[i], true
		}
	}
	return afar.Computer{}, "", false
}

// does does something on another computer, with the reason that counts there: what the person said last, or the last message that
// has these words, or the news from there.
func (b *bench) does(ctx context.Context, c afar.Computer, words string, do func(wire.Afar) error) error {
	a, err := b.core.Word(ctx, c.ID, c.Name, words)
	if err != nil {
		return err
	}
	if err = do(a); err != nil {
		b.afield = true // it can be in the words of the other one
	}
	return err
}

// behind gives what the person said in this turn, for a message to a thread on another computer. If Swarm there is too old to take
// that, note says so.
func (b *bench) behind(ctx context.Context, c afar.Computer) (words, note string, err error) {
	if c.Words {
		words, err = b.core.Behind(ctx)
		return words, "", err
	}
	return "", " Swarm there is too old to know that the person asked you, so a thread there makes, changes and starts no automation because of you. If this is about one, say that " + c.Name + " needs a newer Swarm for it: the person has to update it.", nil
}

// astray says why a call is not for a turn that began because of news from another computer: such a turn does and reads only what
// is there. What a thread there says must reach nothing on any other computer.
func (b *bench) astray(ctx context.Context, call provider.Call) error {
	if b.chat.Kind != wire.Companion {
		return nil
	}
	theirs, news, err := b.core.Begun(ctx, false)
	if err != nil || theirs || news.From == "" {
		return err
	}
	name := "that computer"
	for _, c := range b.far.Computers() {
		if c.ID == news.From {
			name = c.Name
		}
	}
	var in struct{ Computer, Thread, Task, Goal, Question string }
	json.Unmarshal(call.Input, &in) // what it cannot read is not there
	there := false
	switch call.Name {
	case "ask", "offer_next", "take_back", "give_command": // these only reach the person, and answer_question and pass_question look themselves
		there = true
	case "answer_question", "pass_question":
		_, _, there, _ = b.asked(ctx, in.Question)
	case "arrange_threads": // never in such a turn, and it says so itself
		there = true
	case "read_computer", "list_threads", "search_threads", "start_thread", "add_goal":
		there = strings.EqualFold(strings.TrimSpace(in.Computer), name)
	case "read_thread", "write_thread", "stop_thread", "lead_thread", "read_task", "read_command", "change_goal", "finish_goal":
		c, _, yes := b.there(cmp.Or(in.Thread, in.Task, in.Goal))
		there = yes && c.ID == news.From
	}
	if there {
		return nil
	}
	return fmt.Errorf("this turn began because of news from %s, so you only see and do what is there now: name it as computer, or give an ID from there. For anything else ask the person with ask: their answer lets you", name)
}

// own says that something is on this computer: the list can have this one again, under another name.
func (b *bench) own(id string) bool {
	if _, err := b.core.Session(context.Background(), id); err == nil {
		return true
	}
	goals, _, err := b.core.Goals(context.Background(), 1000)
	return err == nil && slices.ContainsFunc(goals, func(g wire.Goal) bool { return g.ID == id })
}

var afarTools = []tools.Tool[*bench]{
	tools.New("read_computer", "All goals and projects of another computer, and the threads there that work, failed or are on a goal.",
		`{"type":"object","properties":{"computer":{"type":"string","description":"its name"}},"required":["computer"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Computer string }) (string, error) {
			c, err := b.computer(ctx, in.Computer)
			if err != nil {
				return "", err
			}
			return b.all(c), nil
		}),
}

func (b *bench) all(c afar.Computer) string {
	s := how(c)
	if unseen(c) {
		return s
	}
	s += "\nProjects:"
	for _, p := range c.Projects {
		s += "\n- " + b.card(p)
	}
	threads := now(c)
	on := map[string]bool{}
	s += "\nOpen goals:"
	for _, g := range open(c) {
		s += fmt.Sprintf("\n- %s %q\n  It counts as done when: %q\n  Where it stands: %q", g.ID, g.Want, g.DoneWhen, g.Stands)
		if g.Waits != "" {
			s += fmt.Sprintf("\n  Waits on the person: %q", g.Waits)
		}
		for _, h := range g.Threads {
			if i := slices.IndexFunc(threads, func(t thread) bool { return t.ID == h.ID }); i >= 0 {
				on[h.ID] = true
				s += "\n  - thread " + threads[i].line()
			}
		}
	}
	s += "\nThreads on no open goal that work or failed:"
	left, told := 0, 0
	for _, t := range threads {
		switch {
		case on[t.ID]:
		case t.rank < ended && told < mostThreads:
			told++
			s += "\n- " + t.line()
		default:
			left++
		}
	}
	return s + fmt.Sprintf("\n(%d other threads: see list_threads)", left)
}

// placed is a thread of another computer.
type placed struct {
	wire.Session
	on    string
	marks string
}

// threadsThere gives the threads of all other computers or of one, and what there is to say of those that cannot be seen.
func (b *bench) threadsThere(ctx context.Context, only string) (list []placed, notes []string, err error) {
	all, err := b.others(ctx, only)
	for _, c := range all {
		if unseen(c) {
			notes = append(notes, how(c))
		}
		for _, s := range c.Threads {
			list = append(list, placed{s, at(c), marked(c.Marks[wire.Archived+s.ID], c.Marks[wire.Pinned+s.ID])})
		}
	}
	return list, notes, err
}

// others gives all other computers that this turn can see, or the one with this name.
func (b *bench) others(ctx context.Context, only string) ([]afar.Computer, error) {
	if strings.EqualFold(only, thisOne) {
		return nil, nil
	}
	if only != "" {
		c, err := b.computer(ctx, only)
		if err != nil {
			return nil, err
		}
		return []afar.Computer{c}, nil
	}
	all, err := b.afar(ctx)
	if err == errAsk {
		return nil, nil
	}
	return all, err
}

// unseen says whether nothing is known of what is there: how says why.
func unseen(c afar.Computer) bool { return c.Old || c.Not != "" || !c.Answers && c.Since.IsZero() }

func find(all []afar.Computer, id string, in func(afar.Computer) []wire.Session) (afar.Computer, wire.Session, bool) {
	for _, c := range all {
		list := in(c)
		if i := slices.IndexFunc(list, func(s wire.Session) bool { return s.ID == id }); i >= 0 {
			return c, list[i], true
		}
	}
	return afar.Computer{}, wire.Session{}, false
}

func (b *bench) threadThere(ctx context.Context, id string) (afar.Computer, wire.Session, bool) {
	all, _ := b.afar(ctx)
	return find(all, id, func(c afar.Computer) []wire.Session { return c.Threads })
}

func (b *bench) taskThere(ctx context.Context, id string) (afar.Computer, wire.Session, bool) {
	all, _ := b.afar(ctx)
	return find(all, id, func(c afar.Computer) []wire.Session { return c.Tasks })
}

// threadThen is a thread as it was seen last.
func threadThen(c afar.Computer, s wire.Session) string {
	list := now(c)
	i := slices.IndexFunc(list, func(t thread) bool { return t.ID == s.ID })
	return list[i].line() + at(c) + tasksOf(c, s.ID)
}

func lineThere(c afar.Computer, t wire.Session) string {
	where := "a project that is gone"
	if i := slices.IndexFunc(c.Projects, func(p wire.Project) bool { return p.ID == t.Project }); i >= 0 {
		where = c.Projects[i].Name
	}
	chat := ", no chat"
	if i := slices.IndexFunc(c.Threads, func(s wire.Session) bool { return s.ID == t.Chat }); i >= 0 {
		chat = fmt.Sprintf(", chat %q", c.Threads[i].Title)
	}
	return taskLine(t, where+at(c), chat)
}

func tasksOf(c afar.Computer, chat string) string {
	var lines []string
	for _, t := range c.Tasks {
		if t.Chat == chat && len(lines) < 20 {
			lines = append(lines, lineThere(c, t))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\nIts tasks, the newest first:\n" + strings.Join(lines, "\n")
}

// tasksThere is what list_tasks adds for the companion.
func (b *bench) tasksThere(ctx context.Context, project, status string) string {
	all, _ := b.afar(ctx)
	var lines []string
	for _, c := range all {
		id := ""
		if project != "" {
			p, err := core.FindProject(c.Projects, project)
			if err != nil {
				continue
			}
			id = p.ID
		}
		n := 0
		for _, t := range c.Tasks {
			if (id == "" || t.Project == id) && (status == "" || said(t) == status) {
				if n++; n <= 60/len(all) {
					lines = append(lines, lineThere(c, t))
				}
			}
		}
		if n > 60/len(all) {
			lines = append(lines, fmt.Sprintf("(and %d older on %s)", n-60/len(all), c.Name))
		}
	}
	return strings.Join(lines, "\n")
}

// readThere is read_task for an agent on another computer.
func (b *bench) readThere(ctx context.Context, c afar.Computer, t wire.Session, diff bool) (string, error) {
	if diff {
		return "", fmt.Errorf("the changed lines are on %s, and cannot be seen from here", c.Name)
	}
	s := lineThere(c, t)
	if t.Error != "" && t.Rests == 0 {
		s += "\nError: " + t.Error
	}
	first, err := c.Messages(ctx, t.ID, 0, 1)
	if err != nil {
		return s + "\n" + err.Error(), nil
	}
	if len(first) > 0 {
		s += "\nBrief: " + first[0].Text
	}
	last, err := c.Messages(ctx, t.ID, max(t.Messages-readLast, 0), readLast)
	if err != nil {
		return s + "\n" + err.Error(), nil
	}
	for _, m := range slices.Backward(last) {
		if m.Role == "assistant" && strings.TrimSpace(m.Text) != "" {
			s += "\nIts last words:\n" + m.Text
			break
		}
	}
	return s + "\n" + core.Where(t), nil
}

// projectThere is what read_project adds for the companion: each project of that name on another computer.
func (b *bench) projectThere(ctx context.Context, ref string) string {
	all, _ := b.afar(ctx)
	var parts []string
	for _, c := range all {
		p, err := core.FindProject(c.Projects, ref)
		if err != nil {
			continue
		}
		s := "The project" + at(c) + ": " + b.card(p) + bullets("Notes", p.Notes)
		var lines []string
		for _, t := range c.Tasks {
			if t.Project == p.ID && len(lines) < 5 {
				lines = append(lines, lineThere(c, t))
			}
		}
		if len(lines) > 0 {
			s += "\nLast tasks:\n" + strings.Join(lines, "\n")
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n\n")
}

// Seen is kept with each message of the person to the companion.
func (d *Desk) Seen() string { return d.far.Seen() }
