// Package auth holds the building blocks for signing in: password hashes, attempt limits, Cloudflare Access.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/argon2"
)

type params struct {
	memory, time uint32
	threads      uint8
}

var (
	adminParams = params{memory: 64 << 10, time: 3, threads: 2}
	shareParams = params{memory: 19 << 10, time: 2, threads: 1}

	// Hashing takes memory on purpose. Two at a time keep that in bounds on a small server.
	slots = make(chan struct{}, 2)
)

func HashAdmin(ctx context.Context, password string) (string, error) {
	return hash(ctx, password, adminParams)
}
func HashShare(ctx context.Context, password string) (string, error) {
	return hash(ctx, password, shareParams)
}

func hash(ctx context.Context, password string, p params) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := derive(ctx, password, salt, p, 32)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.memory, p.time, p.threads, b64(salt), b64(key)), nil
}

func derive(ctx context.Context, password string, salt []byte, p params, n uint32) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(password), salt, p.time, p.memory, p.threads, n), nil
}

// CheckPassword compares a password with a stored hash.
func CheckPassword(ctx context.Context, encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errors.New("unknown password hash")
	}
	var p params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &p.threads); err != nil {
		return false, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}
	got, err := derive(ctx, password, salt, p, uint32(len(want)))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1, err
}

// ─── Generated passwords ────────────────────────────────────────────

// Passwords the web interface makes: three groups of five signs, 74 random bits. Like an API key they need no slow
// hash, and trying them out is hopeless without any limit.
var generated = regexp.MustCompile(`^[a-km-np-z2-9]{5}-[a-km-np-z2-9]{5}-[a-km-np-z2-9]{5}$`)

// LooksGenerated also asks for variety, so nobody gets around the limit with aaaaa-aaaaa-aaaaa.
func LooksGenerated(password string) bool {
	kinds := map[rune]bool{}
	for _, r := range password {
		kinds[r] = true
	}
	return generated.MatchString(password) && len(kinds) >= 8
}

const generatedMark = "$sha256$"

func HashGenerated(password string) string {
	salt := rand.Text()
	return generatedMark + salt + "$" + digest(salt, password)
}

func digest(salt, password string) string {
	h := sha256.Sum256([]byte(salt + "$" + password))
	return base64.RawStdEncoding.EncodeToString(h[:])
}

func Generated(encoded string) bool { return strings.HasPrefix(encoded, generatedMark) }

func CheckGenerated(encoded, password string) bool {
	salt, want, _ := strings.Cut(strings.TrimPrefix(encoded, generatedMark), "$")
	return subtle.ConstantTimeCompare([]byte(digest(salt, password)), []byte(want)) == 1
}

// MakePassword makes one of those, like the web interface does.
func MakePassword() string {
	const signs = "abcdefghijkmnpqrstuvwxyz23456789" // 32, so every byte is fair
	for {
		raw := make([]byte, 15)
		rand.Read(raw)
		out := make([]byte, 0, 17)
		for i, b := range raw {
			if i > 0 && i%5 == 0 {
				out = append(out, '-')
			}
			out = append(out, signs[b%32])
		}
		if p := string(out); LooksGenerated(p) {
			return p
		}
	}
}

// MakeCode makes a short password in one piece, for typing on another device. It only holds for a day and five attempts.
func MakeCode() string {
	const signs = "abcdefghijkmnpqrstuvwxyz23456789"
	raw := make([]byte, 10)
	rand.Read(raw)
	for i, b := range raw {
		raw[i] = signs[b%32]
	}
	return string(raw)
}

// Nobody is a password hash nothing fits, made like those of accounts. Checking it takes as long as checking a real one,
// so the time does not tell whether an account exists.
const Nobody = "$argon2id$v=19$m=65536,t=3,p=2$lUAJV+kUSFibW0X6K9nR6g$FcB5LAt4Rkvf+iM4m05UMcj9jHfE/m7b1NvBgWakYg8"
