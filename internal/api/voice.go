package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"swarm/internal/core"
	"swarm/internal/provider"
	"swarm/wire"
)

// voice has the two streams for sound. In both, something goes in while something comes out,
// a line of JSON each.
func voice(c *core.Core, m *http.ServeMux, on func(string, func(*http.Request) (any, error)), byAgent func(context.Context) bool) {
	on("GET /v1/voice", func(r *http.Request) (any, error) {
		hear, err := c.VoiceState(r.Context(), wire.Hear)
		if err != nil {
			return nil, err
		}
		speak, err := c.VoiceState(r.Context(), wire.Speak)
		return map[string]wire.VoiceState{wire.Hear: hear, wire.Speak: speak}, err
	})
	stream := func(pattern string, f func(ctx context.Context, r *http.Request, out func(context.Context, wire.VoiceNews) error) (string, error)) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if byAgent(r.Context()) {
				reply(w, nil, core.Refuse("only the person speaks with Swarm, not a command of an agent"))
				return
			}
			line := http.NewResponseController(w)
			line.EnableFullDuplex()
			// The answer ends with the connection and is not cut into chunks, so a client only reads lines.
			w.Header().Set("Transfer-Encoding", "identity")
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Cache-Control", "no-store")
			begun := false
			write := func(v any) error {
				begun = true
				if err := json.NewEncoder(w).Encode(v); err != nil {
					return err
				}
				return line.Flush()
			}
			end, err := f(r.Context(), r, func(ctx context.Context, n wire.VoiceNews) error {
				defer context.AfterFunc(ctx, func() { line.SetWriteDeadline(time.Now()) })()
				return write(n)
			})
			line.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err == nil {
				write(wire.VoiceNews{End: end})
			} else if e := core.VoiceError(err); begun {
				write(e)
			} else {
				code := http.StatusBadRequest
				if e.Kind == string(provider.Busy) || e.Kind == string(provider.Limit) {
					code = http.StatusServiceUnavailable
				}
				w.WriteHeader(code)
				write(e)
			}
			line.SetReadDeadline(time.Now()) // somebody can still wait for more sound
		})
	}
	stream("POST /v1/hear", func(ctx context.Context, r *http.Request, out func(context.Context, wire.VoiceNews) error) (string, error) {
		return c.Hear(ctx, r.Body, r.FormValue("turns") == "true", out)
	})
	stream("POST /v1/speak", func(ctx context.Context, r *http.Request, out func(context.Context, wire.VoiceNews) error) (string, error) {
		return wire.Done, c.Speak(ctx, r.Body, out)
	})
}
