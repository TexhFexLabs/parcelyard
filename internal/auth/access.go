package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Access checks the token Cloudflare Access puts on every request it lets through.
type Access struct {
	Team     string // https://<team>.cloudflareaccess.com
	Audience string
	Client   *http.Client

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

func (a *Access) Check(r *http.Request) error {
	raw := r.Header.Get("Cf-Access-Jwt-Assertion")
	if raw == "" {
		return errors.New("no Cloudflare Access token")
	}
	_, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return a.key(r.Context(), kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(a.Team), jwt.WithAudience(a.Audience),
		jwt.WithExpirationRequired(), jwt.WithLeeway(30*time.Second))
	return err
}

func (a *Access) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	age := time.Since(a.fetched)
	// Cloudflare rotates its keys. An unknown one is looked up again, at most once a minute.
	if k := a.keys[kid]; k != nil && age < 12*time.Hour {
		return k, nil
	} else if k == nil && a.keys != nil && age < time.Minute {
		return nil, errors.New("unknown signing key")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Team+"/cdn-cgi/access/certs", nil)
	if err != nil {
		return nil, err
	}
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var set struct {
		Keys []struct{ Kid, Kty, N, E string }
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Cloudflare Access keys: %s", res.Status)
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<20)).Decode(&set); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty == "RSA" && err1 == nil && err2 == nil {
			keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		}
	}
	a.keys, a.fetched = keys, time.Now()
	if k := keys[kid]; k != nil {
		return k, nil
	}
	return nil, errors.New("unknown signing key")
}
