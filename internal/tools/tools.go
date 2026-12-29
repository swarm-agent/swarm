// Package tools holds what an agent can do. Each tool is one file: its name, what
// the model is told about it, and what it does. To add one, write its file and put
// it in the list of whoever should have it.
//
// A tool never touches a disk or starts a program itself. It asks its Place, which
// knows what this agent may reach.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"swarm/internal/provider"
)

// Place is where an agent works. Paths are as the agent gives them.
type Place interface {
	Writer
	// Command runs a line of shell. It gives what the line wrote, and an error if
	// the line failed or did not run. If it has to wait or takes long, it says so
	// instead, and the line goes on by itself.
	Command(ctx context.Context, line string, limit time.Duration) (string, error)
	// Wait waits for a command that goes on by itself, or for the first of them if n is 0. If that takes
	// long, or a message for the agent comes, it says how far they are instead.
	// With stop it ends it, or all of them.
	Wait(ctx context.Context, n int, stop bool) (string, error)
	// Ask asks a question for the agent and gives its ID. TakeBack takes one of its own back, or without an ID the only one.
	Ask(ctx context.Context, question string, choices []string, waits bool) (string, error)
	TakeBack(ctx context.Context, question string) error
	// Give gives the person a command to run themselves, and gives its ID, with which TakeBack takes it back.
	Give(ctx context.Context, command, why string, waits bool) (string, error)
	// Browser is the person's Chrome, as far as they allow it.
	Browser() Chrome
	// NotDone notes that the agent ends without having finished.
	NotDone()
}

// Reader is what can only be looked at.
type Reader interface {
	Read(ctx context.Context, path string) (string, error)
	List(ctx context.Context, path string) ([]string, error)
	IsDir(ctx context.Context, path string) bool
	// Search gives lines as file:line:text.
	Search(ctx context.Context, pattern, path, files string) ([]string, error)
}

// Writer is where files can be changed too.
type Writer interface {
	Reader
	Write(ctx context.Context, path, text string) error
}

// Tool is one thing a model can ask for. P is what the tool works on.
type Tool[P any] struct {
	provider.Tool
	run func(ctx context.Context, at P, input []byte) (Answer, error)
}

// Answer is what a tool gives back: text, and pictures if it has some to show. Each is a PNG; the core says
// no to one that is broken or too large.
type Answer struct {
	Text     string
	Pictures [][]byte
}

// Task is what an agent on a task has.
var Task = append([]Tool[Place]{Lend(Read, "", reader), Lend(Search, "", reader), Lend(Edit, "", writer), Lend(Write, "", writer), bash, wait, ask, takeBack, give}, Browses(Place.Browser)...)

func reader(p Place) Reader { return p }
func writer(p Place) Writer { return p }

// Lend gives a tool to an agent whose place is another one. about replaces what
// the model is told, unless it is empty.
func Lend[P, Q any](t Tool[P], about string, place func(Q) P) Tool[Q] {
	l := Tool[Q]{t.Tool, func(ctx context.Context, at Q, input []byte) (Answer, error) { return t.run(ctx, place(at), input) }}
	if about != "" {
		l.Description = about
	}
	return l
}

// New makes a Tool from a function that takes its input as a struct.
func New[In, P any](name, about, schema string, run func(ctx context.Context, at P, in In) (string, error)) Tool[P] {
	return Shows(name, about, schema, func(ctx context.Context, at P, in In) (Answer, error) {
		text, err := run(ctx, at, in)
		return Answer{Text: text}, err
	})
}

// Shows is New for a tool that can answer with pictures.
func Shows[In, P any](name, about, schema string, run func(ctx context.Context, at P, in In) (Answer, error)) Tool[P] {
	return Tool[P]{provider.Tool{Name: name, Description: about, Schema: json.RawMessage(schema)},
		func(ctx context.Context, at P, input []byte) (Answer, error) {
			var in In
			if err := decode(input, &in); err != nil {
				return Answer{}, fmt.Errorf("this input does not fit the tool: %w", err)
			}
			return run(ctx, at, in)
		}}
}

func decode(input []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(input))
	d.DisallowUnknownFields() // a wrong name would be left out without a word
	return d.Decode(into)
}

// Offer gives the tools as a provider wants them.
func Offer[P any](list []Tool[P]) (offer []provider.Tool) {
	for _, t := range list {
		offer = append(offer, t.Tool)
	}
	return
}

// Run answers a call. What goes wrong is an answer too: the model reads it.
func Run[P any](ctx context.Context, list []Tool[P], at P, call provider.Call) provider.Result {
	r := provider.Result{ID: call.ID, Name: call.Name}
	var err error = fmt.Errorf("there is no tool called %q", call.Name)
	for _, t := range list {
		if t.Name == call.Name {
			var a Answer
			a, err = t.run(ctx, at, call.Input)
			r.Text = a.Text
			for _, png := range a.Pictures {
				r.Pictures = append(r.Pictures, provider.Picture{PNG: png})
			}
		}
	}
	if err != nil {
		r.Failed = true
		if r.Text != "" {
			r.Text += "\n"
		}
		r.Text += plain(err)
	}
	return r
}

// plain says what went wrong without the names of system calls.
func plain(err error) string {
	var p *fs.PathError
	if errors.As(err, &p) {
		if errors.Is(err, fs.ErrNotExist) {
			return p.Path + " does not exist"
		}
		return p.Path + ": " + p.Err.Error()
	}
	return err.Error()
}
