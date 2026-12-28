package mcp

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"swarm/internal/keys"
	"swarm/wire"
)

const (
	back       = "/auth/callback" // where the browser comes back to, on the computer of the person
	revokeTime = 5 * time.Second
	mostTokens = 40 // so many of the last ones are looked for in what the server says
)

// tokens is what the file of a sign-in has. All of it is secret.
type tokens struct {
	way
	For     string `json:"for"` // the address of the server: they are of no use for another one
	Client  string `json:"client"`
	Secret  string `json:"secret,omitempty"` // only if the service insists on one
	Method  string `json:"method"`           // how Client says who it is
	Access  string `json:"access,omitempty"`
	Refresh string `json:"refresh,omitempty"`
	Scope   string `json:"scope,omitempty"`
	Renew   int64  `json:"renew,omitempty"` // when to renew it, in milliseconds; 0 if nobody said how long it lasts
	Until   int64  `json:"until,omitempty"`
	Ended   bool   `json:"ended,omitempty"` // it cannot be renewed any more
}

// account is the sign-in at one server. It stays the same when the server starts anew.
type account struct {
	key *keys.Key

	mu       sync.Mutex
	now      tokens
	unsaved  time.Time // since when the file is older than now
	turn     int       // goes up when the sign-in is replaced or forgotten
	renewal  *renewal  // the one that goes on
	failed   time.Time // when renewing last did not work, and why
	why      error
	pending  *pending
	meta     string // what the server said when it wanted a sign-in
	wants    string // which rights it wants
	more     string // which rights were missing
	secrets  []string
	hides    *strings.Replacer
	closed   bool
	underway sync.WaitGroup
}

type renewal struct {
	done chan struct{}
	err  error
}

// pending is a sign-in that waits for its answer. It is only in memory.
type pending struct {
	tokens
	state, verifier, back string
}

// account gives the sign-in of a server with an address. mu is held.
func (s *Servers) account(c saved) *account {
	if c.Address == "" {
		return nil
	}
	a := s.accounts[c.ID]
	if a == nil {
		a = &account{key: s.o.Keys.Of("mcp-" + c.ID + "-signin")}
		text, err := a.key.Get()
		if err == nil && text != "" && json.Unmarshal([]byte(text), &a.now) != nil {
			err = errors.New("the file is broken") // what is wrong with it could show a part of it
		}
		if err != nil {
			log.Printf("the sign-in at an MCP server cannot be read: %v", err)
		}
		a.remember()
		s.accounts[c.ID] = a
	}
	return a
}

// byHand says whether the person gave the header that a sign-in would set.
func byHand(headers map[string]string) bool {
	return slices.ContainsFunc(slices.Collect(maps.Keys(headers)), func(k string) bool { return strings.EqualFold(k, "Authorization") })
}

// remember has all secrets left out of what the server says from now on. mu is held.
func (a *account) remember() {
	for _, t := range []string{a.now.Access, a.now.Refresh, a.now.Secret} {
		if t != "" && !slices.Contains(a.secrets, t) {
			a.secrets = append(a.secrets, t)
		}
	}
	a.secrets = a.secrets[max(0, len(a.secrets)-mostTokens):]
	values := map[string]string{}
	for i, t := range a.secrets {
		values[fmt.Sprint(i)] = t
	}
	a.hides = hider(values)
}

func (a *account) hide(text string) string {
	if a == nil {
		return text
	}
	a.mu.Lock()
	r := a.hides
	a.mu.Unlock()
	if r == nil {
		return text
	}
	return r.Replace(text)
}

// set has new tokens on the disk before anybody uses them: the old ones may be worth nothing now, or worse. mu is held.
func (a *account) set(t tokens) {
	a.now = t
	a.remember()
	a.save()
}

func (a *account) save() { // mu is held
	b, err := json.Marshal(a.now)
	if err == nil {
		err = a.key.Set(string(b))
	}
	if a.unsaved = (time.Time{}); err != nil { // it is tried again with the next use
		a.unsaved = time.Now()
		log.Printf("the sign-in at an MCP server could not be saved: %v", err)
	}
}

// signedIn says whether there is access for this address.
func (a *account) signedIn(address string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now.Access != "" && a.now.For == address
}

// access gives what opens the server, renewed if it is about to run out, and nothing if nobody is signed in.
func (a *account) access(ctx context.Context, address string) (string, error) {
	if a == nil {
		return "", nil
	}
	for try := 0; ; try++ {
		a.mu.Lock()
		if !a.unsaved.IsZero() && time.Since(a.unsaved) > calmTime {
			a.save()
		}
		t := a.now
		a.mu.Unlock()
		now := time.Now().UnixMilli()
		if t.Access == "" || t.For != address {
			return "", nil
		}
		if t.Refresh == "" || t.Renew == 0 || now < t.Renew || try > 1 {
			return t.Access, nil
		}
		if err := a.renewed(ctx, t.Access); err != nil {
			if ctx.Err() == nil && now < t.Until {
				return t.Access, nil // it still lasts a little
			}
			return "", err
		}
	}
}

// renewed returns when used is not what counts any more. However many calls want that, it is renewed once: most services
// end a sign-in when the same refresh token comes twice.
func (a *account) renewed(ctx context.Context, used string) error {
	a.mu.Lock()
	if a.now.Access != used {
		a.mu.Unlock()
		return nil
	}
	if a.now.Refresh == "" {
		a.end()
		a.mu.Unlock()
		return nil
	}
	r := a.renewal
	if r == nil {
		if a.closed || time.Since(a.failed) < calmTime {
			err := cmp.Or(a.why, error(errAway))
			a.mu.Unlock()
			return err
		}
		r = &renewal{done: make(chan struct{})}
		a.renewal = r
		a.underway.Add(1)
		// It goes on without whoever wanted it: what the service gives now must not get lost.
		go a.renew(r, a.now, a.turn)
	}
	a.mu.Unlock()
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (a *account) renew(r *renewal, t tokens, turn int) {
	defer a.underway.Done()
	defer close(r.done)
	ctx, cancel := context.WithTimeout(context.Background(), askTime)
	defer cancel()
	got, err := t.grant(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.Refresh}})
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turn != turn { // forgotten or replaced meanwhile
		if err == nil && a.now.Access == "" {
			a.giveBack(got)
		}
		return
	}
	a.renewal = nil
	var wait late
	switch {
	case err == nil:
		a.set(got)
	case errors.As(err, &wait):
		r.err = &trouble{unsent: true, text: "The sign-in could not be renewed: " + err.Error() + "."}
		a.failed, a.why = time.Now(), r.err
	default:
		a.end()
	}
}

// end notes that the person has to sign in again. mu is held.
func (a *account) end() {
	a.set(tokens{way: a.now.way, For: a.now.For, Ended: true})
}

// forget ends the sign-in here and, if the service has a way for that, there.
func (a *account) forget() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	was := a.now
	a.turn++
	a.now, a.unsaved, a.renewal, a.pending, a.meta, a.wants, a.more = tokens{}, time.Time{}, nil, nil, "", "", ""
	a.giveBack(was)
	return a.key.Set("")
}

// giveBack tells the service that nobody uses these any more. If it does not hear that, they run out. mu is held.
func (a *account) giveBack(t tokens) {
	token, kind := t.Refresh, "refresh_token"
	if token == "" {
		token, kind = t.Access, "access_token"
	}
	if token == "" || t.Revoke == "" || a.closed {
		return
	}
	a.underway.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), revokeTime)
		defer cancel()
		t.send(ctx, t.Revoke, url.Values{"token": {token}, "token_type_hint": {kind}})
	})
}

// close returns when no renewal goes on any more: the next Swarm needs what it gives.
func (a *account) close() {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	a.underway.Wait()
}

// asks is what to tell the person when the server wants a sign-in.
func (a *account) asks(ctx context.Context, address string, h http.Header) *trouble {
	meta, wants, _ := challenge(h)
	a.mu.Lock()
	a.meta, a.wants = cmp.Or(meta, a.meta), wants
	had := a.now.For == address && (a.now.Ended || a.now.Access != "")
	meta = cmp.Or(a.meta, a.now.Meta)
	a.mu.Unlock()
	t := &trouble{key: true, unsent: true}
	if had {
		t.signIn, t.text = true, "The sign-in at this server has ended, and Swarm could not renew it. Sign in again."
		return t
	}
	_, err := find(ctx, address, meta)
	var wait late
	switch {
	case err == nil:
		t.signIn, t.text = true, "The server wants you to sign in."
	case errors.As(err, &wait):
		t.text = "The server wants a sign-in, but " + err.Error() + "."
	default:
		t.text = "The server wants a sign-in or a key. Swarm cannot sign in there in the browser: " + err.Error() + ". If the service gives you a key, add it as a header, such as Authorization with the value Bearer and the key."
	}
	return t
}

// lacks notes which rights were missing, for the next sign-in.
func (a *account) lacks(h http.Header) {
	if _, scopes, code := challenge(h); code == "insufficient_scope" {
		a.mu.Lock()
		a.more = join(a.more, scopes)
		a.mu.Unlock()
	}
}

func unguessable() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// signsIn gives a server at which the person can sign in.
func (s *Servers) signsIn(id string) (*server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sv, err := s.find(id)
	switch {
	case err != nil:
		return nil, err
	case sv.account == nil:
		return nil, refuse("this MCP server is a program: it has no page to sign in on")
	case !sv.On:
		return nil, refuse("this MCP server is turned off: turn it on first")
	case byHand(sv.values):
		return nil, refuse("this MCP server has a key in the header Authorization: remove that first to sign in")
	}
	return sv, nil
}

// SignIn begins a sign-in on a page that leads back to a port of the person's computer.
func (s *Servers) SignIn(ctx context.Context, id string, port int) (in wire.SignIn, err error) {
	sv, err := s.signsIn(id)
	if err != nil {
		return in, err
	}
	if port < 1 || port > 65535 {
		return in, refuse("port has to be the one where the app waits for the browser")
	}
	a := sv.account
	a.mu.Lock()
	turn, meta, wants, more, had := a.turn, cmp.Or(a.meta, a.now.Meta), a.wants, a.more, a.now.Scope
	a.mu.Unlock()
	w, err := find(ctx, sv.Address, meta)
	if err != nil {
		return in, refuse("you cannot sign in at this server: %w", err)
	}
	if wants = cmp.Or(wants, w.scopes); more != "" {
		wants = join(had, more)
	}
	asks := false
	if w.offline && wants != "" {
		asks, wants = true, join(wants, "offline_access")
	}
	p := &pending{tokens: tokens{way: *w, For: sv.Address, Scope: wants}, state: unguessable(), verifier: unguessable(), back: fmt.Sprintf("http://127.0.0.1:%d%s", port, back)}
	if err := p.registers(ctx); err != nil {
		return in, Refused{err}
	}
	link, err := url.Parse(w.authorize)
	if err != nil {
		return in, Refused{errUnsafe}
	}
	sum := sha256.Sum256([]byte(p.verifier))
	q := link.Query()
	for k, v := range map[string]string{"response_type": "code", "client_id": p.Client, "redirect_uri": p.back, "scope": wants, "resource": w.Resource,
		"state": p.state, "code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256"} {
		if q.Del(k); v != "" {
			q.Set(k, v)
		}
	}
	if asks {
		q.Set("prompt", "consent") // otherwise some give nothing that can be renewed
	}
	link.RawQuery = q.Encode()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turn != turn {
		return in, errChanged
	}
	a.pending = p
	return wire.SignIn{Link: link.String(), Back: p.back}, nil
}

var errChanged = refuse("the MCP server was changed meanwhile. Begin again")

// join gives all rights of both lists.
func join(a, b string) string {
	var all []string
	for _, s := range strings.Fields(a + " " + b) {
		if !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	return strings.Join(all, " ")
}

// registers makes Swarm known to the service (RFC 7591). That is done for each sign-in, as many services want the exact
// port, and it is another one each time.
func (p *pending) registers(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	p.Method = "none"
	if m := p.methods; len(m) > 0 && !slices.Contains(m, "none") {
		if p.Method = "client_secret_basic"; slices.Contains(m, "client_secret_post") {
			p.Method = "client_secret_post"
		}
	}
	about := map[string]any{"client_name": "Swarm", "application_type": "native", "redirect_uris": []string{p.back}, "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "token_endpoint_auth_method": p.Method}
	if p.Scope != "" {
		about["scope"] = p.Scope
	}
	b, err := json.Marshal(about)
	if err != nil {
		return err
	}
	status, b, err := p.outside(ctx).send(ctx, p.register, "application/json", b, "", "")
	if err != nil {
		return err
	}
	var got struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Method string `json:"token_endpoint_auth_method"`
		Error  string
	}
	json.Unmarshal(b, &got)
	if status >= 500 || status == http.StatusTooManyRequests {
		return errAway
	}
	if status/100 != 2 || got.ID == "" {
		return errors.New("the service that signs you in did not take Swarm" + code(got.Error))
	}
	p.Client, p.Secret = got.ID, got.Secret
	if p.Method = cmp.Or(got.Method, p.Method); p.Method != "none" && p.Secret == "" {
		return errors.New("the service that signs you in wants something of Swarm that Swarm does not know")
	}
	return nil
}

// Answer ends a sign-in with the address that the browser was sent back to, and starts the server with it.
func (s *Servers) Answer(ctx context.Context, id, address string) (v wire.MCPServer, err error) {
	sv, err := s.signsIn(id)
	if err != nil {
		return v, err
	}
	a := sv.account
	u, err := url.Parse(address)
	if err != nil || u.Path != back {
		return v, refuse("this is no answer to a sign-in")
	}
	q := u.Query()
	a.mu.Lock()
	p, turn := a.pending, a.turn
	if p == nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.state)) != 1 {
		a.mu.Unlock()
		return v, refuse("this is no answer to the last sign-in. Begin again")
	}
	a.pending = nil // it counts once
	a.mu.Unlock()
	if iss := q["iss"]; len(iss) > 1 || len(iss) == 1 && !same(iss[0], p.Issuer) || len(iss) == 0 && p.saysIssuer {
		return v, refuse("this answer is not from the service that you were sent to. Nothing has changed")
	}
	switch why := q.Get("error"); {
	case why == "access_denied":
		return v, refuse("you did not allow it there, so nothing has changed. Sign in again if you want to")
	case why != "":
		return v, refuse("the service ended the sign-in%s. Try it again", code(why))
	case len(q["code"]) != 1 || q.Get("code") == "":
		return v, refuse("the service did not finish the sign-in. Try it again")
	}
	// The app can go away now, but a code works only once.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), askTime)
	defer stop()
	got, err := p.grant(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {p.verifier}, "redirect_uri": {p.back}})
	if err != nil {
		return v, Refused{err}
	}
	a.mu.Lock()
	if a.turn != turn || a.closed {
		a.giveBack(got)
		a.mu.Unlock()
		return v, errChanged
	}
	a.turn++
	a.renewal, a.more, a.failed = nil, "", time.Time{}
	a.set(got)
	a.mu.Unlock()
	return s.Again(id)
}

// grant asks for tokens. If the error is not late, the service has refused for good.
func (t tokens) grant(ctx context.Context, form url.Values) (tokens, error) {
	form.Set("resource", t.Resource)
	status, b, err := t.send(ctx, t.Token, form)
	if err != nil {
		return t, err
	}
	var got struct {
		Access  string `json:"access_token"`
		Kind    string `json:"token_type"`
		Refresh string `json:"refresh_token"`
		Lasts   any    `json:"expires_in"` // seconds; some say it as a text
		Scope   string
		Error   string
	}
	broken := json.Unmarshal(b, &got) != nil
	switch {
	case status >= 500 || status == http.StatusTooManyRequests || slices.Contains([]string{"temporarily_unavailable", "server_error", "slow_down"}, got.Error):
		return t, late{errors.New("the service that signs you in has trouble now. Try it again later")}
	case got.Error != "":
		return t, errors.New("the service did not take the sign-in" + code(got.Error) + ". Sign in again")
	case broken || status != http.StatusOK || !sendable(got.Access) || got.Refresh != "" && !sendable(got.Refresh):
		return t, late{errors.New("the service that signs you in gave an answer that Swarm cannot read. Try it again later")}
	case got.Kind != "" && !strings.EqualFold(got.Kind, "bearer"):
		return t, errors.New("the service gives a sort of access that Swarm does not know")
	}
	t.Access, t.Refresh, t.Scope = got.Access, cmp.Or(got.Refresh, t.Refresh), cmp.Or(scope(got.Scope), t.Scope)
	t.Renew, t.Until = 0, 0
	if n, err := strconv.ParseFloat(fmt.Sprint(got.Lasts), 64); err == nil && n > 0 {
		lasts := time.Duration(min(n, 10*365*24*3600) * float64(time.Second))
		until := time.Now().Add(lasts)
		t.Until, t.Renew = until.UnixMilli(), until.Add(-min(lasts/10, time.Minute)).UnixMilli()
	}
	return t, nil
}

// sendable says whether a token can be in a header.
func sendable(token string) bool {
	return token != "" && len(token) <= mostValue && !strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' })
}

func (t tokens) outside(ctx context.Context) *outside {
	own, err := url.Parse(t.For)
	if err != nil {
		own = &url.URL{}
	}
	return around(ctx, own)
}

// send gives a form to the service, and says who Swarm is there.
func (t tokens) send(ctx context.Context, to string, form url.Values) (int, []byte, error) {
	password := ""
	if t.Method == "client_secret_basic" {
		password = t.Secret
	} else if form.Set("client_id", t.Client); t.Method == "client_secret_post" {
		form.Set("client_secret", t.Secret)
	}
	return t.outside(ctx).send(ctx, to, "application/x-www-form-urlencoded", []byte(form.Encode()), t.Client, password)
}

// code shows the code of an error, if it is one. What else the service says is not passed on: there could be a secret in it.
func code(word string) string {
	if word == "" || len(word) > 60 || strings.Trim(word, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return ""
	}
	return " (" + word + ")"
}
