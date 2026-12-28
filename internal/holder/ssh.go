package holder

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/internal/run"
)

// patience is how long ssh may take until it is in. Somebody may have to touch a key.
const patience = time.Minute

// options never let ssh ask anything, notice within 20 seconds that the other side is gone, and keep away what else
// the person's own settings may want for this computer. Nobody can share the connection: that would be a file through
// which any program of the person gets in.
var options = []string{"-T", "-a", "-x", "-S", "none", "-o", "ControlMaster=no", "-o", "ControlPersist=no", "-o", "BatchMode=yes", "-o", "ConnectTimeout=20",
	"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3", "-o", "RemoteCommand=none", "-o", "PermitLocalCommand=no"}

// there says which time zone it has and where the home folder is, and becomes the small part of Swarm that leads
// on, see link.go. A Swarm from before has none.
const there = `exec sh -c 'date +"swarm-zone %z"; printf "swarm-home %s\n" "$HOME"; p="$HOME/.swarm/program"; if "$p" link check </dev/null >/dev/null 2>&1; then echo swarm-link; exec "$p" link; fi; echo swarm-old'`

// way leads to Swarm on another computer.
type way struct {
	to         http.RoundTripper
	home, zone string
	old        bool // through a file, as Swarm there is from before
	gone       <-chan struct{}
	end        func()
}

// no says why there is no way, for the person, and whether another try would be refused as well: a server
// may lock out who tries too often.
type no struct {
	why      string
	hopeless bool
	old      bool // Swarm there is from before it could lead on
}

func (n no) Error() string { return n.why }

// program is an ssh that runs.
type program struct {
	cmd  *exec.Cmd
	said words
	gone chan struct{}
}

// words keeps the end of what ssh says.
type words struct {
	mu sync.Mutex
	b  []byte
}

func (w *words) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.b = append(w.b, b...)
	if len(w.b) > 1<<16 {
		w.b = bytes.Clone(w.b[len(w.b)-1<<15:])
	}
	return len(b), nil
}

func (w *words) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.ToValidUTF8(string(w.b), "")
}

func start(env, args []string, own *os.File) (*program, error) {
	p := &program{cmd: exec.Command("ssh", args...), gone: make(chan struct{})}
	p.cmd.Env = append(run.Environ(), env...)
	if own != nil {
		p.cmd.Stdin, p.cmd.Stdout = own, own
	}
	p.cmd.Stderr, p.cmd.SysProcAttr = &p.said, endsWithThis()
	p.cmd.WaitDelay = time.Second // a program that ssh goes through can hold on to its output
	if err := p.cmd.Start(); err != nil {
		return nil, no{why: fmt.Sprintf("ssh could not be started: %v", err)}
	}
	go func() {
		p.cmd.Wait()
		close(p.gone)
	}()
	return p, nil
}

func (p *program) ends(within time.Duration) bool {
	select {
	case <-p.gone:
		return true
	case <-time.After(within):
		return false
	}
}

// end ends all of it: a server can be reached through another program that ssh starts.
func (p *program) end() {
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
	if !p.ends(time.Second) {
		syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		<-p.gone
	}
}

// pair gives both ends of a line between two programs. It has no name, and Linux lets no other program open it,
// which it would with a pipe.
func pair() (ours net.Conn, theirs *os.File, err error) {
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fds[0]), "ssh")
	defer f.Close()
	theirs = os.NewFile(uintptr(fds[1]), "ssh")
	if ours, err = net.FileConn(f); err != nil {
		theirs.Close()
	}
	return ours, theirs, err
}

// connect gives a way over which Swarm there has answered. To an older one there is only one if an app is open.
func connect(ctx context.Context, address string, env []string, app bool) (*way, error) {
	ours, theirs, err := pair()
	if err != nil {
		return nil, err
	}
	p, err := start(env, append(options[:len(options):len(options)], "-o", "ClearAllForwardings=yes", "--", address, there), theirs)
	theirs.Close()
	if err != nil {
		ours.Close()
		return nil, err
	}
	end := func() { ours.Close(); p.end() }
	stop := context.AfterFunc(ctx, func() { ours.Close() })
	ours.SetReadDeadline(time.Now().Add(patience))
	w := &way{gone: p.gone, end: end}
	r, last := bufio.NewReader(ours), ""
	for last != "swarm-link" && last != "swarm-old" {
		b, err := r.ReadSlice('\n') // what the person's shell says there comes first
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			said := ""
			if !errors.Is(err, os.ErrDeadlineExceeded) && p.ends(time.Second) {
				said = p.said.String()
			}
			end()
			return nil, refusal(address, said)
		}
		last = strings.TrimSpace(string(b))
		if v, ok := strings.CutPrefix(last, "swarm-zone "); ok {
			w.zone = v
		} else if v, ok := strings.CutPrefix(last, "swarm-home "); ok {
			w.home = v
		}
	}
	if !stop() {
		end()
		return nil, ctx.Err()
	}
	ours.SetReadDeadline(time.Time{})
	if last == "swarm-old" {
		end()
		if !app {
			return nil, no{why: fmt.Sprintf("Swarm on %s is older. Until it is updated, it is only reached while the app is open.", address), hopeless: true, old: true}
		}
		return throughFile(ctx, address, env, w)
	}
	w.to = over(read{ours, r})
	if !answers(ctx, w.to) {
		end()
		return nil, silence(address, "")
	}
	return w, nil
}

// throughFile leads to a Swarm that cannot lead on by itself: ssh makes a socket here for it.
func throughFile(ctx context.Context, address string, env []string, w *way) (*way, error) {
	at := os.Getenv("XDG_RUNTIME_DIR")
	if i, err := os.Stat(at); at == "" || err != nil || !i.IsDir() {
		at = os.TempDir()
	}
	dir, err := os.MkdirTemp(at, "swarm-") // for this user only, and short, as the path of a socket has to be
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, "s")
	p, err := start(env, append(options[:len(options):len(options)], "-N", "-L", sock+":"+w.home+"/.swarm/swarm.sock", "--", address), nil)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	w.to, w.old, w.gone = toSocket(sock), true, p.gone
	w.end = func() { p.end(); os.RemoveAll(dir) }
	for end := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if ctx.Err() != nil || time.Now().After(end) || p.ends(0) {
			said := p.said.String()
			w.end()
			return nil, refusal(address, said)
		}
	}
	if !answers(ctx, w.to) {
		said := p.said.String()
		w.end()
		return nil, silence(address, said)
	}
	return w, nil
}

// answers says whether Swarm is at the end of a way.
func answers(ctx context.Context, to http.RoundTripper) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, "GET", "http://swarm/v1/status", nil)
	if err != nil {
		return false
	}
	a, err := to.RoundTrip(q)
	if err != nil {
		return false
	}
	defer a.Body.Close()
	_, err = io.Copy(io.Discard, a.Body)
	return err == nil && a.StatusCode == http.StatusOK
}

// silence is ssh being in without an answer of Swarm.
func silence(address, said string) no {
	if strings.Contains(said, "prohibited") {
		return no{why: address + " does not let ssh lead to Swarm. Its setting AllowStreamLocalForwarding has to allow it, or Swarm there has to be updated."}
	}
	return no{why: address + " is there, but Swarm does not run on it."}
}

func refusal(address, said string) no {
	line := lastLine(said)
	for _, w := range []string{"Permission denied", "Host key verification failed", "Too many authentication failures"} {
		if strings.Contains(line, w) {
			return no{why: fmt.Sprintf("Cannot reach %s. ssh says: %s Try “ssh %[1]s” in a terminal once.", address, line), hopeless: true}
		}
	}
	if line == "" {
		return no{why: address + " does not answer."}
	}
	return no{why: fmt.Sprintf("Cannot reach %s. ssh says: %s", address, line)}
}

// lastLine is the last thing that ssh said. If it goes through another program that failed, that one knows
// more than ssh, whose last line is only that nobody is there.
func lastLine(said string) (line string) {
	for l := range strings.Lines(said) {
		if l = strings.TrimSpace(l); l != "" && (line == "" || !strings.Contains(l, "UNKNOWN port")) {
			line = l
		}
	}
	if line = strings.TrimRight(strings.TrimPrefix(line, "ssh: "), "."); line == "" {
		return ""
	}
	return line + "."
}
