package server

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/wipe"
)

// Starting over and uninstalling. The server only takes the wish and stops, the work is done in package wipe.

type wipeView struct {
	Host     string `json:"host"` // has to be typed to confirm
	Files    int64  `json:"files"`
	Bytes    int64  `json:"bytes"`
	Shares   int64  `json:"shares"`
	Accounts int64  `json:"accounts"`
	R2       int64  `json:"r2"` // copies in R2
	R2Bytes  int64  `json:"r2Bytes"`
	R2Off    bool   `json:"r2Off"`   // there are copies, but no access to them
	Problem  string `json:"problem"` // why the last attempt was given up
}

// WipeView tells what would be deleted.
func WipeView(ctx context.Context, cfg *config.Config, st *store.Store) (*wipeView, error) {
	v := &wipeView{Host: cfg.Name(), Problem: wipe.Problem(cfg.DataDir)}
	n, err := st.Everything(ctx)
	if err != nil {
		return nil, err
	}
	v.Files, v.Shares, v.Accounts = n.Files, n.Shares, n.Accounts
	use, err := st.SpaceUse(ctx)
	if err != nil {
		return nil, err
	}
	for _, sp := range use {
		v.Bytes += sp.Sum()
	}
	have, err := st.R2Objects(ctx)
	if err != nil {
		return nil, err
	}
	for _, o := range have {
		v.R2++
		v.R2Bytes += o.Size
	}
	v.R2Off = v.R2 > 0 && !cfg.R2.Enabled()
	return v, nil
}

func (s *Server) getWipe(w http.ResponseWriter, r *http.Request) error {
	v, err := WipeView(r.Context(), s.cfg, s.store)
	if err != nil {
		return err
	}
	return ok(w, v)
}

func (s *Server) postWipe(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Mode              wipe.Mode
		Confirm, Password string
	}](w, r, smallBody)
	if err != nil {
		return err
	}
	if !in.Mode.Valid() {
		return bad("Mode: reset or uninstall.")
	}
	if !strings.EqualFold(strings.TrimSpace(in.Confirm), s.cfg.Name()) {
		return bad("The address does not match.")
	}
	if s.job.working() {
		return errCloudBusy
	}
	// Being signed in is not enough. An open browser must not be able to do this.
	if err := s.checkAdminPassword(r, in.Password); err != nil {
		return err
	}
	v, err := WipeView(r.Context(), s.cfg, s.store)
	if err != nil {
		return err
	}
	if v.R2Off {
		return &apiError{status: 409, Code: "r2_left", Message: "There are copies in R2, but R2 is no longer set up. Enter the access again, otherwise they would stay there."}
	}
	o, out := wipe.Order{Mode: in.Mode}, map[string]string{}
	if in.Mode == wipe.Reset {
		code, setting := newSetupCode()
		o.SetupCode, out["url"] = setting, s.adminOrigin(r)+"/admin/setup#"+code
	}
	if err := wipe.Ask(s.cfg.DataDir, o); err != nil {
		return err
	}
	return writeJSON(w, http.StatusAccepted, out)
}

// watchWipe notices the wish, also when it came from the command on the server.
func (s *Server) watchWipe(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		o, err := wipe.Pending(s.cfg.DataDir)
		if err != nil {
			s.log.Error("wiping", "error", err)
		}
		if o != nil && s.stop != nil && !s.job.working() { // half of a setup at Cloudflare would be forgotten
			s.stop()
			return
		}
	}
}

// WipeScreen answers while everything is being deleted, and after it is gone for good.
type WipeScreen struct {
	mu      sync.Mutex
	step    wipe.Step
	removed bool
	left    []string
}

func (p *WipeScreen) Step(s wipe.Step) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.step = s
}

// Removed switches to the last page, for good.
func (p *WipeScreen) Removed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.removed = true
}

func (p *WipeScreen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	step, removed := p.step, p.removed
	p.mu.Unlock()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if r.URL.Path == "/healthz" { // or Docker would start it anew in the middle
		w.Write([]byte("ok"))
		return
	}
	status, code, text := http.StatusServiceUnavailable, "wiping", "Everything is being deleted right now."
	if removed {
		status, code, text = http.StatusGone, "removed", "Parcelyard has been uninstalled here."
	} else {
		h.Set("Retry-After", "2")
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		h.Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		out := map[string]any{"error": code, "message": text}
		if !removed {
			out["step"] = step
		}
		json.NewEncoder(w).Encode(out)
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Parcelyard</title><p>` + html.EscapeString(text) + `</p></html>`))
}
