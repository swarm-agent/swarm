package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"swarm/internal/permit"
)

// A tool can answer with a link to a file on the site of its server, which wants the same sign-in as the tools. No agent has
// that, so Swarm fetches the file itself and puts it into the folder for files: see docs/files.md.

const (
	quietTime = 2 * time.Minute // a download from which nothing comes for so long is over
	mostHops  = 10              // from one address to the next
)

// Shelf is the folder for files, for one agent. Paths are full ones.
type Shelf interface {
	Dir() string
	Fits(p string) error
	Save(p string, from io.Reader, size int64) (version int, err error)
}

type saveInput struct{ Server, Link, Path string }

// download is a file that is to be saved.
type download struct {
	server, name string // its ID, and what the person calls it
	link         *url.URL
	path         string
}

func (u *Use) aim(input json.RawMessage) (*download, error) {
	var in saveInput
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, err
	}
	u.s.mu.Lock()
	i := slices.IndexFunc(u.s.list, func(sv *server) bool { return strings.EqualFold(sv.Name, strings.TrimSpace(in.Server)) })
	var sv *server
	if i >= 0 {
		sv = u.s.list[i]
	}
	u.s.mu.Unlock()
	if sv == nil {
		return nil, fmt.Errorf("there is no MCP server called %q. find_tools says which there are", in.Server)
	}
	link, err := sv.own(in.Link)
	if err != nil {
		return nil, err
	}
	p := strings.TrimPrefix(strings.TrimSpace(in.Path), "$SWARM_FILES/")
	if !filepath.IsAbs(p) {
		p = filepath.Join(u.shelf.Dir(), p)
	}
	return &download{sv.ID, sv.Name, link, p}, u.shelf.Fits(p)
}

func (d *download) judged() permit.Command {
	input := written(map[string]string{"link": d.link.String(), "path": d.path}, "")
	return permit.Command{Line: seen(fmt.Sprintf("Save a file from the MCP server %s, with the sign-in there\nlink: %s\nas: %s", d.name, d.link, d.path)),
		Call: &permit.Call{Server: d.name, Tool: saves, Input: string(input), Saves: true}}
}

// own reads a link that has to be on the site of the server: only that gets the sign-in.
func (sv *server) own(link string) (*url.URL, error) {
	if !sv.On {
		return nil, fmt.Errorf("the MCP server %s is turned off", sv.Name)
	}
	if sv.Address == "" {
		return nil, fmt.Errorf("the MCP server %s is a program on this computer. It has no site, and Swarm no sign-in for one, so there is nothing to save this way. An agent can put a file that the program wrote, or one that anybody may load, into the folder for files with bash", sv.Name)
	}
	site, err := url.Parse(sv.Address)
	if err != nil {
		return nil, err
	}
	link = strings.TrimSpace(link)
	to, err := site.Parse(link)
	if err != nil || link == "" || len(link) > mostLink || to.User != nil {
		return nil, errors.New("this is no link that Swarm can open")
	}
	to.Fragment, to.RawFragment = "", ""
	if strings.Contains(link, hidden) || strings.Contains(link, url.QueryEscape(hidden)) || sv.hide(to.String()) != to.String() {
		return nil, errors.New("this link has the key of the server in it, which Swarm shows to nobody, so it cannot be used")
	}
	if !oneSite(site, to) {
		return nil, fmt.Errorf("this link is not on the site of the MCP server %s, %s://%s, and its sign-in goes nowhere else. What anybody may load an agent can get with bash", sv.Name, site.Scheme, site.Host)
	}
	return to, nil
}

// oneSite says whether two addresses have the same scheme, host and port.
func oneSite(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		return cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme])
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

// fetch saves a file. If anything goes wrong, nothing has changed in the folder.
func (u *Use) fetch(ctx context.Context, d *download) (string, error) {
	u.s.mu.Lock()
	_, sv, err := u.s.find(d.server)
	u.s.mu.Unlock()
	if err == nil {
		_, err = sv.own(d.link.String()) // it can have another address since this was judged
	}
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(sv.life, func() { cancel(errors.New("the MCP server was changed, turned off or started anew meanwhile")) })()
	quiet := time.AfterFunc(quietTime, func() {
		cancel(fmt.Errorf("nothing came from the server for %d minutes. Try again later", int(quietTime.Minutes())))
	})
	defer quiet.Stop()

	res, err := sv.open(ctx, d.link)
	if err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		return "", fmt.Errorf("nothing was saved: %s", sv.clean(err.Error(), mostWhy))
	}
	defer res.Body.Close()
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if end := strings.ToLower(filepath.Ext(d.path)); kind == "text/html" && end != ".html" && end != ".htm" {
		return "", errors.New("nothing was saved: a web page came and not a file. Most likely the link has expired or the sign-in has ended. Get a new link from the server's tool. If you do want the page, choose a name that ends with .html")
	}
	if c := res.Header.Get("Content-Encoding"); c != "" && !strings.EqualFold(c, "identity") {
		return "", errors.New("nothing was saved: the server sends the file packed in a way that Swarm did not ask for")
	}
	body := &coming{from: res.Body, quiet: quiet}
	n, err := u.shelf.Save(d.path, body, res.ContentLength)
	switch {
	case err == nil:
		return fmt.Sprintf("Saved %s, %s. It is version %d.", d.path, much(body.n), n), nil
	case body.err != nil && ctx.Err() != nil:
		err = context.Cause(ctx)
	case body.err != nil:
		of := ""
		if res.ContentLength > 0 {
			of = " of " + much(res.ContentLength)
		}
		err = fmt.Errorf("the connection broke after %s%s. Try it again", much(body.n), of)
	case errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT):
		err = errors.New("the disk is full")
	}
	return "", fmt.Errorf("nothing was saved: %w", err)
}

// coming is a download. It keeps apart what went wrong with it from what goes wrong with the disk.
type coming struct {
	from  io.Reader
	quiet *time.Timer
	n     int64
	err   error
}

func (c *coming) Read(b []byte) (int, error) {
	n, err := c.from.Read(b)
	c.quiet.Reset(quietTime)
	if c.n += int64(n); err == io.EOF {
		c.quiet.Stop()
	} else if err != nil {
		c.err = err
	}
	return n, err
}

func much(n int64) string {
	switch {
	case n < 1<<20:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// open asks for a file on the site of the server. If that leads to another site, the file is taken from there without any header
// of the person, and only from where a sign-in could lead too. From then on none is sent any more, also not back at the server.
func (sv *server) open(ctx context.Context, at *url.URL) (*http.Response, error) {
	site, err := url.Parse(sv.Address)
	if err != nil {
		return nil, err
	}
	a := sv.account
	if byHand(sv.values) {
		a = nil
	}
	o := around(ctx, site)
	for hops, home, renewed := 0, true, false; hops < mostHops; hops++ {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
		if err != nil {
			return nil, errors.New("this is no link that Swarm can open")
		}
		access := ""
		if home {
			if access, err = a.access(ctx, sv.Address); err != nil {
				return nil, err
			}
			if access == "" && a.over(sv.Address) {
				return nil, errors.New("the sign-in at this server has ended. The person has to sign in again in the settings")
			}
			for k, v := range sv.values {
				r.Header.Set(k, v)
			}
			if access != "" {
				r.Header.Set("Authorization", "Bearer "+access)
			}
		} else if _, err := o.safe(at.String()); err != nil {
			return nil, errors.New("the server leads to another address that Swarm does not trust: it has to begin with https:// and must not lead into your own network")
		}
		r.Header.Set("Accept", "*/*")
		r.Header.Set("Accept-Encoding", "identity")
		res, err := o.client(r).Do(r)
		if errors.Is(err, errUnsafe) {
			return nil, errors.New("the server leads to another address that is in your own network, and Swarm does not go there")
		}
		if err != nil {
			return nil, unreachable(err)
		}
		if res.StatusCode == http.StatusOK {
			return res, nil
		}
		res.Body.Close()
		switch code := res.StatusCode; {
		case slices.Contains([]int{301, 302, 303, 307, 308}, code):
			if at, err = res.Location(); err != nil {
				return nil, errors.New("the server leads to another address, and does not say to which")
			}
			at.Fragment, at.RawFragment = "", ""
			if home = home && oneSite(site, at); !home && sv.hide(at.String()) != at.String() {
				return nil, errors.New("the server leads to another site with its key in the address, and Swarm does not send that there")
			}
		case code == http.StatusUnauthorized && access != "" && !renewed && a.renews():
			renewed = true
			if err := a.renewed(ctx, access); err != nil {
				return nil, err
			}
		case code == http.StatusUnauthorized && home:
			return nil, errors.New("the server does not take the sign-in or key for this link (401). Get a new link from its tool. If the tool does not work either, the person has to sign in again or give another key in the settings")
		case code == http.StatusUnauthorized || code == http.StatusForbidden:
			return nil, fmt.Errorf("the server does not give this file (%d). Most likely the link has expired: get a new one from its tool. Or the person has no right to it there", code)
		case code == http.StatusNotFound || code == http.StatusGone:
			return nil, fmt.Errorf("there is no file at this link (%d). Most likely it has expired: get a new one from the server's tool", code)
		case code == http.StatusTooManyRequests:
			return nil, errors.New("the server gets too many requests. Try again later")
		case code/100 == 5:
			return nil, fmt.Errorf("the server has trouble (%d). Try again later", code)
		default:
			return nil, fmt.Errorf("the server gave no file (%d)", code)
		}
	}
	return nil, errors.New("the link leads from one address to the next without end")
}

// over says whether there was a sign-in for this address that cannot be renewed any more.
func (a *account) over(address string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now.Ended && a.now.For == address
}

// renews says whether the sign-in can be renewed. One that cannot must not end because of a link that has expired.
func (a *account) renews() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now.Refresh != ""
}
