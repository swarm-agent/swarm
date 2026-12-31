package plain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"swarm/internal/provider"
)

// Failure sorts what a service says went wrong: the status of its answer or, in a stream, the
// number of the error, and the body with the error. The services give it in similar ways.
func (s *Service) Failure(status int, h http.Header, body []byte) *provider.Error {
	said, word, source := read(body)
	is := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(word, w) {
				return true
			}
		}
		return false
	}
	text := strings.ToLower(said)
	about := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(text, w) {
				return true
			}
		}
		return false
	}
	why := ""
	if said != "" {
		why = ": " + said
	}
	e := &provider.Error{Kind: provider.Bad, Until: until(h), Text: s.Name + " refused the request" + why}
	paying := func() {
		e.Kind, e.Until, e.Text = provider.SignIn, time.Time{}, s.Name+unpaid+why
	}
	switch {
	// These come first: with X-Should-Retry they would look like a conversation that is too long.
	case is("subscription_sharing_usage_limit"):
		e.Kind, e.Text = provider.Limit, "The limit of your ChatGPT plan, or the one you gave this app, is used up for now. See "+UsagePage
	// Before a key that is not good: ElevenLabs can say these with a 401.
	case is("missing_permissions", "insufficient_permissions") || about("missing the permission"):
		e.Kind, e.Until, e.Text = provider.SignIn, time.Time{}, s.Name+" says that the key "+lacksRight+" for this"+why
	case status == 401 && is("quota_exceeded") || is("insufficient_credits"):
		paying()
	case is("insufficient_quota", "credit_balance", "spend_limit", "organization_usage_limit", "billing_not_active", "prepay credit"):
		paying()
	case is("context_length_exceeded", "token_limit_exceeded", "string_too_long", "payload_too_large") || status == 413 || h.Get("X-Should-Retry") == "false" && status == 429 && !is("slow_down") ||
		status/100 == 4 && status != 429 && about("context length", "context window", "prompt is too long", "maximum number of tokens allowed"):
		e.Kind, e.Until, e.Text = provider.Full, time.Time{}, "The conversation no longer fits into the model. "+s.Name+" says"+cmp.Or(why, " so")
	case is("policy_violation", "bio_policy", "cyber_policy", "content_filter", "refusal") ||
		is("safety", "recitation", "language", "prohibited_content", "spii", "blocklist", "content_blocked"): // Google
		e.Kind, e.Until, e.Text = provider.Refused, time.Time{}, s.Name+" does not want to answer"+why
	case status == 401 || is("authentication", "invalid_api_key", "unauthenticated", "api_key_invalid", "api key not valid", "api key expired"):
		// What it says can have a part of the key in it.
		e.Kind, e.Until, e.Text = provider.SignIn, time.Time{}, s.Name+notAccepted+" or sign-in. Connect it again in the settings."
	case status == 412 || source == "openrouter_credits" || source == "openrouter_key_limit":
		paying()
	case status == 402 && e.Until.IsZero():
		paying()
	case status == 429 || status == 402 || is("rate_limit", "slow_down", "resource_exhausted", "exceeded your current quota"):
		e.Kind, e.Text = provider.Limit, "The limit of "+s.Name+" is used up for now"+why
	case status == 403 || status == 400 && is("failed_precondition"): // such as no billing at Google
		e.Kind, e.Text = provider.SignIn, s.Name+notAllowed+why
	case status == 408 || status >= 500 || is("overloaded", "unavailable", "server", "timeout", "aborted"):
		e.Kind, e.Text = provider.Busy, s.Name+" has trouble now"+cmp.Or(why, fmt.Sprintf(" (%d)", status))
	}
	return e
}

// UsagePage is where a person sees what is left of a ChatGPT plan, and what apps may use of it.
const UsagePage = "https://chatgpt.com/settings/usage"

const notAllowed = " does not allow this with your account"

// NotAllowed says whether a failure is about what the account may do. Signing in again does not help then.
func NotAllowed(text string) bool { return strings.Contains(text, notAllowed) }

const unpaid = " wants to be paid first"

// Unpaid says whether a failure is about money or credits that are missing.
func Unpaid(text string) bool { return strings.Contains(text, unpaid) }

const lacksRight = "does not have the right"

// LacksRight says whether a failure is about what a good key may do. The provider knows which right it needs.
func LacksRight(text string) bool { return strings.Contains(text, lacksRight) }

const notAccepted = " does not accept the key"

// NotAccepted says whether a failure is about the key itself.
func NotAccepted(text string) bool { return strings.Contains(text, notAccepted) }

// read finds the text of an error, the words that name its kind, and who set a limit.
func read(body []byte) (said, word, source string) {
	body = bytes.TrimSpace(body)
	var list []json.RawMessage
	if json.Unmarshal(body, &list) == nil && len(list) > 0 { // Google puts it in a list
		body = list[0]
	}
	var out struct {
		Error           json.RawMessage
		Message, Detail any
	}
	if json.Unmarshal(body, &out) != nil {
		return "", "", "" // a page of somebody in between
	}
	if d, ok := out.Detail.(map[string]any); ok && out.Error == nil { // ElevenLabs has all of it in there
		out.Error, _ = json.Marshal(d)
	}
	var in struct {
		Message  string
		Code     any
		Type     any
		Status   any
		Metadata struct {
			ErrorType string `json:"error_type"`
			Limit     string `json:"limit_source"`
			Raw       any
		}
		Details json.RawMessage
	}
	if json.Unmarshal(out.Error, &in) != nil {
		json.Unmarshal(out.Error, &in.Message)
	}
	for _, more := range []any{out.Message, out.Detail} {
		if t, ok := more.(string); ok && in.Message == "" {
			in.Message = t
		}
	}
	if raw, ok := in.Metadata.Raw.(string); ok && raw != "" { // what the one behind OpenRouter said
		in.Message += ": " + raw
	}
	var details []struct{ Reason string } // Google says only here that a key is wrong
	json.Unmarshal(in.Details, &details)
	reason := ""
	for _, d := range details {
		reason += " " + d.Reason
	}
	in.Message = strings.Join(strings.Fields(in.Message), " ")
	if len(in.Message) > 500 {
		in.Message = strings.ToValidUTF8(in.Message[:500], "") + "…"
	}
	return in.Message, strings.ToLower(fmt.Sprint(in.Metadata.ErrorType, " ", in.Code, " ", in.Type, " ", in.Status, reason)), in.Metadata.Limit
}

// until reads when a limit ends, if the service says so.
func until(h http.Header) time.Time {
	if n, err := strconv.ParseFloat(h.Get("Retry-After-Ms"), 64); err == nil && n >= 0 && n < 1e11 {
		return time.Now().Add(time.Duration(n * float64(time.Millisecond)))
	}
	if s := h.Get("Retry-After"); s != "" {
		if n, err := strconv.ParseFloat(s, 64); err == nil && n >= 0 && n < 1e8 {
			return time.Now().Add(time.Duration(n * float64(time.Second)))
		}
		if t, err := http.ParseTime(s); err == nil {
			return t
		}
	}
	if n, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && n > 1e12 { // milliseconds, at OpenRouter
		return time.UnixMilli(n)
	}
	return time.Time{}
}
