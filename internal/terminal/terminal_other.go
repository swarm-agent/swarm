//go:build !linux

package terminal

import (
	"errors"
	"os/exec"
)

// Is says no: see Run.
func Is() bool { return false }

// Run is only there on Linux: elsewhere Swarm cannot mark what it starts, so a command could speak as the person.
func Run(*exec.Cmd) (Result, error) { return Result{}, errors.New("this works only on Linux so far") }
