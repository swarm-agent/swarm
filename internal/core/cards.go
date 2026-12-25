package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"swarm/wire"
)

// Cards are the projects and environments. There are few of them, so each is one
// row with its JSON, and a list is always read whole.

func refuse(f string, a ...any) error { return Refused{fmt.Errorf(f, a...)} }

// Refuse is for what the person has to give in another way.
func Refuse(f string, a ...any) error { return refuse(f, a...) }

const (
	projects     = "project"
	environments = "environment"
)

func readCards[T any](rows *sql.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		var text string
		var v T
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

const cardsQuery = "select data from cards where kind=? order by name collate nocase"

func (c *Core) Projects(ctx context.Context) ([]wire.Project, error) {
	return readCards[wire.Project](c.r.QueryContext(ctx, cardsQuery, projects))
}

func (c *Core) Environments(ctx context.Context) ([]wire.Environment, error) {
	return readCards[wire.Environment](c.r.QueryContext(ctx, cardsQuery, environments))
}

func (t *Tx) projects() ([]wire.Project, error) {
	return readCards[wire.Project](t.conn.QueryContext(context.Background(), cardsQuery, projects))
}

func (t *Tx) environments() ([]wire.Environment, error) {
	return readCards[wire.Environment](t.conn.QueryContext(context.Background(), cardsQuery, environments))
}

func (t *Tx) putCard(kind, id, name string, v any, e wire.Event) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := t.exec("insert into cards values(?,?,?,?) on conflict(id) do update set name=excluded.name,data=excluded.data", id, kind, name, string(b)); err != nil {
		return err
	}
	return t.event(e)
}

func (t *Tx) dropCard(kind, id string) error {
	if _, err := t.exec("delete from cards where id=?", id); err != nil {
		return err
	}
	return t.event(wire.Event{Gone: &wire.Gone{Kind: kind, ID: id}})
}

// FindProject finds a project by its ID, its name or a nickname.
func FindProject(list []wire.Project, ref string) (wire.Project, error) {
	ref = strings.TrimSpace(ref)
	for _, p := range list {
		if p.ID == ref || strings.EqualFold(p.Name, ref) || holds(p.Nicknames, ref) {
			return p, nil
		}
	}
	return wire.Project{}, missing(projects, ref, list, func(p wire.Project) string { return p.Name })
}

// FindEnvironment finds an environment by its ID or its name.
func FindEnvironment(list []wire.Environment, ref string) (wire.Environment, error) {
	ref = strings.TrimSpace(ref)
	for _, e := range list {
		if e.ID == ref || strings.EqualFold(e.Name, ref) {
			return e, nil
		}
	}
	return wire.Environment{}, missing(environments, ref, list, func(e wire.Environment) string { return e.Name })
}

type notThere struct{ error }

func (notThere) Is(target error) bool { return target == ErrNotFound }

func missing[T any](kind, ref string, list []T, name func(T) string) error {
	var names []string
	for _, v := range list {
		names = append(names, name(v))
	}
	there := "there is none yet"
	if len(names) > 0 {
		there = "there are: " + strings.Join(names, ", ")
	}
	return notThere{fmt.Errorf("there is no %s called %q; %s", kind, ref, there)}
}

func holds(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
}

// Limits keep a card a card: the Orchestrator reads all of them all the time.
const (
	mostName  = 60
	mostAbout = 400
	mostNote  = 600
	mostList  = 40
	mostSetup = 8000
)

func short(what, s string, most int) error {
	if len(s) > most {
		return refuse("%s is too long: %d bytes, and %d is the most", what, len(s), most)
	}
	return nil
}

func line(what, s string, most int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	return s, short(what, s, most)
}

// secret finds what is surely a key. Cards are sent to models and shown.
var secret = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY|\b(sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,}|xox[abprs]-[A-Za-z0-9-]{10,}|sk_live_[A-Za-z0-9]{10,}|glpat-[A-Za-z0-9_-]{16,})`)

// login finds an address with a password in it.
var login = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/:@]*:([^\s/@]+)@(\[[^\]\s]*\]|[^\s/:?#]*)`)

// harmless says whether a login opens nothing: a stand-in for a password, or one for
// a program on the same computer or in the same test setup.
func harmless(password, host string) bool {
	return strings.ContainsAny(password, "$<{*") || !strings.ContainsAny(host, ".:") || host == "127.0.0.1" || host == "[::1]"
}

func noSecret(texts ...string) error {
	for _, s := range texts {
		if withoutSecrets(s) != s {
			return refuse("this holds a key or a password. Swarm has no safe place for those yet, and agents and models read this")
		}
	}
	return nil
}

func withoutSecrets(s string) string {
	const gone = "(a key, left out)"
	s = secret.ReplaceAllString(s, gone)
	return login.ReplaceAllStringFunc(s, func(l string) string {
		if m := login.FindStringSubmatch(l); harmless(m[1], m[2]) {
			return l
		}
		return gone
	})
}

// add puts new things into a list and take removes some. Taking what is not there
// is an error, or a typing mistake would look like success.
func add(what string, list, more []string, most int) ([]string, error) {
	for _, s := range more {
		s, err := line(what, s, most)
		if err != nil {
			return nil, err
		}
		if s != "" && !holds(list, s) {
			list = append(slices.Clone(list), s)
		}
	}
	if len(list) > mostList {
		return nil, refuse("there would be %d entries for %s, and %d is the most", len(list), what, mostList)
	}
	return list, nil
}

func take(what string, list, less []string) ([]string, error) {
	for _, s := range less {
		s = strings.Join(strings.Fields(s), " ")
		i := slices.IndexFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
		if i < 0 {
			return nil, refuse("%s has no %q; it has: %s", what, s, strings.Join(list, "; "))
		}
		list = slices.Delete(slices.Clone(list), i, i+1)
	}
	return list, nil
}

// takeFolders is take for names in which every letter and space counts.
func takeFolders(list, less []string) ([]string, error) {
	for _, s := range less {
		i := slices.Index(list, s)
		if i < 0 {
			return nil, refuse("it has no folder %q; it has: %s", s, strings.Join(list, "; "))
		}
		list = slices.Delete(slices.Clone(list), i, i+1)
	}
	return list, nil
}

// checkProject says whether a card can be saved among the others, and tidies it.
func checkProject(p wire.Project, all []wire.Project) (wire.Project, error) {
	var err error
	if p.Name, err = line("the name", p.Name, mostName); err != nil {
		return p, err
	}
	if p.About, err = line("the sentence about it", p.About, mostAbout); err != nil {
		return p, err
	}
	if p.Into, err = line("the branch", p.Into, 200); err != nil {
		return p, err
	}
	if p.Name == "" {
		return p, refuse("a project needs a name")
	}
	if len(p.Folders) == 0 {
		return p, refuse("a project needs at least one folder")
	}
	if err := noSecret(slices.Concat([]string{p.Name, p.About}, p.Nicknames, p.Notes)...); err != nil {
		return p, err
	}
	p.Nicknames = slices.DeleteFunc(slices.Clone(p.Nicknames), func(n string) bool { return strings.EqualFold(n, p.Name) })
	for _, o := range all {
		if o.ID == p.ID {
			continue
		}
		for _, n := range append([]string{p.Name}, p.Nicknames...) {
			if strings.EqualFold(o.Name, n) || holds(o.Nicknames, n) {
				return p, refuse("the project %s is already called %q", o.Name, n)
			}
		}
	}
	return p, nil
}

func (t *Tx) saveProject(p wire.Project) (wire.Project, error) {
	all, err := t.projects()
	if err != nil {
		return p, err
	}
	if p, err = checkProject(p, all); err != nil {
		return p, err
	}
	p.Updated = t.now
	return p, t.putCard(projects, p.ID, p.Name, p, wire.Event{Project: &p})
}

// checkFolders gives the top folders of repositories. Each has to have the branch
// into, if there is one.
func (c *Core) checkFolders(ctx context.Context, list []string, into string) ([]string, error) {
	var tops []string
	for _, f := range list {
		top, _, _, err := c.workshop.Check(ctx, f, into)
		if err != nil {
			return nil, Refused{err}
		}
		if !slices.Contains(tops, top) {
			tops = append(tops, top)
		}
	}
	return tops, nil
}

func newProject(p wire.Project) (q wire.Project, err error) {
	q = wire.Project{Name: p.Name, About: p.About, Folders: p.Folders, Into: p.Into, ByHand: p.ByHand}
	if q.Nicknames, err = add("nicknames", nil, p.Nicknames, mostName); err == nil {
		q.Notes, err = add("notes", nil, p.Notes, mostNote)
	}
	return q, err
}

// CanCreateProject says what is wrong with a card before its folders are made.
func (c *Core) CanCreateProject(ctx context.Context, p wire.Project) error {
	all, err := c.Projects(ctx)
	if err != nil {
		return err
	}
	if p, err = newProject(p); err == nil {
		_, err = checkProject(p, all)
	}
	return err
}

// CreateProject makes a card. Its ID and times are set here.
func (c *Core) CreateProject(ctx context.Context, p wire.Project) (wire.Project, error) {
	folders, err := c.checkFolders(ctx, p.Folders, strings.TrimSpace(p.Into))
	if err != nil {
		return p, err
	}
	q, err := newProject(p)
	if err != nil {
		return p, err
	}
	err = c.write(ctx, nil, func(t *Tx) (err error) {
		q.ID, q.Folders, q.Created = newID("p"), folders, t.now
		p, err = t.saveProject(q)
		return err
	})
	return p, err
}

// UpdateProject changes a card. All of the change is done, or none.
func (c *Core) UpdateProject(ctx context.Context, ref string, ch wire.ProjectChange) (p wire.Project, err error) {
	all, err := c.Projects(ctx)
	if err != nil {
		return p, err
	}
	now, err := FindProject(all, ref)
	if err != nil {
		return p, err
	}
	set(&now.Into, ch.Into)
	into := strings.TrimSpace(now.Into)
	more, err := c.checkFolders(ctx, ch.AddFolders, into)
	if err == nil && ch.Into != nil && into != "" { // every repository needs that branch
		_, err = c.checkFolders(ctx, slices.DeleteFunc(slices.Clone(now.Folders), func(f string) bool { return slices.Contains(ch.RemoveFolders, f) }), into)
	}
	if err != nil {
		return p, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		all, err := t.projects()
		if err != nil {
			return err
		}
		if p, err = FindProject(all, ref); err != nil {
			return err
		}
		set(&p.Name, ch.Name)
		set(&p.About, ch.About)
		set(&p.Into, ch.Into)
		set(&p.ByHand, ch.ByHand)
		if p.Nicknames, err = take("nicknames", p.Nicknames, ch.RemoveNicknames); err == nil {
			p.Nicknames, err = add("nicknames", p.Nicknames, ch.AddNicknames, mostName)
		}
		if err == nil {
			p.Notes, err = take("notes", p.Notes, ch.RemoveNotes)
		}
		if err == nil {
			p.Notes, err = add("notes", p.Notes, ch.AddNotes, mostNote)
		}
		if err == nil {
			p.Folders, err = takeFolders(p.Folders, ch.RemoveFolders)
		}
		if err != nil {
			return err
		}
		for _, f := range more {
			if !slices.Contains(p.Folders, f) {
				p.Folders = append(slices.Clone(p.Folders), f)
			}
		}
		p, err = t.saveProject(p)
		return err
	})
	return p, err
}

func set[T any](to *T, v *T) {
	if v != nil {
		*to = *v
	}
}

// DeleteProject removes a card and nothing else. It gives the card as it was, and
// the environments that belonged to the project: they stay, without it.
func (c *Core) DeleteProject(ctx context.Context, ref string) (p wire.Project, had []wire.Environment, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		had = nil
		all, err := t.projects()
		if err != nil {
			return err
		}
		if p, err = FindProject(all, ref); err != nil {
			return err
		}
		envs, err := t.environments()
		if err != nil {
			return err
		}
		for _, e := range envs {
			if i := slices.Index(e.Projects, p.ID); i >= 0 {
				had = append(had, e)
				e.Projects = slices.Delete(slices.Clone(e.Projects), i, i+1)
				if err := t.putCard(environments, e.ID, e.Name, e, wire.Event{Environment: &e}); err != nil {
					return err
				}
			}
		}
		autos, err := automations(t.conn.QueryContext(context.Background(), "select body from automations"))
		if err != nil {
			return err
		}
		for _, a := range autos {
			if (a.Project == p.ID || a.After == p.ID) && lives(a) {
				a.Paused, a.Why = true, "Its project was removed."
				if err := t.put(a); err != nil {
					return err
				}
			}
		}
		if err := t.dropDelivery(p.ID); err != nil {
			return err
		}
		return t.dropCard(projects, p.ID)
	})
	return p, had, err
}

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// reserved are variables that Swarm sets itself, or that could lead a command elsewhere.
var reserved = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TERM", "TMPDIR", "SWARM_BASE", "SWARM_COMMANDS", "SWARM_COMMAND", "LD_PRELOAD"}

func (t *Tx) saveEnvironment(e wire.Environment) (wire.Environment, error) {
	var err error
	if e.Name, err = line("the name", e.Name, mostName); err != nil {
		return e, err
	}
	if e.About, err = line("the sentence about it", e.About, mostAbout); err != nil {
		return e, err
	}
	if e.Server, err = line("the server", e.Server, 200); err != nil {
		return e, err
	}
	e.Setup, e.Check = strings.TrimSpace(e.Setup), strings.TrimSpace(e.Check)
	if e.Name == "" {
		return e, refuse("an environment needs a name")
	}
	if err := errors.Join(short("the setup", e.Setup, mostSetup), short("the check", e.Check, mostSetup)); err != nil {
		return e, Refused{err}
	}
	if len(e.Variables) > mostList {
		return e, refuse("there would be %d variables, and %d is the most", len(e.Variables), mostList)
	}
	texts := []string{e.Name, e.About, e.Setup, e.Check, e.Server}
	for k, v := range e.Variables {
		if !variable.MatchString(k) || slices.Contains(reserved, strings.ToUpper(k)) || strings.HasPrefix(k, "GIT_") {
			return e, refuse("the variable %q cannot be set", k)
		}
		if err := short("the variable "+k, v, 2000); err != nil {
			return e, err
		}
		if strings.ContainsRune(v, 0) {
			return e, refuse("the variable %s holds a zero byte", k)
		}
		texts = append(texts, v)
	}
	if err := noSecret(texts...); err != nil {
		return e, err
	}
	all, err := t.environments()
	if err != nil {
		return e, err
	}
	for _, o := range all {
		if o.ID != e.ID && strings.EqualFold(o.Name, e.Name) {
			return e, refuse("there is already an environment called %q", o.Name)
		}
	}
	e.Updated = t.now
	return e, t.putCard(environments, e.ID, e.Name, e, wire.Event{Environment: &e})
}

func (t *Tx) link(e *wire.Environment, more, less []string) error {
	if len(more)+len(less) == 0 {
		return nil
	}
	all, err := t.projects()
	if err != nil {
		return err
	}
	e.Projects = slices.Clone(e.Projects)
	for _, ref := range less {
		p, err := FindProject(all, ref)
		if err != nil {
			return err
		}
		i := slices.Index(e.Projects, p.ID)
		if i < 0 {
			return refuse("the environment %s does not belong to the project %s", e.Name, p.Name)
		}
		e.Projects = slices.Delete(e.Projects, i, i+1)
	}
	for _, ref := range more {
		p, err := FindProject(all, ref)
		if err != nil {
			return err
		}
		if !slices.Contains(e.Projects, p.ID) {
			e.Projects = append(e.Projects, p.ID)
		}
	}
	return nil
}

// CreateEnvironment makes an environment. Its projects can be given by name.
func (c *Core) CreateEnvironment(ctx context.Context, e wire.Environment) (wire.Environment, error) {
	err := c.write(ctx, nil, func(t *Tx) (err error) {
		n := e
		n.ID, n.Projects, n.Created = newID("e"), []string{}, t.now
		if err := t.link(&n, e.Projects, nil); err != nil {
			return err
		}
		if n, err = t.saveEnvironment(n); err == nil {
			e = n
		}
		return err
	})
	return e, err
}

// UpdateEnvironment changes an environment. All of the change is done, or none.
// Tasks that already have it keep what they were made with.
func (c *Core) UpdateEnvironment(ctx context.Context, ref string, ch wire.EnvironmentChange) (e wire.Environment, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		all, err := t.environments()
		if err != nil {
			return err
		}
		if e, err = FindEnvironment(all, ref); err != nil {
			return err
		}
		set(&e.Name, ch.Name)
		set(&e.About, ch.About)
		set(&e.Setup, ch.Setup)
		set(&e.Check, ch.Check)
		set(&e.Server, ch.Server)
		if err := t.link(&e, ch.AddProjects, ch.RemoveProjects); err != nil {
			return err
		}
		e.Variables = maps.Clone(e.Variables)
		if e.Variables == nil {
			e.Variables = map[string]string{}
		}
		for _, k := range ch.RemoveVariables {
			if _, ok := e.Variables[k]; !ok {
				return refuse("there is no variable %q; there are: %s", k, strings.Join(slices.Sorted(maps.Keys(e.Variables)), ", "))
			}
			delete(e.Variables, k)
		}
		maps.Copy(e.Variables, ch.SetVariables)
		e, err = t.saveEnvironment(e)
		return err
	})
	return e, err
}

// DeleteEnvironment removes an environment and gives it as it was.
func (c *Core) DeleteEnvironment(ctx context.Context, ref string) (e wire.Environment, err error) {
	err = c.write(ctx, nil, func(t *Tx) error {
		all, err := t.environments()
		if err != nil {
			return err
		}
		if e, err = FindEnvironment(all, ref); err != nil {
			return err
		}
		return t.dropCard(environments, e.ID)
	})
	return e, err
}

// remembered is the setting with what the person wants every chat to know.
const remembered = "remembered"

func (c *Core) Remembered(ctx context.Context) (list []string, err error) {
	all, err := c.Settings(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if s.Key == remembered {
			err = json.Unmarshal(s.Value, &list)
		}
	}
	return list, err
}

// Remember changes what every chat knows about the person, and gives all of it.
func (c *Core) Remember(ctx context.Context, more, less []string) (list []string, err error) {
	if err := noSecret(more...); err != nil {
		return nil, err
	}
	err = c.write(ctx, nil, func(t *Tx) error {
		list = nil
		var value string
		switch err := t.row("select coalesce((select value from settings where key=?),'[]')", remembered).Scan(&value); {
		case err != nil:
			return err
		default:
			if err := json.Unmarshal([]byte(value), &list); err != nil {
				return err
			}
		}
		if list, err = take("the memory", list, less); err != nil {
			return err
		}
		if list, err = add("the memory", list, more, mostNote); err != nil {
			return err
		}
		b, err := json.Marshal(append([]string{}, list...))
		if err != nil {
			return err
		}
		return t.setting(wire.Setting{Key: remembered, Value: b})
	})
	return list, err
}
