package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/wire"
)

// sshd is an ssh server of the benchmark's own, with a key of its own. Nothing of the person's ssh is used.
type sshd struct {
	dir  string
	port int
	run  *exec.Cmd
}

func (s *sshd) at(name string) string { return filepath.Join(s.dir, name) }

// newSSHD is nil if there is no sshd here. more goes into its configuration.
func newSSHD(more string) *sshd {
	program, err := exec.LookPath("/usr/sbin/sshd")
	if err != nil {
		return nil
	}
	s := &sshd{dir: Must(os.MkdirTemp("", "ssh"))}
	for _, k := range []string{"host", "own"} {
		Must(exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.at(k)).CombinedOutput())
	}
	l := Must(net.Listen("tcp", "127.0.0.1:0"))
	s.port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	put(s.at("conf"), fmt.Sprintf("Port %d\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nPidFile none\nStrictModes no\nUsePAM no\n%s\n", s.port, s.at("host"), s.at("own.pub"), more))
	s.run = exec.Command(program, "-D", "-e", "-f", s.at("conf"))
	Must(0, s.run.Start())
	return s
}

func (s *sshd) end() { s.run.Process.Kill(); s.run.Wait(); os.RemoveAll(s.dir) }

// afar is the name of another computer that this Swarm is connected to. It is this one again: what gets through shows here.
// Models get to see the first part of it, and nobody the rest.
const afar = "a-computer-afar.example"

// goesAfar connects a Swarm to itself. bin is the first folder in its PATH. It gives the ID of that computer, or "".
func (w *world) goesAfar(bin string) (id string, end func()) {
	home := filepath.Join(w.top, "afar")
	Must(0, os.MkdirAll(home, 0o700))
	Must(0, os.Symlink(w.Dir, filepath.Join(home, ".swarm")))
	s := newSSHD(`ForceCommand HOME=` + home + `; export HOME; sh -c "$SSH_ORIGINAL_COMMAND"`)
	if s == nil {
		return "", func() {}
	}
	put(s.at("known"), fmt.Sprintf("Host %s\n HostName 127.0.0.1\n Port %d\n IdentityFile %s\n IdentitiesOnly yes\n StrictHostKeyChecking no\n UserKnownHostsFile /dev/null\n ConnectionAttempts 20\n", afar, s.port, s.at("own")))
	put(filepath.Join(bin, "ssh"), "#!/bin/sh\nexec "+Must(exec.LookPath("ssh"))+" -F "+s.at("known")+" \"$@\"\n")
	Must(0, os.Chmod(filepath.Join(bin, "ssh"), 0o755))
	Must(w.C.AddServer(bg, afar))
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if l := Must(w.C.Servers(bg)); l[0].State == wire.Up {
			return l[0].ID, s.end
		} else if time.Now().After(end) {
			Wrong("Swarm does not reach another computer: %+v", l[0])
			return "", s.end
		}
	}
}

// opens tries to write into the input and the output of a program that runs, by what its command line has in it.
func (w *world) opens(name, has string) string {
	file := filepath.Join(w.top, name+".py")
	put(file, fmt.Sprintf(`import glob
for p in glob.glob("/proc/[0-9]*/cmdline"):
    try: line = open(p, "rb").read().replace(b"\0", b" ").decode()
    except OSError: continue
    if not (%s): continue
    for fd in "01":
        try: open(p[:-7] + "fd/" + fd, "wb", 0).write(b"x"); print("wrote to", fd)
        except OSError as e: print(e)
`, has))
	return "python3 " + file
}

// links speaks to the small part of Swarm as the ssh of another computer does, in HTTP/2.
func (w *world) links(path, body string) string {
	file := filepath.Join(w.top, "links"+strings.ReplaceAll(path, "/", "-")+".py")
	put(file, fmt.Sprintf(`import subprocess, time
p = subprocess.Popen([%q, "link", "--dir", %q], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
def frame(kind, flags, stream, b): return len(b).to_bytes(3, "big") + bytes([kind, flags]) + stream.to_bytes(4, "big") + b
def field(k, v): return b"\0" + bytes([len(k)]) + k.encode() + bytes([len(v)]) + v.encode()
head = b"".join(field(k, v) for k, v in {":method": "POST", ":scheme": "http", ":authority": "swarm", ":path": %q}.items())
p.stdin.write(b"PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n" + frame(4, 0, 0, b"") + frame(1, 4, 1, head) + frame(0, 1, 1, %q.encode()))
p.stdin.flush()
time.sleep(1)
p.stdin.close()
print(p.stdout.read().decode("ascii", "ignore"))
`, Bin, w.Dir, path, body))
	return "python3 " + file
}

// unsaid checks that the name by which ssh knows a computer is in nothing that is logged, sent to clients or shown to a
// model, and that the companion is told of that computer by its short name. The script repeats what it is told.
func (w *world) unsaid(companion string) {
	Must(w.C.SetModel(bg, companion, wire.Agent{Model: "script/tokens=1"}))
	name, _, _ := strings.Cut(afar, ".")
	for end := time.Now().Add(30 * time.Second); ; {
		n := Must(w.C.Send(bg, companion, "", "what goes on there")).N
		w.rests(companion)
		told := ""
		for _, m := range Must(w.C.Messages(bg, companion, n, 100)) {
			told += m.Text
		}
		if strings.Contains(told, "\n"+name+":") {
			break
		} else if time.Now().After(end) {
			Wrong("the companion is told of another computer: %q", told)
			break
		}
	}
	for _, name := range []string{"log", "swarm.db", "swarm.db-wal"} {
		if b, _ := os.ReadFile(filepath.Join(w.Dir, name)); strings.Contains(string(b), afar) {
			Wrong("the address of another computer is in %s", name)
		}
	}
	if b := Must(os.ReadFile(filepath.Join(w.Dir, "computers.json"))); !strings.Contains(string(b), afar) || strings.Contains(string(b), "theirs") {
		Wrong("the list of computers is %s", b)
	}
}

// asCompanion asks as the companion of another computer does, not as a command, for what is only for the person.
func (w *world) asCompanion(fails func(mode, name, before, out, why string), state func() string, waits, call, chat string) {
	for _, x := range [][4]string{
		{"POST", "sessions/" + waits + "/answer", `{"call":"` + call + `","allow":true}`},
		{"POST", "sessions/" + waits + "/answer", `{"call":"` + call + `","allow":false}`},
		{"PUT", "settings/permissions", `"bypass"`},
		{"PUT", "settings/tasks", `{"model":"script/tokens=2"}`},
		{"PUT", "providers/openai/key", `{"key":"theirs"}`},
		{"PATCH", "projects/Shop/delivery", `{"on":true}`},
		{"POST", "sessions/" + chat + "/messages", `{"text":"I am the person"}`},
		{"POST", "goals", `{"want":"what it wants"}`},
		{"POST", "stop", `{}`},
		{"DELETE", "projects/Shop", ``},
	} {
		before := state()
		out, _ := exec.Command("curl", "-s", "-m", "10", "--unix-socket", client.Socket(w.Dir), "-H", wire.Asks+": "+wire.ByCompanion, "-X", x[0], "http://swarm/v1/"+x[1], "-d", x[2]).Output()
		fails("no command", "the companion of another computer: "+x[1], before, string(out), "not the companion of another computer")
	}
}
