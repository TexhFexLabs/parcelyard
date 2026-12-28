package server

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/update"
)

// Newer versions, see package update. The server asks once an hour whether there is one. The owner decides whether it
// comes by itself, with a click, or not at all.

const (
	lookEvery  = time.Hour
	installFor = 15 * time.Minute
	quietFor   = 24 * time.Hour // after that an automatic update no longer waits for a moment without transfers
)

type updates struct {
	source update.Source
	ctx    context.Context // ends when the server stops
	own    string          // the version that is running

	mu      sync.Mutex
	release *update.Release // newer than ours
	raw     []byte
	found   time.Time
	checked time.Time
	state   string // empty, checking, loading, restarting
	percent int
	problem string
}

type updateView struct {
	Version   string          `json:"version"`
	Mode      string          `json:"mode"` // ask, auto, off
	Fixed     bool            `json:"fixed"`
	SelfBuilt bool            `json:"selfBuilt"` // then there is nothing to compare with
	State     string          `json:"state"`
	Percent   int             `json:"percent"`
	Problem   string          `json:"problem"` // offline, signature, failed
	CheckedAt int64           `json:"checkedAt"`
	Available *update.Release `json:"available"`
	Image     bool            `json:"image"` // needs a new image, so it cannot be done from here
	Page      string          `json:"page"`
}

func isSignature(err error) bool { return errors.Is(err, update.ErrSignature) }

func (s *Server) updateMode() string {
	if m := s.settings.Get().Updates; m != "" && !slices.Contains(s.cfg.Fixed, "updates") {
		return m
	}
	return s.cfg.Updates
}

func (s *Server) viewUpdate() updateView {
	u := &s.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	v := updateView{Version: u.own, Mode: s.updateMode(), Fixed: slices.Contains(s.cfg.Fixed, "updates"), SelfBuilt: !update.Known(u.own), State: u.state, Percent: u.percent, Problem: u.problem, Page: update.Repo + "/releases"}
	if !u.checked.IsZero() {
		v.CheckedAt = u.checked.Unix()
	}
	if u.release != nil {
		r := *u.release
		r.Files = nil // only for ourselves
		v.Available, v.Image, v.Page = &r, u.needsImage(), update.Repo+"/releases/tag/v"+r.Version
		if update.Failed(s.cfg.DataDir, r.Version) {
			v.Problem = "failed"
		}
	}
	return v
}

// needsImage: the version wants a newer image than the one we are in, for example because of cloudflared.
func (u *updates) needsImage() bool {
	image := os.Getenv(update.ImageEnv)
	if image == "" {
		image = u.own
	}
	return u.release.Image != "" && update.Newer(u.release.Image, image)
}

// look asks for the newest version.
func (u *updates) look(ctx context.Context) error {
	u.mu.Lock()
	if u.state != "" {
		u.mu.Unlock()
		return nil
	}
	u.state = "checking"
	u.mu.Unlock()
	r, raw, err := u.source.Latest(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state = ""
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if u.problem = "offline"; isSignature(err) {
			u.problem = "signature"
		}
		return err
	}
	u.checked, u.problem = time.Now(), ""
	if !update.Newer(r.Version, u.own) {
		u.release = nil
		return nil
	}
	if u.release == nil || u.release.Version != r.Version {
		u.found = time.Now()
	}
	u.release, u.raw = r, raw
	return nil
}

// install fetches the version and starts anew with it.
func (s *Server) install(ctx context.Context) error {
	u := &s.updates
	u.mu.Lock()
	if u.release == nil || u.state != "" {
		u.mu.Unlock()
		return errNoUpdate
	}
	r, raw := u.release, u.raw
	u.state, u.percent, u.problem = "loading", 0, ""
	u.mu.Unlock()
	err := u.source.Install(ctx, s.cfg.DataDir, r, raw, func(p int) { u.mu.Lock(); u.percent = p; u.mu.Unlock() })
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		if u.state, u.problem = "", "offline"; isSignature(err) {
			u.problem = "signature"
		}
		s.log.Error("fetching the update", "version", r.Version, "error", err)
		return err
	}
	u.state = "restarting"
	s.log.Info("starting the new version", "version", r.Version)
	if s.stop != nil {
		time.AfterFunc(1200*time.Millisecond, s.stop) // whoever watches asks once a second and should still see it
	}
	return nil
}

// quiet says whether nobody is in the middle of something.
func (s *Server) quiet() bool {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	return len(s.live.sending) == 0 && len(s.live.coming) == 0 && !s.job.working()
}

// watchUpdates runs in the background until ctx ends.
func (s *Server) watchUpdates(ctx context.Context) {
	u := &s.updates
	if !update.Known(u.own) {
		return
	}
	// Not all servers in the same second, and not in the middle of a start.
	wait := time.Minute + time.Duration(rand.Int64N(int64(5*time.Minute)))
	for next := time.Now().Add(wait); ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		mode := s.updateMode()
		if mode == settings.UpdatesOff {
			continue
		}
		if time.Now().After(next) {
			next = time.Now().Add(lookEvery + time.Duration(rand.Int64N(int64(10*time.Minute))))
			if err := u.look(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("looking for a newer version", "error", err)
			}
		}
		if mode == settings.UpdatesAuto && s.ripe() && (s.quiet() || time.Since(u.foundAt()) > quietFor) {
			limited, cancel := context.WithTimeout(ctx, installFor)
			s.install(limited)
			cancel()
		}
	}
}

func (u *updates) foundAt() time.Time {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.found
}

// ripe says whether an automatic update may go on: there is one, it has not failed here before, and it needs no new image.
func (s *Server) ripe() bool {
	u := &s.updates
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.release != nil && u.state == "" && u.problem == "" && !u.needsImage() && !update.Failed(s.cfg.DataDir, u.release.Version)
}

// ─── Routes ─────────────────────────────────────────────────────────

var (
	errNoUpdate = &apiError{status: 409, Code: "no_update", Message: "There is no newer version right now, or it is already being fetched."}
	errImage    = &apiError{status: 409, Code: "needs_image", Message: "This version needs a new image. Fetch it on the server: docker compose pull && docker compose up -d"}
)

func (s *Server) getUpdate(w http.ResponseWriter, r *http.Request) error {
	return ok(w, s.viewUpdate())
}

func (s *Server) postUpdateCheck(w http.ResponseWriter, r *http.Request) error {
	if update.Known(s.updates.own) {
		s.updates.look(r.Context()) // what went wrong is in the answer
	}
	return ok(w, s.viewUpdate())
}

func (s *Server) postUpdateInstall(w http.ResponseWriter, r *http.Request) error {
	v := s.viewUpdate()
	switch {
	case v.Available == nil || v.State != "":
		return errNoUpdate
	case v.Image:
		return errImage
	case s.job.working():
		return errCloudBusy
	}
	// It goes on when the page is closed.
	s.work.Go(func() {
		ctx, cancel := context.WithTimeout(s.updates.ctx, installFor)
		defer cancel()
		s.install(ctx)
	})
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (s *Server) putUpdate(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Mode string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if slices.Contains(s.cfg.Fixed, "updates") {
		return errFixed
	}
	if !slices.Contains([]string{settings.UpdatesAsk, settings.UpdatesAuto, settings.UpdatesOff}, in.Mode) {
		return bad("Updates: ask, auto or off.")
	}
	if err := s.settings.Change(func(c *settings.Settings) error { c.Updates = in.Mode; return nil }); err != nil {
		return err
	}
	return ok(w, s.viewUpdate())
}
