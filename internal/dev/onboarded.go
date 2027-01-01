package dev

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Swarm counts one thing: that somebody got through the first start. See "What Swarm counts" in README.md. Nothing else
// is ever sent to its makers.

// NotCounted is the environment variable that switches it off, for the daemon and for the app, with whatever is in it.
const NotCounted = "SWARM_NOT_COUNTED"

// onboarded is where that goes. Like release, a build can have another one, with -ldflags "-X swarm/internal/dev.onboarded=…":
// a test takes its own.
var onboarded = "https://swarmagent.dev/api/onboarded"

func (u *Updater) counted() string { return filepath.Join(string(u.home), "onboarded") }

// Counts says whether the end of a first start would be counted here now: only by a release, outside dev mode, and once.
func (u *Updater) Counts() bool {
	_, off := os.LookupEnv(NotCounted)
	_, release := u.Status()
	_, err := os.Lstat(u.counted())
	return !off && release != nil && os.IsNotExist(err)
}

// Count sends it, if it counts. Nobody waits for that. It is noted before it is tried, so there is one try and never a second.
func (u *Updater) Count() bool {
	if !u.Counts() {
		return false
	}
	f, err := os.OpenFile(u.counted(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	f.Close()
	go count(onboarded)
	return true
}

// count makes one empty request, over HTTP/1.1 so that there is nothing in it but what docs/api.md shows. The user agent is the same
// for everybody: without one, a service in front of a site may turn a request away. What comes of it does not matter.
func count(address string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, http.NoBody)
	if err != nil {
		return
	}
	r.Header.Set("User-Agent", "Swarm")
	only1 := new(http.Protocols)
	only1.SetHTTP1(true)
	c := http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, Protocols: only1, DisableCompression: true, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if a, err := c.Do(r); err == nil {
		a.Body.Close()
	}
}
