//go:build !linux

package terminal

import (
	"errors"
	"os/exec"
)

// Is says no: see Run.
func Is() bool { return false }

// Columns is 0: how wide it is is not known here.
func Columns() int { return 0 }

// Run is only there on Linux: elsewhere Swarm cannot mark what it starts, so a command could speak as the person.
func Run(*exec.Cmd) (Result, error) { return Result{}, errors.New("this works only on Linux so far") }
