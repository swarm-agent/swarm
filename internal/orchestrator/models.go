package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"swarm/internal/core"
	"swarm/internal/provider"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with the model of agents. That the person has to have begun the turn is in borrowed, see desk.go.

const (
	everyJob   = "all"
	mostModels = 40 // of a list
)

// modelsElse is what the companion cannot do, and where the person does it.
const modelsElse = "Your own model is that of all threads too, and only the person changes it: in the app at the left below the box to write in, under \"Companion and all threads\", or in the settings under Models"

const modelWords = "the model in the person's own words, such as opus 5.6, or an ID that show or a refusal gave you. Never one that you guess"

var modelTools = []tools.Tool[*bench]{
	tools.New("agents_model", "Which AI model the agents on this computer use, and how hard it thinks. show gives what is set, the jobs with a model of their own, and the models there are; with model only those with these words. set changes it, for the agents of one thread alone or for all agents, and says from what to what. back has the agents of one thread go with all others again. Only when the person asks for it. "+modelsElse+".",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["show","set","back"]},
			"for":{"type":"string","description":"with set and back: the ID of a thread for its agents alone, open and later ones. With set also `+everyJob+`, for all agents: only if the person means all"},
			"model":{"type":"string","description":"`+modelWords+`. With set it can be left out to change only effort"},
			"effort":{"type":"string","description":"with set, how hard it thinks, such as low or high: only if the person says it"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Do, For, Model, Effort string }) (string, error) {
			switch in.Do {
			case "show":
				if in.For+in.Effort != "" {
					return "", errors.New("show takes only model")
				}
				return b.models(ctx, in.Model)
			case "set":
				if in.For == "" || in.Model+in.Effort == "" {
					return "", errors.New("set needs for, and model, effort or both")
				}
			case "back":
				if in.For == "" || in.For == everyJob || in.Model+in.Effort != "" {
					return "", errors.New("back needs the ID of a thread in for, and takes nothing else")
				}
			default:
				return "", fmt.Errorf("there is no %q: it is show, set or back", in.Do)
			}
			if in.For == everyJob {
				return b.forAll(ctx, in.Model, in.Effort)
			}
			return b.forJob(ctx, in.For, in.Model, in.Effort)
		}),
}

// choosesModel says whether start_thread is to give the agents of the new thread their own model.
func choosesModel(call provider.Call) bool {
	var in struct {
		Model  string `json:"agents_model"`
		Effort string `json:"agents_effort"`
	}
	json.Unmarshal(call.Input, &in) // what it cannot read the tool refuses
	return in.Model+in.Effort != ""
}

// pick finds the model that the person means, in place of now.
func (b *bench) pick(ctx context.Context, name, effort string, now wire.Agent) (wire.Agent, error) {
	to := wire.Agent{Model: now.Model, Effort: strings.ToLower(strings.TrimSpace(effort))}
	if strings.TrimSpace(name) == "" {
		if now.Model == "" {
			return to, errors.New("nothing was changed: no model is set yet, so name one")
		}
		return to, nil
	}
	all := b.core.Ready(ctx)
	fit := core.Fits(all, name)
	switch len(fit) {
	case 0:
		var of []string
		for _, m := range all {
			if !slices.Contains(of, m.Of) {
				of = append(of, m.Of)
			}
		}
		if len(of) == 0 {
			return to, errors.New("nothing was changed: no provider is ready")
		}
		return to, fmt.Errorf("nothing was changed: no model of a provider that is ready fits %q. Ready are %s. Tell the person, and do not take another one by yourself; show with one word finds those that are like it", name, strings.Join(of, ", "))
	case 1:
		if to.Effort == "" {
			to.Effort = b.core.Effort(ctx, fit[0].Model, now)
		}
		to.Model = fit[0].ID
		return to, nil
	}
	return to, fmt.Errorf("nothing was changed: %q fits %d models. Ask the person which one they mean, and do not choose yourself:%s", name, len(fit), listOf(fit))
}

func listOf(list []core.Named) (s string) {
	for _, m := range list[:min(len(list), mostModels)] {
		s += fmt.Sprintf("\n- %s of %s: %s", m.Name, m.Of, m.ID)
		if len(m.Efforts) > 0 {
			s += ", thinks " + strings.Join(m.Efforts, ", ")
		}
	}
	if n := len(list) - mostModels; n > 0 {
		s += fmt.Sprintf("\n(and %d more: give a word of the name)", n)
	}
	return
}

func (b *bench) models(ctx context.Context, words string) (string, error) {
	called := func(a wire.Agent, err error) string {
		if err != nil {
			return "none: " + err.Error()
		}
		return b.core.ModelName(ctx, a)
	}
	s := "All agents: " + called(b.core.AgentModel(ctx, "")) + "\nYou and all threads: " + called(b.core.ThreadModel(ctx))
	jobs, err := b.core.Jobs(ctx)
	if err != nil {
		return "", err
	}
	for _, j := range jobs {
		s += fmt.Sprintf("\nOnly the agents of %s %q: %s", j.ID, j.Title, b.core.ModelName(ctx, *j.Agents))
	}
	list := b.core.Ready(ctx)
	if words != "" {
		list = core.Fits(list, words)
	}
	if len(list) == 0 {
		return s + "\nNo model of a provider that is ready fits.", nil
	}
	return s + "\nModels of providers that are ready:" + listOf(list), nil
}

// changed says from what to what, and what that means for the price.
func (b *bench) changed(ctx context.Context, from, to wire.Agent) string {
	if from.Model == "" {
		return fmt.Sprintf("to %s. There was none before.", b.core.ModelName(ctx, to))
	}
	return fmt.Sprintf("from %s to %s. %s", b.core.ModelName(ctx, from), b.core.ModelName(ctx, to), b.core.Dearer(ctx, from, to))
}

func (b *bench) forAll(ctx context.Context, name, effort string) (string, error) {
	was, _ := b.core.AgentModel(ctx, "") // without one there is nothing to come from
	to, err := b.pick(ctx, name, effort, was)
	if err != nil {
		return "", err
	}
	jobs, err := b.core.Jobs(ctx)
	if err != nil {
		return "", err
	}
	value, err := json.Marshal(to)
	if err != nil {
		return "", err
	}
	if err := b.core.SetSetting(ctx, wire.Setting{Key: "tasks", Value: value}); err != nil {
		return "", err
	}
	s := "All agents on this computer had " + b.core.ModelName(ctx, was) + " already, and keep it."
	if was != to {
		s = "Changed for all agents on this computer, " + b.changed(ctx, was, to) + " What is at work takes it at its next step."
	}
	for _, j := range jobs {
		s += fmt.Sprintf("\nThe agents of %q had %s for themselves. That is over: they go with all others now.", j.Title, b.core.ModelName(ctx, *j.Agents))
	}
	return s + "\nTell the person what changed, from what to what, and what is said of the price.", nil
}

func (b *bench) forJob(ctx context.Context, thread, name, effort string) (string, error) {
	if c, _, yes := b.there(thread); yes {
		return "", errors.New(notThere(c.Name))
	}
	s, err := b.core.Session(ctx, thread)
	if err != nil || s.Kind != wire.Chat {
		return "", fmt.Errorf("nothing was changed: %s is no thread here. list_threads has their IDs", thread)
	}
	was, _ := b.core.AgentModel(ctx, thread)
	if name+effort == "" {
		if s.Agents == nil {
			return "", fmt.Errorf("the agents of %q have no model of their own, and go with all others already", s.Title)
		}
		if _, err := b.core.SetAgents(ctx, thread, wire.Agent{}); err != nil {
			return "", err
		}
		now, err := b.core.AgentModel(ctx, thread)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("The agents of %q go with all others again, %s", s.Title, b.changed(ctx, was, now)), nil
	}
	to, err := b.pick(ctx, name, effort, was)
	if err != nil {
		return "", err
	}
	if _, err := b.core.SetAgents(ctx, thread, to); err != nil {
		return "", err
	}
	return fmt.Sprintf("Changed only for the agents of %q, open and later ones, %s %s", s.Title, b.changed(ctx, was, to), jobHolds), nil
}

const jobHolds = "What is at work there takes it at its next step. All other agents stay as they are. It holds until the person chooses a model for all agents.\nTell the person what changed, from what to what, and what is said of the price."

// notThere says what cannot be done for a job on another computer.
func notThere(name string) string {
	return fmt.Sprintf("nothing was done: you can choose the model of agents only on this computer, not on %s. Say so. For all agents there the person can do it in the app: at the box to write in, with a thread of %s open, under \"All agents\", or in the settings of that computer under Models. For one job alone there is no way there yet", name, name)
}
