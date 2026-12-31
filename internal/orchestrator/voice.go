package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf8"

	"swarm/internal/tools"
)

// What the companion does with the voice that Swarm speaks with. That the person has to have begun the turn is in borrowed, see desk.go.
var voiceTools = []tools.Tool[*bench]{
	tools.New("voice", "Make a new voice for Swarm to speak with, only when the person asks for one. make has ElevenLabs make a few from your description, and gives a sound file of each that the person can hear. It costs them credits of their account there, about one for each letter of text, once for all voices of a round. save puts the one that they picked into their account under a name, and Swarm speaks with it from then on, whoever spoke before. Never for a voice that is to sound like a real person.",
		`{"type":"object","properties":{
			"do":{"type":"string","enum":["make","save"]},
			"description":{"type":"string","description":"with make: the voice in 20 to 1000 letters, best in English: age, gender if they said one, accent, tone, pace, mood, and perfect audio quality. No name of a real person, and nobody who can be recognised"},
			"text":{"type":"string","description":"with make: what each voice says, 100 to 1000 letters, in the language that the person speaks with you and in the mood of the voice. Keep it near 150, as each letter costs. Nothing private"},
			"number":{"type":"integer","description":"with save: the number of the voice that they picked, as make gave it"},
			"name":{"type":"string","description":"with save: what it is called in their account, at most 40 letters"}},
		"required":["do"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Do, Description, Text, Name string
			Number                      int
		}) (string, error) {
			switch in.Do {
			case "make":
				if in.Number != 0 || in.Name != "" || in.Description == "" || in.Text == "" {
					return "", errors.New("make needs description and text, and nothing else")
				}
				list, err := b.core.MakeVoices(ctx, in.Description, in.Text)
				if err != nil {
					return "", err
				}
				text := fmt.Sprintf("Made %d voices, for about %d credits. None is saved yet, and Swarm speaks as before. Show them to the person with these lines, each alone:\n", len(list), utf8.RuneCountInString(in.Text))
				mp3 := ""
				for _, m := range list {
					if m.MP3 {
						mp3 = "\nThe app cannot play those that end with .mp3. Tell the person that, and that they can hear them by opening them in another program: they are in the folder " + filepath.Join(b.files.Dir(), "voices") + " on this computer. They can be saved like the others.\n"
					}
					text += fmt.Sprintf("\n![Voice %d](%s)\n", m.N, m.Path())
				}
				return text + mp3 + "\nThen ask which one they want, or what should be different. One can be saved later too, as long as ElevenLabs keeps it.", nil
			case "save":
				if in.Description+in.Text != "" || in.Number == 0 || in.Name == "" {
					return "", errors.New("save needs number and name, and nothing else")
				}
				v, s, err := b.core.SaveVoice(ctx, in.Number, in.Name)
				if err != nil {
					return "", err
				}
				if !s.Ready {
					return fmt.Sprintf("%q is saved in their account and chosen to speak, but it cannot speak now: %s", v.Name, s.Problem), nil
				}
				return fmt.Sprintf("%q is saved in their account at %s, and Swarm speaks with it from now on. They can choose another voice in the settings, under Voice.", v.Name, s.Name), nil
			}
			return "", fmt.Errorf("there is no %q: it is make or save", in.Do)
		}),
}
