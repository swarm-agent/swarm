package fence

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
)

// insideWord tells Swarm's own program that it is started inside a fence.
const insideWord = "inside-the-fence"

// Where the parts of Swarm are inside.
const (
	helperInside = "/run/swarm/swarm"
	socketInside = "/run/swarm/net.sock"
)

// A port that programs seldom use. Every command has a network of its own, so
// the same port is free in each.
const proxyAddress = "127.0.0.1:61080"

var proxyEnv = []string{
	"HTTP_PROXY=http://" + proxyAddress, "HTTPS_PROXY=http://" + proxyAddress, "http_proxy=http://" + proxyAddress, "https_proxy=http://" + proxyAddress,
	"NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1",
	"NODE_USE_ENV_PROXY=1", // or Node's own fetch does not use it
}

// Inside has to be the first thing the program does. If it was started inside a
// fence, it opens the way to the proxy, runs the command and never returns.
func Inside() {
	if len(os.Args) < 3 || os.Args[1] != insideWord {
		return
	}
	ln, err := net.Listen("tcp", proxyAddress)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Swarm: no internet for this command:", err)
	} else {
		go forward(ln)
	}
	cmd := exec.Command(os.Args[2], os.Args[3:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		os.Exit(0)
	case errors.As(err, &exit):
		if s, ok := exit.Sys().(syscall.WaitStatus); ok && s.Signaled() {
			os.Exit(128 + int(s.Signal()))
		}
		os.Exit(exit.ExitCode())
	default:
		fmt.Fprintln(os.Stderr, "Swarm:", err)
		os.Exit(127)
	}
}

func forward(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			out, err := net.Dial("unix", socketInside)
			if err != nil {
				return
			}
			defer out.Close()
			pipe(c, bufio.NewReader(c), out)
		}()
	}
}
