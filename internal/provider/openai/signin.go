package openai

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
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/wire"
)

// The way of a sign-in, by https://developers.openai.com/siwc/token-sharing-open-source/sign-in.
const (
	issuer    = "https://auth.openai.com"
	newClient = "dynamic_agent_client" // stands for a client ID until there is one
	back      = "/auth/callback"       // only the port may change
	scopes    = "openid profile email offline_access resource.invoke " + mayUse
	askTime   = 20 * time.Second
)

// pending is a sign-in that waits for its answer. It is only in memory.
type pending struct {
	state, nonce, verifier string
	back                   string
	account                account // empty for a new one
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// SignIn registers Swarm for the account at the first time, and later uses the same registration.
func (p *Plan) SignIn(ctx context.Context, port int) (in wire.SignIn, err error) {
	host, err := p.host.Renew(ctx, "", func(context.Context, string) (string, error) {
		var b [16]byte
		rand.Read(b[:])
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
		return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
	})
	if err != nil {
		return in, err
	}
	w := &pending{state: random(), nonce: random(), verifier: random(), back: fmt.Sprintf("http://127.0.0.1:%d%s", port, back)}
	p.mu.Lock()
	if !p.other {
		w.account = read[account](p.account)
	}
	p.pending = w
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(w.verifier))
	q := url.Values{
		"client_id": {cmp.Or(w.account.Client, newClient)}, "ext_agent_host_id": {host}, "response_type": {"code"}, "redirect_uri": {w.back},
		"scope": {scopes}, "resource": {api}, "state": {w.state}, "nonce": {w.nonce},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	if w.account.Client == "" {
		q.Set("agent_name_hint", "Swarm")
	}
	// An ID token could be sent too, but a page's address is no place for one.
	if w.account.Email != "" {
		q.Set("login_hint", w.account.Email)
	}
	if t := read[tokens](p.tokens); w.account.Client != "" && (w.account.Declined || t.Client != "" && !t.may()) {
		q.Set("prompt", "consent") // otherwise it would not ask again
	}
	return wire.SignIn{Link: p.auth + "/api/accounts/authorize?" + q.Encode(), Back: w.back}, nil
}

// Answer ends a sign-in. What was there before stays until the new one is checked.
func (p *Plan) Answer(ctx context.Context, address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Path != back {
		return errors.New("this is no answer to a sign-in")
	}
	q := u.Query()
	p.mu.Lock()
	w := p.pending
	if w == nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(w.state)) != 1 {
		p.mu.Unlock()
		return errors.New("this is no answer to the last sign-in. Begin again")
	}
	p.pending = nil // it counts once
	p.mu.Unlock()
	if iss := q.Get("iss"); iss != "" && iss != issuer {
		return errors.New("this answer is not from ChatGPT")
	}
	if why := q.Get("error"); why == "access_denied" {
		if w.account.Client != "" && !w.account.Declined {
			w.account.Declined = true
			write(p.account, w.account)
		}
		return errors.New("you did not allow it in ChatGPT, so nothing has changed. Sign in again if you want to, or use a key of OpenAI")
	} else if why != "" {
		return errors.New("ChatGPT ended the sign-in" + code(why) + ". Try it again")
	}
	client, of := q.Get("client_id"), w.account
	if of.Client != "" && client != "" && client != of.Client {
		return errors.New("ChatGPT answered for another registration of Swarm. Sign in again")
	}
	of.Client = cmp.Or(of.Client, client)
	if q.Get("code") == "" || of.Client == "" || of.Client == newClient {
		return errors.New("ChatGPT did not finish the sign-in. Try it again")
	}
	// The app can go away now, but a code works only once.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), askTime)
	defer stop()
	if w.account.Client == "" { // kept also if the rest fails, so that Swarm is not registered twice
		if err := write(p.account, of); err != nil {
			return err
		}
		p.mu.Lock()
		p.other = false
		p.mu.Unlock()
	}
	var got granted
	word, err := p.ask(ctx, "token", url.Values{"grant_type": {"authorization_code"}, "client_id": {of.Client}, "code": {q.Get("code")},
		"code_verifier": {w.verifier}, "redirect_uri": {w.back}, "resource": {api}}, &got)
	if word == "invalid_client" {
		p.account.Set("") // the next sign-in makes a new one
	}
	if err != nil {
		return err
	}
	who, err := p.identity(ctx, got.ID, of.Client, w.nonce)
	if err != nil {
		return err
	}
	if of.Subject != "" && who.Subject != of.Subject {
		p.mu.Lock()
		p.other = true
		p.mu.Unlock()
		return errors.New("this is another ChatGPT account than before. To change to it, sign in once more")
	}
	t := got.tokens(of.Client)
	of.Subject, of.Email, of.Declined = who.Subject, who.Email, !t.may()
	if err := errors.Join(write(p.account, of), write(p.tokens, t)); err != nil {
		return err
	}
	p.allowed("")
	return nil
}

// SignOut ends the sign-in here and at ChatGPT. The registration stays for the next one; without a
// sign-in it is forgotten too, so that another account can be used.
func (p *Plan) SignOut(ctx context.Context) error {
	p.mu.Lock()
	p.pending = nil
	p.mu.Unlock()
	p.allowed("")
	for {
		text, err := p.tokens.Get()
		if err != nil {
			return err
		}
		if text == "" {
			return p.account.Set("")
		}
		unsure, mine := error(nil), false
		left, err := p.tokens.Renew(ctx, text, func(ctx context.Context, _ string) (string, error) {
			mine = true
			unsure = p.revoke(ctx, text)
			return "", nil
		})
		if err != nil {
			return err
		}
		if mine || left == "" {
			return unsure
		} // otherwise they were renewed just now
	}
}

func (p *Plan) revoke(ctx context.Context, text string) (err error) {
	var t tokens
	if json.Unmarshal([]byte(text), &t); t.Refresh == "" {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, askTime)
	defer stop()
	for range 2 {
		if _, err = p.ask(ctx, "revoke", url.Values{"token": {t.Refresh}, "token_type_hint": {"refresh_token"}, "client_id": {t.Client}}, nil); err == nil {
			return nil
		}
	}
	return errors.New("you are signed out here, but ChatGPT did not confirm it. To be sure, disconnect Swarm in the settings of ChatGPT")
}

// granted is an answer with tokens.
type granted struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	ID      string `json:"id_token"`
	Lasts   int64  `json:"expires_in"` // seconds
	Scope   string
}

func (g granted) tokens(client string) tokens {
	return tokens{client, g.Access, g.Refresh, time.Now().Add(time.Duration(g.Lasts) * time.Second).UnixMilli(), g.Scope}
}

// renew gives new tokens for old ones, or nothing if they are no longer good. It is only called by keys.Key.Renew.
func (p *Plan) renew(ctx context.Context, old string) (string, error) {
	var was tokens
	json.Unmarshal([]byte(old), &was)
	if was.Refresh == "" {
		return "", nil
	}
	ctx, stop := context.WithTimeout(ctx, askTime)
	defer stop()
	var got granted
	word, err := p.ask(ctx, "token", url.Values{"grant_type": {"refresh_token"}, "client_id": {was.Client}, "refresh_token": {was.Refresh}, "resource": {api}}, &got)
	switch {
	case word == "invalid_client":
		return "", p.account.Set("")
	case slices.Contains([]string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused"}, word):
		return "", nil
	case err != nil:
		return "", err
	}
	got.Scope = cmp.Or(got.Scope, was.Scope) // left out if it is the same
	got.Refresh = cmp.Or(got.Refresh, was.Refresh)
	b, err := json.Marshal(got.tokens(was.Client))
	return string(b), err
}

// ask sends a form to one of the two addresses for tokens. word is the code of an error. What else
// the service says is not passed on: there could be a token in it.
func (p *Plan) ask(ctx context.Context, what string, form url.Values, into *granted) (word string, err error) {
	busy := func(why string) error {
		if ctx.Err() == context.Canceled {
			return context.Cause(ctx)
		}
		return &provider.Error{Kind: provider.Busy, Text: "The sign-in of ChatGPT " + why + ". Try it again later"}
	}
	status, body, err := p.fetch(ctx, "POST", p.auth+"/api/accounts/oauth/"+what, form)
	if err != nil {
		return "", busy("could not be reached")
	}
	if status == http.StatusOK {
		if into != nil && (json.Unmarshal(body, into) != nil || into.Access == "" && into.ID == "") {
			return "", busy("gave an answer that cannot be read")
		}
		return "", nil
	}
	var out struct{ Error json.RawMessage }
	var in struct{ Code string }
	json.Unmarshal(body, &out)
	if json.Unmarshal(out.Error, &word) != nil {
		json.Unmarshal(out.Error, &in)
		word = in.Code
	}
	if status >= 500 || status == http.StatusTooManyRequests {
		return word, busy("has trouble now")
	}
	return word, &provider.Error{Kind: provider.SignIn, Text: "ChatGPT did not take the sign-in" + code(word) + ". Sign in again"}
}

func (p *Plan) fetch(ctx context.Context, method, address string, form url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := plain.Ask(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, err
}

// code shows the code of an error, if it is one.
func code(word string) string {
	if word == "" || len(word) > 60 || strings.Trim(word, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return ""
	}
	return " (" + word + ")"
}
