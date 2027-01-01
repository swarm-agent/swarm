package work

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"swarm/internal/core"
	"swarm/internal/mcp"
	"swarm/internal/permit"
	"swarm/internal/provider"
	"swarm/internal/repo"
	"swarm/internal/run"
	"swarm/internal/tools"
	"swarm/wire"
)

// bench is one agent's place.
type bench struct {
	w      *Workshop
	title  string
	system string
	env    *wire.Environment // nil without one
	tools  []tools.Tool[tools.Place]
	use    *mcp.Use
	job    core.Job
	waits  func(bool) // is told when the agent waits for a command that has not begun, and when that is over

	mu   sync.Mutex // the copy is also filled and shrunk beside the agent. No command holds it while it runs
	copy *repo.Copy
	uses int // commands that run in the copy or are about to; the lock of the workshop is for this

	commands // what runs beside the agent

	unfinished bool // the agent says so

	saw    permit.Command // that was judged last
	led    string         // the mark that it got then; empty if nobody has to look again
	astray bool           // that does not hold now, so it did not begin
}

func (b *bench) Branch() string         { return b.copy.Branch }
func (b *bench) System() string         { return b.system }
func (b *bench) Tools() []provider.Tool { return tools.Offer(b.tools) }

// Judged gives the command of a call, with the setup if that begins because of it, or the use of a tool of an MCP server.
func (b *bench) Judged(ctx context.Context, call provider.Call) (permit.Command, bool) {
	if cmd, ok := b.use.Judged(ctx, call); ok {
		cmd.Title = b.title
		return cmd, true
	}
	line, _, ok := tools.Line(call)
	if !ok {
		return permit.Command{}, false
	}
	if b.brings(line) {
		b.saw = b.judged(b.env.Setup + "\n" + line)
		b.saw.Apart = []string{b.env.Setup, line}
		return b.saw, true
	}
	b.saw = b.judged(line)
	return b.saw, true
}

func (b *bench) judged(line string) permit.Command {
	return permit.Command{Line: line, Title: b.title, Repo: b.copy.Repo.Root, Copy: b.copy.Dir, Tmp: b.copy.Tmp, Files: b.job.Files.Dir(), Base: b.copy.Base}
}

func (b *bench) Run(ctx context.Context, call provider.Call, led string) provider.Result {
	b.heard()
	b.led, b.astray = led, false
	r := tools.Run[tools.Place](ctx, b.tools, b, call)
	b.Unhold()
	if ctx.Err() == nil && !b.astray {
		r.Text = b.WithNews(r.Text)
	}
	return r
}

func (b *bench) Astray() bool { return b.astray }

func (b *bench) Repeats(call provider.Call) bool { return tools.Looks(call) || mcp.Looks(call) }

func (b *bench) Unfinished() bool {
	was := b.unfinished
	b.unfinished = false
	return was
}

// NotDone is what the tool of that name says.
func (b *bench) NotDone() { b.unfinished = true }

func (b *bench) Ask(ctx context.Context, in tools.AskInput) (string, error) {
	q, err := b.job.Ask(ctx, wire.NewQuestion{Text: in.Question, Choices: in.Choices, Files: in.Files, Waits: in.Waits})
	return q.ID, err
}

func (b *bench) Give(ctx context.Context, command, why string, waits bool) (string, error) {
	q, err := b.job.Ask(ctx, wire.NewQuestion{Text: why, Command: command, Waits: waits})
	return q.ID, err
}

func (b *bench) Browser() tools.Chrome { return b.job.Browser }

func (b *bench) TakeBack(ctx context.Context, question, why string) error {
	return b.job.TakeBack(ctx, question, why)
}

// Save puts all work on the branch. It says whether there is any.
func (b *bench) Save(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, saveTime, errors.New("it took too long"))
	defer cancel()
	b.halt(true)
	b.mu.Lock()
	defer b.mu.Unlock()
	some, err := b.copy.Save(ctx, heading(b.title))
	if err != nil {
		return false, fmt.Errorf("the work is not on its branch yet, but still in %s: %w", b.copy.Dir, err)
	}
	return some, nil
}

// heading is the first line of a commit.
func heading(title string) string {
	if title, _, _ = strings.Cut(strings.TrimSpace(title), "\n"); title == "" {
		return "Work by a Swarm agent"
	}
	return title
}

// Leave deletes the copy. Save it first.
func (b *bench) Leave() error {
	b.halt(true)
	b.w.mu.Lock()
	if b.w.forget(b) {
		b.w.going++
		defer b.w.went()
	}
	b.w.mu.Unlock()

	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.Remove()
}

func (b *bench) shrink() { // mu is held
	if err := b.copy.Shrink(context.Background()); err != nil {
		log.Printf("make the copy in %s small again: %v", b.copy.Dir, err)
	}
}

// What follows is what the tools ask for.

// inTmp says whether a path is in the agent's folder for scratch files, and which file
// it is.
func (b *bench) inTmp(p string) (string, bool) {
	return strings.CutPrefix(path.Clean(p), b.copy.Tmp+"/")
}

// inCopy turns a path that the agent gave into one inside the copy.
func (b *bench) inCopy(p string) (string, error) {
	if path.IsAbs(p) {
		rel, err := filepath.Rel(b.copy.Dir, p)
		if err != nil || !filepath.IsLocal(rel) {
			return "", fmt.Errorf("%s is outside your copy of the repository, %s. bash can look at files elsewhere", p, b.copy.Dir)
		}
		return rel, nil
	}
	if p = path.Clean(p); !filepath.IsLocal(p) {
		return "", fmt.Errorf("%s is outside your copy of the repository", p)
	}
	return p, nil
}

func (b *bench) Read(ctx context.Context, p string) (string, error) {
	if b.job.Files.Has(p) {
		return b.job.Files.Read(p)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if name, ok := b.inTmp(p); ok {
		root, err := os.OpenRoot(b.copy.Tmp)
		if err != nil {
			return "", err
		}
		defer root.Close()
		return repo.ReadIn(root, name)
	}
	p, err := b.inCopy(p)
	if err != nil {
		return "", err
	}
	return b.copy.Read(ctx, p)
}

func (b *bench) Write(ctx context.Context, p, text string) error {
	if err := b.mayChange(); err != nil {
		return err
	}
	if b.job.Files.Has(p) {
		return b.job.Files.Write(p, text)
	}
	p, err := b.inCopy(p)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.Write(ctx, p, text)
}

func (b *bench) IsDir(ctx context.Context, p string) bool {
	if b.job.Files.Has(p) {
		return b.job.Files.IsDir(p)
	}
	p, err := b.inCopy(p)
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.IsDir(ctx, p)
}

func (b *bench) List(ctx context.Context, p string) ([]string, error) {
	if b.job.Files.Has(p) {
		return b.job.Files.List(p)
	}
	p, err := b.inCopy(p)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.List(ctx, p)
}

func (b *bench) Search(ctx context.Context, pattern, p, files string) ([]string, error) {
	if b.job.Files.Has(p) {
		return b.job.Files.Search(ctx, pattern, p, files)
	}
	p, err := b.inCopy(p)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	found, err := b.copy.Search(ctx, pattern, p, files)
	list := make([]string, len(found))
	for i, m := range found {
		list[i] = m.String()
	}
	return list, err
}

// shell runs lines in a copy that is open, and shows in p how far they are.
// It does not if the mark led does not hold any more: see permit.Command.Holds.
func (b *bench) shell(ctx context.Context, line, led string, limit time.Duration, p *progress) (string, error) {
	if b.job.Files.Named(line) {
		defer b.job.Files.Uses()()
	}
	out, err := newOutput(b.copy.Tmp, outName(b.nextOut()))
	if err != nil {
		return "", err
	}
	b.cmu.Lock()
	p.out = out
	if p.since.IsZero() {
		p.since = time.Now()
	}
	b.cmu.Unlock()
	in, cancel := context.WithTimeoutCause(ctx, limit, errTime)
	defer cancel()
	env := []string{"NO_COLOR=1", "PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "DEBIAN_FRONTEND=noninteractive"}
	if b.env != nil {
		for k, v := range b.env.Variables {
			if permit.Variable(k, v) == "" {
				env = append(env, k+"="+v)
			}
		}
	}
	env = append(env, "TMPDIR="+b.copy.Tmp, "SWARM_BASE="+b.copy.Base, "SWARM_FILES="+b.job.Files.Dir())
	// Git in a command runs no program that the settings of a repository name for watching files, and takes a folder
	// for a bare repository only if the command names it with --git-dir or GIT_DIR.
	env = append(env, "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=safe.bareRepository", "GIT_CONFIG_VALUE_0=explicit", "GIT_CONFIG_KEY_1=core.fsmonitor", "GIT_CONFIG_VALUE_1=false")
	var left []string
	if !b.judged(line).Holds(led) { // as late as can be
		out.done()
		return "", errAstray
	}
	code, err := b.w.runner.Run(in, run.Job{Args: run.Shell(line), Dir: b.copy.Dir, Env: env, Out: out, Heavy: true, Left: &left})
	text := out.done()
	switch {
	case errors.Is(err, errTime):
		err = fmt.Errorf("(stopped after %v: give it more seconds if it needs them%s)", limit, named(". Still running then: ", left))
	case err != nil:
	case len(left) > 0:
		text = strings.TrimPrefix(text+named("\n(its shell has ended, so it is over. Left behind, and ended with it unless it says otherwise: ", left)+")", "\n")
	}
	switch {
	case err != nil:
	case code == run.Killed && b.w.runner.Memory > 0:
		err = fmt.Errorf("(killed, most likely because it used more than %.1f GB of memory)", float64(b.w.runner.Memory)/(1<<30))
	case code != 0:
		err = fmt.Errorf("(exit code %d)", code)
	}
	return text, err
}

// named puts the first few programs behind some words, or gives nothing if there are none.
func named(words string, programs []string) string {
	const most = 5
	if len(programs) == 0 {
		return ""
	}
	var list []string
	for _, p := range programs[:min(most, len(programs))] {
		list = append(list, short(p))
	}
	words += strings.Join(list, ", ")
	if more := len(programs) - most; more > 0 {
		words += fmt.Sprintf(" and %d more", more)
	}
	return words
}

// output keeps what a command writes: all of it in a file, and the start and the
// end in memory.
type output struct {
	mu         sync.Mutex // an agent that waits looks at it meanwhile
	wrote      time.Time  // the last time
	file       io.WriteCloser
	root       *os.Root
	name       string
	head, tail []byte
	size       int
}

const (
	headBytes = 8_000
	tailBytes = 16_000
	fileBytes = 20 << 20
)

func newOutput(dir, name string) (*output, error) {
	root, err := os.OpenRoot(dir) // an agent can put links here
	if err != nil {
		return nil, err
	}
	root.RemoveAll(name)
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		root.Close()
		return nil, err
	}
	return &output{file: f, root: root, name: name}, nil
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(p)
	o.wrote = time.Now()
	if o.size < fileBytes {
		o.file.Write(p) // if the disk is full, the rest still works
	}
	o.size += n
	if room := headBytes - len(o.head); room > 0 {
		room = min(room, len(p))
		o.head, p = append(o.head, p[:room]...), p[room:]
	}
	o.tail = append(o.tail, p...)
	if len(o.tail) > 4*tailBytes {
		o.tail = append([]byte(nil), o.tail[len(o.tail)-tailBytes:]...)
	}
	return n, nil
}

// last gives how much there is, since when nothing came, and the last lines.
func (o *output) last() (size int, wrote time.Time, lines string) {
	const most, long = 10, 200
	o.mu.Lock()
	text := string(o.tail)
	if len(o.tail) < most*long && o.size == len(o.head)+len(o.tail) {
		text = string(o.head) + text
	}
	size, wrote = o.size, o.wrote
	o.mu.Unlock()
	list := strings.Split(clean(text), "\n")
	list = list[max(0, len(list)-most):]
	for i, l := range list {
		if r := []rune(l); len(r) > long {
			list[i] = string(r[:long]) + "..."
		}
	}
	return size, wrote, strings.Join(list, "\n")
}

// done gives the text for the model. The file stays only if something is left out.
func (o *output) done() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	defer o.root.Close()
	o.file.Close()
	o.tail = o.tail[max(0, len(o.tail)-tailBytes):]
	left := o.size - len(o.head) - len(o.tail)
	if left <= 0 {
		o.root.Remove(o.name)
		return clean(string(o.head) + string(o.tail))
	}
	return fmt.Sprintf("%s\n(%d bytes left out here; all of it is in %s)\n%s", clean(string(o.head)), left, filepath.Join(o.root.Name(), o.name), clean(string(o.tail)))
}

// clean leaves out what only a terminal can show: bars that redraw themselves.
func clean(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "?"), "\r\n", "\n")
	if strings.Contains(s, "\r") {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			l = strings.TrimRight(l, "\r")
			lines[i] = l[strings.LastIndex(l, "\r")+1:]
		}
		s = strings.Join(lines, "\n")
	}
	return strings.TrimRight(strings.ReplaceAll(s, "\x00", ""), "\n")
}
