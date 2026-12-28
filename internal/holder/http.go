package holder

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"swarm/wire"
)

// Path is where all of this is.
const Path = "/v1/computers/"

var (
	errUnknown = errors.New("there is no such computer in the list")
	errOver    = errors.New("Swarm ends")
)

// ServeHTTP answers the person's app. Whoever uses it has made sure that it is that.
func (h *Holder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answer := func(v any, err error) {
		switch {
		case errors.Is(err, errUnknown):
			reply(w, http.StatusNotFound, err.Error())
		case errors.Is(err, errOver):
			reply(w, http.StatusServiceUnavailable, err.Error())
		case err != nil:
			reply(w, http.StatusBadRequest, err.Error())
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
	}
	body := func(into any) error {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		d.DisallowUnknownFields()
		return d.Decode(into)
	}
	id, rest, on := strings.Cut(strings.TrimPrefix(r.URL.Path+"/", Path), "/")
	rest = strings.TrimSuffix(rest, "/")
	switch what := r.Method + " " + rest; {
	case id == "" && r.Method == http.MethodGet && r.FormValue("follow") == "true":
		h.follow(w, r)
	case id == "" && r.Method == http.MethodGet:
		list, _ := h.List()
		answer(wire.Servers{Computers: list}, nil)
	case id == "" && r.Method == http.MethodPost:
		var in wire.NewServer
		if err := body(&in); err != nil {
			answer(nil, err)
			return
		}
		answer(h.Add(in.Address, in.Known))
	case id == "signed_in" && what == "PUT ":
		in := map[string]string{}
		err := body(&in)
		if err == nil {
			h.SignedIn(in)
		}
		answer(struct{}{}, err)
	case what == "DELETE " && id != "":
		answer(struct{}{}, h.Remove(id))
	case what == "POST again":
		answer(struct{}{}, h.Again(id))
	case on && rest != "":
		h.pass(w, r, id, rest)
	default:
		reply(w, http.StatusNotFound, "not found")
	}
}

func (h *Holder) pass(w http.ResponseWriter, r *http.Request, id, rest string) {
	h.mu.Lock()
	s := h.find(func(s *server) bool { return s.ID == id && !s.gone })
	var to *way
	if s != nil {
		to = s.way
	}
	h.mu.Unlock()
	switch {
	case s == nil:
		reply(w, http.StatusNotFound, errUnknown.Error())
	case strings.HasPrefix("/v1/"+rest+"/", Path): // an older Swarm there does not refuse it itself
		reply(w, http.StatusNotFound, "not found")
	case to == nil:
		reply(w, http.StatusServiceUnavailable, silent)
	default:
		raw := ""
		if r.URL.RawPath != "" {
			raw = "/v1/" + strings.TrimPrefix(r.URL.RawPath, Path+id+"/")
		}
		pass(to.to, w, r, "/v1/"+rest, raw)
	}
}

// follow gives the list in one line, now and after each change.
func (h *Holder) follow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	line := http.NewResponseController(w)
	h.Follow(r.Context(), func(list []wire.Server) error {
		line.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := json.NewEncoder(w).Encode(wire.Servers{Computers: list}); err != nil {
			return err
		}
		return line.Flush()
	})
}
