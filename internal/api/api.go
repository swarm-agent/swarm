// Package api is the one way into Swarm, the same for every client.
package api

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"swarm/internal/computer"
	"swarm/internal/core"
	"swarm/internal/mcp"
	"swarm/internal/prices"
	"swarm/wire"
)

//go:embed version.txt
var version string

// Version is that of the daemon, the app and the release files. version.txt is the only place where it is set.
var Version = strings.TrimSpace(version)

// Computer is where Swarm runs, as far as clients can look at it.
type Computer interface {
	Folders(ctx context.Context) (wire.Folders, error)
}

// Dev is dev mode and newer releases, see package dev.
type Dev interface {
	Status() (wire.Dev, *wire.Release)
	Look()
	Update(version string) error
	Counts() bool
	Count() bool
}

// Deliverer pushes checked work, see package deliver.
type Deliverer interface {
	Get(ctx context.Context, project string) (wire.Delivery, error)
	Change(ctx context.Context, project string, in wire.DeliveryChange) (wire.Delivery, error)
}

// Handler also gets what this Swarm was built from, for whoever asks. byAgent says whether a
// request comes from a command of an agent. far leads to other computers, see package holder.
func Handler(c *core.Core, pc Computer, commit string, changed bool, dev Dev, deliver Deliverer, servers *mcp.Servers, far http.Handler, byAgent func(ctx context.Context) bool) http.Handler {
	m := http.NewServeMux()
	on := func(pattern string, f func(r *http.Request) (any, error)) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
			v, err := f(r)
			reply(w, v, err)
		})
	}
	on("GET /v1/status", func(r *http.Request) (any, error) {
		s := c.Status(Version)
		s.Commit, s.Changed = commit, changed
		s.Dev, s.Release = dev.Status()
		all, err := c.Deliveries(r.Context())
		for _, d := range all {
			s.Deliveries = append(s.Deliveries, d.Delivery)
		}
		return s, err
	})
	meter := computer.NewMeter()
	on("GET /v1/computer", func(r *http.Request) (any, error) { return meter.Look(), nil })
	on("GET /v1/providers", func(r *http.Request) (any, error) {
		return map[string]any{"providers": c.Providers(r.Context())}, nil
	})
	connect(c, on)
	voice(c, m, on)
	on("GET /v1/folders", func(r *http.Request) (any, error) { return pc.Folders(r.Context()) })
	on("GET /v1/sessions", func(r *http.Request) (any, error) {
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		before, err := num(r, "before", 0, 1<<62)
		if err != nil {
			return nil, err
		}
		list, seq, err := c.Sessions(r.Context(), int(limit), before, r.FormValue("before_id"))
		return map[string]any{"seq": seq, "sessions": list}, err
	})
	on("GET /v1/sessions/awake", func(r *http.Request) (any, error) {
		list, err := c.Awake(r.Context())
		return map[string]any{"sessions": list}, err
	})
	on("GET /v1/threads", func(r *http.Request) (any, error) {
		since, err := num(r, "since", 0, 1<<62)
		if err != nil {
			return nil, err
		}
		list, older, err := c.Threads(r.Context(), since)
		return map[string]any{"sessions": list, "older": older}, err
	})
	on("GET /v1/threads/search", func(r *http.Request) (any, error) { return c.Search(r.Context(), r.FormValue("text")) })
	on("POST /v1/sessions", func(r *http.Request) (any, error) {
		var in wire.NewSession
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Create(r.Context(), in)
	})
	on("GET /v1/sessions/{id}", func(r *http.Request) (any, error) { return c.Session(r.Context(), r.PathValue("id")) })
	on("PUT /v1/sessions/{id}/model", func(r *http.Request) (any, error) {
		var in wire.Agent
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.SetModel(r.Context(), r.PathValue("id"), in)
	})
	on("GET /v1/sessions/{id}/messages", func(r *http.Request) (any, error) {
		after, err := num(r, "after", 0, 1<<31)
		if err != nil {
			return nil, err
		}
		limit, err := num(r, "limit", 200, 1000)
		if err != nil {
			return nil, err
		}
		if r.PathValue("id") == c.Companion() && byAgent(r.Context()) {
			return nil, core.Refuse("%s, not a command of an agent", ownWords)
		}
		list, err := c.Messages(r.Context(), r.PathValue("id"), int(after), int(limit))
		return map[string]any{"messages": list}, err
	})
	on("POST /v1/sessions/{id}/messages", func(r *http.Request) (any, error) {
		var in wire.NewMessage
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Text) == "" && len(in.Files) == 0 {
			return nil, bad{errors.New("the message has no text")}
		}
		return c.Send(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/sessions/{id}/stop", func(r *http.Request) (any, error) {
		if err := c.Stop(r.Context(), r.PathValue("id")); err != nil {
			return nil, err
		}
		return c.Session(r.Context(), r.PathValue("id"))
	})
	on("POST /v1/sessions/{id}/give_back", func(r *http.Request) (any, error) { return c.GiveBack(r.Context(), r.PathValue("id")) })
	on("POST /v1/stop", func(r *http.Request) (any, error) {
		var in struct{ Chat string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		n, err := c.StopAll(r.Context(), in.Chat)
		return map[string]int{"stopped": n}, err
	})
	on("POST /v1/sessions/{id}/answer", func(r *http.Request) (any, error) {
		var in wire.Answer
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Decide(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/sessions/{id}/shown", func(r *http.Request) (any, error) {
		var in wire.Shown
		if err := body(r, &in); err != nil {
			return nil, err
		}
		code, err := c.Show(r.Context(), r.PathValue("id"), in)
		return map[string]string{"code": code}, err
	})
	on("GET /v1/settings", func(r *http.Request) (any, error) {
		list, err := c.Settings(r.Context())
		return map[string]any{"settings": list}, err
	})
	on("PUT /v1/settings/{key}", func(r *http.Request) (any, error) {
		s := wire.Setting{Key: r.PathValue("key")}
		if err := body(r, &s.Value); err != nil {
			return nil, err
		}
		err := c.SetSetting(r.Context(), s)
		if err == nil && s.Key == wire.DevMode {
			dev.Look()
		}
		return s, err
	})
	on("POST /v1/update", func(r *http.Request) (any, error) {
		var in wire.ReleaseWanted
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if err := dev.Update(in.Version); err != nil {
			return nil, core.Refuse("%v", err)
		}
		_, now := dev.Status()
		return now, nil
	})
	on("GET /v1/usage", func(r *http.Request) (any, error) {
		since, err := num(r, "since", 0, 1<<62)
		if err != nil {
			return nil, err
		}
		q := wire.UsageQuery{Since: since, Session: r.FormValue("session"), Project: r.FormValue("project"), Chat: r.FormValue("chat")}
		if s := r.FormValue("by"); s != "" {
			q.By = strings.Split(s, ",")
		}
		list, seq, err := c.Usage(r.Context(), q)
		return map[string]any{"seq": seq, "usage": list}, err
	})
	on("GET /v1/sessions/{id}/steps", func(r *http.Request) (any, error) {
		after, err := num(r, "after", 0, 1<<31)
		if err != nil {
			return nil, err
		}
		limit, err := num(r, "limit", 200, 1000)
		if err != nil {
			return nil, err
		}
		list, err := c.Steps(r.Context(), r.PathValue("id"), int(after), int(limit))
		return map[string]any{"steps": list}, err
	})
	on("GET /v1/sessions/{id}/shortened", func(r *http.Request) (any, error) {
		list, err := c.Shortened(r.Context(), r.PathValue("id"))
		return map[string]any{"shortened": list}, err
	})
	on("GET /v1/prices", func(r *http.Request) (any, error) {
		return map[string]any{"sellers": prices.List()}, nil
	})
	m.HandleFunc("GET /v1/pictures/{id}", func(w http.ResponseWriter, r *http.Request) {
		b, err := c.Picture(r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Write(b)
	})
	cards(c, on)
	companion(c, on, byAgent)
	goals(c, on, byAgent)
	learned(c, on, byAgent)
	questions(c, m, on, byAgent)
	afar(c, on)
	designs(c, on)
	look(c, on)
	files(c, m, on)
	browser(c, m, on)
	toolServers(c, servers, on)
	on("GET /v1/onboarded", func(r *http.Request) (any, error) { return map[string]bool{"counts": dev.Counts()}, nil })
	on("POST /v1/onboarded", func(r *http.Request) (any, error) { return map[string]bool{"counts": dev.Count()}, nil })
	on("GET /v1/projects/{ref}/delivery", func(r *http.Request) (any, error) { return deliver.Get(r.Context(), r.PathValue("ref")) })
	on("PATCH /v1/projects/{ref}/delivery", func(r *http.Request) (any, error) {
		var in wire.DeliveryChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return deliver.Change(r.Context(), r.PathValue("ref"), in)
	})
	on("/", func(r *http.Request) (any, error) {
		return nil, fmt.Errorf("%s %s: %w", r.Method, r.URL.Path, core.ErrNotFound)
	})
	m.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		draws := r.FormValue("draws") == "true"
		if draws && byAgent(r.Context()) {
			reply(w, nil, core.Refuse("%s, not a command of an agent", ownDrawings))
			return
		}
		events(c, w, r, draws, byAgent(r.Context()))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if beyond(r) {
			reply(w, nil, core.Refuse("%s, not the companion of another computer", whose(r)))
			return
		}
		// What is on other computers a command cannot even look at from here.
		if strings.HasPrefix(r.URL.Path+"/", "/v1/computers/") {
			if byAgent(r.Context()) {
				reply(w, nil, core.Refuse("%s, not a command of an agent", whose(r)))
				return
			}
			far.ServeHTTP(w, r)
			return
		}
		// The person's Chrome is reached by tools alone, so a command cannot even look who is connected.
		if strings.HasPrefix(r.URL.Path+"/", "/v1/browser/") && byAgent(r.Context()) {
			reply(w, nil, core.Refuse("%s, not a command of an agent", whose(r)))
			return
		}
		// Agents have tools for what they do. Their commands can look, and nothing else.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && byAgent(r.Context()) {
			reply(w, nil, core.Refuse("%s, not a command of an agent", whose(r)))
			return
		}
		m.ServeHTTP(w, r)
	})
}

// ownWords is about what the companion says and reads, also of other computers.
const ownWords = "only the person reads what the companion says and sees"

const ownDrawings = "only the person's own app draws for the companion"

// whose says who does what is asked for.
func whose(r *http.Request) string {
	what, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
	switch what {
	case "sessions", "chats", "tasks":
		switch {
		case strings.HasSuffix(rest, "/answer"), strings.HasSuffix(rest, "/shown"):
			return "only the person allows a risky command"
		case strings.HasSuffix(rest, "/give_back"):
			return "only the person gives a thread back to the companion"
		case strings.HasSuffix(rest, "/browser/end"):
			return ownBrowser
		case strings.HasSuffix(rest, "/model"):
			return "only the person changes the model of a session"
		}
		return "only the person writes to chats and agents, and starts and stops them"
	case "companion":
		if rest == "work_again" {
			return "only the person has the companion work again"
		}
		return "only the companion does this"
	case "afar":
		return "only the companion of another computer does this"
	case "browser":
		return ownBrowser
	case "onboarded":
		return "only the person goes through the first start"
	case "goals":
		return ownGoals
	case "questions":
		return ownQuestions
	case "learned":
		return ownLearned
	case "designs":
		return "only the person chooses the character of the companion"
	case "look":
		return "only the person chooses how the app looks"
	case "drawings":
		return ownDrawings
	case "attached":
		return "only the person sends files"
	case "computers":
		return "only the person reaches other computers"
	case "settings":
		switch rest {
		case wire.InUse:
			return "only the person changes which provider is in use"
		case wire.Permissions:
			return "only the person changes what agents may do"
		case wire.Hear, wire.Speak:
			return "only the person changes who hears and who speaks"
		}
		return "only the person changes the settings"
	case "update":
		return "only the person updates Swarm"
	case "providers":
		return "only the person connects providers"
	case "mcp":
		return "only the person connects MCP servers"
	case "hear", "speak":
		return "only the person speaks with Swarm"
	case "projects":
		if strings.HasSuffix(rest, "/delivery") {
			return "only the person decides what Swarm delivers"
		}
	}
	return "only the person does this"
}

type bad struct{ error }

func body(r *http.Request, into any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return bad{err}
	}
	return nil
}

func num(r *http.Request, name string, def, most int64) (int64, error) {
	s := r.FormValue(name)
	if s == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, bad{errors.New(name + " must be a number, 0 or more")}
	}
	return min(n, most), nil
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusInternalServerError
		var b bad
		var in core.Refused
		switch {
		case errors.As(err, &b), errors.As(err, &in):
			code = http.StatusBadRequest
		case errors.Is(err, core.ErrNotFound):
			code = http.StatusNotFound
		case errors.Is(err, core.ErrClosed):
			code = http.StatusServiceUnavailable
		}
		w.WriteHeader(code)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

// events is the live stream: first what the client missed, then the
// half-written text, then every update as it happens.
func events(c *core.Core, w http.ResponseWriter, r *http.Request, draws, agent bool) {
	from := r.Header.Get("Last-Event-ID") // browsers send this by themselves
	if from == "" {
		from = r.FormValue("after")
	}
	after := int64(-1)
	if from != "" {
		n, err := strconv.ParseInt(from, 10, 64)
		if err != nil || n < 0 {
			reply(w, nil, bad{errors.New("after must be the number of an event")})
			return
		}
		after = n
	}
	text := r.FormValue("text")
	var only []string
	if text != "" && text != "all" && text != "none" {
		only = strings.Split(text, ",")
	}
	sub, head, live := c.Subscribe(text == "" || text == "all", only, draws)
	defer c.Unsubscribe(sub)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	out := http.NewResponseController(w)
	send := func(b []byte) bool {
		if agent {
			b = without(b, c.Companion())
		}
		out.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := w.Write(b)
		return err == nil && out.Flush() == nil
	}
	if !send([]byte(": hello\n\n")) {
		return
	}
	if after >= 0 {
		for first := true; first || after < head; first = false {
			evs, known, err := c.Events(r.Context(), after, head, 500)
			if err != nil {
				return
			}
			if !known {
				// Too far behind, or from another database.
				if !send(core.EncodeReset(head)) {
					return
				}
				break
			}
			if len(evs) == 0 {
				break
			}
			if !send(core.Encode(wire.Frame{Events: evs})) {
				return
			}
			after = evs[len(evs)-1].Seq
		}
	}
	if len(live.Text) > 0 && !send(core.Encode(live)) {
		return
	}
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		select {
		case b, ok := <-sub.C:
			if !ok || !send(b) {
				return
			}
		case <-beat.C:
			if !send([]byte(": still here\n\n")) {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

// without takes what a session says, and the questions, out of an update, for a command of an agent.
func without(update []byte, session string) []byte {
	_, data, ok := bytes.Cut(update, []byte("data: "))
	var f wire.Frame
	if !ok || !bytes.Contains(data, []byte(session)) && !bytes.Contains(data, []byte(`"question":`)) || json.Unmarshal(data, &f) != nil {
		return update
	}
	f.Text = slices.DeleteFunc(f.Text, func(d wire.Delta) bool { return d.Session == session })
	f.Events = slices.DeleteFunc(f.Events, func(e wire.Event) bool { return e.Question != nil || e.Message != nil && e.Message.Session == session })
	return core.Encode(f)
}
