// Command swarm runs Swarm in the background and talks to it.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"swarm/client"
	"swarm/internal/afar"
	"swarm/internal/api"
	"swarm/internal/chrome"
	"swarm/internal/core"
	"swarm/internal/deliver"
	"swarm/internal/desktop"
	"swarm/internal/dev"
	"swarm/internal/holder"
	"swarm/internal/keys"
	"swarm/internal/mcp"
	"swarm/internal/orchestrator"
	"swarm/internal/provider"
	"swarm/internal/provider/claudecode"
	"swarm/internal/provider/elevenlabs"
	"swarm/internal/provider/fireworks"
	"swarm/internal/provider/google"
	"swarm/internal/provider/openai"
	"swarm/internal/provider/openrouter"
	"swarm/internal/provider/script"
	"swarm/internal/run"
	"swarm/internal/work"
	"swarm/wire"
)

const usage = `swarm runs AI agents in parallel.

  swarm daemon   run Swarm (stop it with Ctrl+C; running work carries on at the next start)
  swarm chat     talk to the Orchestrator, which knows your projects and gives work
                 to agents. With --session ID it is an earlier chat. With a message after
                 it, it answers and ends
  swarm do       give one agent a task in the Git repository of this folder:
                 swarm do "fix the failing test"
                 It works in its own copy; the result is a new branch. With
                 --session ID it is a message to an agent that worked before
  swarm allow    show the risky commands that wait for you. Below each stands what lets it run:
                 swarm allow ID CODE. The code is only for the command that you see. If the
                 agent waits with another one by now, nothing runs and you see that one.
                 swarm refuse ID says no, also to a command that you should run yourself,
                 and swarm refuse all to all that wait
  swarm run      run the command that an agent gave you, because it needs you, such as for sudo:
                 swarm run ID, in a terminal. Without an ID it shows what waits. The agent hears
                 how it ended and what it showed. --stay waits for Enter at the end
  swarm usage    tokens and cost at list price, by day: swarm usage --days 7 --by project,model
                 --by takes day, hour, project, chat, kind, session, provider, model,
                 served, place, result, paid and automation. With --session ID it is one agent, turn by turn
  swarm autostart on
                 start when you sign in to the computer; off ends that
  swarm dev on   keep Swarm at the newest commit of the branch dev of its repository; off
                 ends that, and without either it says how it is
  swarm update   look for a newer release now, and go over to it if there is one. Agents go on
                 afterwards. It is for a Swarm that was installed ready-built
  swarm version  which version this program is
  swarm deliver  how checked work of projects gets to a branch of a remote. It is off, until
                 you turn it on for one:
                 swarm deliver on --project shop --check "make test"
                 --remote git@github.com:me/shop.git --branch main --key ~/.ssh/shop
                 --quick "sh keys.sh" is looked at before work goes in, see docs/delivering.md
                 Later "on" alone is enough, also after it stopped; off ends it
  swarm chrome   let threads ask to use your Chrome: it puts the plugin into your home folder and
                 says how to add it. off takes it away
  swarm status   what runs now, for how long and at what cost
  swarm stop     stop everything that works, and pause the automations. With --session ID
                 it is one agent, or a chat with all of its agents. Their work so far stays
  swarm check    look for damage in the database, with Swarm stopped

Chats use the model of the companion and all threads, and do that of all agents, as chosen in the app or recommended.
--model and --effort give this one another, until you choose in the app again.
Everything is in ~/.swarm. Use --dir for another folder.
Options stand right after the command, before a word or a message: swarm autostart --dir FOLDER on.
Only swarm deliver takes them after its word too. After -- all is the message: swarm do -- "--dir is ignored"
swarm daemon --notify shows news from automations on the desktop.
swarm daemon --releases ADDRESS looks for newer releases somewhere else than on GitHub.
The Orchestrator looks for projects in your home folder; swarm daemon --home changes that.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	home, _ := os.UserHomeDir()
	f := flag.NewFlagSet("swarm", flag.ExitOnError)
	f.Usage = func() { fmt.Print(usage) }
	dir := f.String("dir", filepath.Join(home, ".swarm"), "")
	scripted := f.Bool("script-model", false, "")
	standIn := f.String("stand-in", "", "")
	playedVoices := f.Bool("played-voices", false, "")
	notify := f.Bool("notify", false, "")
	releases := f.String("releases", dev.Releases, "")
	projects := f.String("home", home, "")
	model := f.String("model", "", "")
	effort := f.String("effort", "", "")
	session := f.String("session", "", "")
	by := f.String("by", "day", "")
	days := f.Int("days", 30, "")
	stay := f.Bool("stay", false, "")
	asJSON := f.Bool("json", false, "")
	if os.Args[1] != "deliver" && os.Args[1] != "hold" { // they have options of their own
		f.Parse(os.Args[2:])
		if err := misplaced(f, os.Args[1], os.Args[2:]); err != nil && !strings.HasPrefix(os.Args[1], "-") {
			fmt.Fprintln(os.Stderr, "swarm:", err)
			os.Exit(2)
		}
	}
	var err error
	switch os.Args[1] {
	case "daemon":
		err = daemon(*dir, *projects, *releases, *scripted, *notify, *standIn, *playedVoices)
	case "chat":
		err = chat(*dir, *model, *effort, *session, strings.Join(f.Args(), " "))
	case "do":
		err = do(*dir, *model, *effort, *session, strings.Join(f.Args(), " "))
	case "allow", "refuse":
		err = answer(*dir, f.Arg(0), f.Arg(1), os.Args[1] == "allow")
	case "run":
		var code int
		if code, err = runGiven(*dir, f.Arg(0), *stay); err == nil {
			os.Exit(code)
		}
	case "run-marked": // only swarm run starts this
		err = runMarked(*dir, f.Arg(0))
	case "usage":
		if *session != "" {
			err = turns(*dir, *session)
		} else {
			err = totals(*dir, *by, *days)
		}
	case "autostart":
		err = autostart(*dir, f.Arg(0))
	case "start-service": // only the app starts this
		err = startService(*dir)
	case "deliver":
		err = deliverWork(*dir, os.Args[2:])
	case "hold":
		err = hold(os.Args[2:])
	case "link":
		err = link(*dir, f.Arg(0))
	case "chrome":
		err = chromePlugin(*dir, f.Arg(0), *asJSON)
	case "chrome-helper": // only Chrome starts this
		err = chrome.Help(*dir, f.Arg(0), os.Stdin, os.Stdout)
	case "dev":
		err = devMode(*dir, f.Arg(0))
	case "dev-watch":
		err = dev.Watch(os.Args[2:])
	case "update":
		err = update(*dir)
	case "version", "--version":
		fmt.Println(dev.Name(api.Version, dev.Release()))
	case "status":
		err = status(*dir)
	case "stop":
		err = stop(*dir, *session)
	case "check":
		err = check(*dir)
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "swarm:", clean(err.Error())) // it can have words of an agent or a model in it
		os.Exit(1)
	}
}

// lock makes sure only one Swarm uses a folder. The system lets go of it when
// the process ends, however it ends.
func lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	// A program that Swarm was just starting when it was killed holds the lock for a
	// moment longer.
	for end := time.Now().Add(3 * time.Second); syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			f.Close()
			return nil, fmt.Errorf("another Swarm is already using %s", dir)
		}
	}
	return f, nil
}

// spare is never touched, so it costs no memory. It makes Go clean up after every
// 32 MB of garbage or more, instead of many times a second while little is in use.
var spare = make([]byte, 32<<20)

// findOwn makes the person's own programs known, such as Claude Code or one that their ssh goes through: a desktop knows
// that folder only after the next sign-in if it is new.
func findOwn() {
	person, _ := os.UserHomeDir()
	if own := filepath.Join(person, ".local", "bin"); person != "" && !slices.Contains(filepath.SplitList(os.Getenv("PATH")), own) {
		os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+own)
	}
}

func daemon(dir, home, releases string, scripted, notify bool, standIn string, playedVoices bool) error {
	if u, err := url.Parse(standIn); err != nil || standIn != "" && u.Hostname() != "127.0.0.1" {
		return errors.New("--stand-in is only for benchmarks on this computer") // keys go there
	}
	if err := dev.CheckReleases(releases); err != nil {
		return err
	}
	syscall.Umask(0o077) // everything Swarm makes is for this user only
	findOwn()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	try := dev.Arrive(dir) // dev mode is just trying whether this Swarm works
	var l *os.File
	var err error
	if try != nil {
		l = try.Lock
	} else if l, err = lock(dir); err == nil {
		err = dev.Recover(dir, l)
	}
	if err != nil {
		return err
	}
	defer l.Close()
	if err := run.Mark(l); err != nil { // before anything is started
		return fmt.Errorf("mark what Swarm starts: %w", err)
	}
	// at is the address of a service: its own, or a place in the stand-in of a benchmark.
	at := func(name string) string {
		if standIn == "" {
			return ""
		}
		return standIn + "/" + name
	}
	safe := keys.In(dir)
	// One line for each provider.
	providers := provider.Set{
		"chatgpt":    openai.NewPlan(safe, at("chatgpt")),
		"claude":     claudecode.New(filepath.Join(dir, "claude")),
		"elevenlabs": elevenlabs.New(safe.Of("elevenlabs"), at("elevenlabs")),
		"fireworks":  fireworks.New(safe.Of("fireworks"), at("fireworks")),
		"google":     google.New(safe.Of("google"), at("google")),
		"openai":     openai.New(safe.Of("openai"), at("openai")),
		"openrouter": openrouter.New(safe.Of("openrouter"), at("openrouter")),
	}
	if scripted {
		providers["script"] = script.Provider{}
	}
	if playedVoices && standIn != "" {
		for name, title := range map[string]string{"played": "Played", "played-too": "Played Too"} {
			providers[name] = script.NewPlayed(title, safe.Of(name), at(name))
		}
	}
	shop, err := work.New(filepath.Join(dir, "work"))
	if err != nil {
		return err
	}
	tooling, err := mcp.Open(mcp.Options{File: filepath.Join(dir, "mcp.json"), Keys: safe, Runner: shop.Runner(), Home: home})
	if err != nil {
		return err
	}
	defer tooling.Close()
	shop.Servers = tooling
	far, err := holder.Open(holder.Options{File: servers(dir)})
	if err != nil {
		return err
	}
	defer far.Close()
	seen := afar.Watch(far)
	defer seen.Close()
	desk, err := orchestrator.New(home, seen, tooling)
	if err != nil {
		return err
	}
	tell := func(title, text string) { log.Printf("to the person: %s", title) }
	if notify {
		tell = desktop.Tell
	}
	c, err := core.Open(dir, providers, shop, desk, tell, try != nil)
	if err != nil {
		return err
	}
	go seen.Serve(ctx, c, c.Free)
	go c.TellMCP(ctx, tooling.Changed)
	sock := client.Socket(dir)
	os.Remove(sock) // left over from a crash; the lock says nobody uses it
	ln, err := net.Listen("unix", sock)
	if err != nil {
		c.Close()
		return err
	}
	if err := leave(dir); err != nil {
		log.Printf("other computers cannot reach this Swarm: %v", err)
	}
	updates := dev.New(dir, releases, c, shop.Take, tell)
	delivers := deliver.New(dir, c, shop)
	commit, changed := dev.Commit()
	type conn struct{}
	asks := func(from net.Conn) bool { return shop.Asks(from) || delivers.Asks(from) }
	type caller struct {
		net.Conn
		agent bool // when it connected: another process can have its number later
	}
	byAgent := func(ctx context.Context) bool {
		from, ok := ctx.Value(conn{}).(caller)
		return !ok || from.agent || asks(from.Conn)
	}
	srv := &http.Server{Handler: api.Handler(c, desk, commit, changed, updates, delivers, tooling, far, byAgent), ReadHeaderTimeout: 10 * time.Second,
		ConnContext: func(ctx context.Context, from net.Conn) context.Context {
			return context.WithValue(ctx, conn{}, caller{from, asks(from)})
		}}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	log.Printf("Swarm %s is running in %s", cmp.Or(dev.Release(), api.Version), dir)
	go updates.Run(ctx, try)
	delivering, endDelivering := context.WithCancel(context.Background())
	delivered := make(chan struct{})
	go func() {
		defer close(delivered)
		delivers.Run(delivering)
	}()
	over := false
	select {
	case <-ctx.Done():
		dev.End(dir)
	case err = <-failed:
	case <-updates.Ready:
		over = true
	}
	runtime.KeepAlive(spare)
	endDelivering()
	<-delivered
	c.Close()
	tooling.Close()
	seen.Close()
	far.Close()
	end, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if srv.Shutdown(end) != nil {
		srv.Close()
	}
	if over {
		if ctx.Err() == nil {
			return updates.HandOver(l)
		}
		dev.End(dir)
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// autostart makes Swarm start with the computer (on), no longer (off), or says which it is.
func autostart(dir, want string) error {
	switch want {
	case "on", "off":
		if want == "on" { // or it would fail at each sign-in, in place of the one that works
			if err := core.Opens(dir); err != nil {
				return fmt.Errorf("this Swarm cannot use %s, so nothing was changed: %w", dir, err)
			}
		}
		program, err := dev.Program()
		if err != nil {
			return err
		}
		if err := desktop.SetStarts(want == "on", program, "daemon", "--notify", "--dir", dir); err != nil {
			return err
		}
	case "":
	default:
		return fmt.Errorf("autostart is on or off, not %q", want)
	}
	if desktop.Starts() {
		fmt.Println("on")
	} else {
		fmt.Println("off")
	}
	return nil
}

// startService starts the service of swarm autostart if that is for this folder, and waits until Swarm answers. The app
// asks this before it starts Swarm itself, so that there are not two ways.
func startService(dir string) error {
	c := client.New(dir)
	is, err := desktop.Start(dir, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := c.Status(ctx)
		return err == nil
	})
	if err != nil {
		return err
	}
	if is {
		fmt.Println("started")
	} else {
		fmt.Println("none")
	}
	return nil
}

func status(dir string) error {
	s, err := client.New(dir).Status(context.Background())
	if err != nil {
		return fmt.Errorf("Swarm is not running in %s", dir)
	}
	fmt.Printf("Swarm %s is running: %d working, %d clients connected\n", s.Version, s.Running, s.Clients)
	fmt.Println(commit(s))
	if s.Dev.On {
		fmt.Println(entry(devState(s), ""))
	}
	if s.Release != nil {
		fmt.Println(entry(releaseState(*s.Release), ""))
	}
	if err := deliveries(client.New(dir), s.Deliveries); err != nil {
		return err
	}
	list, _, err := client.New(dir).Sessions(context.Background(), 1000)
	if err != nil {
		return err
	}
	for _, a := range list {
		if a.Status != wire.Running {
			continue
		}
		what := "agent"
		if a.Kind == wire.Chat {
			what = "Orchestrator"
		}
		for _, w := range []struct {
			is   bool
			what string
		}{{a.Asks != nil, "waits for your OK"}, {a.Rests > 0, "waits for the plan"}, {a.Merging, "its work goes in"}, {a.Late, "over its time"}} {
			if w.is {
				what += ", " + w.what
			}
		}
		took := time.Since(time.UnixMilli(a.Since)).Round(time.Second).String()
		if a.Kind == wire.Task {
			took = a.Spent.String()
		}
		fmt.Println(entry(fmt.Sprintf("%s  %-50s %6s  $%.2f  %s", a.ID, clean(short(a.Title, 200)), took, float64(a.Cost)/1e9, what), "  "))
	}
	if o, err := client.New(dir).Companion(context.Background()); err == nil { // an older Swarm has none
		if o.Session.Status == wire.Running {
			fmt.Printf("  %s  the companion answers\n", o.Session.ID)
		}
		if o.Waits > 0 {
			fmt.Printf("%d waiting for you\n", o.Waits)
		}
	}
	return nil
}

// stop stops one agent, a chat with its agents, or everything.
func stop(dir, session string) error {
	c, ctx := client.New(dir), context.Background()
	if session != "" {
		s, err := c.Session(ctx, session)
		if err != nil {
			return err
		}
		if s.Kind != wire.Chat {
			_, err = c.Stop(ctx, session)
			return err
		}
	}
	n, err := c.StopAll(ctx, session)
	if err != nil {
		return err
	}
	fmt.Printf("%d stopped. Their work so far is kept, and a message lets each go on.\n", n)
	if session == "" {
		fmt.Println("Automations are paused, until you let them go on in the app.")
	}
	return nil
}

func check(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "swarm.db")); err != nil {
		return err
	}
	l, err := lock(dir)
	if err != nil {
		return err
	}
	defer l.Close()
	look := core.Check
	if dev.IsTrial(dir) {
		look = core.Trial
	}
	bad, err := look(dir)
	if err != nil {
		return err
	}
	for _, b := range bad {
		fmt.Println(b)
	}
	if len(bad) > 0 {
		return fmt.Errorf("%d problems", len(bad))
	}
	fmt.Println("no problems")
	return nil
}
