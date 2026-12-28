package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	mostAsk    = 300 // bytes
	mostChoice = 120
	mostReply  = 10_000
	mostOpen   = 3 // questions of one session
)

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
		on conflict(id) do update set answer_key=excluded.answer_key,holder=excluded.holder,news=excluded.news,ended=excluded.ended,data=excluded.data`,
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
	if why, err := t.beyond(c.Model, "orchestrator"); err != nil || why != "" {
		return person, err
	}
	return wire.Hand{Who: wire.Companion, Session: id, Title: c.Title, At: t.now}, nil
}

// Ask asks something for a session, or offers what to do next.
func (c *Core) Ask(ctx context.Context, in wire.NewQuestion) (out wire.Question, err error) {
	if in.Text, err = line("the question", in.Text, mostAsk); err != nil {
		return out, err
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
	err = c.write(ctx, nil, func(t *Tx) error {
		if in.Key != "" {
			if old, err := questionRows(t.conn, "key=?", in.Key); err != nil || len(old) > 0 {
				if err == nil {
					out = old[0].Question
				}
				return err
			}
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
		if in.Offer {
			if !talks(s.Kind) || next.Who != wire.ByPerson {
				return refuse("only who speaks with the person offers what to do next. Say it at the end of your answer")
			}
			if err := t.dropOffers(s.ID, "There is a newer one"); err != nil {
				return err
			}
		} else {
			open, err := questionRows(t.conn, "asker=? and ended=0 and data->>'offer' is null", s.ID)
			if err != nil {
				return err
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
		q := questionRow{Question: wire.Question{ID: newID("q"), Thread: thread.ID, Title: thread.Title, Place: c.place, Text: in.Text, Choices: choices, Waits: in.Waits, Offer: in.Offer,
			Way: []wire.Hand{{Who: who, Session: s.ID, Title: s.Title, At: t.now}}, Status: wire.QuestionOpen, Created: t.now}, key: in.Key}
		if err := t.give(&q, next); err != nil {
			return err
		}
		out = q.Question
		return nil
	})
	return out, err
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
			t.tellings = append(t.tellings, telling{cmp.Or(q.Title, "Swarm") + " asks", q.Text})
		}
		return nil
	case q.news != "":
		return t.note(q.Thread, hasQuestion)
	}
	if _, err := t.hear(to.Session, update, "", q.asks(), true); err != nil {
		return err
	}
	return t.leadOn(q.asker(), to.Session)
}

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
	return fmt.Sprintf("%s %s, %q, asks something. %s\nThe question %s: %q\n1. %q (it recommends this)\n2. %q\nAnswer it only with what the person already said. Else pass the same question on. If you do neither, Swarm passes it on when your turn ends.",
		who, from.Session, from.Title, how, q.ID, q.Text, q.Choices[0], q.Choices[1])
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
func (c *Core) Reply(ctx context.Context, id, by string, in wire.NewAnswer) (out wire.Question, err error) {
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
			if err := errors.Join(q.has(by), t.mayReply(q)); err != nil {
				return err
			}
			if a.By = q.holder().Who; a.By == wire.Companion {
				m.Role = wire.Companion
			}
		} else if q.Way[0].Who == wire.Companion {
			if b, err := t.joined(); err != nil {
				return err
			} else if b.by != "" {
				return refuse(sayRests)
			}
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
			words, err := t.behind()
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
		if by != "" {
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

// mayReply keeps the limits for what is not the person's answer.
func (t *Tx) mayReply(q questionRow) error {
	th, err := scanSession(t.row(sessionCols+" where id=?", q.Thread))
	if err != nil {
		return err
	}
	if th.halted > 0 {
		return refuse(sayStopped, th.ID)
	}
	if h := q.holder(); h.Who == wire.Companion {
		n, err := t.saidTo(h.Session, q.asker())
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
