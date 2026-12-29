package holder

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"swarm/wire"
)

// Look is another computer for whoever may only look there, such as the companion. It is without the address, as
// what is in it goes to models.
type Look struct {
	ID, Name string
	Old      bool              // Swarm there is too old for this
	Gone     bool              // the person took it off: it is only to be told that
	To       http.RoundTripper // asks there as the companion, see looker; nil while there is no connection
}

// Looks gives all computers, and what is closed when that is not true any more.
func (h *Holder) Looks() ([]Look, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var list []Look
	names := h.names()
	for _, s := range h.all {
		if s.gone {
			l := Look{ID: s.ID, Old: s.old, Gone: true}
			if s.way != nil && !s.old {
				l.To = looker{s.way.to}
			}
			list = append(list, l)
			continue
		}
		l := Look{ID: s.ID, Name: names[s], Old: s.old}
		if s.way != nil && !s.old {
			l.To = looker{s.way.to}
		}
		list = append(list, l)
	}
	return list, h.change
}

// names gives each computer in the list a name that no other one has. h.mu is held.
func (h *Holder) names() map[*server]string {
	names, used := map[*server]string{}, map[string]bool{}
	for _, s := range h.all {
		if s.gone {
			continue
		}
		name := called(s.Address)
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprint(called(s.Address), " ", n)
		}
		used[strings.ToLower(name)] = true
		names[s] = name
	}
	return names
}

// called is the short name of an address: "box" for you@box.example.com. One that is only a number says too much.
func called(address string) string {
	a := strings.TrimPrefix(address, "ssh://")
	a = a[strings.LastIndex(a, "@")+1:]
	if _, err := netip.ParseAddr(a); err == nil || strings.HasPrefix(a, "[") {
		return "Server"
	}
	a, _, _ = strings.Cut(a, ":")
	a, _, _ = strings.Cut(a, ".")
	if strings.Trim(a, "0123456789") == "" {
		return "Server"
	}
	return a
}

// looker looks at another computer, and does only what the companion of this one may do there. It says that it is that, so
// Swarm there refuses all else too: see wire.Asks.
type looker struct{ to http.RoundTripper }

func (l looker) RoundTrip(r *http.Request) (*http.Response, error) {
	looks := r.Method == http.MethodGet && r.Body == nil && !strings.HasPrefix(r.URL.Path+"/", Path)
	if does := r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/afar/"); !looks && !does {
		return nil, errors.New("the companion does not do this on another computer")
	}
	r = r.Clone(r.Context())
	r.Header.Set(wire.Asks, wire.ByCompanion)
	return l.to.RoundTrip(r)
}
