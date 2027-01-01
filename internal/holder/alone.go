package holder

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Alone is a holder for one app, on a computer where no Swarm runs. It listens to the program that started it and to
// nobody else, and ends with it: then its input ends.
func Alone(socket string, o Options) error {
	app := os.Getppid()
	h, err := Open(o)
	if err != nil {
		return err
	}
	defer h.Close()
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer os.Remove(filepath.Dir(socket)) // the app made it for this
	defer l.Close()
	type conn struct{}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, ErrorLog: quiet,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, conn{}, app > 1 && peer(c) == app)
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if own, _ := r.Context().Value(conn{}).(bool); !own {
				reply(w, http.StatusBadRequest, "only the app that started this uses it")
				return
			}
			h.ServeHTTP(w, r)
		})}
	go srv.Serve(l)
	for b := make([]byte, 64); ; {
		if _, err := os.Stdin.Read(b); err != nil {
			return nil
		}
	}
}
