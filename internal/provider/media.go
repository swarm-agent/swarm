package provider

import (
	"maps"
	"slices"
	"strings"

	"swarm/wire"
)

// spelled has the kinds of sound and video that Swarm can pass on, by the name that it uses, with the other names that they go by.
// Bare samples, such as PCM, are not here: nothing in such a file says how fast they are, and a service has to be told.
var spelled = map[string][]string{
	"audio/wav":       {"audio/x-wav", "audio/wave", "audio/vnd.wave"},
	"audio/mpeg":      {"audio/mp3"},
	"audio/mp4":       {"audio/m4a", "audio/x-m4a"},
	"audio/ogg":       {"audio/opus"},
	"audio/flac":      {"audio/x-flac"},
	"audio/aac":       {"audio/x-aac"},
	"audio/aiff":      {"audio/x-aiff"},
	"audio/webm":      nil,
	"video/mp4":       nil,
	"video/mpeg":      {"video/mpg"},
	"video/quicktime": {"video/mov"},
	"video/x-msvideo": {"video/avi"},
	"video/x-flv":     nil,
	"video/webm":      nil,
	"video/x-ms-wmv":  {"video/wmv"},
	"video/3gpp":      nil,
}

// MediaType is the name that Swarm uses for a kind of sound or video, and whether a provider could pass it on.
func MediaType(name string) (string, bool) {
	for is, also := range spelled {
		if name == is || slices.Contains(also, name) {
			return is, true
		}
	}
	return name, false
}

// Media is what the service of a provider takes of sound and video within a request: by the name that Swarm uses, what the service
// calls it.
type Media map[string]string

// Takes says what a model gets of it, if it takes that kind at all, which is wire.KindAudio or wire.KindVideo. can is nil if nobody knows it.
func (m Media) Takes(kind string, can *bool) wire.Take {
	var types []string
	for _, t := range slices.Sorted(maps.Keys(m)) {
		if strings.HasPrefix(t, kind+"/") {
			types = append(append(types, t), spelled[t]...)
		}
	}
	if len(types) == 0 {
		no := false
		return wire.Take{Can: &no}
	}
	if can == nil || !*can {
		return wire.Take{Can: can}
	}
	return wire.Take{Can: can, Types: types, Most: MostFiles}
}
