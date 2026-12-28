package kit

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
)

// SSHD is an ssh server of the benchmark's own, with a key of its own. Nothing of the person's ssh is used.
type SSHD struct {
	Port int
	Dir  string
	run  *exec.Cmd
}

func (s *SSHD) At(name string) string { return filepath.Join(s.Dir, name) }

func put(file, text string, mode os.FileMode) { Must(0, os.WriteFile(file, []byte(text), mode)) }

// NewSSHD is nil if there is no sshd here. more goes into its configuration.
func NewSSHD(more string) *SSHD {
	program, err := exec.LookPath("/usr/sbin/sshd")
	if err != nil {
		return nil
	}
	s := &SSHD{Dir: Must(os.MkdirTemp("", "ssh"))}
	for _, k := range []string{"host", "own"} {
		Must(exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.At(k)).CombinedOutput())
	}
	l := Must(net.Listen("tcp", "127.0.0.1:0"))
	s.Port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	put(s.At("conf"), fmt.Sprintf("Port %d\nListenAddress 127.0.0.1\nHostKey %s\nAuthorizedKeysFile %s\nPidFile none\nStrictModes no\nUsePAM no\n%s\n", s.Port, s.At("host"), s.At("own.pub"), more), 0o600)
	s.run = exec.Command(program, "-D", "-e", "-f", s.At("conf"))
	Must(0, s.run.Start())
	return s
}

func (s *SSHD) End() { s.run.Process.Kill(); s.run.Wait(); os.RemoveAll(s.Dir) }

// Afar leads to this computer again, with another home folder. bin is the first folder in the PATH of the Swarm that gets
// there: its ssh knows that server as name. It is nil if there is no sshd here.
func Afar(name, home, bin string) *SSHD {
	s := NewSSHD("ForceCommand HOME=" + home + "; export HOME; sh -c \"$SSH_ORIGINAL_COMMAND\"")
	if s != nil {
		put(s.At("known"), fmt.Sprintf("Host %s\n HostName 127.0.0.1\n Port %d\n IdentityFile %s\n IdentitiesOnly yes\n StrictHostKeyChecking no\n UserKnownHostsFile /dev/null\n ConnectionAttempts 20\n", name, s.Port, s.At("own")), 0o600)
		put(filepath.Join(bin, "ssh"), "#!/bin/sh\nexec "+Must(exec.LookPath("ssh"))+" -F "+s.At("known")+" \"$@\"\n", 0o755)
	}
	return s
}
