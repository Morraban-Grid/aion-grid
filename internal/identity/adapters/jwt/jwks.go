package jwtadapter

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/Morraban-Grid/aion-grid/internal/identity/domain"
	"github.com/Morraban-Grid/aion-grid/internal/shared/kernel"
)

const (
	// refreshEvery is the least time between two reads of the keys.
	refreshEvery = 10 * time.Second
	fetchTimeout = 5 * time.Second
	maxKeysBody  = 1 << 20
	maxModulus   = 8192 // bits
)

// keySet caches the public keys of a JWKS endpoint, by key identifier.
type keySet struct {
	url    string
	client *http.Client
	clock  kernel.Clock

	mu        sync.Mutex
	keys      map[string]crypto.PublicKey
	fetchedAt time.Time // of the last attempt, good or not
	attempted bool
	lastErr   error
}

// key returns the key of a token. An unknown identifier makes the set be read again, at most once
// every 10 seconds, so a rotation is followed and an invented identifier costs nothing.
func (s *keySet) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key, found := s.keys[kid]; found {
		return key, nil
	}
	if now := s.clock.Now(); !s.attempted || now.Sub(s.fetchedAt) >= refreshEvery {
		s.attempted, s.fetchedAt = true, now
		keys, err := s.fetch(ctx)
		s.lastErr = err
		if err == nil {
			s.keys = keys
		}
	}
	if key, found := s.keys[kid]; found {
		return key, nil
	}
	if len(s.keys) == 0 && s.lastErr != nil {
		return nil, kernel.WrapError(kernel.KindUnavailable, "The keys to verify tokens are not available.", errors.Join(domain.ReasonKeys, s.lastErr))
	}
	return nil, kernel.WrapError(kernel.KindUnauthenticated, "The access token is missing or not valid.", domain.ReasonKey)
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (s *keySet) fetch(ctx context.Context) (map[string]crypto.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, fmt.Errorf("build the request for the keys: %w", err)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("read the keys: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read the keys: status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxKeysBody+1))
	if err != nil {
		return nil, fmt.Errorf("read the keys: %w", err)
	}
	if len(body) > maxKeysBody {
		return nil, errors.New("the keys are larger than 1 MiB")
	}
	var document struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("decode the keys: %w", err)
	}
	keys := make(map[string]crypto.PublicKey, len(document.Keys))
	for _, entry := range document.Keys {
		if entry.Kid == "" || (entry.Use != "" && entry.Use != "sig") {
			continue
		}
		if key := entry.publicKey(); key != nil {
			keys[entry.Kid] = key
		}
	}
	return keys, nil
}

// publicKey returns the RSA or P-256 key of the entry, or nil for any other.
func (k jwk) publicKey() crypto.PublicKey {
	decode := func(text string) *big.Int {
		raw, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil || len(raw) == 0 {
			return nil
		}
		return new(big.Int).SetBytes(raw)
	}
	switch k.Kty {
	case "RSA":
		n, e := decode(k.N), decode(k.E)
		if n == nil || e == nil || n.BitLen() < 2048 || n.BitLen() > maxModulus || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
			return nil
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}
	case "EC":
		x, y := decode(k.X), decode(k.Y)
		if k.Crv != "P-256" || x == nil || y == nil || x.BitLen() > 256 || y.BitLen() > 256 {
			return nil
		}
		point := make([]byte, 65) // 0x04, x, y: the uncompressed form, checked to be on the curve
		point[0] = 4
		x.FillBytes(point[1:33])
		y.FillBytes(point[33:])
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
		if err != nil {
			return nil
		}
		return key
	}
	return nil
}
