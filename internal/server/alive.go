package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The start page tells everybody whether Parcelyard works. Only that: no names of disks, no sizes, no versions, no reasons.
// The answer is kept for a while, so many visitors do not mean many checks.

const aliveFor = 20 * time.Second

type alive struct {
	OK       bool  `json:"ok"`
	Database bool  `json:"database"`
	Storage  bool  `json:"storage"`
	Delivery *bool `json:"delivery,omitempty"` // by Cloudflare, only if it is set up
	Manage   bool  `json:"manage"`             // the administration can be reached this way, so a link to it leads somewhere
}

type aliveBook struct {
	mu   sync.Mutex
	at   time.Time
	last alive
}

func (s *Server) getPublicStatus(w http.ResponseWriter, r *http.Request) error {
	s.alive.mu.Lock()
	defer s.alive.mu.Unlock()
	if time.Since(s.alive.at) > aliveFor {
		// Not the context of this visitor: the answer is for all of them.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		s.alive.last, s.alive.at = s.look(ctx), time.Now()
	}
	out := s.alive.last
	out.Manage = s.mayAdmin(r) == nil
	return ok(w, out)
}

func (s *Server) look(ctx context.Context) alive {
	_, err := s.store.Setting(ctx, "cookie_secret")
	a := alive{Database: err == nil, Storage: true}
	for _, v := range s.volumes() {
		if !writable(v.Dir) {
			a.Storage = false
		}
	}
	a.OK = a.Database && a.Storage
	if st, err := s.mirror.Status(ctx); err == nil && st.Enabled {
		good := st.Error == ""
		a.Delivery = &good
		a.OK = a.OK && good
	}
	return a
}

func writable(dir string) bool {
	f, err := os.CreateTemp(filepath.Join(dir, "uploads"), "probe-")
	if err != nil {
		return false
	}
	_, err = f.Write([]byte("ok"))
	gone := os.Remove(f.Name())
	return err == nil && f.Close() == nil && gone == nil
}
