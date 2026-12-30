package plain

import (
	"strings"

	"swarm/internal/prices"
	"swarm/wire"
)

// Pictures says how a model counts a picture, or nil if it cannot get one from a tool. Which ones can look at
// pictures is in the price list.
func Pictures(seller, model string) *wire.Pictures {
	if !prices.List()[seller].Models[model].Pictures {
		return nil
	}
	if seller == "google" && strings.HasPrefix(model, "gemini-2") {
		return nil // only from Gemini 3 on: https://aistudio.google.com/docs/function-calling#multimodal
	}
	return count(seller, model)
}

// Takes is what a model gets itself of the files that the person sends.
func Takes(seller, model string) *wire.Takes {
	t := prices.Takes(seller, model, count(seller, model), Media[seller])
	if seller == "openai" && t.Audio.Most > 0 {
		t.Audio.Long = 20 * 60
	}
	return t
}

// count is how a model counts a picture. It is from the documentation of their makers, read on 2026-12-28. After a
// step the service says itself how much it was; this is for the time before that.
func count(seller, model string) *wire.Pictures {
	maker, name := seller, model
	if m, rest, ok := strings.Cut(strings.TrimPrefix(model, "~"), "/"); ok && seller == "openrouter" {
		maker, name = m, rest
	}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(name, p) {
				return true
			}
		}
		return false
	}
	switch maker {
	case "google": // https://aistudio.google.com/docs/media-resolution#token-counts
		return &wire.Pictures{Most: 1120}
	case "openai": // https://developers.openai.com/api/docs/guides/images-vision#calculating-costs
		switch {
		case has("gpt-4o-mini"):
			return &wire.Pictures{Most: 2833 + 8*5667} // in tiles, of which there are at most eight
		case has("gpt-4.1-mini", "gpt-4.1-nano", "o4-mini"):
			return &wire.Pictures{Side: 32, By: 2.46, Most: 15_115}
		case has("gpt-4", "gpt-5.1", "o1", "o3") || name == "gpt-5" || strings.HasPrefix(name, "gpt-5-20"):
			return &wire.Pictures{Most: 85 + 8*170}
		case has("gpt-5.4"):
			return &wire.Pictures{Side: 32, By: 1.2, Most: 3000}
		}
		return &wire.Pictures{Side: 32, By: 1.2, Most: 12_000}
	case "anthropic": // https://platform.claude.com/docs/en/build-with-claude/vision#evaluate-image-size
		if has("claude-3", "-4-1", "-4.1", "-4-5", "-4.5", "-4-6", "-4.6") || strings.HasSuffix(name, "-4") {
			return &wire.Pictures{Side: 28, Most: 1568}
		}
	}
	return &wire.Pictures{Side: 28, Most: 4784} // the others do not say it, so this rather expects too many
}
