//go:build !linux

package fence

import (
	"context"
	"errors"
)

var errNone = errors.New("Swarm has no sandbox for this system yet, so agents cannot work in a folder here. Linux has one")

func (f *Fence) Problem() error                        { return errNone }
func (f *Fence) run(context.Context, Job) (int, error) { return 0, errNone }

func limits() (int64, []string) { return 0, []string{} }

func Room(string) (int64, error) { return 1 << 62, nil }

func (f *Fence) endOrphans() error { return nil }
