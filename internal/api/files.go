package api

import (
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"swarm/internal/core"
	"swarm/wire"
)

// files adds the files that agents and chats made. To change one, change it in the folder.
func files(c *core.Core, m *http.ServeMux, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/files", func(r *http.Request) (any, error) {
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		before, err := num(r, "before", 0, 1<<62)
		if err != nil {
			return nil, err
		}
		return c.Files(r.Context(), wire.FilesQuery{Session: r.FormValue("session"), Paths: r.Form["path"], Tags: r.Form["tag"], Deleted: r.FormValue("deleted") == "true", Limit: int(limit), Before: before, BeforeID: r.FormValue("before_id")})
	})
	on("GET /v1/files/{id}", func(r *http.Request) (any, error) {
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		before, err := num(r, "before", 0, 1<<31)
		if err != nil {
			return nil, err
		}
		return c.FileVersions(r.Context(), r.PathValue("id"), before, int(limit))
	})
	// A file can be larger than the memory, so it has no limit here: the core looks how much room the disk has.
	m.HandleFunc("POST /v1/attached", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sent, err := c.Attach(r.Context(), q.Get("name"), q.Get("from"), r.Body, r.ContentLength)
		reply(w, sent, err)
	})
	m.HandleFunc("GET /v1/files/{id}/versions/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.ParseInt(r.PathValue("n"), 10, 64)
		if err != nil {
			reply(w, nil, bad{err})
			return
		}
		aside := int64(0)
		if a := r.URL.Query().Get("aside"); a != "" {
			if aside, err = strconv.ParseInt(a, 10, 64); err != nil || aside < 1 {
				reply(w, nil, bad{fmt.Errorf("aside is a number from 1, not %q", a)})
				return
			}
		}
		name, v, stays, content, err := c.FileContent(r.Context(), r.PathValue("id"), n, aside)
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer content.Close()
		kind := mime.TypeByExtension(filepath.Ext(name))
		if kind == "" {
			kind = "application/octet-stream"
		}
		h := w.Header()
		h.Set("Content-Type", kind)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox") // a page can be from anybody
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		h.Set("ETag", `"`+v.Hash+`"`)
		h.Set("Cache-Control", "private, no-cache") // ask each time: the ETag says whether it is still the same
		if stays {
			h.Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		http.ServeContent(w, r, "", time.Time{}, content)
	})
}
