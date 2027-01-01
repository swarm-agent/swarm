package holder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// One ssh carries all requests at once, as HTTP/2: Go has that already, a slow answer holds up no other, and
// one that nobody wants any more ends alone.

func only2() *http.Protocols {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return p
}

var quiet = log.New(io.Discard, "", 0) // it could say an address

// read is a connection of which something was read already.
type read struct {
	net.Conn
	r io.Reader
}

func (c read) Read(b []byte) (int, error) { return c.r.Read(b) }

// over asks on this one connection, and never opens another.
func over(c net.Conn) http.RoundTripper {
	var once sync.Mutex
	return &http.Transport{Protocols: only2(), DisableCompression: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		if !once.TryLock() {
			return nil, errors.New("the connection has ended")
		}
		return c, nil
	}}
}

type unreached struct{ error }

func toSocket(path string) http.RoundTripper {
	return &http.Transport{DisableKeepAlives: true, DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
		if err != nil {
			err = unreached{err}
		}
		return c, err
	}}
}

// pass hands a request on and brings the answer back while it still comes. If it is not known whether Swarm got
// it, there is no answer at all, as when Swarm itself is cut off.
func pass(to http.RoundTripper, w http.ResponseWriter, r *http.Request, path, raw string) {
	line := http.NewResponseController(w)
	line.EnableFullDuplex()
	lines := false
	p := httputil.ReverseProxy{Transport: to, FlushInterval: -1, ErrorLog: quiet,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL = &url.URL{Scheme: "http", Host: "swarm", Path: path, RawPath: raw, RawQuery: p.In.URL.RawQuery}
			p.Out.Host = "swarm"
		},
		ModifyResponse: func(a *http.Response) error {
			if lines = r.ProtoMajor == 1 && a.Header.Get("Content-Type") == "application/x-ndjson"; lines {
				a.Header.Set("Transfer-Encoding", "identity") // see voice.go in internal/api
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if u := (unreached{}); errors.As(err, &u) {
				reply(w, http.StatusServiceUnavailable, silent)
				return
			}
			panic(http.ErrAbortHandler)
		}}
	p.ServeHTTP(w, r)
	if lines {
		line.SetReadDeadline(time.Now()) // somebody can still wait for more sound
	}
}

// silent is what the app says itself when nothing was asked.
const silent = "Swarm does not answer."

func reply(w http.ResponseWriter, code int, why string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": why})
}

// stdio is the line to the holder on the other computer.
type stdio struct{ over func() }

func (s stdio) Read(b []byte) (int, error) {
	n, err := os.Stdin.Read(b)
	if err != nil {
		s.over()
	}
	return n, err
}
func (s stdio) Write(b []byte) (int, error)    { return os.Stdout.Write(b) }
func (s stdio) Close() error                   { s.over(); return nil }
func (stdio) LocalAddr() net.Addr              { return &net.UnixAddr{} }
func (stdio) RemoteAddr() net.Addr             { return &net.UnixAddr{} }
func (stdio) SetDeadline(time.Time) error      { return nil }
func (stdio) SetReadDeadline(time.Time) error  { return nil }
func (stdio) SetWriteDeadline(time.Time) error { return nil }

// one is a listener that hears only one.
type one chan net.Conn

func (o one) Accept() (net.Conn, error) { return <-o, nil }
func (one) Close() error                { return nil }
func (one) Addr() net.Addr              { return &net.UnixAddr{} }

// Link is the small part of Swarm that ssh starts on the other computer. It leads from its input to the Swarm that
// runs there, which sees who started it, and ends with that input. A command cannot get in between: see closed.
func Link(socket string) error {
	if err := closed(); err != nil {
		return err
	}
	end := make(chan struct{})
	c := make(one, 1)
	c <- stdio{sync.OnceFunc(func() { close(end) })}
	to := toSocket(socket)
	srv := &http.Server{Protocols: only2(), ErrorLog: quiet, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path+"/", Path) { // nobody goes on from here to a third computer
			reply(w, http.StatusNotFound, "not found")
			return
		}
		pass(to, w, r, r.URL.Path, r.URL.RawPath)
	})}
	go srv.Serve(c)
	<-end
	return nil
}

// To gives the way to a computer in the list, or nil while there is none.
func (h *Holder) To(id string) http.RoundTripper {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.find(func(s *server) bool { return s.ID == id && !s.gone }); s != nil && s.way != nil {
		return s.way.to
	}
	return nil
}
