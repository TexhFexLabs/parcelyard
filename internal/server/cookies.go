package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// seal signs a value for one purpose and a limited time, so the browser can keep it for us and nobody can fill our
// memory or database by asking for more of them.
func (s *Server) seal(purpose, value string, life time.Duration) string {
	body := base64.RawURLEncoding.EncodeToString([]byte(value)) + "." + strconv.FormatInt(time.Now().Add(life).Unix(), 10)
	return body + "." + s.sign(purpose, body)
}

// unseal returns the value, if the signature is ours, the purpose is the same and the time is not over.
func (s *Server) unseal(purpose, token string) (string, bool) {
	at := strings.LastIndexByte(token, '.')
	if at < 0 || !hmac.Equal([]byte(token[at+1:]), []byte(s.sign(purpose, token[:at]))) {
		return "", false
	}
	raw, stamp, _ := strings.Cut(token[:at], ".")
	until, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || until <= time.Now().Unix() {
		return "", false
	}
	value, err := base64.RawURLEncoding.DecodeString(raw)
	return string(value), err == nil
}

func (s *Server) sign(purpose, body string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(purpose + "\x00" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// ─── Known devices ──────────────────────────────────────────────────

const deviceLife = 365 * 24 * time.Hour

// device returns the id of a browser that has signed in here before. Its attempts are counted on their own, so
// strangers who guess passwords cannot lock the owner out.
func (s *Server) device(r *http.Request) string {
	id, _ := s.unseal("device", s.cookie(r, "parcelyard_device"))
	return id
}

func (s *Server) rememberDevice(w http.ResponseWriter, r *http.Request) {
	id := s.device(r)
	if id == "" {
		id = store.NewID()
	}
	s.setCookie(w, r, "parcelyard_device", s.seal("device", id, deviceLife), deviceLife, http.SameSiteStrictMode)
}

// ─── Passkey challenges ─────────────────────────────────────────────

const flowLife = 5 * time.Minute

// usedChallenges remembers the challenges that led to success until they run out, so an answer works only once.
// Only the owner can add to it.
type usedChallenges struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (u *usedChallenges) first(challenge string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	for c, until := range u.seen {
		if now.After(until) {
			delete(u.seen, c)
		}
	}
	if _, used := u.seen[challenge]; used {
		return false
	}
	if u.seen == nil {
		u.seen = map[string]time.Time{}
	}
	u.seen[challenge] = now.Add(flowLife)
	return true
}
