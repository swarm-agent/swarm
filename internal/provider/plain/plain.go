// Package plain is what every service with a plain HTTP API needs: asking it, reading its
// stream, telling its errors apart, trying again, and a status with a key. What a service
// says in its stream is up to the packages that use this one.
package plain

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"swarm/internal/provider"
)

const (
	mostQuiet = 5 * time.Minute // without one byte; a model can think for long before it writes
	tries     = 3               // of one step; after that the core waits longer, without a connection
	soon      = 10 * time.Second
	mostEvent = 64 << 20
)

// Service is one that Swarm talks to. Many agents use it at once.
type Service struct {
	Name string // as people know it
	Base string // such as https://openrouter.ai/api/v1
	// Secret gives the key or token for the next request.
	Secret func(ctx context.Context) (string, error)
	// Sign puts it into the head of a request. Without it that is "Authorization: Bearer".
	Sign func(h http.Header, secret string)
	// Renew gives another secret for one that the service did not take, if it can run out.
	Renew func(ctx context.Context, refused string) (string, error)
}

// A redirect could take a key to somebody else.
var web = &http.Client{Transport: func() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 64
	return t
}(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Ask sends a request that is not about a model, such as one of a sign-in, just as safely.
func Ask(req *http.Request) (*http.Response, error) { return web.Do(req) }

// Warm opens a connection to the service, so that the next request does not wait for one. It asks for
// nothing, sends no key and does not wait, and if it fails nobody hears of it: the request then does it again.
func (s *Service) Warm(ctx context.Context) {
	at, err := url.Parse(s.Base)
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, soon)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "HEAD", at.Scheme+"://"+at.Host+"/", nil)
		if err != nil {
			return
		}
		if res, err := web.Do(req); err == nil {
			res.Body.Close()
		}
	}()
}

// send gives an answer only if it is a good one. hide takes the secret out of a text.
func (s *Service) send(ctx context.Context, method, path string, head http.Header, body any) (res *http.Response, hide func(string) string, err error) {
	hide = func(t string) string { return t }
	secret, err := s.Secret(ctx)
	if err != nil {
		return nil, hide, err
	}
	if secret == "" {
		return nil, hide, &provider.Error{Kind: provider.SignIn, Text: s.Name + " is not connected. Connect it in the settings."}
	}
	res, hide, err = s.sendWith(ctx, secret, method, path, head, body)
	if refused := new(unaccepted); errors.As(err, refused) {
		err = refused.why
		if s.Renew == nil {
			return nil, hide, err
		}
		again, e := s.Renew(ctx, secret)
		if e != nil || again == "" || again == secret {
			return nil, hide, cmp.Or(e, err)
		}
		if res, hide, err = s.sendWith(ctx, again, method, path, head, body); errors.As(err, refused) {
			err = refused.why
		}
	}
	return res, hide, err
}

// unaccepted is a secret that the service does not take.
type unaccepted struct{ why error }

func (u unaccepted) Error() string { return u.why.Error() }

func (s *Service) sendWith(ctx context.Context, secret, method, path string, head http.Header, body any) (res *http.Response, hide func(string) string, err error) {
	hide = func(t string) string { return strings.ReplaceAll(t, secret, "[key]") }
	var in io.Reader
	if body != nil {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false) // the code in it would cost more tokens
		if err := e.Encode(body); err != nil {
			return nil, hide, err
		}
		in = &b
	}
	req, err := http.NewRequestWithContext(ctx, method, s.Base+path, in)
	if err != nil {
		return nil, hide, err
	}
	for k, v := range head {
		req.Header[k] = v
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.Sign != nil {
		s.Sign(req.Header, secret)
	} else {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if res, err = web.Do(req); err != nil {
		if ctx.Err() != nil {
			return nil, hide, context.Cause(ctx)
		}
		return nil, hide, &provider.Error{Kind: provider.Busy, Text: s.Name + " could not be reached: " + hide(inner(err).Error())}
	}
	if res.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, mostEvent)) // it can have the text of a PDF in it
		res.Body.Close()
		b = []byte(hide(string(b)))
		err = s.Failure(res.StatusCode, res.Header, b)
		if e, ok := err.(*provider.Error); ok {
			e.Said = b
		}
		if res.StatusCode == http.StatusUnauthorized {
			err = unaccepted{err}
		}
		return nil, hide, err
	}
	return res, hide, nil
}

// inner leaves out the address, which can have something in it that is not for others.
func inner(err error) error {
	if in := errors.Unwrap(err); in != nil {
		return in
	}
	return err
}

// Get asks for something small, such as the models.
func (s *Service) Get(ctx context.Context, path string, into any) error {
	return s.whole(ctx, "GET", path, nil, into)
}

// Post has something made, once, and reads the whole answer.
func (s *Service) Post(ctx context.Context, path string, body, into any) error {
	return s.whole(ctx, "POST", path, body, into)
}

func (s *Service) whole(ctx context.Context, method, path string, body, into any) error {
	res, _, err := s.send(ctx, method, path, nil, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, mostEvent)).Decode(into); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return &provider.Error{Kind: provider.Busy, Text: s.Name + " gave an answer that cannot be read"}
	}
	return nil
}

// Stream asks once and hands over each server-sent event: its name, which can be empty, and
// its data. It ends without an error when the stream ends, or when each gives io.EOF. Whether
// the answer was whole then, only the protocol says: if not, return Broken.
func (s *Service) Stream(ctx context.Context, path string, head http.Header, body any, each func(event string, data []byte) error) error {
	in, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := time.AfterFunc(mostQuiet, func() {
		cancel(&provider.Error{Kind: provider.Busy, Text: s.Name + " said nothing for too long"})
	})
	defer quiet.Stop()
	res, hide, err := s.send(in, "POST", path, head, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	r := bufio.NewReaderSize(res.Body, 64<<10)
	name := ""
	var data []byte
	for {
		line, err := r.ReadSlice('\n')
		quiet.Reset(mostQuiet)
		part := bytes.TrimRight(line, "\r\n")
		if err == bufio.ErrBufferFull || err == nil && len(part) > 0 {
			whole := append([]byte(nil), part...)
			for err == bufio.ErrBufferFull {
				line, err = r.ReadSlice('\n')
				if whole = append(whole, line...); len(whole) > mostEvent {
					return &provider.Error{Kind: provider.Bad, Text: s.Name + " sent an answer that is too long"}
				}
			}
			field, value, _ := bytes.Cut(bytes.TrimRight(whole, "\r\n"), []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(field) {
			case "event":
				name = string(value)
			case "data":
				if data != nil {
					data = append(data, '\n')
				}
				data = append(data, value...)
			}
		}
		if err == nil && len(part) > 0 {
			continue
		}
		if (err == nil || err == io.EOF) && data != nil {
			if said := each(name, []byte(hide(string(data)))); said == io.EOF {
				return nil
			} else if said != nil {
				return said
			}
		}
		name, data = "", nil
		switch {
		case in.Err() != nil:
			return context.Cause(in)
		case err == io.EOF:
			return nil
		case err != nil:
			return &provider.Error{Kind: provider.Busy, Text: "the connection to " + s.Name + " was cut: " + hide(err.Error())}
		}
	}
}

// Broken is for a stream that ended before the answer did.
func (s *Service) Broken() error {
	return &provider.Error{Kind: provider.Busy, Text: "the connection to " + s.Name + " was cut in the middle of an answer"}
}

// garbled is what a model wrote wrong. It can be right the next time.
type garbled struct{ why *provider.Error }

func (g garbled) Error() string { return g.why.Text }
func (g garbled) Unwrap() error { return g.why }

// Garbled is for an answer that cannot be used, such as a call that is no JSON.
func Garbled(text string) error { return garbled{&provider.Error{Kind: provider.Bad, Text: text}} }

type watched struct {
	provider.Out
	wrote bool
}

func (w *watched) Text(s string)  { w.wrote = true; w.Out.Text(s) }
func (w *watched) Think(s string) { w.wrote = true; w.Out.Think(s) }

// Step makes one step, and makes it again if trying again soon can help. once asks the
// service one time.
func Step(ctx context.Context, out provider.Out, once func(out provider.Out) error) error {
	for n := 1; ; n++ {
		w := &watched{Out: out}
		err := once(w)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var e *provider.Error
		var g garbled
		if err == nil || n == tries || !errors.As(err, &e) {
			return err
		}
		wait := time.Second<<(n-1) + rand.N(time.Second/2)
		switch left := time.Until(e.Until); {
		case errors.As(err, &g):
			wait = 0
		case e.Until.IsZero() && e.Kind == provider.Busy:
		case !e.Until.IsZero() && left < soon && (e.Kind == provider.Busy || e.Kind == provider.Limit):
			wait = max(left, 0) + rand.N(time.Second/2)
		default:
			return err
		}
		if w.wrote {
			out.Restart()
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}
