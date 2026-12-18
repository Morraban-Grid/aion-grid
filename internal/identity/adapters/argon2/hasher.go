// Package argon2adapter hashes passwords with argon2id in the PHC string format (ADR-0137).
package argon2adapter

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memory  = 64 * 1024 // KiB
	passes  = 3
	threads = 2
	saltLen = 16
	keyLen  = 32
	// atOnce bounds the memory that hashing takes in a process.
	atOnce = 4
)

var errMalformed = errors.New("the password hash is not well formed")

var encoding = base64.RawStdEncoding

// Hasher hashes and verifies passwords.
type Hasher struct{ slots chan struct{} }

// New returns a hasher.
func New() *Hasher { return &Hasher{slots: make(chan struct{}, atOnce)} }

// Hash returns the PHC string of a password with a new salt.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLen)
	_, _ = rand.Read(salt) // it never fails
	key, err := h.derive(ctx, password, salt, passes, memory, threads, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memory, passes, threads,
		encoding.EncodeToString(salt), encoding.EncodeToString(key)), nil
}

// Verify reports whether the password gives the hash, comparing in constant time.
func (h *Hasher) Verify(ctx context.Context, hash, password string) (bool, error) {
	var m, t uint32
	var p uint8
	var version int
	// "$argon2id$v=19$m=65536,t=3,p=2$salt$key" splits into an empty field and five.
	fields := strings.Split(hash, "$")
	if len(fields) != 6 || fields[0] != "" {
		return false, errMalformed
	}
	fields = fields[1:]
	if fields[0] != "argon2id" {
		return false, errMalformed
	}
	if _, err := fmt.Sscanf(fields[1], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errMalformed
	}
	if _, err := fmt.Sscanf(fields[2], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil ||
		fields[2] != fmt.Sprintf("m=%d,t=%d,p=%d", m, t, p) {
		return false, errMalformed
	}
	salt, saltErr := encoding.DecodeString(fields[3])
	want, keyErr := encoding.DecodeString(fields[4])
	// The bounds keep a damaged row from taking the memory or the processor of the process.
	if saltErr != nil || keyErr != nil || len(salt) < 8 || len(want) < 16 || len(want) > 64 ||
		m < 8*1024 || m > 256*1024 || t < 1 || t > 10 || p < 1 || p > 16 {
		return false, errMalformed
	}
	got, err := h.derive(ctx, password, salt, t, m, p, uint32(len(want))) //nolint:gosec // bounded above
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

func (h *Hasher) derive(ctx context.Context, password string, salt []byte, t, m uint32, p uint8, length uint32) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case h.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h.slots }()
	return argon2.IDKey([]byte(password), salt, t, m, p, length), nil
}
