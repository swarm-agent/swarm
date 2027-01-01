package tools

import (
	"context"
	"fmt"
)

// What an agent on a task asks. Chats and the companion have the same three, with more beside them: see internal/orchestrator.

// AskInput is what everybody gives who asks.
type AskInput struct {
	Question string
	Choices  []string
	Files    []string
	Waits    bool
}

const AskSchema = `{"type":"object","properties":{
		"question":{"type":"string","description":"one short sentence that somebody understands who does not see your work"},
		"choices":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":2,"description":"two answers of a few words, the one you recommend first. Own words are always possible too, so do not offer that"},
		"files":{"type":"array","items":{"type":"string"},"maxItems":5,"description":"what the question is about, if it can be looked at, such as the page or the pictures to choose between: files in the folder for files, by their path in it or their full path. Whatever the person has to look at to decide belongs here, never only its path in the question. One that was made for the person and lies elsewhere has to be copied there first. Never copy any other file there, such as a private one"},
		"waits":{"type":"boolean","description":"true if you can do nothing more without the answer"}},
	"required":["question","choices"],"additionalProperties":false}`

const TakeBackSchema = `{"type":"object","properties":{"question":{"type":"string","description":"its ID, also that of a command; may be left out if only one of yours is open"},"why":{"type":"string","description":"one short sentence for the person: why nobody has to answer it any more"}},"additionalProperties":false}`

// TakeBackAbout says what take_back is for.
const TakeBackAbout = "Take back a question of yours that nobody has to answer any more, or a command that you gave the person and that they need not run any more."

var ask = New("ask", "Ask for a decision that is not yours and that neither the task nor the code answers. It goes to who gave you the task, and to the person if they have not said it yet. The answer comes to you by itself.", AskSchema,
	func(ctx context.Context, at Place, in AskInput) (string, error) {
		id, err := at.Ask(ctx, in)
		if err != nil {
			return "", err
		}
		return Asked(id, in.Waits), nil
	})

// Asked is what who asked is told.
func Asked(id string, waits bool) string {
	if waits {
		return fmt.Sprintf("Asked, as %s. End your turn now: the answer comes by itself, and you go on then.", id)
	}
	return fmt.Sprintf("Asked, as %s. The answer comes by itself. Go on with all that does not need it, and then end your turn.", id)
}

var takeBack = New("take_back", TakeBackAbout, TakeBackSchema,
	func(ctx context.Context, at Place, in struct{ Question, Why string }) (string, error) {
		if err := at.TakeBack(ctx, in.Question, in.Why); err != nil {
			return "", err
		}
		return "Taken back.", nil
	})

// GiveInput is a command for the person.
type GiveInput struct {
	Command, Why string
	Waits        bool
}

const GiveSchema = `{"type":"object","properties":{
		"command":{"type":"string","description":"all of it, as bash takes it. It begins in the person's home folder, so give full paths"},
		"why":{"type":"string","description":"one short line for the person: what it does and why you need it"},
		"waits":{"type":"boolean","description":"true if you can do nothing more before it has run"}},
	"required":["command","why"],"additionalProperties":false}`

// GiveAbout says what give_command is for.
const GiveAbout = "Give the person a command that you cannot run yourself, because it needs them at a terminal: sudo, or a sign-in. They see all of it with your line, and one click runs it in a terminal on this computer. How it ended comes to you by itself, with the exit code and what the terminal showed, but nothing that they typed at a hidden prompt."

// GiveRules are for everybody who has it.
const GiveRules = "A command that needs the person at a terminal, such as sudo or a sign-in, you give them with give_command, not only in your text. Only what you cannot run yourself: never one that was refused or that waits for their OK, also not in other words. Give the full command that does the work, so that they see what they run, and not a script that you wrote. Put no password, key or token in it. It is done only when Swarm writes to you that it ended with exit code 0. If they do not run it, do not look for a way around that."

var give = New("give_command", GiveAbout, GiveSchema,
	func(ctx context.Context, at Place, in GiveInput) (string, error) {
		id, err := at.Give(ctx, in.Command, in.Why, in.Waits)
		if err != nil {
			return "", err
		}
		return Given(id, in.Waits), nil
	})

// Given is what who gave a command is told.
func Given(id string, waits bool) string {
	if waits {
		return fmt.Sprintf("The person has it, as %s. It has not run yet. End your turn now: how it ended comes by itself, and you go on then.", id)
	}
	return fmt.Sprintf("The person has it, as %s. It has not run yet. How it ended comes by itself. Go on with all that does not need it, and then end your turn.", id)
}
