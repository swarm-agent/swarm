package main

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"syscall"

	"swarm/client"
	"swarm/internal/dev"
	"swarm/internal/holder"
)

// servers is where the list of other computers is, in Swarm's folder.
func servers(dir string) string { return filepath.Join(dir, "computers.json") }

// hold is what an app starts where no Swarm runs, to reach the other computers. With --server it is only for
// these, and keeps nothing.
func hold(args []string) error {
	f := flag.NewFlagSet("hold", flag.ContinueOnError)
	dir := f.String("dir", "", "")
	socket := f.String("socket", "", "")
	o := holder.Options{Shared: true}
	f.Func("server", "", func(name string) error { o.Only = append(o.Only, name); return nil })
	if err := f.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *socket == "" || f.NArg() > 0 { // options after a word would be ignored
		return errors.New("only the app starts this")
	}
	if len(o.Only) == 0 {
		o.File = servers(*dir)
	}
	syscall.Umask(0o077)
	findOwn() // or a server is out of reach that Swarm itself reaches
	return holder.Alone(*socket, o)
}

// link is what the ssh of another computer starts here. With "check" it only says that it can.
func link(dir, what string) error {
	if what == "check" {
		return nil
	}
	return holder.Link(client.Socket(dir))
}

// leave puts a link to this program into Swarm's folder, where that ssh finds it. While an update is tried it leads to
// the old program, and then to the new one in the same place.
func leave(dir string) error {
	program, err := dev.Program()
	if err != nil {
		return err
	}
	at := filepath.Join(dir, "program")
	if now, err := os.Readlink(at); err == nil && now == program {
		return nil
	}
	os.Remove(at + ".new")
	if err := os.Symlink(program, at+".new"); err != nil {
		return err
	}
	return os.Rename(at+".new", at)
}
