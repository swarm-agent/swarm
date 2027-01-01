package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"swarm/internal/provider"
	"swarm/wire"
)

// New voices, for the companion. A provider makes a few from a description. They become sound files that the person can hear, and
// the one that they pick is saved in their account and speaks from then on. Which were made is kept, so that one can be saved
// later too, also after a restart. That is one row of the settings, as with the look: see look.go.

const (
	madeVoices = "made_voices" // the setting
	mostMade   = 30
	voiceName  = 40 // letters

	// Requests for one message of the person.
	mostMakes = 3
	mostSaves = 1
)

type keptVoices struct {
	Last int         `json:"last"` // number that was given; none is given twice
	List []MadeVoice `json:"list"`

	// What was sent since the person wrote the message with this number.
	Message int64 `json:"message,omitempty"`
	Makes   int   `json:"makes,omitempty"`
	Saves   int   `json:"saves,omitempty"`
}

// MadeVoice is one that was made.
type MadeVoice struct {
	N           int    `json:"n"`
	Provider    string `json:"provider"`
	ID          string `json:"id"` // of the service, to save it
	Description string `json:"description"`
	MP3         bool   `json:"mp3,omitempty"`   // its file is not a WAV
	Voice       string `json:"voice,omitempty"` // its ID in the account, once it was saved
}

// Path is that of what it says, in the folder for files.
func (m MadeVoice) Path() string {
	if m.MP3 {
		return fmt.Sprintf("voices/voice-%d.mp3", m.N)
	}
	return fmt.Sprintf("voices/voice-%d.wav", m.N)
}

func (t *Tx) madeVoices() (k keptVoices, err error) {
	var text string
	if err = t.row("select coalesce((select value from settings where key=?),'{}')", madeVoices).Scan(&text); err == nil {
		err = json.Unmarshal([]byte(text), &k)
	}
	return
}

func (t *Tx) keepVoices(k keptVoices) error {
	k.List = k.List[max(0, len(k.List)-mostMade):]
	value, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if _, err := t.exec("insert into settings values(?,?) on conflict(key) do update set value=excluded.value", madeVoices, string(value)); err != nil {
		return err
	}
	t.set = append(t.set, wire.Setting{Key: madeVoices, Value: value})
	return nil
}

// sendsVoice counts a request for a new voice, or refuses it if there were enough since the last message of the person that the
// companion has read. It is on disk before the request goes out, so one that fails or that a restart cuts off counts too.
func (c *Core) sendsVoice(ctx context.Context, save bool) error {
	return c.write(ctx, nil, func(t *Tx) error {
		k, err := t.madeVoices()
		if err != nil {
			return err
		}
		var message int64
		if err := t.row("select coalesce((select n from messages where session=?1 and role='user' and step<=(select steps from sessions where id=?1) order by n desc limit 1),0)", c.companion).Scan(&message); err != nil {
			return err
		}
		if k.Message != message {
			k.Message, k.Makes, k.Saves = message, 0, 0
		}
		if save {
			if k.Saves >= mostSaves {
				return refuse("nothing was sent: for each message of the person Swarm asks only once to save a voice, also if that fails, and it did. Tell them that, and that they can ask again: their next message allows it")
			}
			k.Saves++
		} else {
			if k.Makes >= mostMakes {
				return refuse("nothing was sent: for each message of the person Swarm asks at most %d times for new voices, also if that fails, and it did. Tell them that, and that they can ask again: their next message allows it", mostMakes)
			}
			k.Makes++
		}
		return t.keepVoices(k)
	})
}

// voiceMaker finds who can make voices, or says what the person has to do for that.
func (c *Core) voiceMaker(ctx context.Context) (name string, m provider.VoiceMaker, err error) {
	err = refuse("no provider of this Swarm can make voices")
	for _, name := range slices.Sorted(maps.Keys(c.providers)) {
		if m, ok := c.providers[name].(provider.VoiceMaker); ok {
			p := c.providers.One(ctx, name)
			if p.Ready {
				return name, m, nil
			}
			err = refuse("a new voice needs %s. %s The person puts that right in the settings, under Providers. About it: %s Its keys are at %s", p.Name, ended(p.Problem), p.About, p.KeyPage)
		}
	}
	return "", nil, err
}

// MakeVoices has a few voices made and gives them with their files. left says what of the answer was not taken.
func (c *Core) MakeVoices(ctx context.Context, description, text string) (list []MadeVoice, left string, err error) {
	description, text = strings.TrimSpace(description), strings.TrimSpace(text)
	if err := noSecret(description, text); err != nil {
		return nil, "", err
	}
	name, m, err := c.voiceMaker(ctx)
	if err != nil {
		return nil, "", err
	}
	began := time.Now()
	made, left, err := m.MakeVoices(ctx, description, text, func() error { return c.sendsVoice(ctx, false) })
	if err != nil {
		return nil, "", err
	}
	// They are paid for now, so nothing cuts this off.
	ctx = context.WithoutCancel(ctx)
	err = c.write(ctx, nil, func(t *Tx) error {
		k, err := t.madeVoices()
		if err != nil {
			return err
		}
		list = nil
		for _, v := range made {
			k.Last++
			list = append(list, MadeVoice{N: k.Last, Provider: name, ID: v.ID, Description: description, MP3: v.Rate == 0})
		}
		k.List = append(k.List, list...)
		return t.keepVoices(k)
	})
	if err != nil {
		return nil, "", err
	}
	// In the usage it is speaking, without a price: the list has none for it.
	by := voicing{c: c, ctx: ctx, what: wire.Speak, who: wire.VoiceState{VoiceSetting: wire.VoiceSetting{Provider: name, Model: "new voices"}}, began: began}
	err = by.count(provider.VoiceUsage{Characters: int64(utf8.RuneCountInString(text))})
	shelf := c.Shelf(c.companion)
	for i, v := range made {
		file := v.Sound
		if v.Rate > 0 {
			file = wavOf(v.Sound, v.Rate)
		}
		_, e := shelf.Save(filepath.Join(shelf.Dir(), list[i].Path()), bytes.NewReader(file), int64(len(file)))
		err = errors.Join(err, e)
	}
	return list, left, err
}

// SaveVoice puts one of them into the account of the person and has it speak, whoever spoke before. One that is saved already
// only speaks again. The state says whether it can.
func (c *Core) SaveVoice(ctx context.Context, n int, name string) (v wire.Voice, s wire.VoiceState, err error) {
	name = strings.Join(strings.Fields(name), " ")
	if l := utf8.RuneCountInString(name); l == 0 || l > voiceName {
		return v, s, refuse("give the voice a name with 1 to %d letters", voiceName)
	}
	if err := noSecret(name); err != nil {
		return v, s, err
	}
	var k keptVoices
	c.mu.Lock()
	text := c.set[madeVoices]
	c.mu.Unlock()
	if text != "" {
		if err := json.Unmarshal([]byte(text), &k); err != nil {
			return v, s, err
		}
	}
	i := slices.IndexFunc(k.List, func(m MadeVoice) bool { return m.N == n })
	if i < 0 {
		return v, s, refuse("there is no voice %d, or no longer: Swarm knows the last %d that were made", n, mostMade)
	}
	made := k.List[i]
	m, ok := c.providers[made.Provider].(provider.VoiceMaker)
	if !ok {
		return v, s, refuse("%s cannot save voices in this Swarm", made.Provider)
	}
	p := c.providers.One(ctx, made.Provider)
	if !p.Ready {
		_, _, err := c.voiceMaker(ctx)
		if err == nil {
			err = refuse("%s", p.Problem)
		}
		return v, s, err
	}
	if at := slices.IndexFunc(p.Voices, func(o wire.Voice) bool { return made.Voice != "" && o.ID == made.Voice }); at >= 0 {
		v = p.Voices[at]
	} else {
		if slices.ContainsFunc(p.Voices, func(o wire.Voice) bool { return strings.EqualFold(o.Name, name) }) {
			return v, s, refuse("there is a voice %q in the account at %s already, and nothing was saved now. If an earlier try ended without an answer, it can be this one: the person can choose it in the settings, under Voice. Else take another name", name, p.Name)
		}
		if v, err = m.SaveVoice(ctx, made.ID, name, made.Description, func() error { return c.sendsVoice(ctx, true) }); err != nil {
			return v, s, err
		}
	}
	ctx = context.WithoutCancel(ctx)
	err = c.write(ctx, nil, func(t *Tx) error {
		k, err := t.madeVoices()
		if err != nil {
			return err
		}
		for i := range k.List {
			if k.List[i].N == n {
				k.List[i].Voice = v.ID
			}
		}
		if err := t.keepVoices(k); err != nil {
			return err
		}
		var old string
		var speak wire.VoiceSetting
		if err := t.row("select coalesce((select value from settings where key=?),'{}')", wire.Speak).Scan(&old); err != nil {
			return err
		}
		json.Unmarshal([]byte(old), &speak) // what cannot be read is replaced
		if speak.Provider != made.Provider {
			speak = wire.VoiceSetting{Provider: made.Provider} // with its recommended model
		}
		speak.Voice = v.ID
		value, err := json.Marshal(speak)
		if err != nil {
			return err
		}
		return t.setting(wire.Setting{Key: wire.Speak, Value: value})
	})
	if err != nil {
		return v, s, fmt.Errorf("the voice %q is saved in the account at %s, but Swarm could not take it to speak. The person can choose it in the settings, under Voice: %w", v.Name, p.Name, err)
	}
	s, err = c.VoiceState(ctx, wire.Speak)
	return v, s, err
}

// wavOf makes a file of sound with 16 bit and one channel.
func wavOf(pcm []byte, rate int) []byte {
	le := binary.LittleEndian
	b := le.AppendUint32([]byte("RIFF"), uint32(36+len(pcm)))
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), 1) // PCM, one channel
	b = le.AppendUint32(le.AppendUint32(b, uint32(rate)), uint32(2*rate))
	b = le.AppendUint16(le.AppendUint16(b, 2), 16)
	return append(le.AppendUint32(append(b, "data"...), uint32(len(pcm))), pcm...)
}
