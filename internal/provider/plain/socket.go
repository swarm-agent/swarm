package plain

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"swarm/internal/provider"
)

const mostMessage = 16 << 20 // of a service, in one piece

// Socket is a WebSocket to a service: JSON or bytes in both directions, for hearing and for
// speaking. One goroutine can send while another one reads.
type Socket struct {
	s    *Service
	ctx  context.Context
	conn *websocket.Conn
	hide func(string) string
	once sync.Once
}

// Dial opens one, with the key in the head like every request. path comes behind Base, or is a whole
// address if the service has another one for this. The socket is gone when ctx ends.
func (s *Service) Dial(ctx context.Context, path string, head http.Header) (*Socket, error) {
	secret, err := s.Secret(ctx)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, &provider.Error{Kind: provider.SignIn, Text: s.Name + " is not connected. Connect it in the settings."}
	}
	hide := func(t string) string { return strings.ReplaceAll(t, secret, "[key]") }
	h := http.Header{}
	for k, v := range head {
		h[k] = v
	}
	if s.Sign != nil {
		s.Sign(h, secret)
	} else {
		h.Set("Authorization", "Bearer "+secret)
	}
	if !strings.Contains(path, "://") {
		path = s.Base + path
	}
	conn, res, err := websocket.Dial(ctx, path, &websocket.DialOptions{HTTPClient: web, HTTPHeader: h})
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case res != nil && res.StatusCode != http.StatusSwitchingProtocols:
		var b []byte
		if res.Body != nil {
			b, _ = io.ReadAll(io.LimitReader(res.Body, 1<<20))
		}
		return nil, s.Failure(res.StatusCode, res.Header, []byte(hide(string(b))))
	default: // the address can be in the error
		return nil, &provider.Error{Kind: provider.Busy, Text: s.Name + " could not be reached"}
	}
	conn.SetReadLimit(mostMessage)
	return &Socket{s: s, ctx: ctx, conn: conn, hide: hide}, nil
}

// Send writes v as JSON.
func (k *Socket) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return k.failed(k.conn.Write(k.ctx, websocket.MessageText, b))
}

// SendBytes writes a binary message, for a service that takes sound as it is.
func (k *Socket) SendBytes(b []byte) error {
	return k.failed(k.conn.Write(k.ctx, websocket.MessageBinary, b))
}

// Read waits for the next message. It gives io.EOF when the service hangs up in good order, with
// the code 1000. Whether it had said everything then, only the protocol knows: if not, return Broken.
func (k *Socket) Read() ([]byte, error) {
	_, b, err := k.conn.Read(k.ctx)
	return b, k.failed(err)
}

func (k *Socket) failed(err error) error {
	var end websocket.CloseError
	switch {
	case err == nil:
		return nil
	case k.ctx.Err() != nil:
		return context.Cause(k.ctx)
	case !errors.As(err, &end):
		return &provider.Error{Kind: provider.Busy, Text: "the connection to " + k.s.Name + " was cut"}
	case end.Code == websocket.StatusNormalClosure:
		return io.EOF
	}
	// Many services say why only here. Failure knows their words.
	status := http.StatusBadRequest
	switch end.Code {
	case websocket.StatusGoingAway, websocket.StatusInternalError, websocket.StatusServiceRestart, websocket.StatusTryAgainLater, websocket.StatusBadGateway:
		status = http.StatusServiceUnavailable
	}
	b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": k.hide(end.Reason), "code": k.hide(end.Reason)}})
	return k.s.Failure(status, nil, b)
}

// Failed is Failure for an error that comes as a message: status is the number that the
// service would answer a request with, or 400 if it does not say one.
func (k *Socket) Failed(status int, body []byte) error {
	return k.s.Failure(status, nil, []byte(k.hide(string(body))))
}

// Close hangs up at once, without waiting for the service.
func (k *Socket) Close() { k.once.Do(func() { k.conn.CloseNow() }) }
