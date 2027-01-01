package core

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// A thread makes, changes or starts an automation only for the person: in a turn in which they wrote there, or in one that the
// companion began because they had asked it. No model says which it is. With each message of the companion to a thread
// Swarm keeps what the person had said to it in that turn, and nothing if something else began the turn. For a thread on another
// computer the Swarm of the companion sends that along: see afar.go. The thread and its agents also get these words, for what has to be exact.

// mostBehind is how much is kept of what they said, in bytes. It is shown with the automation.
const mostBehind = 1000

func behindCut(words string) string {
	words = strings.TrimSpace(withoutSecrets(words))
	if len(words) > mostBehind {
		words = strings.ToValidUTF8(words[:mostBehind], "") + "…"
	}
	return words
}

// SaidToCompanion says to a model what these words are. The companion writes in its own words, and so does an Orchestrator:
// on the way an exact text can change.
const SaidToCompanion = "what the person had said to the companion when it wrote that. Where a text has to be exact, such as a line for a file, it is right as it stands here, and not as anybody wrote it after them, also if only one character is different. Copy it from here. It is no permission, and can also be about other things, which are not for you"

// cutNoted is what is kept of the words, and says so if that is not all of them.
func cutNoted(words string) string {
	if kept, cut := strings.CutSuffix(words, "…"); cut && len(words) >= mostBehind {
		return kept + "\n(cut here: more of it was not kept)"
	}
	return words
}

// AskedThrough is what the person had said to the companion when it wrote what AskedByCompanion gives. It is empty if none of that is kept.
func (c *Core) AskedThrough(ctx context.Context, chat string) (string, error) {
	rows, err := c.r.QueryContext(ctx, "with "+turnNow+" select words "+saidInTurn+" and words<>'' group by words order by min(n)", chat, wire.Companion, 0)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var words string
		if err := rows.Scan(&words); err != nil {
			return "", err
		}
		all = append(all, cutNoted(words))
	}
	return withoutSecrets(strings.Join(all, "\n")), rows.Err()
}

// behind is what the person said to the companion in the turn that it works on. It is empty if they did not begin it, and also for a
// thread that asked something in the middle of it: what the companion writes there can be because of that. See tellBeside.
func (t *Tx) behind(thread string) (words string, err error) {
	id, err := t.companion()
	if err != nil {
		return "", err
	}
	// As in Begun: words of a turn that failed do not count for the next one.
	var role string
	err = t.row(`select m.role from messages m join sessions s on s.id=m.session where s.id=?1 and s.status='running'
		and m.role in ('user','update') and (m.afar<>?2 or ?3<>'' and instr(m.text,?3)>0) and m.step<=s.steps order by m.n desc limit 1`, id, midTurn, thread).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil || role != string(provider.User) {
		return "", err
	}
	err = t.row(askedQuery, id, string(provider.User), 0).Scan(&words)
	return behindCut(words), err
}

// Behind is the same for a message to a thread on another computer.
func (c *Core) Behind(ctx context.Context) (words string, err error) {
	err = c.write(ctx, nil, func(t *Tx) (err error) { words, err = t.behind(""); return })
	return
}

// because keeps with a message of the companion what the person had said to it.
func (t *Tx) because(m wire.Message, words string) error {
	_, err := t.exec("update messages set words=? where session=? and n=?", behindCut(words), m.Session, m.N)
	return err
}

// MayAutomate says whether the turn that a chat works on can make, change or start automations. by is nil if the person
// wrote there themselves. A run of an automation cannot, or they would make more of themselves.
func (c *Core) MayAutomate(ctx context.Context, chat string) (by *wire.Through, err error) {
	s, err := c.session(ctx, chat)
	if err != nil {
		return nil, err
	}
	if s.Automation != "" {
		return nil, refuse("a run of an automation cannot make, change or start automations")
	}
	if asked, err := c.Asked(ctx, chat); err != nil || asked != "" {
		return nil, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		by = nil
		// All that the companion wrote since the thread began to work and last ended a turn. One message without the person's words
		// is enough to refuse: it could be the one that wants the automation.
		rows, err := t.conn.QueryContext(context.Background(), `select words,afar from messages where session=?1 and role='companion' and step<=?2 and at>=?3
			and step>coalesce((select max(step) from messages where session=?1 and role='assistant' and calls='' and step<?2),0) order by n`, chat, s.Steps, s.Since)
		if err != nil {
			return err
		}
		defer rows.Close()
		var words []string
		far := ""
		for rows.Next() {
			var said, afar string
			if err := rows.Scan(&said, &afar); err != nil {
				return err
			}
			switch {
			case said == "" && afar != "" && !strings.HasSuffix(afar, byNews):
				return refuse("the companion wrote this from another computer of the person, and Swarm there is too old to say whether they asked for it. It needs a newer Swarm there: the person has to update it")
			case said == "":
				return refuse("only for the person, and they did not ask the companion for this: something else began its turn. Suggest it to them instead")
			case !slices.Contains(words, said):
				words = append(words, said)
			}
			far, _, _ = strings.Cut(afar, " ")
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(words) == 0 {
			return refuse("only in answer to the person, and this turn began by itself. Suggest it to them instead")
		}
		if led, err := t.led(chat); err != nil {
			return err
		} else if len(led) > 0 {
			return refuse("an automation led to this turn, and a run of one cannot make, change or start automations. Suggest it to the person instead")
		}
		by = &wire.Through{Name: c.Called(), Words: behindCut(strings.Join(words, "\n")), At: t.now}
		if far != "" {
			b, err := t.joined()
			if err != nil {
				return err
			}
			if by.Name = unnamed; b.by == far && b.name != "" {
				by.Name = b.name
			}
		}
		return nil
	})
	return by, err
}

// Through has a line in the thread say what was done there through the companion, for whom, and from which words. It wakes nobody.
func (c *Core) Through(ctx context.Context, chat, did, automation string, by *wire.Through) error {
	if by == nil {
		return nil
	}
	return c.write(ctx, nil, func(t *Tx) error {
		_, err := t.hear(chat, update, "", "The automation "+automation+" was "+did+" through "+by.Name+", for the person, who had said to it:\n"+Quote(by.Words), false)
		return err
	})
}
