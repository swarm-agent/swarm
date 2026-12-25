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
	waits  func(bool) // is told when a command waits for its turn, and when it has it

	mu   sync.Mutex // the copy is also shrunk while the agent thinks
	copy *repo.Copy
	outs int // outputs that were kept in full

	unfinished bool // the agent says so
}

func (b *bench) Branch() string         { return b.copy.Branch }
func (b *bench) System() string         { return b.system }
func (b *bench) Tools() []provider.Tool { return tools.Offer(b.tools) }

// Judged gives the command of a call, with the setup if that runs before it.
func (b *bench) Judged(call provider.Call) (permit.Command, bool) {
	line, ok := tools.Line(call)
	if !ok {
		return permit.Command{}, false
	}
	if !b.isSetUp() {
		line = b.env.Setup + "\n" + line
	}
	return permit.Command{Line: line, Title: b.title, Repo: b.copy.Repo.Root, Copy: b.copy.Dir, Tmp: b.copy.Tmp}, true
}

func (b *bench) Run(ctx context.Context, call provider.Call) provider.Result {
	return tools.Run[tools.Place](ctx, b.tools, b, call)
}

func (b *bench) Unfinished() bool {
	was := b.unfinished
	b.unfinished = false
	return was
}

// NotDone is what the tool of that name says.
func (b *bench) NotDone() { b.unfinished = true }

// Save puts all work on the branch. It says whether there is any.
func (b *bench) Save(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, saveTime, errors.New("it took too long"))
	defer cancel()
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
	p, err := b.inCopy(p)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.Write(ctx, p, text)
}

func (b *bench) IsDir(ctx context.Context, p string) bool {
	p, err := b.inCopy(p)
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.IsDir(ctx, p)
}

func (b *bench) List(ctx context.Context, p string) ([]string, error) {
	p, err := b.inCopy(p)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.copy.List(ctx, p)
}

func (b *bench) Search(ctx context.Context, pattern, p, files string) ([]string, error) {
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

// Command waits for its turn and for room, opens the whole copy and runs a line of shell.
func (b *bench) Command(ctx context.Context, line string, limit time.Duration) (string, error) {
	done, err := b.w.turns.take(ctx, b.waits)
	if err != nil {
		return "", err
	}
	defer done()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.w.place(ctx, b); err != nil {
		return "", err
	}
	if err := b.w.room(); err != nil {
		return "", err
	}
	if err := b.copy.Fill(ctx); err != nil {
		return "", err
	}
	problem, err := b.setUp(ctx)
	if err != nil {
		return "", err
	}
	text, err := b.shell(ctx, line, limit)
	return problem + text, err
}

const setupTime = 20 * time.Minute

// setUp runs the setup of the environment once in a new copy. If that fails, the
// agent hears why, together with what its own command did: it may be able to help.
func (b *bench) setUp(ctx context.Context) (problem string, err error) {
	if b.isSetUp() {
		return "", nil
	}
	text, failed := b.shell(ctx, b.env.Setup, setupTime)
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err := os.WriteFile(b.setupMark(), []byte(b.env.Setup), 0o600); err != nil {
		return "", err
	}
	if failed != nil {
		problem = fmt.Sprintf("(the setup of the environment %s failed: %v)\n%s\n(your command:)\n", b.env.Name, failed, text)
	}
	return problem, nil
}

// setupMark is a file beside what the agent works with, gone with the copy.
func (b *bench) setupMark() string { return b.copy.Tmp + ".setup" }

func (b *bench) isSetUp() bool {
	if b.env == nil || b.env.Setup == "" {
		return true
	}
	done, err := os.ReadFile(b.setupMark())
	return err == nil && string(done) == b.env.Setup
}

// shell runs lines in a copy that is open.
func (b *bench) shell(ctx context.Context, line string, limit time.Duration) (string, error) {
	b.outs++
	out, err := newOutput(b.copy.Tmp, fmt.Sprintf("output-%d.txt", b.outs))
	if err != nil {
		return "", err
	}
	in, cancel := context.WithTimeoutCause(ctx, limit, errTime)
	defer cancel()
	env := []string{"TMPDIR=" + b.copy.Tmp, "NO_COLOR=1", "PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "DEBIAN_FRONTEND=noninteractive", "SWARM_BASE=" + b.copy.Base}
	if b.env != nil {
		for k, v := range b.env.Variables {
			env = append(env, k+"="+v)
		}
	}
	code, err := b.w.runner.Run(in, run.Job{Args: run.Shell(line), Dir: b.copy.Dir, Env: env, Out: out, Heavy: true})
	text := out.done()
	switch {
	case errors.Is(err, errTime):
		err = fmt.Errorf("(stopped after %v: give it more seconds if it needs them)", limit)
	case err != nil:
	case code == run.Killed && b.w.runner.Memory > 0:
		err = fmt.Errorf("(killed, most likely because it used more than %.1f GB of memory)", float64(b.w.runner.Memory)/(1<<30))
	case code != 0:
		err = fmt.Errorf("(exit code %d)", code)
	}
	return text, err
}

// output keeps what a command writes: all of it in a file, and the start and the
// end in memory.
type output struct {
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
	n := len(p)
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

// done gives the text for the model. The file stays only if something is left out.
func (o *output) done() string {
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
