package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"syscall"
)

// web is a server with an address. Each message to it is a request of its own, and it answers with JSON or with a
// stream of events: https://modelcontextprotocol.io/specification/2025-11-25/basic/transports
type web struct {
	address string
	headers map[string]string // secret
	account *account          // nil if a key in the headers is in its place
	http    *http.Client
	changed chan struct{}
	gone    chan struct{}

	mu      sync.Mutex
	number  int
	session string
	version string
	reason  *trouble
}

func (sv *server) address() (link, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 16
	a := sv.account
	if byHand(sv.values) {
		a = nil
	}
	return &web{address: sv.Address, headers: sv.values, account: a, changed: make(chan struct{}, 1), gone: make(chan struct{}),
		// The headers go to this address and nowhere else.
		http: &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (w *web) speaks(version string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.version = version
}

// end notes that the link is of no use any more.
func (w *web) end(t *trouble) *trouble {
	t.dead = true
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reason == nil {
		w.reason = t
		close(w.gone)
	}
	return t
}

// request sends a message. If the server does not take the access of a sign-in any more, that is renewed and the message sent
// once more: a server that says so did nothing with it.
func (w *web) request(ctx context.Context, method string, b []byte) (*http.Response, error) {
	for try := 0; ; try++ {
		access, err := w.account.access(ctx, w.address)
		if err != nil {
			return nil, err
		}
		w.mu.Lock()
		session := w.session
		w.mu.Unlock()
		res, err := w.send(ctx, method, b, access)
		if err != nil {
			return nil, err
		}
		if res.StatusCode/100 == 2 {
			return res, nil
		}
		if res.StatusCode == http.StatusUnauthorized && access != "" && try == 0 && method != http.MethodDelete {
			if err := w.account.renewed(ctx, access); err != nil {
				res.Body.Close()
				return nil, err
			}
			if w.account.signedIn(w.address) {
				res.Body.Close()
				continue
			}
		}
		defer res.Body.Close()
		return nil, w.refused(ctx, res, session, access)
	}
}

func (w *web) send(ctx context.Context, method string, b []byte, access string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, w.address, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	for k, v := range w.headers {
		r.Header.Set(k, v)
	}
	if access != "" {
		r.Header.Set("Authorization", "Bearer "+access)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w.mu.Lock()
	session, version := w.session, w.version
	w.mu.Unlock()
	if session != "" {
		r.Header.Set("Mcp-Session-Id", session)
	}
	if version != "" {
		r.Header.Set("Mcp-Protocol-Version", version)
	}
	res, err := w.http.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, w.end(unreachable(err))
	}
	return res, nil
}

// unreachable says why there was no answer at all.
func unreachable(err error) *trouble {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	var dns *net.DNSError
	var op *net.OpError
	t := &trouble{unsent: errors.As(err, &op) && op.Op == "dial"}
	switch {
	case errors.As(err, &dns):
		t.text = "There is no server with this name. Look at the address, and whether this computer is online."
	case errors.Is(err, syscall.ECONNREFUSED):
		t.text = "Nothing answers at this address. Perhaps the server is not running."
	default:
		t.text = "The server cannot be reached: " + err.Error()
	}
	return t
}

// refused says what an answer means that is none.
func (w *web) refused(ctx context.Context, res *http.Response, session, access string) *trouble {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var m message
	said := ""
	if json.Unmarshal(b, &m) == nil && m.Error != nil {
		said = m.Error.Message
	}
	switch code := res.StatusCode; {
	case code == http.StatusUnauthorized && w.account != nil && res.Request.Method != http.MethodDelete:
		t := w.account.asks(ctx, w.address, res.Header)
		if t.said = said; !t.signIn && len(w.headers) > 0 {
			t.text = "The server does not take this key. Look at the headers, or get a new key from the service."
		}
		return w.end(t)
	case code == http.StatusUnauthorized:
		return w.end(&trouble{key: true, unsent: true, text: "The server does not take this key. Look at the headers, or get a new key from the service.", said: said})
	case code == http.StatusForbidden && access != "":
		w.account.lacks(res.Header)
		return &trouble{key: true, signIn: true, unsent: true, text: "The server does not allow this with this sign-in. The person can sign in again in the settings, and allow more there.", said: said}
	case code == http.StatusForbidden:
		return &trouble{key: true, unsent: true, text: "The server does not allow this. The key can be wrong, or have no right to do it.", said: said}
	case code == http.StatusNotFound && session != "":
		return w.end(&trouble{unsent: true, text: "The server has forgotten Swarm. It is asked anew at the next use."})
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return &trouble{text: fmt.Sprintf("There is no MCP server at this address that Swarm can speak to (%d). Look at the address: it often ends with /mcp. One that ends with /sse is of an older kind that Swarm does not know.", code), said: said}
	case code/100 == 3:
		return &trouble{text: "This address leads to another one, and Swarm does not send the headers there. If you trust it, use that one: " + res.Header.Get("Location")}
	case code == http.StatusTooManyRequests:
		return &trouble{text: "The server gets too many requests. Try again later.", said: said}
	case code/100 == 5:
		return &trouble{text: fmt.Sprintf("The server has trouble (%d). Try again later.", code), said: said}
	default:
		return &trouble{text: fmt.Sprintf("The server refused that (%d).", code), said: said}
	}
}

func (w *web) tell(ctx context.Context, method string) error {
	b, err := json.Marshal(message{Version: "2.0", Method: method})
	if err != nil {
		return err
	}
	return w.post(ctx, b)
}

// post sends what needs no answer.
func (w *web) post(ctx context.Context, b []byte) error {
	res, err := w.request(ctx, http.MethodPost, b)
	if err == nil {
		res.Body.Close()
	}
	return err
}

func (w *web) ask(ctx context.Context, method string, params any) (json.RawMessage, error) {
	w.mu.Lock()
	w.number++
	id := strconv.Itoa(w.number)
	w.mu.Unlock()
	b, err := json.Marshal(message{Version: "2.0", ID: json.RawMessage(id), Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	res, err := w.request(ctx, http.MethodPost, b)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if s := res.Header.Get("Mcp-Session-Id"); s != "" && method == "initialize" && len(s) < 4096 {
		w.mu.Lock()
		w.session = s
		w.mu.Unlock()
	}
	m, err := w.read(ctx, res, id)
	if err != nil {
		if ctx.Err() == nil {
			return nil, err
		}
		if method != "initialize" { // the server can stop now
			bye, cancel := context.WithTimeout(context.WithoutCancel(ctx), byeTime)
			b, _ := json.Marshal(message{Version: "2.0", Method: "notifications/cancelled", Params: map[string]any{"requestId": json.RawMessage(id), "reason": "nobody waits for it any more"}})
			go func() {
				defer cancel()
				w.post(bye, b)
			}()
		}
		return nil, context.Cause(ctx)
	}
	return m.outcome()
}

// read finds the answer in a body.
func (w *web) read(ctx context.Context, res *http.Response, id string) (m message, err error) {
	most := &io.LimitedReader{R: res.Body, N: mostMessage}
	broken := func(err error) error {
		if most.N <= 0 {
			return &trouble{text: fmt.Sprintf("The answer is larger than Swarm takes (%d MB).", mostMessage>>20)}
		}
		if err == nil || err == io.EOF {
			return &trouble{text: "The connection ended before the answer was there, so it is not known what the server did."}
		}
		return &trouble{text: "The connection broke before the answer was there, so it is not known what the server did: " + err.Error()}
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != "text/event-stream" {
		b, err := io.ReadAll(most)
		if err != nil || most.N <= 0 {
			return m, broken(err)
		}
		if json.Unmarshal(b, &m) != nil || string(m.ID) != id {
			return m, &trouble{text: "Something answers at this address, but not as an MCP server does. Look at the address: it often ends with /mcp."}
		}
		return m, nil
	}
	lines := bufio.NewReader(most)
	var data []byte
	for {
		l, err := lines.ReadBytes('\n')
		if err != nil {
			return m, broken(err)
		}
		l = bytes.TrimRight(l, "\r\n")
		if more, ok := bytes.CutPrefix(l, []byte("data:")); ok {
			data = append(append(data, bytes.TrimPrefix(more, []byte(" "))...), '\n')
			continue
		}
		if len(l) > 0 || len(data) == 0 {
			continue
		}
		m = message{}
		ok := json.Unmarshal(data, &m) == nil
		data = data[:0]
		switch {
		case !ok:
		case m.Method != "" && m.ID != nil:
			if err := w.post(ctx, m.reply()); err != nil {
				return m, err
			}
		case m.Method == "notifications/tools/list_changed":
			signal(w.changed)
		case m.Method == "" && string(m.ID) == id:
			return m, nil
		}
	}
}

func (w *web) ended() <-chan struct{} { return w.gone }
func (w *web) news() <-chan struct{}  { return w.changed }
func (w *web) why() *trouble {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reason
}

func (w *web) close() {
	w.mu.Lock()
	session, alive := w.session, w.reason == nil
	w.mu.Unlock()
	if alive && session != "" {
		ctx, cancel := context.WithTimeout(context.Background(), byeTime)
		if res, err := w.request(ctx, http.MethodDelete, nil); err == nil {
			res.Body.Close()
		}
		cancel()
	}
	w.end(&trouble{text: "Swarm ended the connection."})
	w.http.CloseIdleConnections()
}
