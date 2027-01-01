package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// How to sign in at a server, by https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization: the server
// names who signs people in (RFC 9728), and that one says where (RFC 8414). All of it can be from anybody, so only
// addresses that outside lets through are asked, opened or get a secret.

const (
	askTime    = 20 * time.Second // the most that one step of a sign-in takes
	mostSaid   = 1 << 20          // bytes of an answer
	mostIssuer = 3                // of those that sign people in, so many are tried
	mostScope  = 2000             // bytes
	mostLink   = 8000             // bytes of an address; those with a signature are long
)

// way is how to sign in at one server.
type way struct {
	Meta     string `json:"meta,omitempty"` // where the server says who signs people in
	Resource string `json:"resource"`       // what the access is for
	Issuer   string `json:"issuer"`
	Token    string `json:"token_endpoint"`
	Revoke   string `json:"revocation_endpoint,omitempty"`

	authorize, register string
	scopes              string // all that the server has
	offline             bool   // access that can be renewed has to be asked for
	methods             []string
	saysIssuer          bool // each answer says who gives it (RFC 9207)
}

// late is an error that can be over at the next try.
type late struct{ error }

var (
	errUnsafe = errors.New("it names an address that Swarm does not trust with a sign-in: each has to begin with https:// and must not lead into your own network")
	errAway   = late{errors.New("the service that signs you in cannot be reached now. Try it again later")}
	errNoWay  = errors.New("it does not say how to sign in")
)

// find asks how to sign in at the server with this address. meta is where the server said that this is written, if it did.
func find(ctx context.Context, address, meta string) (*way, error) {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	own, err := url.Parse(address)
	if err != nil {
		return nil, errNoWay
	}
	o := around(ctx, own)
	if own.Scheme != "https" && !o.here {
		return nil, errors.New("a sign-in needs an address with https://, as otherwise others could read it on the way")
	}
	places := known(own, "oauth-protected-resource", false)
	if own.Path != "" && own.Path != "/" {
		places = append(places, known(&url.URL{Scheme: own.Scheme, Host: own.Host}, "oauth-protected-resource", false)...)
	}
	if meta != "" {
		if _, err := o.safe(meta); err != nil {
			return nil, err
		}
		places = append([]string{meta}, places...)
	}
	var says struct {
		Resource string
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
	}
	w := &way{}
	var away error
	for _, p := range places {
		says.Resource, says.Servers, says.Scopes = "", nil, nil
		ok, err := o.get(ctx, p, &says)
		if ok && len(says.Servers) > 0 {
			w.Meta = p
			break
		}
		if err != nil {
			away = err
		}
	}
	switch {
	case w.Meta != "":
		if !covers(says.Resource, own) {
			return nil, errors.New("what it says about the sign-in is for another address")
		}
		w.Resource, w.scopes = says.Resource, scope(strings.Join(says.Scopes, " "))
	case away != nil:
		return nil, away
	default: // before 2025-06-18 a server signed people in itself
		w.Resource, says.Servers = address, []string{own.Scheme + "://" + own.Host}
	}
	err = errNoWay
	for _, issuer := range says.Servers[:min(len(says.Servers), mostIssuer)] {
		if err = o.at(ctx, w, issuer); err == nil {
			return w, nil
		}
	}
	return nil, err
}

// at reads what the one that signs people in says about itself.
func (o *outside) at(ctx context.Context, w *way, issuer string) error {
	u, err := o.safe(issuer)
	if err != nil || u.RawQuery != "" {
		return errUnsafe
	}
	places := append(known(u, "oauth-authorization-server", false), known(u, "openid-configuration", false)...)
	if strings.Trim(u.Path, "/") != "" {
		places = append(places, known(u, "openid-configuration", true)...)
	}
	var says struct {
		Issuer     string
		Authorize  string   `json:"authorization_endpoint"`
		Token      string   `json:"token_endpoint"`
		Register   string   `json:"registration_endpoint"`
		Revoke     string   `json:"revocation_endpoint"`
		Challenges []string `json:"code_challenge_methods_supported"`
		Methods    []string `json:"token_endpoint_auth_methods_supported"`
		Scopes     []string `json:"scopes_supported"`
		SaysIssuer bool     `json:"authorization_response_iss_parameter_supported"`
	}
	found, away := false, error(nil)
	for _, p := range places {
		ok, err := o.get(ctx, p, &says)
		if found = ok && says.Issuer != ""; found {
			break
		}
		if err != nil {
			away = err
		}
	}
	switch {
	case !found && away != nil:
		return away
	case !found:
		return errNoWay
	case !same(says.Issuer, issuer):
		return errors.New("the service that signs you in says that it is another one")
	case !slices.Contains(says.Challenges, "S256"):
		return errors.New("the service that signs you in does not offer the protection that a sign-in needs (PKCE with S256)")
	case says.Register == "":
		return errors.New("the service that signs you in only takes programs that it knows already, and Swarm cannot register itself there")
	}
	for _, a := range []string{says.Authorize, says.Token, says.Register} {
		if _, err := o.safe(a); err != nil {
			return err
		}
	}
	if _, err := o.safe(says.Revoke); err != nil {
		says.Revoke = ""
	}
	w.Issuer, w.authorize, w.Token, w.register, w.Revoke = says.Issuer, says.Authorize, says.Token, says.Register, says.Revoke
	w.offline, w.methods, w.saysIssuer = slices.Contains(says.Scopes, "offline_access"), says.Methods, says.SaysIssuer
	return nil
}

// known gives the well-known address for u. Its path comes behind the name, or before it for what is older.
func known(u *url.URL, name string, older bool) []string {
	path := strings.TrimSuffix(u.EscapedPath(), "/")
	at := u.Scheme + "://" + u.Host
	if older {
		return []string{at + path + "/.well-known/" + name}
	}
	if at += "/.well-known/" + name + path; u.RawQuery != "" {
		at += "?" + u.RawQuery
	}
	return []string{at}
}

func same(a, b string) bool { return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/") }

// covers says whether access for resource is meant for this address.
func covers(resource string, own *url.URL) bool {
	r, err := url.Parse(resource)
	if err != nil || r.Scheme != own.Scheme || !strings.EqualFold(r.Host, own.Host) || r.User != nil || r.Fragment != "" {
		return false
	}
	under := strings.TrimSuffix(r.Path, "/") + "/"
	return strings.HasPrefix(strings.TrimSuffix(own.Path, "/")+"/", under)
}

// scope gives a list of rights, or nothing if it is none.
func scope(text string) string {
	if len(text) > mostScope || strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' || r == '"' || r == '\\' }) {
		return ""
	}
	return strings.Join(strings.Fields(text), " ")
}

var challenged = regexp.MustCompile(`(?i)(?:^|[\s,])(resource_metadata|scope|error)\s*=\s*(?:"([^"]*)"|([^\s,"]+))`)

// challenge reads the header with which a server says what it wants.
func challenge(h http.Header) (meta, scopes, code string) {
	for _, l := range h.Values("WWW-Authenticate") {
		for _, m := range challenged.FindAllStringSubmatch(l, -1) {
			switch strings.ToLower(m[1]) {
			case "resource_metadata":
				meta = m[2] + m[3]
			case "scope":
				scopes = scope(m[2] + m[3])
			case "error":
				code = m[2] + m[3]
			}
		}
	}
	return
}

// outside asks addresses that a server names. The person gave only that of the server itself.
type outside struct {
	own  string // the host that the person gave
	here bool   // it is this computer
	near bool   // it is in a network that not everybody reaches, so others there are fine too
}

func around(ctx context.Context, own *url.URL) *outside {
	o := &outside{own: strings.ToLower(own.Hostname())}
	if o.here = local(o.own); o.here {
		o.near = true
	} else if ip, err := netip.ParseAddr(o.own); err == nil {
		o.near = !public(ip)
	} else if all, err := net.DefaultResolver.LookupNetIP(ctx, "ip", o.own); err == nil {
		o.near = len(all) > 0 && !slices.ContainsFunc(all, public)
	}
	return o
}

// local says whether a host is this computer.
func local(host string) bool {
	host = strings.TrimSuffix(host, ".")
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && ip.Unmap().IsLoopback()
}

var shared = netip.MustParsePrefix("100.64.0.0/10") // of a provider, or of a private network over others

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip)
}

// safe reads an address that may be asked and opened.
func (o *outside) safe(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(address) > mostLink ||
		strings.ContainsFunc(address, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, errUnsafe
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && o.here && local(host)) {
		return nil, errUnsafe
	}
	ip, err := netip.ParseAddr(host)
	if host != o.own && !o.near && (local(host) || err == nil && !public(ip)) {
		return nil, errUnsafe
	}
	return u, nil
}

// get reads what is written at an address. Without an error and not ok, there is nothing of use.
func (o *outside) get(ctx context.Context, address string, into any) (ok bool, err error) {
	for range 4 { // it can be somewhere else
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return false, errUnsafe
		}
		res, b, err := o.ask(r)
		if err != nil {
			return false, err
		}
		switch {
		case res.StatusCode == http.StatusOK:
			return json.Unmarshal(b, into) == nil, nil
		case res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests:
			return false, errAway
		case res.StatusCode/100 != 3:
			return false, nil
		}
		to, err := res.Location()
		if err != nil {
			return false, nil
		}
		address = to.String()
	}
	return false, nil
}

// send gives something to an address. It is not sent on to another one.
func (o *outside) send(ctx context.Context, address, kind string, b []byte, name, password string) (int, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(b))
	if err != nil {
		return 0, nil, errUnsafe
	}
	r.Header.Set("Content-Type", kind)
	if password != "" {
		r.SetBasicAuth(url.QueryEscape(name), url.QueryEscape(password))
	}
	res, b, err := o.ask(r)
	if err != nil {
		return 0, nil, err
	}
	return res.StatusCode, b, nil
}

// ask looks at the address before.
func (o *outside) ask(r *http.Request) (*http.Response, []byte, error) {
	if _, err := o.safe(r.URL.String()); err != nil {
		return nil, nil, err
	}
	r.Header.Set("Accept", "application/json")
	res, err := o.client(r).Do(r)
	if errors.Is(err, errUnsafe) {
		return nil, nil, errUnsafe
	}
	if err != nil {
		return nil, nil, errAway
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, mostSaid))
	if err != nil {
		return nil, nil, errAway
	}
	return res, b, nil
}

// client is for one request. It looks at where the name of the address leads to, and follows nothing.
func (o *outside) client(r *http.Request) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	if by, _ := http.ProxyFromEnvironment(r); by == nil && !o.near && strings.ToLower(r.URL.Hostname()) != o.own {
		t.DialContext = (&net.Dialer{Timeout: askTime, Control: func(_, to string, _ syscall.RawConn) error {
			if at, err := netip.ParseAddrPort(to); err != nil || !public(at.Addr()) {
				return errUnsafe
			}
			return nil
		}}).DialContext
	}
	return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
