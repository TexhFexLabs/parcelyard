// Package ways keeps the connections to the outside alive: our own cloudflared, or Tailscale inside this program.
package ways

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// State is how a way is doing.
type State struct {
	// off, starting, on, problem. For Tailscale also login, approve, locked, https, funnel: something the owner has to do.
	State  string `json:"state"`
	Login  string `json:"login,omitempty"`  // where to sign in at Tailscale
	Host   string `json:"host,omitempty"`   // the address Tailscale gives
	Detail string `json:"detail,omitempty"` // for the owner, holds no secrets
}

type holder struct {
	mu    sync.Mutex
	state State
}

func (h *holder) set(s State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = s
}

func (h *holder) State() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

// Tunnel runs cloudflared.
type Tunnel struct {
	holder
	Token string
	Log   *slog.Logger
	pause context.CancelFunc
}

const metrics = "127.0.0.1:20241"

// Program finds cloudflared. The image brings it along.
func Program() (string, error) {
	return exec.LookPath("cloudflared")
}

// Run keeps it going until ctx ends or Stop is called.
func (t *Tunnel) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t.mu.Lock()
	t.pause = cancel
	t.mu.Unlock()
	path, err := Program()
	if err != nil {
		t.set(State{State: "problem", Detail: "cloudflared is missing on this computer"})
		t.Log.Error("the tunnel cannot start", "error", "cloudflared is missing")
		return
	}
	t.set(State{State: "starting"})
	// First whatever it chooses, that is QUIC over UDP. Where that does not get through, it can take minutes to give up by
	// itself, so we go over to TCP.
	protocol := "auto"
	for n := 0; ctx.Err() == nil; n++ {
		slow := t.once(ctx, path, protocol)
		if ctx.Err() != nil {
			break
		}
		if slow && protocol == "auto" {
			protocol = "http2"
			t.Log.Info("the tunnel goes over TCP, UDP does not get through")
			continue
		}
		t.set(State{State: "problem", Detail: "the tunnel stops again and again"})
		select {
		case <-ctx.Done():
		case <-time.After(min(time.Minute, time.Duration(n+1)*2*time.Second)):
		}
	}
	t.set(State{State: "off"})
}

// Stop ends the tunnel, for example before it is deleted.
func (t *Tunnel) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pause != nil {
		t.pause()
	}
}

func (t *Tunnel) once(ctx context.Context, path, protocol string) (slow bool) {
	run, stop := context.WithCancel(ctx)
	defer stop()
	// Level "fatal", because cloudflared writes whole addresses on errors, and with them links to shares.
	cmd := exec.CommandContext(run, path, "tunnel", "--no-autoupdate", "--loglevel", "fatal", "--transport-loglevel", "fatal",
		"--metrics", metrics, "--protocol", protocol, "run")
	cmd.Env = []string{"TUNNEL_TOKEN=" + t.Token, "HOME=/tmp", "GOMEMLIMIT=150MiB", "PATH=" + os.Getenv("PATH")}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Log.Error("the tunnel cannot start", "error", err)
		return false
	}
	ended := make(chan struct{})
	go func() { cmd.Wait(); close(ended) }()
	began, up := time.Now(), false
	for {
		select {
		case <-ended:
			return false
		case <-time.After(time.Second):
		}
		switch ready := connected(run); {
		case ready:
			if !up {
				t.Log.Info("the tunnel is up")
			}
			up = true
			t.set(State{State: "on"})
		case up:
			t.set(State{State: "starting"}) // cloudflared tries again by itself
		case protocol == "auto" && time.Since(began) > 20*time.Second:
			stop()
			<-ended
			return true
		}
	}
}

func connected(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+metrics+"/ready", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

func short(err error) string {
	s, _, _ := strings.Cut(err.Error(), "\n")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
