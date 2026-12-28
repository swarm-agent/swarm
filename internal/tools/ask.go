package tools

import (
	"context"
	"fmt"
)

// What an agent on a task asks. Chats and the companion have the same two, with more beside them: see internal/orchestrator.

// AskInput is what everybody gives who asks.
type AskInput struct {
	Question string
	Choices  []string
	Waits    bool
}

const AskSchema = `{"type":"object","properties":{
		"question":{"type":"string","description":"one short sentence that somebody understands who does not see your work"},
		"choices":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":2,"description":"two answers of a few words, the one you recommend first. Own words are always possible too, so do not offer that"},
		"waits":{"type":"boolean","description":"true if you can do nothing more without the answer"}},
	"required":["question","choices"],"additionalProperties":false}`

const TakeBackSchema = `{"type":"object","properties":{"question":{"type":"string","description":"its ID; may be left out if only one of yours is open"}},"additionalProperties":false}`

// TakeBackAbout says what take_back is for.
const TakeBackAbout = "Take back a question of yours that nobody has to answer any more."

var ask = New("ask", "Ask for a decision that is not yours and that neither the task nor the code answers. It goes to who gave you the task, and to the person if they have not said it yet. The answer comes to you by itself.", AskSchema,
	func(ctx context.Context, at Place, in AskInput) (string, error) {
		id, err := at.Ask(ctx, in.Question, in.Choices, in.Waits)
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
	func(ctx context.Context, at Place, in struct{ Question string }) (string, error) {
		if err := at.TakeBack(ctx, in.Question); err != nil {
			return "", err
		}
		return "Taken back.", nil
	})
