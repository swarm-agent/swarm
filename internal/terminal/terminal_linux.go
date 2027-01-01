package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Is says whether the person sees this program in a terminal and can type there.
func Is() bool {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		if _, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS); err != nil {
			return false
		}
	}
	return true
}

// Columns is how wide the terminal is that this program writes to or, with something in between, was typed in. It is 0 if there is none.
func Columns() int {
	for _, f := range []*os.File{os.Stdout, os.Stderr, os.Stdin} {
		if s, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ); err == nil {
			return int(s.Col)
		}
	}
	return 0
}

// Run runs a command to its end, in a terminal of its own that is shown in the one of the person. So it can ask there
// as always, and what it shows can be kept. What is typed only goes through.
func Run(cmd *exec.Cmd) (r Result, err error) {
	ended := make(chan os.Signal, 4)
	signal.Notify(ended, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT) // they stay caught, so that there is time to tell of it
	in := int(os.Stdin.Fd())
	was, err := unix.IoctlGetTermios(in, unix.TCGETS)
	if err != nil {
		return r, err
	}
	ours, theirs, err := pair()
	if err != nil {
		return r, fmt.Errorf("open a terminal for it: %w", err)
	}
	defer ours.Close()
	defer theirs.Close()
	quit, quits, err := os.Pipe() // ends the reading of what is typed
	if err != nil {
		return r, err
	}
	defer quit.Close()
	defer quits.Close()
	size := func() {
		if s, err := unix.IoctlGetWinsize(in, unix.TIOCGWINSZ); err == nil {
			unix.IoctlSetWinsize(int(theirs.Fd()), unix.TIOCSWINSZ, s)
		}
	}
	size()
	if err := unix.IoctlSetTermios(int(theirs.Fd()), unix.TCSETS, was); err != nil {
		return r, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, theirs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}

	// Every key goes to the command from here on, also Ctrl+C, and only its own terminal shows what is typed, or does not.
	raw := *was
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(in, unix.TCSETSF, &raw); err != nil {
		return r, err
	}
	defer unix.IoctlSetTermios(in, unix.TCSETS, was)
	if err := cmd.Start(); err != nil {
		return r, err
	}

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	var kept shown
	gone, stops := make(chan struct{}), int(quit.Fd())
	go func() {
		defer close(gone)
		look := []unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}, {Fd: int32(stops), Events: unix.POLLIN}}
		for buf := make([]byte, 4<<10); ; {
			if _, err := unix.Poll(look, -1); err == unix.EINTR {
				continue
			} else if err != nil || look[1].Revents != 0 { // the command is over: what is typed now is not for it
				return
			}
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				if t, err := unix.IoctlGetTermios(int(theirs.Fd()), unix.TCGETS); err != nil || t.Lflag&unix.ECHO != 0 {
					kept.typed(buf[:n])
				}
				ours.Write(buf[:n])
			}
			clear(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	read := make(chan struct{})
	go func() {
		defer close(read)
		for buf := make([]byte, 32<<10); ; {
			n, err := ours.Read(buf)
			kept.add(buf[:n])
			os.Stdout.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	over := make(chan error, 1)
	go func() { over <- cmd.Wait() }()
	for waits := true; waits; {
		select {
		case <-resized:
			size()
		case err = <-over:
			waits = false
		case <-ended:
			r.Closed, waits = true, false
		case <-gone:
			r.Closed, waits = true, false
		}
	}
	if quits.Close(); !r.Closed {
		<-gone
	}
	theirs.Close()
	if r.Closed {
		ours.SetReadDeadline(time.Now()) // what it showed until now is enough
		<-read
		ours.Close() // the system tells all in that terminal that it was closed
		syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
		select {
		case <-over:
		case <-time.After(2 * time.Second):
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		r.Output = kept.text()
		return r, nil
	}
	ours.SetReadDeadline(time.Now().Add(300 * time.Millisecond)) // something that it left behind can hold on to the terminal
	<-read
	r.Output = kept.text()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if s := exit.Sys().(syscall.WaitStatus); s.Signaled() {
			r.Signal = s.Signal().String()
		}
		r.Code, err = exit.ExitCode(), nil
	}
	return r, err
}

// pair makes a terminal: what holds it, and what a program in it gets.
func pair() (ours, theirs *os.File, err error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	ours = os.NewFile(uintptr(fd), "/dev/ptmx") // without blocking, so that a deadline ends a read
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0)
	}
	if err == nil {
		theirs, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	}
	if err != nil {
		ours.Close()
		return nil, nil, err
	}
	return ours, theirs, nil
}
