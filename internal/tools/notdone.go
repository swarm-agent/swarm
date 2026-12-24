package tools

import "context"

// Lands is what an agent has whose work goes to the person as soon as it ends.
var Lands = append(Task[:len(Task):len(Task)], notDone)

var notDone = New("not_done", "Say that the task is not finished, because you need an answer or could not make it work. Your work is kept but does not go into the person's branch yet. Call it right before you end your turn with the question, or with what is missing.",
	`{"type":"object","properties":{},"additionalProperties":false}`,
	func(ctx context.Context, at Place, in struct{}) (string, error) {
		at.NotDone()
		return "Noted. Now end your turn with the question, or with what is missing.", nil
	})
