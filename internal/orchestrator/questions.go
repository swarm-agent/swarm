package orchestrator

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"swarm/internal/afar"
	"swarm/internal/tools"
	"swarm/wire"
)

// What an Orchestrator and the companion do with questions: their own, and those that are with them. All of it goes through
// internal/core/questions.go, which knows who asks and who has what.

const sayNotSaid = "nobody said these words to you, so this is not an answer that the person gave. If they did not say it, pass the question on with pass_question"

var questionTools = []tools.Tool[*bench]{
	tools.New("ask", "Ask for a decision about the work that nobody has answered yet. It goes to who has to answer, and the answer comes to you by itself. They see the question and both choices, so do not repeat them in your text.", tools.AskSchema,
		func(ctx context.Context, b *bench, in tools.AskInput) (string, error) {
			if err := b.placed(ctx, in.Files); err != nil {
				return "", err
			}
			q, err := b.core.Ask(ctx, wire.NewQuestion{From: b.chat.ID, Text: in.Question, Choices: in.Choices, Files: in.Files, Waits: in.Waits})
			if err != nil {
				return "", err
			}
			return tools.Asked(q.ID, in.Waits), nil
		}),
	tools.New("answer_question", "Answer a question that is with you, only with what the person already said. The answer goes to who asked. Give one of its choices or a text.",
		`{"type":"object","properties":{
			"question":{"type":"string","description":"its ID; may be left out if only one is with you"},
			"choice":{"type":"integer","enum":[1,2]},
			"text":{"type":"string","description":"the answer in the person's words, if it is no choice"},
			"words":{"type":"string","description":"what was said that answers it, word for word, from a message to you, a goal or what you remember of the person"}},
		"required":["words"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Question, Text, Words string
			Choice                int
		}) (string, error) {
			c, id, far, err := b.asked(ctx, in.Question)
			if err != nil {
				return "", err
			}
			if said, err := b.core.SaidBefore(ctx, b.chat.ID, in.Words); err != nil {
				return "", err
			} else if !said {
				return "", errors.New(sayNotSaid)
			}
			a := wire.NewAnswer{Choice: in.Choice, Text: in.Text, Key: rand.Text()}
			if far {
				var words string
				if words, err = b.core.Behind(ctx); err != nil {
					return "", err
				}
				err = b.does(ctx, c, "", func(by wire.Afar) error {
					_, err := b.far.Answer(ctx, c, id, wire.AfarAnswer{Afar: by, Answer: a, Words: words})
					return err
				})
			} else {
				_, err = b.core.Reply(ctx, id, b.chat.ID, a)
			}
			if err != nil {
				return "", err
			}
			return "Answered. Who asked has it.", nil
		}),
	tools.New("pass_question", "Pass a question that is with you on as it is, because the person has not said the answer. The answer goes back by itself to who asked, and you see it too.",
		`{"type":"object","properties":{"question":{"type":"string","description":"its ID; may be left out if only one is with you"}},"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Question string }) (string, error) {
			c, id, far, err := b.asked(ctx, in.Question)
			if err != nil {
				return "", err
			}
			var q wire.Question
			if far {
				err = b.does(ctx, c, "", func(by wire.Afar) (err error) { q, err = b.far.Pass(ctx, c, id, by); return })
			} else {
				q, err = b.core.PassOn(ctx, id, b.chat.ID)
			}
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("The %s has it now, with both choices. Do not say it again.", q.With), nil
		}),
	tools.New("take_back", tools.TakeBackAbout, tools.TakeBackSchema,
		func(ctx context.Context, b *bench, in struct{ Question, Why string }) (string, error) {
			id, err := b.core.Mine(ctx, b.chat.ID, in.Question, false)
			if err == nil {
				_, err = b.core.Withdraw(ctx, id, b.chat.ID, in.Why)
			}
			if err != nil {
				return "", err
			}
			return "Taken back.", nil
		}),
	tools.New("give_command", tools.GiveAbout, tools.GiveSchema,
		func(ctx context.Context, b *bench, in tools.GiveInput) (string, error) {
			q, err := b.core.Ask(ctx, wire.NewQuestion{From: b.chat.ID, Text: in.Why, Command: in.Command, Waits: in.Waits})
			if err != nil {
				return "", err
			}
			return tools.Given(q.ID, in.Waits), nil
		}),
	tools.New("offer_next", "Offer the person two next steps, after something that they wanted is done. Nobody waits for it, and it goes when they write something else.",
		`{"type":"object","properties":{
			"text":{"type":"string","description":"one short sentence above the two, such as: The shop is online. What next?"},
			"steps":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":2,"description":"two real next steps, a few words each, the better one first"}},
		"required":["text","steps"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Text  string
			Steps []string
		}) (string, error) {
			if _, err := b.core.Ask(ctx, wire.NewQuestion{From: b.chat.ID, Text: in.Text, Choices: in.Steps, Offer: true}); err != nil {
				return "", err
			}
			return "Offered. The person sees both steps, so do not repeat them.", nil
		}),
}

// placed makes sure that each file of a question that is said to be on another computer names one that this turn is about, as the
// app knows it.
func (b *bench) placed(ctx context.Context, files []string) error {
	for i, f := range files {
		far, is := strings.CutPrefix(strings.TrimSpace(f), wire.FarFile)
		if !is || b.chat.Kind != wire.Companion { // the core refuses it
			continue
		}
		name, path, _ := strings.Cut(far, "/")
		if n, err := url.PathUnescape(name); err == nil {
			name = n
		}
		c, there, err := b.where(ctx, name)
		if err != nil {
			return err
		}
		if files[i] = path; there {
			files[i] = wire.FarFile + c.Name + "/" + path
		}
	}
	return nil
}

// asked finds a question that is with this chat, here or for the companion on another computer.
func (b *bench) asked(ctx context.Context, id string) (c afar.Computer, found string, far bool, err error) {
	if b.chat.Kind == wire.Companion {
		theirs, news, err := b.core.Begun(ctx, false)
		if err != nil {
			return c, "", false, err
		}
		for _, x := range b.far.Computers() {
			if !theirs && x.ID != news.From {
				continue
			}
			for _, q := range x.Questions {
				had := slices.ContainsFunc(q.Way, func(h wire.Hand) bool { return h.Session == b.chat.ID })
				if q.ID == id || id == "" && !theirs && had && q.With == wire.Companion {
					if found != "" {
						return c, "", false, errors.New("several questions could be meant: give the ID")
					}
					c, found, far = x, q.ID, true
				}
			}
		}
		if far || news.From != "" && !theirs {
			if !far {
				err = fmt.Errorf("there is no such question on that computer that is with you")
			}
			return c, found, far, err
		}
	}
	found, err = b.core.Mine(ctx, b.chat.ID, id, true)
	return c, found, false, err
}
