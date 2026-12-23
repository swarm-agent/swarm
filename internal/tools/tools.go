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
	Read(ctx context.Context, path string) (string, error)
	Write(ctx context.Context, path, text string) error
	List(ctx context.Context, path string) ([]string, error)
	IsDir(ctx context.Context, path string) bool
	// Search gives lines as file:line:text.
	Search(ctx context.Context, pattern, path, files string) ([]string, error)
	// Command runs a line of shell. It gives what the line wrote, and an error if
	// the line failed or did not run.
	Command(ctx context.Context, line string, limit time.Duration) (string, error)
}

// Tool is one thing a model can ask for.
type Tool struct {
	provider.Tool
	run func(ctx context.Context, at Place, input []byte) (string, error)
}

// Task is what an agent on a task has.
var Task = []Tool{read, search, edit, write, bash}

// tool makes a Tool from a function that takes its input as a struct.
func tool[In any](name, about, schema string, run func(ctx context.Context, at Place, in In) (string, error)) Tool {
	return Tool{provider.Tool{Name: name, Description: about, Schema: json.RawMessage(schema)},
		func(ctx context.Context, at Place, input []byte) (string, error) {
			var in In
			d := json.NewDecoder(bytes.NewReader(input))
			d.DisallowUnknownFields() // a wrong name would be left out without a word
			if err := d.Decode(&in); err != nil {
				return "", fmt.Errorf("this input does not fit the tool: %w", err)
			}
			return run(ctx, at, in)
		}}
}

// Offer gives the tools as a provider wants them.
func Offer(list []Tool) (offer []provider.Tool) {
	for _, t := range list {
		offer = append(offer, t.Tool)
	}
	return
}

// Run answers a call. What goes wrong is an answer too: the model reads it.
func Run(ctx context.Context, list []Tool, at Place, call provider.Call) provider.Result {
	r := provider.Result{ID: call.ID, Name: call.Name}
	var err error = fmt.Errorf("there is no tool called %q", call.Name)
	for _, t := range list {
		if t.Name == call.Name {
			r.Text, err = t.run(ctx, at, call.Input)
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
