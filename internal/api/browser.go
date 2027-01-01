package api

import (
	"encoding/json"
	"net/http"
	"time"

	"swarm/internal/core"
	"swarm/wire"
)

const ownBrowser = "only the person and their own Chrome do this"

// beatChrome is how often an empty line says that Swarm is still there.
const beatChrome = 10 * time.Second

// browser adds how the person's Chrome connects, and how they end its use. No command of an agent and no companion gets here.
func browser(c *core.Core, m *http.ServeMux, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/browser", func(r *http.Request) (any, error) { return c.Browsers(), nil })
	on("POST /v1/sessions/{id}/browser/end", func(r *http.Request) (any, error) { return c.EndBrowser(r.Context(), r.PathValue("id")) })
	on("POST /v1/browser/said", func(r *http.Request) (any, error) {
		var in wire.FromBrowser
		// A newer plugin may say more, and a step waits for this answer.
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, bad{err}
		}
		return struct{}{}, c.BrowserSaid(r.Context(), in)
	})
	m.HandleFunc("POST /v1/browser/work", func(w http.ResponseWriter, r *http.Request) {
		var in wire.BrowserWork
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
			reply(w, nil, bad{err})
			return
		}
		ch, err := c.Connect(r.Context(), in)
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer c.Disconnect(ch)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-cache")
		out, lines := http.NewResponseController(w), json.NewEncoder(w)
		send := func(l wire.ToBrowser) bool {
			out.SetWriteDeadline(time.Now().Add(10 * time.Second))
			return lines.Encode(l) == nil && out.Flush() == nil
		}
		beat := time.NewTicker(beatChrome)
		defer beat.Stop()
		for ok := send(wire.ToBrowser{}); ok; {
			select {
			case l := <-ch.Lines:
				ok = send(l)
			case <-beat.C:
				ok = send(wire.ToBrowser{})
			case <-ch.Gone:
				return
			case <-r.Context().Done():
				return
			}
		}
	})
}
