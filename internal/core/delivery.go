package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"swarm/wire"
)

// Delivering puts checked work of a project on a branch of a remote; package deliver does it.
// Here is what is kept of it, one row for each project, so that every phase is known after a
// crash. What it has to say to a chat is saved in the same change as the reason.

// Delivery is what is known of one project.
type Delivery struct {
	wire.Delivery
	Good    string `json:"good,omitempty"`    // checked and good, and not pushed yet
	Settled string `json:"settled,omitempty"` // the newest commit here for which there is nothing more to do
	Seen    string `json:"seen,omitempty"`    // what the remote had that is not here, when a chat heard of it
	Tried   string `json:"tried,omitempty"`   // the commit whose check came to no answer
	Tries   int    `json:"tries,omitempty"`   // how often, or how often in a row the remote was not reached
	Again   int64  `json:"again,omitempty"`   // not before then
	Told    string `json:"told,omitempty"`    // the trouble that the person heard of last
	Unsure  string `json:"unsure,omitempty"`  // why the quick part gave no answer, when the person heard of it last
	// Looked is the commit up to which the quick part looked at all, and Stays has those that it refused and that are
	// in the branch all the same.
	Looked string   `json:"looked,omitempty"`
	Stays  []string `json:"stays,omitempty"`
	Mending

	// Before is how it was when the folder here could no longer be read.
	Before *wire.Delivery `json:"before,omitempty"`
}

// Mending is what is known of commits that are not good, since the last one that was; see
// mend.go in package deliver.
type Mending struct {
	Checked  string         `json:"checked,omitempty"`  // the last commit that was good, as far as a search found out
	First    string         `json:"first,omitempty"`    // the first one after it that was not, as far as a search found out
	Search   *Search        `json:"search,omitempty"`   // for the work that broke it, between these two
	Cause    string         `json:"cause,omitempty"`    // how the last check ended that was not good
	Broke    string         `json:"broke,omitempty"`    // the work that broke it, if that is known
	BrokeBy  string         `json:"broke_by,omitempty"` // its task
	Repair   string         `json:"repair,omitempty"`   // the task that repairs now, or did last
	Repairs  int            `json:"repairs,omitempty"`  // how many began, up to the one in Repair
	Repaired []string       `json:"repaired,omitempty"` // what repairs that did not help put in, the oldest first
	Halted   bool           `json:"halted,omitempty"`   // the person stopped Repair
	GaveUp   string         `json:"gave_up,omitempty"`  // the commit for which nothing more begins
	Undo     *Undo          `json:"undo,omitempty"`     // is being taken out, or was just before Swarm ended
	Back     map[string]int `json:"back,omitempty"`     // how often a task got its work back
}

// Calm is for when a commit is good, or is on the remote. A repair that still works stays the only one.
func (m *Mending) Calm() {
	*m = Mending{Checked: m.Checked, Repair: m.Repair, Back: m.Back}
}

// Search is for the first bad one of several commits. What it found out is in Checked and First.
type Search struct {
	Turn    bool   `json:"turn,omitempty"`    // the newest commit had its check, so the next one is of a commit between
	Tries   int    `json:"tries,omitempty"`   // how often the check of the same one came to no answer
	Again   int64  `json:"again,omitempty"`   // not before then
	Unclear string `json:"unclear,omitempty"` // why it came to no end
}

// Undo is a commit that takes out work.
type Undo struct {
	Commit string `json:"commit"` // it stands on Top
	Top    string `json:"top"`
}

// News is what somebody has to hear. Without a chat that is there it is for the person.
type News struct {
	Task string // whose work it is about; its chat hears it
	Text string // for the chat
	// For the person, if no chat hears it, or with Both anyway.
	Title, Short string
	Both         bool
}

func (t *Tx) delivery(project string) (d Delivery, err error) {
	var body string
	err = t.row("select coalesce((select body from deliveries where project=?),'')", project).Scan(&body)
	if err == nil && body != "" {
		err = json.Unmarshal([]byte(body), &d)
	}
	d.Project = project
	return d, err
}

func (t *Tx) putDelivery(d Delivery) error {
	body, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = t.exec("insert into deliveries values(?,?) on conflict(project) do update set body=excluded.body", d.Project, string(body))
	return err
}

func (t *Tx) dropDelivery(project string) error {
	t.deliver = true
	_, err := t.exec("delete from deliveries where project=?", project)
	return err
}

// Deliveries lists those that were ever set up.
func (c *Core) Deliveries(ctx context.Context) ([]Delivery, error) {
	return readCards[Delivery](c.r.QueryContext(ctx, "select body from deliveries order by project"))
}

// Delivery is the one of a project, also if it was never set up.
func (c *Core) Delivery(ctx context.Context, project string) (Delivery, error) {
	all, err := c.Deliveries(ctx)
	if i := slices.IndexFunc(all, func(d Delivery) bool { return d.Project == project }); i >= 0 {
		return all[i], err
	}
	return Delivery{Delivery: wire.Delivery{Project: project, State: wire.DeliverOff}}, err
}

// ErrChanged is for who works for a setting that is not there any more.
var ErrChanged = errors.New("the setting was changed")

// SetDelivery is what the person wants for a project.
func (c *Core) SetDelivery(ctx context.Context, project string, set func(*Delivery) error) (d Delivery, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		all, err := t.projects()
		if err != nil {
			return err
		}
		if _, err := FindProject(all, project); err != nil { // it was removed just now
			return err
		}
		if d, err = t.delivery(project); err != nil {
			return err
		}
		was := d
		if err := set(&d); err != nil {
			return err
		}
		if err := noSecret(d.Check, d.Quick, d.Remote, d.Branch, d.Key, d.Folder, d.From); err != nil {
			return err
		}
		if d.DeliverySetting != was.DeliverySetting {
			d.Good, d.State = "", wire.DeliverWaits
			if d.Remote != was.Remote || d.Branch != was.Branch {
				d.Done, d.DoneAt = "", 0
			}
		}
		// Who sets it again without a change only wants it to go on.
		d.Settled, d.Seen, d.Tried, d.Told, d.Unsure, d.GaveUp, d.Before, d.Search = "", "", "", "", "", "", nil, nil
		if d.Quick != was.Quick || d.Folder != was.Folder || d.From != was.From || d.Remote != was.Remote || d.Branch != was.Branch {
			d.Looked, d.Stays = "", nil
		}
		if d.Check != was.Check || d.Folder != was.Folder || d.From != was.From { // what was good says nothing now
			d.Mending = Mending{Repair: d.Repair, Undo: d.Undo, Back: d.Back}
		}
		if err := t.anew(&d); err != nil {
			return err
		}
		d.Failed, d.Tries, d.Again = 0, 0, 0
		if !d.On {
			d.State = wire.DeliverOff
		} else if d.State != wire.DeliverChecks && d.State != wire.DeliverPushes {
			d.State = wire.DeliverWaits
		}
		if d.State == wire.DeliverOff || d.State == wire.DeliverWaits {
			d.Commit, d.Why, d.Said, d.Since = "", "", "", t.now
		}
		t.deliver = true
		return t.putDelivery(d)
	})
	return d, err
}

// NoteDelivery saves how the delivering for a setting goes, and tells who has to know. It
// saves nothing if the person changed the setting meanwhile.
func (c *Core) NoteDelivery(ctx context.Context, project string, set wire.DeliverySetting, note func(*Delivery) *News) (d Delivery, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		if d, err = t.delivery(project); err != nil {
			return err
		}
		if d.DeliverySetting != set {
			return ErrChanged
		}
		state, commit := d.State, d.Commit
		news := note(&d)
		if d.State != state || d.Commit != commit {
			d.Since = t.now
		}
		if news != nil {
			chat, err := t.hears(*news)
			if err != nil {
				return err
			}
			if news.Title != "" && (chat == "" || news.Both) {
				t.tellings = append(t.tellings, telling{news.Title, withoutSecrets(news.Short)})
			}
		}
		d.Said, d.Why = withoutSecrets(d.Said), withoutSecrets(d.Why)
		return t.putDelivery(d)
	})
	return d, err
}

// rules are the deliveries whose check has a quick part for the branch that the work of a session goes into.
func (c *Core) rules(ctx context.Context, s sessionRow) (list []Delivery, err error) {
	all, err := c.Deliveries(ctx)
	for _, d := range all {
		if d.On && d.Quick != "" && d.Folder == s.Repo && d.From == s.Into {
			list = append(list, d)
		}
	}
	return list, err
}

// Unsure tells the person once that the quick part of a check gives no answer: nothing waits for that, so nobody
// would see it.
func (c *Core) Unsure(ctx context.Context, d Delivery, why string) error {
	if d.Unsure == why {
		return nil
	}
	_, err := c.NoteDelivery(ctx, d.Project, d.DeliverySetting, func(d *Delivery) *News {
		if d.Unsure == why {
			return nil
		}
		d.Unsure = why
		return &News{Title: "The quick part of a check gave no answer", Short: "For " + d.From + " in " + d.Folder + ": " + why + ". Work goes in without it, and the whole check decides."}
	})
	return err
}

// hears gives news to the chat of a task, if there is one.
func (t *Tx) hears(n News) (chat string, err error) {
	if n.Task == "" {
		return "", nil
	}
	s, err := scanSession(t.row(sessionCols+" where id=?", n.Task))
	if err == ErrNotFound || err == nil && s.Chat == "" {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if _, err = t.hear(s.Chat, update, "", withoutSecrets(n.Text), true); err == ErrNotFound {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return s.Chat, t.leadOn(s.ID, s.Chat)
}

// Arrived names the tasks whose work these commits are.
func (c *Core) Arrived(ctx context.Context, commits []string) (map[string]wire.Session, error) {
	if len(commits) == 0 {
		return nil, nil
	}
	list, args := strings.Repeat(",?", len(commits))[1:], make([]any, len(commits))
	for i, id := range commits {
		args[i] = id
	}
	rows, err := c.r.QueryContext(ctx, fmt.Sprintf("%s where merged in (%s)", sessionCols, list), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[string]wire.Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		found[s.Merged] = s.Session
	}
	return found, rows.Err()
}
