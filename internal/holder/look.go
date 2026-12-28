package holder

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// Look is another computer for whoever may only look there, such as the companion. It is without the address, as
// what is in it goes to models.
type Look struct {
	ID, Name string
	Old      bool              // Swarm there is too old for this
	To       http.RoundTripper // asks there, and refuses all but a look; nil while there is no connection
}

// Looks gives all computers, and what is closed when that is not true any more.
func (h *Holder) Looks() ([]Look, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var list []Look
	used := map[string]bool{}
	for _, s := range h.all {
		name := called(s.Address)
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprint(called(s.Address), " ", n)
		}
		used[strings.ToLower(name)] = true
		l := Look{ID: s.ID, Name: name, Old: s.old}
		if s.way != nil && !s.old {
			l.To = looker{s.way.to}
		}
		list = append(list, l)
	}
	return list, h.change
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

// looker can change nothing on another computer, whoever uses it and for what.
type looker struct{ to http.RoundTripper }

func (l looker) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.Body != nil || strings.HasPrefix(r.URL.Path+"/", Path) {
		return nil, errors.New("on another computer Swarm only looks")
	}
	return l.to.RoundTrip(r)
}
