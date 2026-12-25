package openai

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"swarm/internal/provider"
)

// who is the part of an ID token that Swarm needs.
type who struct {
	Subject string `json:"sub"`
	Email   string
}

// identity checks an ID token: that OpenAI signed it, for this client and for this sign-in.
func (p *Plan) identity(ctx context.Context, token, client, nonce string) (who, error) {
	wrong := errors.New("ChatGPT did not say clearly who signed in. Sign in again")
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return who{}, wrong
	}
	var head struct{ Alg, Kid string }
	var says struct {
		who
		Issuer  string          `json:"iss"`
		For     json.RawMessage `json:"aud"` // one or a list
		Party   string          `json:"azp"`
		Expires float64         `json:"exp"`
		Nonce   string
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !part(parts[0], &head) || !part(parts[1], &says) || head.Alg != "RS256" {
		return who{}, wrong
	}
	status, body, err := p.fetch(ctx, "GET", p.auth+"/.well-known/jwks.json", nil)
	var set struct {
		Keys []struct{ Kty, Kid, N, E string }
	}
	if err != nil || status != http.StatusOK || json.Unmarshal(body, &set) != nil {
		return who{}, &provider.Error{Kind: provider.Busy, Text: "ChatGPT could not be asked who signed in. Try it again later"}
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signed := false
	for _, k := range set.Keys {
		n, bad := base64.RawURLEncoding.DecodeString(k.N)
		e, worse := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || k.Kid != head.Kid || bad != nil || worse != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		signed = signed || rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], signature) == nil
	}
	var list []string
	if json.Unmarshal(says.For, &list) != nil {
		list = make([]string, 1)
		json.Unmarshal(says.For, &list[0])
	}
	if !signed || says.Issuer != issuer || !slices.Contains(list, client) || (len(list) > 1 || says.Party != "") && says.Party != client ||
		says.Nonce != nonce || says.Subject == "" || time.Unix(int64(says.Expires), 0).Before(time.Now().Add(-time.Minute)) {
		return who{}, wrong
	}
	return says.who, nil
}

func part(text string, into any) bool {
	b, err := base64.RawURLEncoding.DecodeString(text)
	return err == nil && json.Unmarshal(b, into) == nil
}
