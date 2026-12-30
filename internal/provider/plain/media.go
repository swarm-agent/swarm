package plain

import "swarm/internal/provider"

// Media is what each seller takes of sound and video within a request, from its documentation as it was on 2026-12-30. Whether a
// model takes any is in the price list. All others get none.
var Media = map[string]provider.Media{
	// https://aistudio.google.com/api-reference/interactions-api, which also has three kinds of bare samples: audio/l16, alaw and mulaw.
	"google": {
		"audio/wav": "audio/wav", "audio/mpeg": "audio/mpeg", "audio/mp4": "audio/m4a", "audio/ogg": "audio/ogg", "audio/flac": "audio/flac",
		"audio/aac": "audio/aac", "audio/aiff": "audio/aiff", "audio/webm": "audio/webm",
		"video/mp4": "video/mp4", "video/mpeg": "video/mpeg", "video/quicktime": "video/mov", "video/x-msvideo": "video/avi",
		"video/x-flv": "video/x-flv", "video/webm": "video/webm", "video/x-ms-wmv": "video/wmv", "video/3gpp": "video/3gpp",
	},
	// https://developers.openai.com/api/docs/guides/audio-understanding#formats-and-limits, which also has audio/pcm. One can have 20
	// minutes. All of a request can have 64 MiB once they are opened, which is about as much.
	"openai": {
		"audio/wav": "audio/wav", "audio/mpeg": "audio/mpeg", "audio/mp4": "audio/mp4", "audio/ogg": "audio/ogg", "audio/webm": "audio/webm",
	},
	// https://openrouter.ai/docs/guides/overview/multimodal/audio, which wants a word for sound, and .../videos.
	"openrouter": {
		"audio/wav": "wav", "audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/ogg": "ogg", "audio/flac": "flac", "audio/aac": "aac", "audio/aiff": "aiff",
		"video/mp4": "video/mp4", "video/mpeg": "video/mpeg", "video/quicktime": "video/mov", "video/webm": "video/webm",
	},
}
