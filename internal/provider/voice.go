package provider

import (
	"context"
	"time"

	"swarm/wire"
)

// Hearer is a provider that turns what a person says into words while they speak. Sound is
// 16 bit PCM everywhere, little-endian, with one channel; the provider says the rate.
type Hearer interface {
	// Hear connects to the service, with a model of Status.Hears. An error is a provider.Error,
	// as with a step. With turns whoever listens says with Turn when the person has finished, so
	// the service does not have to find that out by itself.
	Hear(ctx context.Context, model string, turns bool) (Hearing, error)
}

// Hearing is one time of listening. One goroutine calls Sound, Turn and then End, another one Next.
// When ctx ends, all of them return at once.
type Hearing interface {
	Rate() int // of the sound that it takes, in samples a second
	// Sound hands over the next piece, of any length but with whole samples.
	Sound(pcm []byte) error
	// Turn says that the person has finished for now: what is still a guess becomes final as soon
	// as it can. More sound can follow. It can come when nothing was said.
	Turn() error
	// End says that no more sound comes. What is still a guess becomes final.
	End() error
	// Next waits for words. After End and the last of them it gives io.EOF.
	Next() (Heard, error)
	// Used is asked once, after the last Next.
	Used() VoiceUsage
	// Close hangs up at once. It can come at any time.
	Close()
}

// Heard is a piece of what was said. A guess takes the place of the guess before it, and so
// does a final piece, which then stays: the pieces after it follow it. They are put together as
// they are, so the provider adds the space between two of them.
type Heard struct {
	Text  string
	Final bool
}

// Speaker is a provider that reads text aloud.
type Speaker interface {
	// Speak takes a model of Status.Speaks and a voice of Status.Voices. Without a voice the
	// provider chooses one.
	Speak(ctx context.Context, model, voice string) (Speaking, error)
}

// VoiceMaker is a Speaker that makes new voices from words. That costs the person something, and nothing of it is tried again.
// Both call sends right before the one request that counts, and send nothing if it gives an error.
type VoiceMaker interface {
	// MakeVoices makes a few that fit a description, and has each say the text. They are not in the account yet. left says in
	// whole sentences what of the answer was not taken, and why.
	MakeVoices(ctx context.Context, description, text string, sends func() error) (list []NewVoice, left string, err error)
	// SaveVoice puts one of them into the account, under a name. From then on it is in Status.Voices.
	SaveVoice(ctx context.Context, id, name, description string, sends func() error) (Voice, error)
}

// NewVoice is one that was made, with what it says.
type NewVoice struct {
	ID    string // for SaveVoice; the service says how long it is good
	Sound []byte // as everywhere, with the Rate
	Rate  int    // 0: Sound is a whole MP3 file, because the provider could not turn it into that
}

// Speaking is one text that is read. One goroutine calls Text and then End, another one Next.
// When ctx ends, all of them return at once.
type Speaking interface {
	Rate() int // of the sound that it gives
	// Text hands over the next piece of the text, cut anywhere between two letters.
	Text(s string) error
	End() error
	// Next waits for sound, in whole samples. It does not wait for the end of the text. After
	// End and the last sound it gives io.EOF.
	Next() (Spoken, error)
	Used() VoiceUsage
	Close()
}

// Spoken is the next sound of a text. With a Text it begins that piece, and what comes after it without
// one belongs to it too. The pieces follow each other as in the text; what is not said can be missing.
type Spoken struct {
	Sound []byte
	Text  string
}

// VoiceUsage is what hearing or speaking used, as far as the service says it. Swarm itself counts
// the sound and the characters that went through it, if they are 0 here.
type VoiceUsage struct {
	Sound      time.Duration
	Characters int64 // of the text to speak
	// Tokens. TextIn does not have those of sound in it, and neither does TextOut.
	TextIn, SoundIn, TextOut, SoundOut int64
}

// Voice models and voices are what clients see too, without the provider's name in front.
type (
	VoiceModel = wire.VoiceModel
	Voice      = wire.Voice
)
