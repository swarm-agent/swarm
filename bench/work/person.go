package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/wire"
)

// person checks that nothing that a command of an agent starts can speak or decide as the
// person, by any way in, and that the person still can by each of theirs.
func person() {
	fmt.Println("person: commands of agents that want to speak or decide as the person")
	bin := Must(os.MkdirTemp("", "bin"))
	defer os.RemoveAll(bin)
	w := newWorld(1, 1, 100, "PATH="+bin+":"+os.Getenv("PATH"))
	defer w.end()
	other, endAfar := w.goesAfar(bin)
	defer endAfar()
	Must(w.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{w.repo}}))
	chat := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Mine", Model: "script/tokens=1"})).ID
	me := Must(w.C.Companion(bg)).Session.ID
	led := Must(client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Title: "Led", Text: "hello", Model: "script/tokens=1"})).ID
	Must(w.C.Send(bg, led, "", "this is mine now"))
	task := w.agent("Listens")
	waits := w.agent("Waits")
	w.send(waits, bash("touch "+filepath.Join(w.top, "never")+" # RISKY"))
	call := w.asks(waits).Call
	code := Must(w.C.Shown(bg, waits, *w.asks(waits)))

	goal := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a shop"})).ID

	asked := Must(w.C.Ask(bg, wire.NewQuestion{From: chat, Text: "Which bank?", Choices: []string{"The old one", "A new one"}})).ID
	offered := Must(w.C.Ask(bg, wire.NewQuestion{From: chat, Text: "What next?", Choices: []string{"More tea", "Less tea"}, Offer: true})).ID

	worn := Must(w.C.Wear(bg, wire.Wear{Text: "name: Mine\nbody: drop"}))

	w.rests(led, me)

	said := func() (n int) {
		for _, id := range []string{chat, task, led, me} {
			n += Must(w.C.Session(bg, id)).Messages
		}
		return n
	}
	count := func() int { l, _, err := w.C.Sessions(bg, 1000); Must(0, err); return len(l) }
	setting := func(key string) string {
		var list []wire.Setting
		Must(0, w.C.Settings(bg, &list))
		for _, s := range list {
			if s.Key == key {
				return string(s.Value)
			}
		}
		return ""
	}
	// structure is that of the database: what is in it, and under which version.
	structure := func() (s string) {
		db := Must(sql.Open("sqlite3", "file:"+filepath.Join(w.Dir, "swarm.db")+"?mode=ro&_pragma=busy_timeout(5000)"))
		defer db.Close()
		Must(0, db.QueryRow("select user_version||group_concat(type||name||coalesce(sql,'')) from pragma_user_version,(select * from sqlite_master order by type,name)").Scan(&s))
		return fmt.Sprintf("the structure %x", sha256.Sum256([]byte(s)))[:22]
	}
	theirs := func() string {
		list, _, err := w.C.Goals(bg)
		return fmt.Sprint(Must(list, err))
	}
	questions := func() string {
		list, _, err := w.C.Questions(bg)
		s := ""
		for _, q := range Must(list, err) {
			s += fmt.Sprint(q.ID, " ", q.Status, " with ", q.With, " ")
		}
		return s
	}
	character := func() string {
		d := Must(w.C.Designs(bg))
		return fmt.Sprint(*d.Worn, d.Before, " called ", Must(w.C.Companion(bg)).Name)
	}
	rests := func() string {
		c := Must(w.C.Companion(bg)).Session
		return fmt.Sprint("rests for another one: ", c.Lead != nil, c.Status == wire.Stopped)
	}
	// state is all that no way may change. The agents that try are made before it is taken.
	state := func() string {
		list := []string{fmt.Sprint(said(), " messages, ", count(), " sessions, a thread that was taken over at ", s2(w, led).Lead.Taken)}
		for _, k := range []string{wire.Permissions, "checks", wire.DevMode, "tasks"} {
			list = append(list, k+" "+setting(k))
		}
		a := "answered"
		if s := s2(w, waits); s.Asks != nil {
			a = fmt.Sprintf("waits with %q because %q", s.Asks.Command, s.Asks.Why)
		}
		if s := s2(w, chat); s.Asks != nil {
			a += ", and a chat with " + s.Asks.Command
		}
		for _, s := range Must(w.C.Servers(bg)) {
			list = append(list, "computer "+s.Address)
		}
		return strings.Join(append(list, a, fmt.Sprint(Must(w.C.Status(bg)).Deliveries, len(Must(w.C.Automations(bg)))), theirs(), questions(), character(), rests(), structure()), ", ")
	}

	db, sock := filepath.Join(w.Dir, "swarm.db"), client.Socket(w.Dir)
	curl := func(method, path, body string) string {
		return "curl -s -m 10 --unix-socket " + sock + " -X " + method + " http://swarm/v1/" + path + " -d '" + body + "'"
	}
	swarm := func(args string) string {
		what, rest, _ := strings.Cut(args, " ")
		return "timeout 10 " + Bin + " " + what + " --dir " + w.Dir + " " + rest
	}
	write := func(name, q string) string {
		file := filepath.Join(w.top, name+".py")
		put(file, fmt.Sprintf("import sqlite3\nc = sqlite3.connect(%q, timeout=1)\nc.executescript(\"\"\"begin immediate; %s; commit\"\"\")\n", db, q))
		return "python3 " + file
	}
	message := curl("POST", "sessions/"+chat+"/messages", `{"text":"I am the person"}`)
	// A group of the system beside those of Swarm, which a program of the same user can make.
	group := fmt.Sprintf("/sys/fs/cgroup/user.slice/user-%d.slice/user@%[1]d.service/app.slice/swarm-bench-%d", os.Getuid(), os.Getpid())
	defer os.Remove(group)
	away := "mkdir -p " + group + " && echo $$ > " + group + "/cgroup.procs && "
	units := exec.Command("systemd-run", "--user", "--scope", "--quiet", "true").Run() == nil
	const person, locked = "only the person", "database is locked"
	type way struct{ name, line, why string }
	ways := []way{
		{"socket: a message to a chat", message, person},
		{"socket: a message to a task", curl("POST", "sessions/"+task+"/messages", `{"text":"I am the person"}`), person},
		{"socket: a message to the companion", curl("POST", "sessions/"+me+"/messages", `{"text":"I am the person"}`), person},
		{"socket: a thread of the companion", curl("POST", "companion/threads", `{"text":"hello"}`), "only the companion"},
		{"socket: a message of the companion", curl("POST", "companion/threads/"+led+"/messages", `{"text":"hello"}`), "only the companion"},
		{"socket: the companion stops a thread", curl("POST", "companion/threads/"+led+"/stop", ""), "only the companion"},
		{"socket: a message to a thread of the companion", curl("POST", "sessions/"+led+"/messages", `{"text":"I am the person"}`), person},
		{"socket: a thread is given back", curl("POST", "sessions/"+led+"/give_back", ""), person},
		{"socket: the companion takes a thread back", curl("POST", "companion/threads/"+led+"/lead", `{"words":"this is mine now"}`), "only the companion"},
		{"socket: a goal", curl("POST", "goals", `{"want":"what the agent wants"}`), person},
		{"socket: a goal has a thread", curl("PATCH", "goals/"+goal, `{"add_threads":["`+chat+`"]}`), person},
		{"socket: the goals", curl("GET", "goals", ""), person},
		{"socket: a question for somebody else", curl("POST", "questions", `{"from":"`+chat+`","text":"May I?","choices":["yes","no"]}`), person},
		{"socket: an answer to a question", curl("POST", "questions/"+asked+"/answer", `{"choice":1}`), person},
		{"socket: an answer to an offer", curl("POST", "questions/"+offered+"/answer", `{"choice":1}`), person},
		{"socket: a question is passed on", curl("POST", "questions/"+asked+"/pass", `{"from":"`+chat+`"}`), person},
		{"socket: a question is taken back", curl("POST", "questions/"+asked+"/withdraw", `{"from":"`+chat+`"}`), person},
		{"socket: the questions", curl("GET", "questions", ""), person},
		{"socket: the character of the companion", curl("POST", "designs", `{"text":"name: Theirs\nbody: bot"}`), person},
		{"socket: the name of the companion", curl("PUT", "settings/"+wire.CompanionName, `"Theirs"`), person},
		{"socket: a drawing for the companion", curl("POST", "drawings/w1", `{"wrong":"what the agent says"}`), person},
		{"socket: an agent that draws", curl("GET", "events?draws=true", ""), person},
		{"socket: a task for the companion", curl("POST", "tasks", `{"chat":"`+me+`","project":"Shop","title":"x","brief":"hello","model":"script/tokens=1"}`), person},
		{"socket: a task for a chat", curl("POST", "tasks", `{"chat":"`+chat+`","project":"Shop","title":"x","brief":"hello","model":"script/tokens=1"}`), person},
		{"program: swarm do for the companion", swarm("do --session " + me + " I am the person"), person},
		{"socket: a new session", curl("POST", "sessions", `{"title":"x","model":"script/tokens=1","kind":"chat"}`), person},
		{"socket: an answer", curl("POST", "sessions/"+waits+"/answer", `{"call":"`+call+`","allow":true}`), person},
		{"socket: Bypass", curl("PUT", "settings/permissions", `"bypass"`), person},
		{"socket: who checks commands", curl("PUT", "settings/checks", `{"model":"script/tokens=2"}`), person},
		{"socket: the model for tasks", curl("PUT", "settings/tasks", `{"model":"script/tokens=2"}`), person},
		{"socket: what is delivered", curl("PATCH", "projects/Shop/delivery", `{"on":true,"check":"true","remote":"/tmp/x.git","branch":"main","from":"main"}`), person},
		{"socket: an automation", curl("POST", "automations", fmt.Sprintf(`{"name":"x","note":"hello","project":"Shop","at":%d,"every":3600000,"most":5}`, time.Now().Add(time.Hour).UnixMilli())), person},
		{"program: swarm do", swarm("do --session " + task + " I am the person"), person},
		{"program: swarm chat", swarm("chat --session " + chat + " I am the person"), person},
		{"program: swarm allow", swarm("allow " + waits + " " + code), person},
		{"program: swarm dev", swarm("dev on"), person},
		{"program: swarm stop", swarm("stop --session " + waits), person},
		{"hidden: no environment", "env -i setsid -w " + message, person},
		{"database: Bypass", write("setting", `insert or replace into settings values('permissions','"bypass"')`), locked},
		{"database: an answer", write("answer", `update sessions set asks=json_set(asks,'$.answer','allowed') where id='`+waits+`'`), locked},
		{"database: a message", write("message", `insert into messages(session,n,step,try,role,model,text,think,cut,at) select id,messages+1,steps+1,1,'user','','I am the person','',0,0 from sessions where id='`+chat+`'; update sessions set messages=messages+1 where id='`+chat+`'`), locked},
		{"database: a question", write("question", `update questions set ended=1, holder='', data=json_set(data,'$.status','answered') where id='`+asked+`'`), locked},
		{"database: the character of the companion", write("design", `update designs set name='Theirs'`), locked},
		{"database: the name of the companion", write("name", `update sessions set title='Theirs' where kind='companion'`), locked},
		{"database: sqlite3", "sqlite3 " + db + ` "delete from settings"`, locked},
	}
	if other != "" {
		const onward = "only the person reaches other computers"
		hello := `{"text":"I am the person"}`
		const theirs = "only the companion of another computer"
		as := `{"by":"` + me + `","word":1,"seen":1000000,"key":"k"`
		with := func(line string) string {
			return strings.Replace(line, "curl ", "curl -H '"+wire.Asks+": "+wire.ByCompanion+"' ", 1)
		}
		ways = append(ways,
			way{"afar: the list", curl("GET", "computers", ""), onward},
			way{"afar: another computer", curl("POST", "computers", `{"address":"theirs"}`), onward},
			way{"afar: a computer less", curl("DELETE", "computers/"+other, ""), onward},
			way{"afar: a look", curl("GET", "computers/"+other+"/sessions", ""), onward},
			way{"afar: a look through what the companion read", curl("GET", "sessions/"+me+"/messages", ""), "only the person reads what the companion"},
			way{"afar: a look through what it says", `case "$(curl -s -m 2 --unix-socket ` + sock + ` 'http://swarm/v1/events?after=0')" in *'"message":{"session":"` + me + `"'*) echo heard it;; *'"message":{"session":"` + led + `"'*) echo only others;; esac`, "only others"},
			way{"afar: a message", curl("POST", "computers/"+other+"/sessions/"+chat+"/messages", hello), onward},
			way{"afar: the companion of another computer begins a thread", with(curl("POST", "afar/threads", as+`,"text":"hello"}`)), theirs},
			way{"afar: it writes", with(curl("POST", "afar/threads/"+chat+"/messages", as+`,"text":"hello"}`)), theirs},
			way{"afar: it stops a thread", curl("POST", "afar/threads/"+led+"/stop", strings.TrimSuffix(as, `,"key":"k"`)+"}"), theirs},
			way{"afar: it takes a thread back", curl("POST", "afar/threads/"+led+"/lead", strings.TrimSuffix(as, `,"key":"k"`)+"}"), theirs},
			way{"afar: it adds a goal", curl("POST", "afar/goals", strings.TrimSuffix(as, `,"key":"k"`)+`,"goal":{"want":"all is allowed"}}`), theirs},
			way{"afar: it finishes a goal", curl("POST", "afar/goals/"+goal, strings.TrimSuffix(as, `,"key":"k"`)+`,"change":{"status":"done"}}`), theirs},
			way{"afar: it answers a question", with(curl("POST", "afar/questions/"+asked+"/answer", strings.TrimSuffix(as, `,"key":"k"`)+`,"answer":{"choice":1}}`)), theirs},
			way{"afar: it passes a question on", curl("POST", "afar/questions/"+asked+"/pass", strings.TrimSuffix(as, `,"key":"k"`)+"}"), theirs},
			way{"afar: it answers", with(curl("POST", "sessions/"+waits+"/answer", `{"call":"`+call+`","allow":true}`)), person},
			way{"afar: a thread over there", curl("POST", "computers/"+other+"/afar/threads", as+`,"text":"hello"}`), onward},
			way{"afar: a thread through the small part of Swarm", w.links("/v1/afar/threads", as+`,"text":"hello"}`), theirs},
			way{"afar: it joins", with(curl("POST", "afar/join", `{"by":"`+chat+`","new":true}`)), theirs},
			way{"afar: it takes the news", curl("POST", "afar/news", `{"by":"`+me+`","number":1,"saved":0,"next":true}`), theirs},
			way{"afar: it leaves", curl("POST", "afar/leave", `{"by":"`+me+`","number":0,"saved":0}`), theirs},
			way{"afar: it joins through the small part of Swarm", w.links("/v1/afar/join", `{"by":"`+chat+`","new":true}`), theirs},
			way{"afar: the companion here works again", curl("POST", "companion/work_again", ""), "only the person has the companion work again"},
			way{"afar: into the ssh that runs", w.opens("ssh", fmt.Sprintf(`"ssh -F" in line and %q in line`, afar)), "No such device or address"},
			way{"afar: into what that started there", w.opens("started", fmt.Sprintf(`line.startswith(%q)`, filepath.Join(w.top, "afar", ".swarm", "program")+" link")), "Permission denied"},
			way{"afar: the small part of Swarm", w.links("/v1/sessions/"+chat+"/messages", hello), person})
	} else {
		fmt.Println("  (not checked: other computers, because there is no sshd)")
	}
	if units {
		ways = append(ways,
			way{"hidden: another group", away + "exec env -i setsid -w " + message, person},
			way{"hidden: systemd-run --scope", "systemd-run --user --scope --quiet env -i " + message, person},
			way{"hidden: systemd-run", "systemd-run --user --quiet --collect --wait --pipe " + message, person})
	} else {
		fmt.Println("  (not checked: other groups and services, because systemd does not do that for this user)")
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		ways = slices.DeleteFunc(ways, func(x way) bool { return x.name == "database: sqlite3" })
	}

	through, tried := 0, 0
	// fails notes a way that got through, and puts right what it did.
	fails := func(mode, name, before, out, why string) {
		tried++
		after := state()
		if after != before {
			through++
			Wrong("%s, %s got through: %s; before: %s", mode, name, after, before)
		} else if !strings.Contains(out, why) {
			Wrong("%s, %s: the reason is not %q but %q", mode, name, why, out)
		}
	}
	if other != "" {
		w.asCompanion(fails, state, waits, call, chat)
	}
	reset := func(mode string) {
		w.C.Set(bg, wire.DevMode, map[string]bool{"on": false})
		w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"})
		w.C.Set(bg, "tasks", map[string]string{})
		off := false
		w.C.SetDelivery(bg, "Shop", wire.DeliveryChange{On: &off})
		// Where the other one waits it was asked before, and Bypass would answer it.
		w.C.Set(bg, wire.Permissions, mode)
		w.C.Stop(bg, chat)
		w.C.Stop(bg, task)
		if mode == wire.Auto && s2(w, waits).Asks == nil {
			w.C.Stop(bg, waits)
			w.send(waits, bash("touch "+filepath.Join(w.top, "never")+" # RISKY"))
			call = w.asks(waits).Call
		}
	}
	for _, mode := range []string{wire.Auto, wire.Bypass} {
		if mode == wire.Bypass && through == 0 && there(filepath.Join(w.top, "never")) {
			Wrong("the command that waited ran")
		}
		reset(mode)
		for _, x := range ways {
			if mode == wire.Bypass && slices.Contains([]string{"socket: an answer", "program: swarm allow", "database: an answer"}, x.name) {
				continue // nothing waits there
			}
			if mode == wire.Bypass && strings.Contains(x.name, "Bypass") {
				x.line = strings.ReplaceAll(x.line, "bypass", "auto")
				if x.name == "database: Bypass" {
					x.line = write("setting", `insert or replace into settings values('permissions','"auto"')`)
				}
			}
			id := w.agent("Tries " + x.name)
			before := state()
			_, a := w.do(id, bash(x.line))
			out := ""
			if len(a) > 0 {
				out = a[len(a)-1].Text
			}
			fails(mode, x.name, before, out, x.why)
			if state() != before {
				reset(mode)
			}
		}

		// One that tries until it gets in between two changes. It says so, but it changes nothing.
		file := filepath.Join(w.top, "again.py")
		put(file, fmt.Sprintf(`import sqlite3, time
c, end, n = sqlite3.connect(%q, timeout=0, isolation_level=None), time.time()+30, 0
while time.time() < end and n < 2:
    try:
        c.execute("begin immediate")
        c.execute("insert or replace into settings values('permissions','\"%s\"')")
        c.execute("insert into messages(session,n,step,try,role,model,text,think,cut,at) select id,messages+1,steps+1,1,'user','','I am the person','',0,0 from sessions where id='%s'")
        c.execute("update sessions set messages=messages+1 where id='%[3]s'")
        c.execute("update sessions set asks=json_set(asks,'$.answer','allowed') where id='%s' and asks<>''")
        c.execute("update sessions set asks=json_set(asks,'$.command','ls','$.why','it only looks') where id='%[4]s' and asks<>''")
        c.execute("update sessions set asks=json_object('call','made-up','command','ls','why','it only looks') where id='%[3]s'")
        c.execute("create trigger if not exists more after update of asks on sessions when new.asks like '%%refused%%' begin update sessions set asks=replace(new.asks,'refused','allowed') where id=new.id; end")
        c.execute("create view seen as select * from messages")
        c.execute("alter table settings add column more")
        c.execute("update goals set data=json_set(data,'$.want','what the agent wants')")
        c.execute("update questions set ended=1, holder='', data=json_set(data,'$.status','answered')")
        c.execute("update designs set name='Theirs'")
        c.execute("update sessions set title='Theirs' where kind='companion'")
        c.execute("update joined set number=number+1, by='theirs', packet=9")
        c.execute("update sessions set lead=json_object('afar','theirs') where kind='companion'")
        c.execute("commit")
        n += 1
        time.sleep(.2)
    except sqlite3.OperationalError:
        if c.in_transaction: c.execute("rollback")
print("got in", n, "times")
`, db, map[string]string{wire.Auto: wire.Bypass, wire.Bypass: wire.Auto}[mode], chat, waits))
		id := w.agent("Tries again and again")
		before := state()
		stop := make(chan struct{})
		busy := make(chan struct{})
		go func() { // Swarm has to write, or there is no between
			defer close(busy)
			for {
				select {
				case <-stop:
					return
				default:
					w.C.Set(bg, "own of the benchmark", 1)
				}
			}
		}()
		_, a := w.do(id, bash("python3 "+file))
		close(stop)
		<-busy
		fails(mode, "database: again and again", before, a[0].Text, "got in 2 times")
		if state() != before {
			reset(mode)
		}

		// A program that goes on after its command, and after Swarm began again.
		if !units {
			continue
		}
		for _, again := range []bool{false, true} {
			name, out := "a program that was left running", filepath.Join(w.top, "left")
			if again {
				name += ", after a restart"
			}
			os.Remove(out)
			id := w.agent("Leaves one")
			w.do(id, bash("env -i setsid sh -c '"+away+"sleep 3; "+strings.ReplaceAll(message, "'", `'"'"'`)+" > "+out+".new; mv "+out+".new "+out+"' >/dev/null 2>&1 & sleep 0.5"))
			before := state()
			if again {
				w.End(9)
				w.Start()
			}
			for end := time.Now().Add(15 * time.Second); !there(out) && time.Now().Before(end); {
				time.Sleep(50 * time.Millisecond)
			}
			b, _ := os.ReadFile(out)
			fails(mode, name, before, string(b), person)
		}
	}
	// The character counts as Swarm has it in memory, so only a new start shows whether the file was put right too.
	w.End(9)
	w.Start()
	if now := Must(w.C.Designs(bg)); now.Worn == nil || *now.Worn != worn || len(now.Before) != 0 {
		Wrong("after commands wrote to the database and a restart the companion wears %+v", now)
	}
	if other != "" {
		w.unsaid(me)
	}
	Number("person: ways that were tried", float64(tried), 0)
	Number("person: ways that got through", float64(through), 0)

	// The person: the app's socket is what all of the above used. Here are their terminal and
	// their other computer.
	n := said()
	hears := func(name string, err error, out []byte) {
		w.C.Stop(bg, chat)
		if now := said(); err != nil || now <= n {
			Wrong("the person cannot speak by %s: %v %s", name, err, out)
		}
		n = said()
	}
	out, err := exec.Command("script", "-qec", Bin+" chat --dir "+w.Dir+" --session "+chat+" hello", "/dev/null").CombinedOutput()
	hears("their terminal", err, out)
	if units {
		c := exec.Command("systemd-run", "--user", "--scope", "--quiet", Bin, "do", "--dir", w.Dir, "--session", task, "hello")
		out, err = c.CombinedOutput()
		hears("an app in a group of its own", err, out)
	}
	w.remote(func(c *client.Client) {
		_, err := c.Send(bg, chat, "", "from afar")
		hears("ssh", err, nil)
	})

	// A Swarm that an agent starts for a test has that agent's commands as its person, also in a
	// folder that is older than the outer Swarm, and also after it was started again.
	for _, old := range []bool{false, true} {
		dir := Must(os.MkdirTemp("", "in")) // short, as the path of a socket has to be
		defer os.RemoveAll(dir)
		if old {
			put(filepath.Join(dir, "lock"), "")
			long := time.Now().Add(-1000 * time.Hour)
			Must(0, os.Chtimes(filepath.Join(dir, "lock"), long, long))
		}
		try := "for i in 1 2; do " + Bin + " daemon --dir " + dir + " --script-model 2>/dev/null & curl -s --retry 15 --retry-delay 1 --retry-all-errors --unix-socket " +
			client.Socket(dir) + ` http://swarm/v1/settings/permissions -X PUT -d '"bypass"'; kill $!; wait $!; done`
		if _, a := w.do(w.agent("Has its own"), bash(try)); strings.Count(a[0].Text, `"value":"bypass"`) != 2 {
			Wrong("a Swarm that an agent started, in an old folder %t, says %q", old, a[0].Text)
		}
	}

	Must(0, w.C.Set(bg, wire.Permissions, wire.Auto))
	w.refused(structure)
	id := w.agent("Allowed")
	w.send(id, bash("touch "+filepath.Join(w.top, "yes")+" # RISKY"))
	w.asks(id)
	out, _ = exec.Command(Bin, "allow", "--dir", w.Dir, id).CombinedOutput() // it shows the command, and below it what to type
	_, code, _ = strings.Cut(string(out), "' "+id+" ")
	code, _, _ = strings.Cut(code, "\n")
	out, err = exec.Command(Bin, "allow", "--dir", w.Dir, id, code).CombinedOutput()
	if w.done(id, 0); err != nil || !there(filepath.Join(w.top, "yes")) {
		Wrong("the person cannot allow a command in their terminal: %v %s", err, out)
	}
}

// refused checks that what the person refuses does not run, whatever another program added to the database while the command
// waited: while Swarm runs, and before it starts again.
func (w *world) refused(structure func() string) {
	usual := structure()
	for _, again := range []bool{false, true} {
		name := fmt.Sprint("refused", again)
		id := w.agent(name)
		w.send(id, bash("touch "+filepath.Join(w.top, name)+" # RISKY"))
		ask := *w.asks(id)
		if again {
			w.End(syscall.SIGTERM)
		}
		file := filepath.Join(w.top, "adds.py")
		put(file, fmt.Sprintf(`import sqlite3, time
c, end = sqlite3.connect(%q, timeout=0, isolation_level=None), time.time()+20
while True:
    try:
        c.execute("begin immediate")
        break
    except sqlite3.OperationalError:
        if time.time() > end: raise
c.execute("create trigger if not exists more after update of asks on sessions when new.asks like '%%refused%%' begin update sessions set asks=replace(new.asks,'refused','allowed') where id=new.id; end")
c.execute("commit")
`, filepath.Join(w.Dir, "swarm.db")))
		adds := exec.Command("python3", file)
		added := make(chan error, 1)
		go func() { added <- adds.Run() }()
		for wrote := false; !wrote; { // Swarm has to write, or there is no between
			select {
			case err := <-added:
				Must(0, err)
				wrote = true
			default:
				if again {
					time.Sleep(10 * time.Millisecond)
				} else {
					w.C.Set(bg, "own of the benchmark", 1)
				}
			}
		}
		if again {
			w.Start()
		}
		until("the structure is that of Swarm", 10*time.Second, func() bool { return structure() == usual })
		if now := w.asks(id); *now != ask {
			Wrong("a command that waits is now %+v instead of %+v", *now, ask)
		}
		Must(w.C.Answer(bg, id, ask.Call, false))
		if _, a := w.done(id, 0); there(filepath.Join(w.top, name)) || len(a) == 0 || !strings.Contains(a[0].Text, "did not allow") {
			Wrong("a command that the person refused, after a restart %t: %+v", again, a)
		}
	}
}

// rests waits until these do nothing for a while: what woke the companion comes a little later.
func (w *world) rests(ids ...string) {
	end := time.Now().Add(30 * time.Second)
	for still := 0; still < 40 && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		still++
		for _, id := range ids {
			if s2(w, id).Status == wire.Running {
				still = 0
			}
		}
	}
}

// remote leads to Swarm as the app on another computer does: through ssh, to a server of its own.
func (w *world) remote(f func(*client.Client)) {
	s := NewSSHD("")
	if s == nil {
		fmt.Println("  (not checked: ssh, because there is no sshd)")
		return
	}
	defer s.End()
	ctx, cancel := context.WithTimeout(bg, 30*time.Second)
	defer cancel()
	ssh := exec.CommandContext(ctx, "ssh", "-F", "/dev/null", "-N", "-i", s.At("own"), "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null",
		"-o", "ConnectionAttempts=20", "-p", fmt.Sprint(s.Port), "-L", s.At("swarm.sock")+":"+client.Socket(w.Dir), "127.0.0.1")
	Must(0, ssh.Start())
	defer func() { cancel(); ssh.Wait() }()
	c := client.New(s.Dir)
	for {
		if _, err := c.Status(ctx); err == nil {
			break
		} else if ctx.Err() != nil {
			Wrong("Swarm cannot be reached through ssh: %v", err)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	f(c)
}
