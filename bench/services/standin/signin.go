package standin

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	issuer   = "https://auth.openai.com"
	resource = "https://api.openai.com/v1"
	mayUse   = "chatgpt.tokens.use.direct"
)

// Account plays Sign in with ChatGPT for one person, by
// https://developers.openai.com/siwc/token-sharing-open-source/sign-in and /profiles-and-sessions.
type Account struct {
	mu      sync.Mutex
	set     Person
	key     *rsa.PrivateKey
	codes   map[string]url.Values // what each was asked with
	access  map[string]time.Time  // until when each is good
	refresh map[string]bool       // false if it was used
	saw     Saw
}

// Person is how the sign-in goes.
type Person struct {
	Name     string // another one is another account
	Declines bool   // says no to everything
	NoPlan   bool   // signs in, but does not allow the use of the plan
	Forged   bool   // the ID token is signed by somebody else
	Lasts    int    // seconds that a token is good
	Down     bool   // nothing can be renewed or revoked
}

// Saw is what happened so far.
type Saw struct {
	Clients []string // that were given out
	Hosts   []string // each only once
	Asked   []url.Values
	Renewed int
	Revoked int
	Secrets []string
}

func newAccount() *Account {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return &Account{key: key, codes: map[string]url.Values{}, access: map[string]time.Time{}, refresh: map[string]bool{}}
}

func (a *Account) Be(p Person) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set = p
}

func (a *Account) Saw() Saw {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.saw
	s.Clients, s.Hosts, s.Asked, s.Secrets = slices.Clone(s.Clients), slices.Clone(s.Hosts), slices.Clone(s.Asked), slices.Clone(s.Secrets)
	return s
}

// Forget makes the tokens for requests bad, and with all also those to renew them.
func (a *Account) Forget(all bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.access)
	if all {
		clear(a.refresh)
	}
}

func (a *Account) takes(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.access[token])
}

func (a *Account) name() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.set.Name
}

func (a *Account) secret(what string) string {
	t := "made-up-" + what + "-" + strings.ToLower(rand.Text())
	a.saw.Secrets = append(a.saw.Secrets, t)
	return t
}

func (a *Account) serve(s *Server, w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	give := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	wrong := func(f string, v ...any) {
		s.Wrong("sign-in: "+f, v...)
		give(400, map[string]any{"error": "invalid_request"})
	}
	b64 := base64.RawURLEncoding.EncodeToString
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/auth") {
	case "GET /.well-known/jwks.json":
		give(200, map[string]any{"keys": []any{map[string]any{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "one", "n": b64(a.key.N.Bytes()), "e": b64(big.NewInt(int64(a.key.E)).Bytes())}}})
	case "GET /api/accounts/authorize":
		q := r.URL.Query()
		a.saw.Asked = append(a.saw.Asked, q)
		for _, k := range []string{"state", "nonce", "code_challenge", "ext_agent_host_id", "client_id"} {
			if q.Get(k) == "" {
				wrong("%s is missing", k)
				return
			}
		}
		to, _ := url.Parse(q.Get("redirect_uri"))
		if to == nil || to.Scheme != "http" || to.Hostname() != "127.0.0.1" || to.Path != "/auth/callback" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
			q.Get("resource") != resource || q.Get("scope") != "openid profile email offline_access resource.invoke "+mayUse || !strings.HasPrefix(q.Get("ext_agent_host_id"), "urn:uuid:") {
			wrong("it was asked for with %v", q)
			return
		}
		if h := q.Get("ext_agent_host_id"); !slices.Contains(a.saw.Hosts, h) {
			a.saw.Hosts = append(a.saw.Hosts, h)
		}
		client, answer := q.Get("client_id"), url.Values{"state": q["state"], "iss": {issuer}}
		if fresh := client == "dynamic_agent_client"; fresh != (q.Get("agent_name_hint") == "Swarm") || !fresh && !slices.Contains(a.saw.Clients, client) {
			wrong("the client %q is not known, or has the name %q", client, q.Get("agent_name_hint"))
			return
		} else if a.set.Declines {
			answer.Set("error", "access_denied")
		} else {
			if fresh {
				client = fmt.Sprintf("oaiapp_made_up_%d", len(a.saw.Clients)+1)
				a.saw.Clients = append(a.saw.Clients, client)
				answer.Set("client_id", client)
				q.Set("client_id", client)
			}
			code := a.secret("code")
			a.codes[code] = q
			answer.Set("code", code)
		}
		to.RawQuery = answer.Encode()
		http.Redirect(w, r, to.String(), http.StatusFound)
	case "POST /api/accounts/oauth/token":
		r.ParseForm()
		f := r.PostForm
		if a.set.Down {
			give(503, map[string]any{"error": "temporarily_unavailable"})
			return
		}
		if f.Get("resource") != resource {
			wrong("tokens for %q", f.Get("resource"))
			return
		}
		out := map[string]any{"token_type": "Bearer", "expires_in": a.set.Lasts}
		if f.Get("grant_type") == "refresh_token" {
			old := f.Get("refresh_token")
			good, known := a.refresh[old]
			if known && !good {
				s.Wrong("sign-in: a token to renew was used twice")
			}
			if !good {
				give(400, map[string]any{"error": "invalid_grant", "error_description": "The token " + old + " is not good"})
				return
			}
			a.refresh[old] = false
			a.saw.Renewed++
		} else {
			q := a.codes[f.Get("code")]
			delete(a.codes, f.Get("code"))
			sum := sha256.Sum256([]byte(f.Get("code_verifier")))
			if q == nil || q.Get("client_id") != f.Get("client_id") || q.Get("redirect_uri") != f.Get("redirect_uri") || q.Get("code_challenge") != b64(sum[:]) {
				wrong("a code was not used as it has to be")
				return
			}
			out["scope"] = "openid profile email offline_access resource.invoke"
			if !a.set.NoPlan {
				out["scope"] = out["scope"].(string) + " " + mayUse
			}
			out["id_token"] = a.identity(q.Get("client_id"), q.Get("nonce"))
		}
		access, refresh := a.secret("access"), a.secret("refresh")
		a.access[access], a.refresh[refresh] = time.Now().Add(time.Duration(a.set.Lasts)*time.Second), true
		out["access_token"], out["refresh_token"] = access, refresh
		give(200, out)
	case "POST /api/accounts/oauth/revoke":
		r.ParseForm()
		if a.set.Down {
			give(503, map[string]any{"error": "temporarily_unavailable"})
			return
		}
		if t := r.PostForm.Get("token"); !a.refresh[t] || r.PostForm.Get("client_id") == "" {
			s.Wrong("sign-in: the token that was revoked is not the last one")
		}
		a.saw.Revoked++
		clear(a.refresh)
	default:
		wrong("%s %s is not there", r.Method, r.URL.Path)
	}
}

func (a *Account) identity(client, nonce string) string {
	b64 := base64.RawURLEncoding.EncodeToString
	head, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "one", "typ": "JWT"})
	says, _ := json.Marshal(map[string]any{"iss": issuer, "aud": []string{client}, "sub": "made-up-" + a.set.Name, "email": a.set.Name + "@example.com", "nonce": nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
	text := b64(head) + "." + b64(says)
	sum := sha256.Sum256([]byte(text))
	key := a.key
	if a.set.Forged {
		key, _ = rsa.GenerateKey(rand.Reader, 2048)
	}
	sign, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	token := text + "." + b64(sign)
	a.saw.Secrets = append(a.saw.Secrets, token)
	return token
}
