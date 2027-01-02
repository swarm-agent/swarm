// Package core keeps every chat, step and setting, runs the agents, and tells
// every client what changed.
package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	_ "github.com/ncruces/go-sqlite3/driver"
)

// Each entry moves the database one version up. Never change one that shipped.
var schema = []string{`
create table sessions(
	id text primary key,
	key text unique,                      -- given by the client, so a retry makes no second session
	title text not null,
	model text not null,
	effort text not null default '',
	status text not null,
	error text not null default '',
	messages integer not null default 0,  -- number of the newest message
	steps integer not null default 0,     -- finished steps
	try integer not null default 1,       -- try of the step after those
	created integer not null,
	updated integer not null
) without rowid;
create index sessions_updated on sessions(updated desc, id);
create index sessions_running on sessions(id) where status = 'running';

create table messages(
	id integer primary key,
	session text not null,
	n integer not null,
	step integer not null,
	try integer not null,
	role text not null,
	model text not null,                  -- who wrote it, if a model did
	text text not null,
	think text not null,
	cut integer not null,
	at integer not null,
	key text,
	state blob,                           -- the provider's own note, only for that provider
	unique(session, n)
);
create index messages_step on messages(session, step, n);
create unique index messages_key on messages(session, key) where key is not null;

-- One row for each finished agent step. Every usage total is a sum of these.
create table steps(
	id text primary key,
	session text not null,
	n integer not null,
	try integer not null,
	model text not null,
	place text not null,                  -- the computer it ran on
	result text not null,                 -- ok, failed or stopped
	started integer not null,
	ended integer not null,
	input integer not null,               -- all tokens read, with the next two
	cache_read integer not null,
	cache_write integer not null,
	output integer not null,
	unique(session, n)
) without rowid;
create index steps_ended on steps(ended);

-- Text of steps that are not finished yet, in the pieces it was saved in.
create table partial(
	session text not null,
	step integer not null,
	try integer not null,
	think integer not null,
	off integer not null,
	text text not null,
	primary key(session, step, try, think, off)
) without rowid;

-- What changed, in order. Clients catch up from here.
create table events(
	seq integer primary key autoincrement,
	at integer not null,
	data text not null
);

create table settings(key text primary key, value text not null) without rowid;
`, `
-- An agent can work in a repository.
alter table sessions add column repo text not null default '';
alter table sessions add column base text not null default '';     -- the commit it started from
alter table sessions add column branch text not null default '';   -- holds its work, if there is any
alter table sessions add column pending integer not null default 0; -- calls of the last step without an answer
-- What the assistant asked for, or for a message of the tools, what it answers.
alter table messages add column calls text not null default '';
`, `
-- The model that answered, by the name its maker gives it.
alter table steps add column served text not null default '';
-- Projects and environments, as JSON.
create table cards(
	id text primary key,
	kind text not null,
	name text not null,
	data text not null
) without rowid;
-- A chat with the Orchestrator owns tasks.
alter table sessions add column kind text not null default '';          -- chat, task or empty
alter table sessions add column chat text not null default '';          -- of a task: hears when it ends
alter table sessions add column project text not null default '';
alter table sessions add column environment text not null default '';
create table wakeups(
	id text primary key,
	chat text not null,
	note text not null,
	at integer not null,
	every integer not null, -- 0: only once
	until integer not null  -- 0: no end
) without rowid;
create index sessions_tasks on sessions(chat, updated desc) where kind = 'task';
`, `
-- What a step costs by the public price list, in billionths of a dollar.
alter table steps add column cache_write_long integer;               -- part of cache_write; null: not known
alter table steps add column seller text not null default '';        -- whose price list counts
alter table steps add column cost integer;                           -- null: the price is not known
alter table steps add column paid text not null default '';          -- plan, money or not known
create index steps_unpriced on steps(seller, served) where cost is null;
-- The steps of each quarter of an hour added up, so totals over months are quick.
-- It only repeats what steps says, and changes together with it.
create table usage(
	at integer not null,                                              -- when the quarter begins
	session text not null,
	model text not null,
	served text not null,
	place text not null,
	result text not null,
	paid text not null,
	steps integer not null,
	input integer not null,
	cache_read integer not null,
	cache_write integer not null,
	output integer not null,
	cost integer not null,
	unpriced integer not null,
	primary key(at, session, model, served, place, result, paid)
) without rowid;
insert into usage select ended/900000*900000, session, model, served, place, result, paid,
	count(*), sum(input), sum(cache_read), sum(cache_write), sum(output), 0, count(*) from steps group by 1,2,3,4,5,6,7;
`, `
-- The work of a task goes into a branch of the person when it is finished.
alter table sessions add column target text not null default '';       -- that branch; empty: the work stays on its own
alter table sessions add column merged text not null default '';       -- the commit there, once it is in
alter table sessions add column landing integer not null default 0;     -- the agent has ended and its work is on the way
alter table sessions add column waits text not null default '';        -- why finished work cannot go in yet
alter table sessions add column unfinished integer not null default 0;  -- the agent said so
alter table sessions add column clashes integer not null default 0;     -- times in a row that it did not fit
alter table sessions add column given text not null default '';        -- the commit with both sides that the agent got
alter table sessions add column settles text not null default '';      -- the files it settles, as JSON
create index sessions_waits on sessions(id) where waits <> '';
`, `
-- An agent that the service has no room for carries on by itself later.
alter table sessions add column rests integer not null default 0; -- until when; error says why
`, `
-- An automation starts tasks or chats by itself. Wake-ups become automations.
create table automations(
	id text primary key,
	at integer not null, -- the next time; 0: none, or it is paused
	body text not null   -- all of it, as JSON
) without rowid;
create index automations_due on automations(at) where at > 0;
insert into automations select id, at, json_object('id',id, 'name',trim(substr(replace(note,char(10),' '),1,60)), 'note',note, 'chat',chat, 'same',json('true'),
	'at',at, 'every',every, 'until',until, 'most',1440) from wakeups;
drop table wakeups;
alter table sessions add column automation text not null default ''; -- whose run this is, or belongs to
create index sessions_automation on sessions(automation, created desc) where automation <> '';
`, `
-- A command can wait until the person allows it.
alter table sessions add column asks text not null default ''; -- it and the answer, as JSON
create index sessions_asks on sessions(id) where asks <> '';
`, `
-- What a session has cost so far, and since when it is in its state. The cost repeats
-- what steps says, and changes together with it.
alter table sessions add column cost integer not null default 0;
alter table sessions add column unpriced integer not null default 0; -- steps whose price is not known
alter table sessions add column since integer not null default 0;
update sessions set since=updated, cost=coalesce((select sum(cost) from steps where session=sessions.id),0),
	unpriced=(select count(*)-count(cost) from steps where session=sessions.id);
`, `
-- An automation can start after work went into a project's branch. This is the work
-- that no run was told of yet.
create table arrivals(
	n integer primary key autoincrement,
	automation text not null,
	at integer not null,
	what text not null, -- one line for the run
	led text not null   -- as below
);
create index arrivals_automation on arrivals(automation, n);
-- The automations whose runs led to what a session does, with spaces. Its work does not start them.
alter table sessions add column led text not null default '';
update sessions set led=automation;
`, `
-- Checked work of a project goes to a branch of a remote: what the person chose, and how it is.
create table deliveries(
	project text primary key,
	body text not null -- all of it, as JSON
) without rowid;
`, `
-- Where the time of a session went, in milliseconds. It counts from here on.
alter table sessions add column thinking integer not null default 0;
alter table sessions add column commands integer not null default 0;
alter table sessions add column waiting integer not null default 0;
alter table sessions add column counted integer not null default 0; -- up to when
alter table sessions add column queued integer not null default 0;  -- its command waits for its turn
alter table sessions add column minutes integer not null default 0; -- of a task: its chat is told when it works for longer
alter table sessions add column late integer not null default 0;    -- that was done
update sessions set minutes=30 where kind='task';
update sessions set counted=cast(unixepoch('subsec')*1000 as integer) where status='running';
`, `
-- How many tokens of what the model holds the conversation takes after a step; 0: not known.
alter table steps add column used integer not null default 0;
-- Conversations that became too long for the model. It gets the newest of these in place of
-- everything before the answer of a step. The messages stay as they are.
create table shorter(
	session text not null,
	n integer not null,       -- how often it was made shorter
	made integer not null,    -- the step before which that was done
	before integer not null,  -- the step whose answer is the first thing that the model still gets
	trim integer not null,    -- bytes that are left of each tool's answer, up to the step made; 0: all
	text text not null,       -- what the model gets instead: what was asked, and the notes
	notes text not null,      -- for the next time
	at integer not null,
	primary key(session, n)
) without rowid;
`, `
-- With rests: nobody said when there is room again, so it is only tried then.
alter table sessions add column tries integer not null default 0;
`, `
-- Hearing and speaking are steps of no session, with the result hear or speak.
alter table steps add column sound integer not null default 0;        -- milliseconds that were heard or spoken
alter table steps add column characters integer not null default 0;   -- of the text that was spoken
alter table steps add column sound_tokens integer not null default 0; -- part of input when hearing, of output when speaking
`, `
alter table messages add column spoken integer not null default 0; -- the person said it, and hears the answer
`, `
alter table messages add column goes_on integer not null default 0; -- it belongs to the message of the person before it
alter table messages add column cut_at text;                        -- what they heard last of an answer that was cut off
`, `
-- There is one companion. Swarm makes it when it starts without one.
create unique index sessions_companion on sessions(kind) where kind = 'companion';
alter table sessions add column follows integer not null default 0; -- of the companion: it uses the model of the setting orchestrator
alter table sessions add column lead text not null default '';      -- of a thread: what the companion has to do with it, as JSON
`, `
-- What happened in threads that the companion has to look at, until it was told: see attend.go.
create table tidings(
	thread text not null,
	what text not null, -- ended, failed, asks or late
	at integer not null,
	primary key(thread, what)
) without rowid;
create index sessions_lead on sessions(updated desc) where lead <> '';
update sessions set minutes=60 where lead <> '';
alter table sessions add column news integer not null default 0;  -- of the companion: the number of its last message that is for the person
alter table messages add column quiet integer not null default 0; -- it only says that there is nothing to report
`, `
-- What the person wants, as the companion remembers it: see goals.go.
create table goals(
	id text primary key,
	key text unique,        -- given by the client, so a retry makes no second one
	ended integer not null, -- when it was done; 0: it is open
	data text not null      -- as JSON
) without rowid;
create index goals_ended on goals(ended);
`, `
-- Of a chat: the newest message of all when the person stopped it, until they say otherwise. 0: they did not.
alter table sessions add column halted integer not null default 0;
update sessions set halted=(select coalesce(max(id),0) from messages) where kind='chat' and case when lead='' then status='stopped' else lead->>'stopped' end;
`, `
alter table messages add column failed text not null default ''; -- of the companion: why its turn failed here
`, `
-- The character of the companion, and those before it: see designs.go.
create table designs(
	n integer primary key, -- 0: it is worn; 1: the one before
	id text not null,
	name text not null,
	text text not null,
	at integer not null    -- when it was put on last
);
`, `
-- Pictures of tools that the model of a session no longer gets, because there were too many: see pictures.go.
create table unseen(
	session text primary key,
	gone integer not null, -- the number of the message up to which they have left
	made integer not null  -- the step before which that was done
) without rowid;
`, `
-- What the companion was told of how a thread is, so that it is told once, also when the person gives it back: see attend.go.
create table told(
	thread text not null,
	what text not null, -- see marksOf
	primary key(thread, what)
) without rowid;
`, `
-- What the companion of one computer does on another: see afar.go.
-- Of a chat: the last event when the person wrote there or stopped it. What they did before this was built counts as just now.
alter table sessions add column acted integer not null default 0;
update sessions set acted=(select coalesce((select seq from sqlite_sequence where name='events'),0)) where kind='chat';
-- Of a message. To the companion from the person: the last event of each other computer that had arrived then. An answer of its
-- tools: read, if it has something from another one. Of the companion of another one: whose it is, and for which word of the person.
alter table messages add column afar text not null default '';
update messages set afar=case role when 'user' then '{}' else 'read' end where session in (select id from sessions where kind='companion')
	and (role='user' or role='tools' and calls->0->>'name' in ('list_threads','read_thread','list_tasks','read_task','read_project','read_computer'));
`, `
-- The companion of another computer that works for this Swarm, while the own one rests. There is one row: see joined.go.
create table joined(
	one integer primary key check(one=1),
	number integer not null,  -- of this joining: only the current one counts
	by text not null,         -- the ID of that companion; empty: nobody has joined
	alone integer not null,   -- the person said that the own one works again
	packet integer not null,  -- the number of the last news that were handed over
	news text not null        -- and these, until they have been saved over there
);
insert into joined values(1,0,'',0,0,'');
-- The other end of that: the Swarms that the companion of this one works for.
create table joins(
	computer text primary key, -- its ID in the list
	number integer not null,   -- of the joining; 0: there is none, -1: that is not known yet
	packet integer not null    -- the number of the last news from there that are saved here
) without rowid;
`, `
alter table joined add column name text not null default ''; -- what the person calls that companion
`, `
-- How full the model is, as JSON: see wire.Context. Of what was there before, only what the last answer counted is known.
alter table sessions add column context text not null default '';
update sessions set context=json_object('used',(select used from steps where session=sessions.id and n=sessions.steps)) where exists(
	select 1 from steps t where t.session=sessions.id and t.n=sessions.steps and t.used>0 and t.result='ok' and t.model=sessions.model)
	and not exists(select 1 from shorter h where h.session=sessions.id and h.made>sessions.steps);
-- Where the model got the beginning of a conversation in short, for the person to see: by Swarm (as in shorter), or by the provider.
create table shortened(
	session text not null,
	step integer not null, -- the first one after it
	at integer not null,
	by text not null,
	tokens integer not null, -- before it; 0: not known
	primary key(session, step)
) without rowid;
insert into shortened select session, made, max(at), 'swarm', 0 from shorter group by session, made;
`, `
-- What agents, Orchestrators and the companion ask, and what they offer to do next: see questions.go.
create table questions(
	id text primary key,
	key text unique,
	answer_key text not null, -- given with the answer, so a retry is no second one
	asker text not null,      -- the session
	thread text not null,     -- the chat that it comes from
	holder text not null,     -- who has it now: a session, or person; empty once it is not open any more
	news text not null,       -- what the companion has yet to hear of it
	ended integer not null,   -- 0: it is open
	data text not null        -- all of it, as JSON
) without rowid;
create index questions_open on questions(asker) where ended=0;
create index questions_ended on questions(ended);
create index questions_news on questions(thread) where news<>'';
alter table messages add column answers text not null default ''; -- the ID of the question that this answers
`, `
-- Of a message of the companion to a thread: what the person had said to it in that turn. Empty if they did not begin it: see through.go.
alter table messages add column words text not null default '';
`, `
-- What the companion learned about the person by itself, and how far it has read: see learn.go. There is one row.
create table learned(
	one integer primary key check(one=1),
	body text not null -- all of it, as JSON
);
insert into learned values(1,'{}');
`, `
-- The files that agents and chats made, and every version of them: see files.go. The contents are in the folder versions.
create table files(
	id text primary key,
	path text not null unique, -- in the folder
	n integer not null,        -- the newest version
	stamp text not null,       -- how the file on the disk was then
	tags text not null         -- of a file that has the tags of another one: these, as JSON
) without rowid;
create table versions(
	file text not null,
	n integer not null,
	at integer not null,       -- when Swarm saw it
	modified integer not null, -- what the file itself said
	size integer not null,
	hash text not null,        -- of the content; empty: it was deleted
	by text not null,          -- the session that wrote it; empty: that is not known
	maybe text not null,       -- sessions that can have done it, as JSON
	primary key(file, n)
) without rowid;
`, `
-- All that the person wrote is read again from the beginning: see learn.go. Only what they corrected goes into the draft of the new picture.
update learned set body=json_set(body,'$.draft',json((select json_group_array(json(value)) from json_each(body,'$.items') where value->>'corrected'>0)));
`, `
-- What one session does to a file in one turn is one version. Those from before have no turn, so none of them is replaced.
alter table versions add column turn text not null default ''; -- in which it came up, if one session made it or can have
create index versions_hash on versions(hash);
-- States that a later one of the same turn replaced, but that can have been somebody else's. They are in no list.
create table aside(
	file text not null,
	n integer not null,
	at integer not null,
	modified integer not null,
	size integer not null,
	hash text not null,
	maybe text not null,
	unique(file, n, hash)
);
create index aside_hash on aside(hash);
-- What Swarm is about to write into a file for a session, so that it still knows whose it is if it is killed before it saved the version.
create table writing(
	path text primary key,
	hash text not null,
	by text not null,
	turn text not null
) without rowid;
`, `
-- Finds the files of one chat, among all versions there are.
create index versions_by on versions(by) where by<>'';
`, `
-- What a chat, or a task without one, has to do with the person's Chrome, as JSON: see browser.go.
alter table sessions add column browser text not null default '';
create index sessions_browser on sessions(id) where browser <> '';
`, `
-- The files that the person sent with a message, as JSON: see sent.go.
alter table messages add column files text not null default '';
create index messages_files on messages(session) where files <> '';
-- What became of them later, as the model was told before a step.
create table strayed(
	session text not null,
	step integer not null,
	at integer not null,
	files text not null, -- how each was then, by its path, as JSON
	primary key(session, step)
) without rowid;
`, `
-- PDFs that the person sent: see pdf.go. A provider with its own copy of the conversation begins anew without the files up to a message.
alter table unseen add column anew integer not null default 0;   -- how often that was
alter table unseen add column copied integer not null default 0; -- the message up to which its copy has none
alter table unseen add column refused text not null default '';  -- PDFs that a model does not get, and why, as JSON
`, `
-- There are two models to choose: one for the companion and all threads, and one for all agents. What a single session had is
-- over, and that of the companion is looked at once more: see unite in models.go.
insert or replace into settings select 'companion_model', json_object('model',model,'effort',effort) from sessions where kind='companion' and follows=0 and model<>'';
alter table sessions rename column follows to own; -- a program gave it its model
update sessions set own=0 where own<>0;
`, `
alter table sessions add column agents text not null default ''; -- of a chat: the model that only its agents have, as JSON; see SetAgents in models.go
`}

func openDB(dir string) (w *sql.Conn, wdb, r *sql.DB, err error) {
	// synchronous=FULL and fullfsync: a write is confirmed only when the disk has it.
	// wal_autocheckpoint: up to 16 MB wait in the log, as most pages change again soon and are
	// then copied into the database only once. After a crash they are read from the log.
	// They are set in this order: busy_timeout is first, as all others can have to wait.
	dsn := fileOf(dir) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=fullfsync(1)&_pragma=journal_size_limit(67108864)&_pragma=wal_autocheckpoint(4000)"
	if wdb, err = sql.Open("sqlite3", dsn); err != nil {
		return
	}
	defer func() {
		if err != nil {
			wdb.Close()
		}
	}()
	wdb.SetMaxOpenConns(1)
	ctx := context.Background()
	if w, err = wdb.Conn(ctx); err != nil {
		return
	}
	var v int
	if err = w.QueryRowContext(ctx, "pragma user_version").Scan(&v); err != nil {
		return
	}
	if err = known(v); err != nil {
		return
	}
	if v < len(schema) {
		if err = toNewest(ctx, w); err != nil {
			return
		}
	}
	if r, err = sql.Open("sqlite3", dsn+"&_pragma=query_only(1)"); err != nil {
		return
	}
	r.SetMaxOpenConns(8)
	r.SetMaxIdleConns(8)
	return
}

// toNewest makes the database one of this version, or leaves it as it is.
func toNewest(ctx context.Context, w *sql.Conn) (err error) {
	if _, err = w.ExecContext(ctx, "begin immediate"); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			w.ExecContext(ctx, "rollback")
		}
	}()
	var v int
	if err = w.QueryRowContext(ctx, "pragma user_version").Scan(&v); err != nil {
		return err
	}
	if err = known(v); err != nil {
		return err
	}
	if _, _, err = putRight(w, v, nil); err != nil {
		return err
	}
	for ; v < len(schema); v++ {
		if _, err = w.ExecContext(ctx, fmt.Sprintf("%s; pragma user_version=%d", schema[v], v+1)); err != nil {
			return fmt.Errorf("update the database to version %d: %w", v+1, err)
		}
	}
	_, err = w.ExecContext(ctx, "commit")
	return err
}

func known(v int) error {
	if v > len(schema) {
		return fmt.Errorf("this database was made by a newer Swarm (version %d, this one knows %d)", v, len(schema))
	}
	return nil
}

// Opens says whether this Swarm could open the database of a folder, also while another one uses it. It changes nothing.
func Opens(dir string) error {
	path := filepath.Join(dir, "swarm.db")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("pragma user_version").Scan(&v); err != nil {
		return err
	}
	return known(v)
}

func fileOf(dir string) string { return "file:" + filepath.Join(dir, "swarm.db") }

// damage has questions about a database. Each answer is something broken in it.
var damage = []string{
	`select integrity_check from pragma_integrity_check where integrity_check <> 'ok'`,
	`select 'session '||id||' counts '||messages||' messages but has '||(select count(*) from messages where session=s.id)
		from sessions s where messages <> (select count(*) from messages where session=s.id)`,
	`select 'session '||id||' counts '||steps||' steps but has '||(select count(*) from steps where session=s.id and n>0)
		from sessions s where steps <> (select count(*) from steps where session=s.id and n>0)`,
	`select 'the cost of session '||id||' is not that of its steps' from sessions s
		where (cost,unpriced) <> (select coalesce(sum(cost),0), count(*)-count(cost) from steps where session=s.id)`,
	`select distinct 'session '||p.session||' has leftover text of finished step '||p.step
		from partial p join sessions s on s.id=p.session where p.step <= s.steps`,
	`select 'the totals of session '||session||' are not those of its steps' from (
		select * from (select ended/900000*900000, session, model, served, place, result, paid, count(*), sum(input), sum(cache_read), sum(cache_write), sum(output), coalesce(sum(cost),0), count(*)-count(cost)
			from steps group by 1,2,3,4,5,6,7 except select * from usage)
		union select * from (select * from usage except select ended/900000*900000, session, model, served, place, result, paid, count(*), sum(input), sum(cache_read), sum(cache_write), sum(output), coalesce(sum(cost),0), count(*)-count(cost)
			from steps group by 1,2,3,4,5,6,7))`,
	`select 'session '||h.session||' was made shorter up to the answer of step '||h.before||', which is not there' from shorter h
		where not exists(select 1 from messages where session=h.session and step=h.before and role='assistant')`,
	`select 'automation '||id||' counts '||coalesce(json_extract(body,'$.new'),0)||' new pieces of work but has '||(select count(*) from arrivals where automation=a.id)
		from automations a where coalesce(json_extract(body,'$.new'),0) <> (select count(*) from arrivals where automation=a.id)`,
	`select 'session '||session||' has '||asked||' calls in step '||step||' but '||answered||' answers' from (
		select m.session, m.step, json_array_length(m.calls) asked, case when s.steps=m.step then s.pending else 0 end pending,
			(select count(*) from messages r where r.session=m.session and r.step=m.step+1 and r.role='tools') answered
		from messages m join sessions s on s.id=m.session where m.role='assistant' and m.calls <> '')
		where asked <> answered+pending`,
}

func ask(r *sql.DB, question string) (bad []string, err error) {
	rows, err := r.Query(question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		bad = append(bad, s)
	}
	return bad, rows.Err()
}

// Check reads the whole database and reports anything broken.
func Check(dir string) ([]string, error) {
	w, wdb, r, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	defer wdb.Close()
	defer w.Close()
	defer r.Close()
	var bad []string
	for _, q := range damage {
		more, err := ask(r, q)
		if err != nil {
			return nil, err
		}
		bad = append(bad, more...)
	}
	more, err := checkPictures(filepath.Join(dir, "pictures"), r)
	if err != nil {
		return nil, err
	}
	files, err := checkKept(dir, r)
	if err != nil {
		return nil, err
	}
	kept, err := checkFiles(dir, r)
	return slices.Concat(bad, more, files, kept), err
}
