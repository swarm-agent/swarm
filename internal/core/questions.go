package core

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"swarm/internal/provider"
	"swarm/wire"
)

// A question is one thing for everybody: an agent asks its Orchestrator, that one the companion if it leads the thread, and
// the companion the person. All that happens to one goes through this file: asking, passing on, answering and taking back. Each
// is one change together with what others hear because of it, so nothing is lost or told twice, also in a crash.
//
//   - It goes up one step at a time, see up. Who has it answers it or passes the same one on. If they do neither until
//     their turn ends, it goes on by itself: see turnOver.
//   - The first answer counts. It goes to the one who asked as a message, and everybody in between hears of it.
//   - Only the answer of the person is a message of the person. That of an Orchestrator or of the companion never is, and none allows a
//     risky command: these stay in permit.go.
//   - An offer is what to do next. It goes to the person at once, waits for nobody, and is over when somebody writes there.

const (
	mostAsk      = 300 // bytes
	mostChoice   = 120
	mostReply    = 10_000
	mostOpen     = 3 // questions of one session
	mostAttached = 5 // files of one question

	// mostHeld is how long the companion can have a question that it is not at: it works on something long, or is on a
	// computer that is off. Then the person gets it.
	mostHeld = 2 * time.Minute
)

// midTurn marks, in the column afar, what the companion was told in the middle of a turn. The turn stays whose it was: see Begun.
const midTurn = "beside"

// questionRow is a question as it is saved.
type questionRow struct {
	wire.Question
	key, answerKey string
	news           string // what the companion has yet to hear of it, one of these; a note in tidings says that there is something
}

const (
	newsAsks     = "asks"     // it has it now
	newsAnswered = "answered" // it passed it on, and the person answered
	newsGone     = "gone"     // it had it, and it was taken back
)

func (q *questionRow) asker() string     { return q.Way[0].Session }
func (q *questionRow) holder() wire.Hand { return q.Way[len(q.Way)-1] }

const questionCols = "select data,coalesce(key,''),answer_key,news from questions"

func scanQuestion(r scanner) (q questionRow, err error) {
	var data string
	if err = r.Scan(&data, &q.key, &q.answerKey, &q.news); err == nil {
		err = json.Unmarshal([]byte(data), &q.Question)
	}
	return
}

func questionRows(l lister, where string, args ...any) (list []questionRow, err error) {
	rows, err := l.QueryContext(context.Background(), questionCols+" where "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, q)
	}
	return list, rows.Err()
}

// Questions lists the open ones, the first one first, and then those that ended last, with the event number the list matches.
func (c *Core) Questions(ctx context.Context, limit int) (list []wire.Question, seq int64, err error) {
	c.hub.mu.Lock()
	seq = c.hub.head // before the rest, as in Sessions
	c.hub.mu.Unlock()
	list, err = readCards[wire.Question](c.r.QueryContext(ctx, `select data from questions where ended=0 or id in (select id from questions where ended>0 order by ended desc limit ?)
		order by ended>0, ended desc, data->>'created', id`, limit))
	return list, seq, err
}

func (t *Tx) question(id string) (questionRow, error) {
	list, err := questionRows(t.conn, "id=?", id)
	if err == nil && len(list) == 0 {
		return questionRow{}, notThere{fmt.Errorf("there is no question %s", id)}
	} else if err != nil {
		return questionRow{}, err
	}
	return list[0], nil
}

func (t *Tx) saveQuestion(q questionRow) error {
	q.Updated = t.now
	if q.With = ""; q.Status == wire.QuestionOpen {
		q.With = q.holder().Who
	}
	if err := t.putQuestion(q); err != nil {
		return err
	}
	t.moved = true
	t.questions = append(t.questions, q)
	return t.event(wire.Event{Question: &q.Question})
}

func (t *Tx) putQuestion(q questionRow) error {
	holder := ""
	if q.Status == wire.QuestionOpen {
		holder = cmp.Or(q.holder().Session, wire.ByPerson)
	}
	_, err := t.exec(`insert into questions(id,key,answer_key,asker,thread,holder,news,ended,data) values(?,?,?,?,?,?,?,?,?)
		on conflict(id) do update set answer_key=excluded.answer_key,thread=excluded.thread,holder=excluded.holder,news=excluded.news,ended=excluded.ended,data=excluded.data`,
		q.ID, nullable(q.key), q.answerKey, q.asker(), q.Thread, holder, q.news, q.Ended, asJSON(q.Question))
	return err
}

// up says who is asked next after a session.
func (t *Tx) up(s sessionRow) (wire.Hand, error) {
	person := wire.Hand{Who: wire.ByPerson, At: t.now}
	switch {
	case s.Kind == wire.Task && s.Chat != "":
		chat, err := scanSession(t.row(sessionCols+" where id=?", s.Chat))
		if err == ErrNotFound || err == nil && chat.halted > 0 { // the person stopped it, so it begins nothing
			return person, nil
		} else if err != nil {
			return person, err
		}
		if chat.Kind != wire.Companion {
			return wire.Hand{Who: wire.ByOrchestrator, Session: chat.ID, Title: chat.Title, At: t.now}, nil
		}
	case s.Kind == wire.Chat && s.Lead != nil && s.Lead.Taken == 0 && s.halted == 0:
	default:
		return person, nil
	}
	b, err := t.joined()
	if err != nil {
		return person, err
	}
	if b.by != "" {
		if s.Lead == nil || s.Lead.Afar != b.by {
			return person, nil
		}
		return wire.Hand{Who: wire.Companion, Session: b.by, Title: b.name, At: t.now}, nil
	}
	id, err := t.companion()
	if err != nil {
		return person, err
	}
	c, err := scanSession(t.row(sessionCols+" where id=?", id))
	if err != nil || c.Status == wire.Stopped {
		return person, err
	}
	// What keeps it from hearing anything now would keep the question too.
	if why, err := t.paused(); err != nil || why != "" {
		return person, err
	}
	if why, err := t.beyond(c.ownModel(), "orchestrator"); err != nil || why != "" {
		return person, err
	}
	return wire.Hand{Who: wire.Companion, Session: id, Title: c.Title, At: t.now}, nil
}

// Ask asks something for a session, or offers what to do next.
func (c *Core) Ask(ctx context.Context, in wire.NewQuestion) (out wire.Question, err error) {
	if in.Text, err = line("the question", in.Text, mostAsk); err != nil {
		return out, err
	}
	if in.Command != "" {
		if in.Text == "" || in.Choices != nil || in.Offer {
			return out, refuse("a command for the person has one short line on why, and no choices")
		}
		if err := showable(in.Command); err != nil {
			return out, err
		}
		in.Choices = runChoices
	}
	if in.Text == "" || len(in.Choices) != 2 {
		return out, refuse("a question is one short sentence with two choices, the one that you recommend first")
	}
	choices := make([]string, 2)
	for i, s := range in.Choices {
		if choices[i], err = line("a choice", s, mostChoice); err != nil {
			return out, err
		}
	}
	if choices[0] == "" || choices[1] == "" || choices[0] == choices[1] {
		return out, refuse("the two choices have to be there and to differ")
	}
	if in.Offer && in.Waits {
		return out, refuse("nobody waits for an offer")
	}
	if err := noSecret(in.Text, choices[0], choices[1]); err != nil {
		return out, err
	}
	shown, wrong := c.shown(in.Files, in.From == c.companion)
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			if old, err := questionRows(t.conn, "key=?", in.Key); err != nil || len(old) > 0 {
				if err == nil {
					out = old[0].Question
				}
				return err
			}
		}
		if wrong != nil {
			return wrong
		}
		s, err := scanSession(t.row(sessionCols+" where id=?", in.From))
		if err == ErrNotFound {
			return notThere{fmt.Errorf("there is no session %s that could ask", in.From)}
		} else if err != nil {
			return err
		}
		if s.Kind == wire.Companion {
			if b, err := t.joined(); err != nil {
				return err
			} else if b.by != "" {
				return refuse(sayRests)
			}
		}
		next, err := t.up(s)
		if err != nil {
			return err
		}
		if in.Command != "" { // nobody else can run it
			next = wire.Hand{Who: wire.ByPerson, At: t.now}
		}
		if in.Offer {
			if !talks(s.Kind) || next.Who != wire.ByPerson {
				return refuse("only who speaks with the person offers what to do next. Say it at the end of your answer")
			}
			if err := t.dropOffers(s.ID, "There is a newer one"); err != nil {
				return err
			}
		} else {
			open, err := t.questionsOf(s.ID)
			if err != nil {
				return err
			}
			for _, q := range open { // it did not hear that it had asked, as Swarm ended just then
				if q.Text == in.Text && slices.Equal(q.Files, shown) && (q.Run == nil && in.Command == "" || q.Run != nil && q.Run.Command == in.Command) {
					out = q.Question
					return nil
				}
			}
			if len(open) >= mostOpen {
				return refuse("%d of your questions are open, and that is the most. Wait for an answer, or take one back", len(open))
			}
		}
		who, thread := wire.ByAgent, s
		switch {
		case s.Kind == wire.Companion:
			who = wire.Companion
		case s.Kind == wire.Chat:
			who = wire.ByOrchestrator
		case s.Kind == wire.Task && s.Chat != "":
			if chat, err := scanSession(t.row(sessionCols+" where id=?", s.Chat)); err == nil {
				thread = chat
			} else if err != ErrNotFound {
				return err
			}
		}
		q := questionRow{Question: wire.Question{ID: newID("q"), Thread: thread.ID, Title: thread.Title, Place: c.place, Text: in.Text, Choices: choices, Files: shown, Waits: in.Waits, Offer: in.Offer,
			Way: []wire.Hand{{Who: who, Session: s.ID, Title: s.Title, At: t.now}}, Status: wire.QuestionOpen, Created: t.now}, key: in.Key}
		if in.Command != "" {
			q.Run = &wire.Run{Command: in.Command, State: wire.RunWaits}
		}
		if err := t.give(&q, next); err != nil {
			return err
		}
		out = q.Question
		return nil
	})
	return out, err
}

// onlyMade ends a refusal. Every connected computer can open what is in the folder, so nothing may lead a private file there. It is the
// same for every path: where a file lies does not say whether it is private, as a project can have keys and links in it too.
const onlyMade = "Only a file that was made for the person to look at may be copied there. Leave any other where it is, and ask without it"

// shown gives the paths in the folder for files of what a question is about. It looks at the disk, as Swarm can have yet to notice a
// file that was just written. Only the companion can name one on another computer. Nobody here looks there: the app does.
func (c *Core) shown(paths []string, companion bool) (list []string, err error) {
	if len(paths) > mostAttached {
		return nil, refuse("a question has at most %d files. Give those that matter most, or one page that shows all", mostAttached)
	}
	s := c.Shelf("")
	for _, given := range paths {
		if far, is := strings.CutPrefix(strings.TrimSpace(given), wire.FarFile); is {
			on, p, _ := strings.Cut(far, "/")
			if !companion {
				return nil, refuse("nothing was asked, because only the companion can name a file on another computer. Give files of this one, by their path in the folder for files, %s", s.Dir())
			}
			if p = strings.TrimPrefix(p, "/"); on == "" || p == "." || !fs.ValidPath(p) {
				return nil, refuse("nothing was asked, because %q names no file on another computer. That is %sbox/site/logo.svg for site/logo.svg in the folder for files on box", given, wire.FarFile)
			}
			if !slices.Contains(list, wire.FarFile+far) {
				list = append(list, wire.FarFile+far)
			}
			continue
		}
		p := strings.TrimPrefix(strings.TrimSpace(given), "$SWARM_FILES/")
		if !filepath.IsAbs(p) {
			p = filepath.Join(s.Dir(), p)
		}
		if !s.Has(p) {
			return nil, refuse("nothing was asked, because %s is not in the folder for files, %s. "+onlyMade, p, s.Dir())
		}
		if p, err = s.in(p); err != nil {
			return nil, err
		}
		if _, err := c.shelf.Look(p); err != nil {
			return nil, refuse("nothing was asked, because there is no file %q in the folder for files, %s. Look for its right path, and then ask again. "+onlyMade, p, s.Dir())
		}
		if !slices.Contains(list, p) {
			list = append(list, p)
		}
	}
	return list, noSecret(list...)
}

// give hands a question to the next one, who hears of it in the same change.
func (t *Tx) give(q *questionRow, to wire.Hand) error {
	q.Way = append(q.Way, to)
	if q.news = ""; to.Who == wire.Companion && q.Thread != to.Session {
		q.news = newsAsks
	}
	q.With = to.Who
	if err := t.saveQuestion(*q); err != nil {
		return err
	}
	switch {
	case to.Who == wire.ByPerson:
		if !q.Offer {
			what := " asks"
			if q.Run != nil {
				what = " needs you to run a command"
			}
			t.tellings = append(t.tellings, telling{cmp.Or(q.Title, "Swarm") + what, q.Text})
		}
		return nil
	case q.news != "":
		return t.note(q.Thread, hasQuestion)
	}
	if _, err := t.hear(to.Session, update, "", q.asks()+"\n"+howToAnswer, true); err != nil {
		return err
	}
	return t.leadOn(q.asker(), to.Session)
}

const howToAnswer = "If the person already said the answer, give it with answer_question. Else pass the same question on with pass_question. If you do neither, Swarm passes it on when your turn ends."

// asks puts a question into words for who has to deal with it.
func (q *questionRow) asks() string {
	from, how := q.Way[0], "It goes on with other work meanwhile."
	if q.Waits {
		how = "It cannot go on without the answer."
	}
	who := "The task"
	if from.Who == wire.ByOrchestrator {
		who = "The thread"
	}
	text := fmt.Sprintf("%s %s, %q, asks something. %s\nThe question %s: %q\n1. %q (it recommends this)\n2. %q",
		who, from.Session, from.Title, how, q.ID, q.Text, q.Choices[0], q.Choices[1])
	if len(q.Files) > 0 {
		text += fmt.Sprintf("\nIt is about these files, in the folder for files on the computer that it was asked on: %q. They stay with the question when you pass it on.", q.Files)
	}
	return text
}

// PassOn gives a question to the next one. from is the session that has it.
func (c *Core) PassOn(ctx context.Context, id, from string) (out wire.Question, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		q, err := t.question(id)
		if err != nil {
			return err
		}
		if err := q.has(from); err != nil {
			return err
		}
		err = t.passOn(&q)
		out = q.Question
		return err
	})
	return out, err
}

// PassAfar is PassOn for the companion of another computer. It can be asked the same again if the answer was lost.
func (c *Core) PassAfar(ctx context.Context, id string, a wire.Afar) (out wire.Question, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if err := t.may(a); err != nil {
			return err
		}
		q, err := t.question(id)
		if err != nil {
			return err
		}
		if err = q.has(a.By); err == nil {
			err = t.passOn(&q)
		} else if q.Status == wire.QuestionOpen && q.had(a.By) {
			err = nil
		}
		out = q.Question
		return err
	})
	return out, err
}

// had says whether a question was with a session.
func (q *questionRow) had(session string) bool {
	return slices.ContainsFunc(q.Way[1:], func(h wire.Hand) bool { return h.Session == session && session != "" })
}

// has refuses who does not have the question now.
func (q *questionRow) has(session string) error {
	if q.Status != wire.QuestionOpen {
		return q.over()
	}
	if session == "" || q.holder().Session != session {
		return refuse("the question %s is not with you now, but with the %s", q.ID, q.With)
	}
	return nil
}

func (q *questionRow) over() error {
	if q.Answer != nil {
		return refuse("this question was answered already, by the %s: %q", q.Answer.By, middle(q.Answer.Text, 300))
	}
	return refuse("this question was taken back")
}

func (t *Tx) passOn(q *questionRow) error {
	to := wire.Hand{Who: wire.ByPerson, At: t.now}
	if h := q.holder(); h.Who == wire.ByOrchestrator {
		s, err := scanSession(t.row(sessionCols+" where id=?", h.Session))
		if err == nil {
			to, err = t.up(s)
		}
		if err != nil {
			return err
		}
	}
	return t.give(q, to)
}

// passAll passes on the questions that fit.
func (t *Tx) passAll(where string, args ...any) error {
	list, err := questionRows(t.conn, "ended=0 and "+where+" order by data->>'created', id", args...)
	for i := range list {
		if err == nil {
			err = t.passOn(&list[i])
		}
	}
	return err
}

// withCompanion is which questions a companion has, of whatever computer.
const withCompanion = "data->>'with'='companion'"

// turnOver passes on what somebody had and neither answered nor passed on when their turn ended. What the companion was not
// told yet stays for its next turn, unless it was stopped.
func (t *Tx) turnOver(s wire.Session) error {
	return t.passAll("holder=? and (news='' or ?)", s.ID, s.Status == wire.Stopped)
}

// Reply answers a question. by is the session that does it, which has to have the question now, or empty for the person, who can
// always answer. Of two answers the first counts.
func (c *Core) Reply(ctx context.Context, id, by string, in wire.NewAnswer) (wire.Question, error) {
	return c.reply(ctx, id, by, in, nil, "")
}

// ReplyAfar is Reply for the companion of another computer.
func (c *Core) ReplyAfar(ctx context.Context, id string, in wire.AfarAnswer) (wire.Question, error) {
	if in.By == "" { // or it would be the person's
		return wire.Question{}, refuse(sayNoSuch)
	}
	return c.reply(ctx, id, in.By, in.Answer, &in.Afar, in.Words)
}

// reply has in said what the person said to the companion of another computer in its turn.
func (c *Core) reply(ctx context.Context, id, by string, in wire.NewAnswer, afar *wire.Afar, said string) (out wire.Question, err error) {
	in.Text = strings.TrimSpace(in.Text)
	if (in.Choice == 0) == (in.Text == "") || in.Choice < 0 || in.Choice > 2 {
		return out, refuse("an answer is the choice 1 or 2, or a text")
	}
	if err := short("the answer", in.Text, mostReply); err != nil {
		return out, err
	}
	if by != "" {
		if err := noSecret(in.Text); err != nil {
			return out, err
		}
	}
	seen := ""
	if by == "" {
		seen = c.desk.Seen() // before it is saved, as in Send
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		if afar != nil {
			if err := t.may(*afar); err != nil {
				return err
			}
		}
		q, err := t.question(id)
		if err != nil {
			return err
		}
		if in.Key != "" && q.answerKey == in.Key {
			out = q.Question
			return nil
		}
		if q.Status != wire.QuestionOpen {
			return q.over()
		}
		a := wire.QuestionAnswer{By: wire.ByPerson, Session: by, Choice: in.Choice, Text: in.Text, At: t.now}
		m := wire.Message{Session: q.asker(), Role: string(provider.User), Answers: q.ID}
		if by != "" {
			if err := t.mayReply(q, by, afar); err != nil {
				return err
			}
			for _, h := range q.Way[1:] {
				if h.Session == by {
					a.By = h.Who
				}
			}
			if a.By == wire.Companion {
				m.Role = wire.Companion
			}
		} else if err := t.rests(&q); err != nil {
			return err
		}
		if q.Run != nil {
			if err := q.declines(in.Choice); err != nil {
				return err
			}
			q.Run.State = wire.RunDeclined
		}
		if in.Choice > 0 {
			a.Text = q.Choices[in.Choice-1]
		}
		// Only who speaks with the person themself answers in a way to be heard.
		m.Text, m.Spoken = a.Text, in.Spoken && by == "" && len(q.Way) == 2 && q.Way[0].Who != wire.ByAgent
		q.Answer, q.answerKey, q.Status, q.Ended, q.news = &a, in.Key, wire.QuestionAnswered, t.now, ""
		if err := t.putQuestion(q); err != nil { // or an offer would be taken back by its own answer
			return err
		}
		if m, err = t.hearAs(m, "", true); err != nil {
			return err
		}
		if m.Role == wire.Companion { // as with all that it writes to a thread: see through.go
			words, err := t.behind(m.Session)
			if afar != nil {
				if words = said; afar.News > 0 {
					words = ""
				}
			}
			if err != nil {
				return err
			}
			if err := t.because(m, words); err != nil {
				return err
			}
		}
		if by == "" && q.Way[0].Who == wire.Companion && seen != "" {
			if _, err := t.exec("update messages set afar=? where session=? and n=?", seen, m.Session, m.N); err != nil {
				return err
			}
		}
		if afar != nil {
			if _, err := t.exec("update messages set afar=? where session=? and n=?", wordOf(*afar), m.Session, m.N); err != nil {
				return err
			}
		} else if by != "" {
			if err := t.leadOn(by, q.asker()); err != nil {
				return err
			}
		}
		a.Message = m.N
		for _, h := range q.Way[1:] {
			if h.Session != "" && h.Session != by {
				if err := t.tellOf(&q, h, newsAnswered); err != nil {
					return err
				}
			}
		}
		err = t.saveQuestion(q)
		q.With = ""
		out = q.Question
		return err
	})
	return out, err
}

// mayReply keeps the limits for what is not the person's answer. Who passed a question on answers it only in a turn in which the
// person spoke to them: they can have answered there.
func (t *Tx) mayReply(q questionRow, by string, afar *wire.Afar) error {
	if err := q.has(by); err != nil {
		if q.With != wire.ByPerson || !q.had(by) {
			return err
		}
		spoke := afar != nil && afar.News == 0
		if afar == nil {
			var said string
			if e := t.row(askedQuery, by, string(provider.User), 0).Scan(&said); e != nil {
				return e
			}
			spoke = said != ""
		}
		if !spoke {
			return err
		}
	}
	th, err := scanSession(t.row(sessionCols+" where id=?", q.Thread))
	if err != nil {
		return err
	}
	if th.halted > 0 {
		return refuse(sayStopped, th.ID)
	}
	id, err := t.companion()
	if err != nil {
		return err
	}
	if by == id || afar != nil {
		n, err := t.saidTo(by, q.asker())
		if afar != nil {
			n, err = t.saidAfar(q.asker(), wordOf(*afar))
		}
		if err != nil {
			return err
		}
		if n >= mostSaid {
			return refuse(sayEnough, q.asker(), n)
		}
	}
	return nil
}

// tellOf lets somebody who had a question know what became of it. That wakes nobody.
func (t *Tx) tellOf(q *questionRow, h wire.Hand, news string) error {
	if h.Who == wire.Companion && q.Thread != h.Session {
		th, err := scanSession(t.row(sessionCols+" where id=?", q.Thread))
		if err != nil || th.Lead == nil || th.Lead.Taken > 0 { // it is not for the companion any more
			return err
		}
		q.news = news
		return t.note(q.Thread, hasQuestion)
	}
	_, err := t.hear(h.Session, update, "", q.became(), false)
	if err == ErrNotFound {
		return nil
	}
	return err
}

func (q *questionRow) became() string {
	from := q.Way[0]
	text := fmt.Sprintf("The question %s of %s, %q, that was with you: %q\n", q.ID, from.Session, from.Title, q.Text)
	if q.Answer == nil {
		return text + "It was taken back, so nobody has to answer it any more."
	}
	return text + fmt.Sprintf("The %s answered it, and the one who asked has the answer already, so do not tell it again:\n%s", q.Answer.By, Quote(middle(q.Answer.Text, mostLast)))
}

// questionNews is what the companion has yet to hear of the questions of a thread. wake says that it has one of them now.
func (t *Tx) questionNews(th sessionRow) (text string, wake bool, err error) {
	list, err := questionRows(t.conn, "thread=? and news<>'' order by data->>'created', id", th.ID)
	if err != nil || len(list) == 0 {
		return "", false, err
	}
	text = fmt.Sprintf("- The thread %s, %q:", th.ID, th.Title)
	how := howToAnswer
	if th.Lead != nil && th.Lead.Afar != "" {
		how += " If you have no such tools, the Swarm that you run in is older than this one: tell the person that it needs a newer Swarm, and what is asked."
	}
	for _, q := range list {
		if q.news == newsAsks {
			text, wake = text+"\n"+q.asks(), true
		} else {
			text += "\n" + q.became()
		}
		q.news = ""
		if err := t.putQuestion(q); err != nil {
			return "", false, err
		}
		t.questions = append(t.questions, q)
	}
	if wake {
		text += "\n" + how
	}
	return text, wake, nil
}

// Withdraw takes a question back for the session that asked it. Without one it is the person, who can put an offer away.
func (c *Core) Withdraw(ctx context.Context, id, from, why string) (out wire.Question, err error) {
	if why, err = line("the reason", why, mostAsk); err == nil {
		err = noSecret(why)
	}
	if err != nil {
		return out, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		q, err := t.question(id)
		if err != nil {
			return err
		}
		if from == "" && !q.Offer {
			return refuse("only the one who asked takes a question back. Answer it in your own words")
		} else if from != "" && from != q.asker() {
			return refuse("the question %s is not yours", q.ID)
		}
		if q.Status == wire.QuestionAnswered {
			return q.over()
		}
		if q.Status == wire.QuestionOpen && q.Run != nil && q.Run.State == wire.RunGoes {
			return refuse("the person runs it right now. How it ends comes to you by itself")
		}
		if q.Status == wire.QuestionOpen {
			err = t.withdraw(&q, why)
		}
		out = q.Question
		return err
	})
	return out, err
}

func (t *Tx) withdraw(q *questionRow, why string) error {
	unheard := q.news == newsAsks
	q.Status, q.With, q.Why, q.Ended, q.news = wire.QuestionWithdrawn, "", why, t.now, ""
	if h := q.holder(); h.Session != "" && !unheard {
		if err := t.tellOf(q, h, newsGone); err != nil {
			return err
		}
	}
	return t.saveQuestion(*q)
}

// withdrawAll takes back the open questions that fit.
func (t *Tx) withdrawAll(why, where string, args ...any) error {
	list, err := questionRows(t.conn, "ended=0 and "+where, args...)
	for i := range list {
		if err == nil {
			err = t.withdraw(&list[i], why)
		}
	}
	return err
}

// questionsOf gives the open questions of one session, without what it offered.
func (t *Tx) questionsOf(asker string) ([]questionRow, error) {
	return questionRows(t.conn, "asker=? and ended=0 and data->>'offer' is null order by data->>'created', id", asker)
}

// awaits says whether an agent that has ended its turn has open questions. Then it has done all that it could without the answers,
// so from now on it waits for them, and its work is not finished.
func (t *Tx) awaits(asker string) (bool, error) {
	list, err := t.questionsOf(asker)
	for _, q := range list {
		if err == nil && !q.Waits {
			q.Waits = true
			err = t.saveQuestion(q)
		}
	}
	return len(list) > 0, err
}

// quits takes back what agents asked that were stopped. They hear it when they go on.
func (t *Tx) quits(where string, args ...any) error {
	list, err := questionRows(t.conn, "ended=0 and "+where, args...)
	for i := range list {
		q := &list[i]
		if err == nil {
			err = t.withdraw(q, "Who asked was stopped")
		}
		if err == nil && !q.Offer {
			_, err = t.hear(q.asker(), update, "", fmt.Sprintf("Your question %q was taken back, because you were stopped. If it still matters when you go on, ask it again.", q.Text), false)
		}
	}
	return err
}

// takeBack is quits for who may not work now, so that no stop of a run sees to it. may can refuse it.
func (c *Core) takeBack(ctx context.Context, may func(*Tx) error, where string, args ...any) error {
	var some bool
	if err := c.r.QueryRowContext(ctx, "select exists(select 1 from questions where ended=0 and "+where+")", args...).Scan(&some); err != nil || !some {
		return err
	}
	return c.write(ctx, nil, func(t *Tx) error {
		if may != nil {
			if err := may(t); err != nil {
				return err
			}
		}
		return t.quits(where, args...)
	})
}

// moves takes the questions of a task along to another chat. Who had them does not hear of the task any more.
func (t *Tx) moves(task wire.Session, to wire.Session) error {
	list, err := t.questionsOf(task.ID)
	if err != nil {
		return err
	}
	for _, q := range list {
		q.Thread, q.Title, q.news = to.ID, to.Title, ""
		if q.With == wire.ByPerson {
			err = t.saveQuestion(q)
		} else {
			err = t.again(&q, task.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// again asks anew whoever is above a session now.
func (t *Tx) again(q *questionRow, below string) error {
	s, err := scanSession(t.row(sessionCols+" where id=?", below))
	if err != nil {
		return err
	}
	to, err := t.up(s)
	if err != nil {
		return err
	}
	return t.give(q, to)
}

// handOver gives what one companion had to the one that has its threads now.
func (t *Tx) handOver() error {
	list, err := questionRows(t.conn, "ended=0 and "+withCompanion+" order by data->>'created', id")
	for i := range list {
		if q := &list[i]; err == nil {
			err = t.again(q, q.Way[len(q.Way)-2].Session)
		}
	}
	return err
}

// passHeld gives the person what the companion has had for too long without being at it.
func (c *Core) passHeld() error {
	const where = withCompanion + " and (news='asks' or holder not in (select id from sessions)) and data->>'$.way[#-1].at'<?"
	before := time.Now().Add(-mostHeld).UnixMilli()
	var some bool
	if err := c.r.QueryRow("select exists(select 1 from questions where ended=0 and "+where+")", before).Scan(&some); err != nil || !some {
		return err
	}
	return c.write(context.Background(), nil, func(t *Tx) error { return t.passAll(where, before) })
}

// tellBeside tells the companion of a question while it works, so that nobody waits for the end of a long turn. It reads that at its
// next step. A turn that news from another computer began is only about that one, so there it waits.
func (t *Tx) tellBeside(s sessionRow) error {
	var at string
	if err := t.row("select coalesce((select afar from messages where session=? and role='update' and afar<>? and n>coalesce((select max(n) from messages where session=?1 and role='user'),0) order by n desc limit 1),'')", s.ID, midTurn).Scan(&at); err != nil || at != "" {
		return err
	}
	if why, err := t.held(s); err != nil || why != "" {
		return err
	}
	list, err := listed(t.conn, "id in (select thread from questions where ended=0 and news='asks' and holder=?)", s.ID)
	if err != nil {
		return err
	}
	for _, th := range list {
		text, _, err := t.questionNews(th)
		if err != nil {
			return err
		}
		m, err := t.hear(s.ID, update, "", newsHead+" while you work:\n\n"+text+newsEnd+". Go on with what you are at, and deal with this beside it. Say nothing about a question that you passed on. If nothing else is left to say, answer with only these words, and nothing before or after them: "+Nothing, true)
		if err != nil {
			return err
		}
		if _, err := t.exec("update messages set afar=? where session=? and n=?", midTurn, s.ID, m.N); err != nil {
			return err
		}
		if _, err := t.exec("delete from tidings where thread=? and what=?", th.ID, hasQuestion); err != nil {
			return err
		}
		if err := t.leadOn(th.ID, s.ID); err != nil {
			return err
		}
	}
	return nil
}

// Mine finds an open question by its ID, or without one the only one there is: that a session asked, or with has that it has now.
func (c *Core) Mine(ctx context.Context, session, id string, has bool) (string, error) {
	if id = strings.TrimSpace(id); id != "" {
		return id, nil
	}
	which := "asker=?"
	if has {
		which = "holder=?"
	}
	ids, err := c.texts("select id from questions where ended=0 and data->>'offer' is null and "+which, session)
	if err == nil && len(ids) != 1 {
		err = refuse("%d questions are open that could be meant: give the ID", len(ids))
	}
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// SaidBefore says whether the person said these words to a session, or the companion wrote them to it, or whether they are in a goal or
// in what is remembered of the person. Only that is an answer that somebody else can give for them.
func (c *Core) SaidBefore(ctx context.Context, session, words string) (bool, error) {
	w := plain(words)
	if w == "" {
		return false, nil
	}
	texts, err := c.texts("select text from messages where session=? and role in ('user','companion') order by n desc limit 2000", session)
	if err != nil {
		return false, err
	}
	notes, err := c.Remembered(ctx)
	if err != nil {
		return false, err
	}
	goals, err := c.goals(ctx, 0, 0)
	if err != nil {
		return false, err
	}
	for _, g := range goals {
		notes = append(notes, g.Want, g.DoneWhen)
	}
	return slices.ContainsFunc(append(texts, notes...), func(s string) bool { return strings.Contains(" "+plain(s)+" ", " "+w+" ") }), nil
}

// dropOffers ends what a session offered, because the conversation went on.
func (t *Tx) dropOffers(session, why string) error {
	return t.withdrawAll(why, "asker=? and data->>'offer'", session)
}

// readQuestions notes the open questions, so that undo can put them back: see own.go.
func (c *Core) readQuestions() error {
	list, err := questionRows(c.r, "ended=0")
	c.open = map[string]questionRow{}
	for _, q := range list {
		c.open[q.ID] = q
	}
	return err
}

// returnQuestions opens again what another program answered, passed on or took back, and removes what it asked.
func (c *Core) returnQuestions(t *Tx) error {
	if _, err := t.exec("delete from questions where ended=0"); err != nil {
		return err
	}
	for _, q := range c.open {
		if _, err := t.exec("delete from questions where id=? or key=?", q.ID, nullable(q.key)); err != nil {
			return err
		}
		if err := t.putQuestion(q); err != nil {
			return err
		}
	}
	return nil
}
