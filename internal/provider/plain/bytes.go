package plain

import (
	"context"
	"io"
	"time"

	"swarm/internal/provider"
)

// Bytes asks once, for a service that answers with a sound as it is, and hands over each part the moment it
// comes. An answer that was cut or that has nothing in it is an error.
func (s *Service) Bytes(ctx context.Context, path string, body any, each func([]byte)) error {
	in, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := time.AfterFunc(mostQuiet, func() {
		cancel(&provider.Error{Kind: provider.Busy, Text: s.Name + " said nothing for too long"})
	})
	defer quiet.Stop()
	res, _, err := s.send(in, "POST", path, nil, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	for some := false; ; {
		b := make([]byte, 16<<10)
		n, err := res.Body.Read(b)
		quiet.Reset(mostQuiet)
		if n > 0 {
			some = true
			each(b[:n])
		}
		switch {
		case in.Err() != nil:
			return context.Cause(in)
		case err == io.EOF && some:
			return nil
		case err != nil:
			return s.Broken()
		}
	}
}
