package wire

// What a provider can do with sound. These are also the settings that say who does it, each a
// VoiceSetting, and the results of the steps that say what it cost.
const (
	Hear  = "hear"
	Speak = "speak"
)

// Voiced is the kind of these steps when Usage is split by it. They belong to no session.
const Voiced = "voice"

// VoiceSetting is who hears or who speaks. Without a model it is the recommended one, and without a
// voice the provider chooses. Without a provider Swarm takes the first connected one, and puts it here.
type VoiceSetting struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"` // an ID from Hears or Speaks of the provider
	Voice    string `json:"voice,omitempty"` // an ID from Voices, only for speaking
}

type VoiceModel struct {
	ID          string `json:"id"` // what VoiceSetting.Model takes, without the provider in front
	Name        string `json:"name"`
	Price       string `json:"price,omitempty"` // its seller and name in the price list
	Recommended bool   `json:"recommended,omitempty"`
}

// Voice is one that a provider can speak with.
type Voice struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"` // a few words, such as "calm, British"
}

// VoiceState says who would hear or speak now, or why nobody can.
type VoiceState struct {
	Ready bool `json:"ready"`
	VoiceSetting
	Name string `json:"name,omitempty"` // of the provider, for a person
	// Problem is a sentence for the person, and Do is what helps: Connect or Choose.
	Problem string `json:"problem,omitempty"`
	Do      string `json:"do,omitempty"`
}

const (
	Connect = "connect" // a provider has to be connected, or this one again
	Choose  = "choose"  // the person has to choose a provider or a model in the settings
)

// VoiceNews is one line of an answer to POST /v1/hear or /v1/speak. It has one of these, and Said beside Sound.
type VoiceNews struct {
	Rate  int     `json:"rate,omitempty"`  // the first line: samples a second
	Turns bool    `json:"turns,omitempty"` // with Rate: the sound has to come in frames, and an empty one ends a turn
	Text  *string `json:"text,omitempty"`  // heard; it replaces the last text that was not final
	Final bool    `json:"final,omitempty"` // with Text: this stays, and what comes next follows it
	Sound []byte  `json:"sound,omitempty"` // to play, in base64
	Said  string  `json:"said,omitempty"`  // with Sound: the piece of the text that begins with it, until the next one
	End   string  `json:"end,omitempty"`   // the last line, if all went well: Done or Silence
	*VoiceError
}

const (
	Done    = "done"
	Silence = "silence" // nobody said a word for too long
)

// VoiceError is the last line if something went wrong, or the whole answer if nothing began.
type VoiceError struct {
	Error string `json:"error"`           // for the person
	Kind  string `json:"kind"`            // sign_in, limit, busy, refused or bad, see docs/providers.md; or Connect or Choose
	Until int64  `json:"until,omitempty"` // when a limit ends, if the service says so
}

// VoiceList has the models of a seller that hear or that speak.
type VoiceList struct {
	Recommended string                 `json:"recommended,omitempty"`
	Models      map[string]PricedVoice `json:"models"`
}

type PricedVoice struct {
	Name  string      `json:"name"`
	Rates []VoiceRate `json:"rates"`
}

// VoiceRate is in dollars. What is missing has no price of its own.
type VoiceRate struct {
	From       string   `json:"from,omitempty"`       // the first day it counts, if it is not there yet
	Minute     *float64 `json:"minute,omitempty"`     // of sound that is heard or spoken
	Characters *float64 `json:"characters,omitempty"` // a million characters of text to speak
	TextIn     *float64 `json:"text_in,omitempty"`    // these are for a million tokens
	SoundIn    *float64 `json:"sound_in,omitempty"`
	TextOut    *float64 `json:"text_out,omitempty"`
	SoundOut   *float64 `json:"sound_out,omitempty"`
}
