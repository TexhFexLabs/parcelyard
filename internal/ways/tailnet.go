package ways

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"crypto/tls"

	"tailscale.com/client/local"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg/nodecap"
	"tailscale.com/tsnet"
)

// Tailnet is a device in the owner's Tailscale network, inside this program. Encryption ends here, Tailscale only passes
// on what it cannot read.
type Tailnet struct {
	holder
	Dir     string // keeps the identity of the device
	Name    string
	Log     *slog.Logger
	Handler http.Handler
	// Funnel and Own say through which door a connection came: from the internet, or from a device of the owner.
	Funnel func(ctx context.Context, c net.Conn, visitor netip.Addr) context.Context
	Own    func(ctx context.Context, c net.Conn) context.Context
	// Host is told the address, once it is known.
	Host func(string)
	stop context.CancelFunc
}

func (t *Tailnet) server() *tsnet.Server {
	quiet := func(string, ...any) {} // the log would hold the link to sign in and addresses of visitors
	return &tsnet.Server{Dir: t.Dir, Hostname: t.Name, Logf: quiet, UserLogf: quiet}
}

func (t *Tailnet) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil {
		t.stop()
	}
}

// Run stays until ctx ends or Stop is called. What the owner has to do meanwhile is in the state.
func (t *Tailnet) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t.mu.Lock()
	t.stop = cancel
	t.mu.Unlock()
	for n := 0; ctx.Err() == nil; n++ {
		t.set(State{State: "starting"})
		if err := t.once(ctx); err != nil && ctx.Err() == nil {
			t.Log.Error("Tailscale", "error", short(err))
			t.set(State{State: "problem", Detail: short(err)})
		}
		select {
		case <-ctx.Done():
		case <-time.After(min(time.Minute, time.Duration(n+1)*5*time.Second)):
		}
	}
	t.set(State{State: "off"})
}

func (t *Tailnet) once(ctx context.Context) error {
	if err := os.MkdirAll(t.Dir, 0o700); err != nil {
		return err
	}
	srv := t.server()
	defer srv.Close()
	if err := srv.Start(); err != nil {
		return err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}
	host := ""
	for wait := time.Duration(0); ; wait = time.Second {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		st, err := lc.StatusWithoutPeers(ctx)
		if err != nil {
			continue
		}
		s := look(ctx, lc, st, t.State())
		t.set(s)
		if s.State == "on" {
			host = s.Host
			break
		}
	}
	t.set(State{State: "starting", Host: host})
	ln, err := srv.ListenFunnel("tcp", ":443")
	if err != nil {
		return err
	}
	defer ln.Close()
	hs := &http.Server{
		Handler: t.Handler, DisableGeneralOptionsHandler: true, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 16 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog: log.New(io.Discard, "", 0), // its lines name visitor addresses
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			inner := c
			if secure, ok := c.(*tls.Conn); ok {
				inner = secure.NetConn()
			}
			if f, ok := inner.(*ipn.FunnelConn); ok {
				return t.Funnel(ctx, c, f.Src.Addr())
			}
			return t.Own(ctx, c)
		},
	}
	t.Host(host)
	t.set(State{State: "on", Host: host})
	t.Log.Info("reachable through Tailscale", "address", host)
	failed := make(chan error, 1)
	go func() { failed <- hs.Serve(ln) }()
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if hs.Shutdown(end) != nil {
			hs.Close()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-failed:
			return err
		case <-time.After(30 * time.Second):
		}
		// Signed out at Tailscale, or Funnel taken away.
		if st, err := lc.StatusWithoutPeers(ctx); err == nil {
			if s := look(ctx, lc, st, State{}); s.State != "on" {
				t.set(s)
				return fmt.Errorf("the way through Tailscale is closed: %s", s.State)
			}
		}
	}
}

// look tells what is still missing.
func look(ctx context.Context, lc *local.Client, st *ipnstate.Status, before State) State {
	// Tailscale is asked for the page only once, not every second.
	page := func(state, name string) State {
		if before.State == state && before.Login != "" {
			return before
		}
		return State{State: state, Login: feature(ctx, lc, name)}
	}
	switch st.BackendState {
	case ipn.NeedsLogin.String():
		return State{State: "login", Login: st.AuthURL}
	case ipn.NeedsMachineAuth.String():
		return State{State: "approve"}
	case ipn.Running.String():
	default:
		return State{State: "starting"}
	}
	if lock, err := lc.TailnetLockStatus(ctx); err == nil && lock.Enabled && !lock.NodeKeySigned {
		detail := ""
		if lock.NodeKey != nil {
			detail = "tailscale lock sign " + lock.NodeKey.String()
		}
		return State{State: "locked", Detail: detail}
	}
	if st.Self == nil || len(st.CertDomains) == 0 || !st.Self.HasCap(nodecap.HTTPS) {
		return page("https", "serve")
	}
	if ipn.CheckFunnelAccess(443, st.Self) != nil {
		return page("funnel", "funnel")
	}
	return State{State: "on", Host: strings.TrimSuffix(st.CertDomains[0], ".")}
}

// feature is the page where the owner turns something on with one click, if Tailscale names one.
func feature(ctx context.Context, lc *local.Client, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := lc.QueryFeature(ctx, name)
	if err != nil || !strings.HasPrefix(res.URL, "https://login.tailscale.com/") {
		return ""
	}
	return res.URL
}

// Leave signs the device out for good, so it does not stay behind in the owner's network.
func Leave(ctx context.Context, dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	srv := (&Tailnet{Dir: dir, Name: "parcelyard"}).server()
	defer srv.Close()
	if err := srv.Start(); err != nil {
		return err
	}
	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}
	for {
		if st, err := lc.StatusWithoutPeers(ctx); err == nil {
			switch st.BackendState {
			case ipn.NeedsLogin.String():
				return nil // was never in
			case ipn.Running.String(), ipn.NeedsMachineAuth.String():
				return lc.Logout(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}
