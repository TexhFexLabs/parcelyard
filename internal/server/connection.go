package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/cloudflare"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/ways"
)

// Ways tells how the connection to the outside is doing, and ends it on request.
type Ways interface {
	State() ways.State
	Stop()
}

// TunnelTarget is where cloudflared finds us. Only this program and its children can reach it.
const TunnelTarget = "127.0.0.1:8082"

type connectionView struct {
	Run        string     `json:"run"` // another one after every start, so a page knows when a change has arrived
	Done       bool       `json:"done"`
	Way        string     `json:"way"`
	ShareHost  string     `json:"shareHost"`
	AdminHost  string     `json:"adminHost"`
	Guard      string     `json:"guard"`
	HomeClosed bool       `json:"homeClosed"`
	Sharing    string     `json:"sharing"`
	NoRequests bool       `json:"noRequests"`
	ProxyKind  string     `json:"proxyKind"`
	State      ways.State `json:"state"`
	AtHome     bool       `json:"atHome"` // the owner is here through the door for home
	AdminURL   string     `json:"adminUrl"`
	Tunnel     bool       `json:"tunnel"` // cloudflared is there
	Fixed      []string   `json:"fixed"`
	ReserveGB  float64    `json:"reserveGB"`
	UploadDays float64    `json:"uploadDays"`
	R2         r2Settings `json:"r2"`
	Made       []madeView `json:"made"` // what exists at Cloudflare because of us
	ZoneName   string     `json:"zoneName"`
	Token      tokenView  `json:"token"`
}

// tokenView says what a token for Cloudflare needs, and where to make one.
type tokenView struct {
	Rights      []cloudflare.Right `json:"rights"`
	Link        string             `json:"link"`
	LinkDevices string             `json:"linkDevices"`
}

type madeView struct {
	Kind string `json:"kind"`
	Note string `json:"note"`
}

type r2Settings struct {
	Set      bool    `json:"set"`
	Endpoint string  `json:"endpoint"`
	Bucket   string  `json:"bucket"`
	KeyID    string  `json:"keyId"`
	MaxGB    float64 `json:"maxGB"`
	MinMB    float64 `json:"minMB"`
}

func (s *Server) getConnection(w http.ResponseWriter, r *http.Request) error {
	c := s.settings.Get()
	v := connectionView{
		Run:  s.run,
		Done: c.Done, Way: c.Way, ShareHost: c.ShareHost, AdminHost: c.AdminHost, Guard: c.Guard, HomeClosed: c.HomeClosed, Sharing: c.Sharing,
		NoRequests: c.NoRequests, ProxyKind: c.Proxy.Kind, AtHome: doorOf(r) == HomeDoor, Fixed: append([]string{}, s.cfg.Fixed...),
		ReserveGB: float64(s.cfg.ReserveBytes) / 1e9, UploadDays: s.cfg.UploadTTL.Hours() / 24, Made: []madeView{},
		Token: tokenView{cloudflare.Rights, cloudflare.TokenLink(false), cloudflare.TokenLink(true)},
		R2:    r2Settings{s.cfg.R2.Enabled(), s.cfg.R2.Endpoint, s.cfg.R2.Bucket, s.cfg.R2.KeyID, float64(s.cfg.R2.MaxBytes) / 1e9, float64(s.cfg.R2.MinBytes) / 1e6},
	}
	if s.cfg.AdminURL != nil {
		v.AdminURL = "https://" + s.cfg.AdminURL.Host + "/admin"
	}
	if s.connected != nil {
		v.State = s.connected.State()
	}
	if _, err := ways.Program(); err == nil {
		v.Tunnel = true
	}
	if c.Cloudflare != nil {
		v.ZoneName = c.Cloudflare.ZoneName
		for _, m := range c.Cloudflare.Made {
			v.Made = append(v.Made, madeView{m.Kind, m.Note})
		}
	}
	return ok(w, v)
}

// again starts the server anew with the settings as they are now. The answer goes out first.
func (s *Server) again(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusAccepted)
	if s.stop != nil {
		time.AfterFunc(300*time.Millisecond, s.stop)
	}
	return nil
}

// sure asks for the password once more. During the first setup it has just been chosen.
func (s *Server) sure(r *http.Request, password string) error {
	if !s.settings.Get().Done || s.localTool(r) {
		return nil
	}
	return s.checkAdminPassword(r, password)
}

// localTool says whether this is the command line on the server itself. It has written the hash of its session into the
// database, so it could set a new password as well. It also comes through the door for home.
func (s *Server) localTool(r *http.Request) bool {
	token := s.cookie(r, "parcelyard_session")
	if token == "" || doorOf(r) != HomeDoor {
		return false
	}
	want, err := s.store.Setting(r.Context(), LocalTool)
	return err == nil && want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(store.Hash(token))) == 1
}

// LocalTool is the setting that holds the hash of the session of the command line.
const LocalTool = "local_tool"

var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

func cleanHost(h string) (string, error) {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	h = strings.TrimSuffix(h, "/")
	if h != "" && (len(h) > 253 || !hostName.MatchString(h)) {
		return "", bad("An address looks like files.example.org.")
	}
	return h, nil
}

var errMix = &apiError{status: 400, Code: "mix", Message: "These choices do not go together."}

// putConnection takes the choices for everything that needs no token.
func (s *Server) putConnection(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Way, ShareHost, AdminHost, Guard, Sharing, ProxyKind, Password string
		HomeClosed, NoRequests, Done                                   bool
	}](w, r, smallBody)
	if err != nil {
		return err
	}
	if err := s.sure(r, in.Password); err != nil {
		return err
	}
	if s.job.working() {
		return errCloudBusy
	}
	if in.HomeClosed && doorOf(r) == HomeDoor && !s.cfg.HomeClosed {
		return &apiError{status: 409, Code: "locks_you_out", Message: "Do this from outside, on a device that gets in there. Otherwise you might lock yourself out."}
	}
	if err := s.r2Fits(in.Sharing); err != nil {
		return err
	}
	if in.ShareHost, err = cleanHost(in.ShareHost); err != nil {
		return err
	}
	if in.AdminHost, err = cleanHost(in.AdminHost); err != nil {
		return err
	}
	if in.Guard != settings.Devices {
		in.AdminHost = "" // then there is only one name
	}
	err = s.settings.Change(func(c *settings.Settings) error {
		way, guard, host := c.Way, c.Guard, c.AdminHost
		if in.Way == settings.Cloudflare && c.Way != settings.Cloudflare {
			return errMix // that needs the token, see cloudflare.go
		}
		if in.Way != settings.Cloudflare {
			if in.Way != settings.Tailscale || c.Way != settings.Tailscale {
				c.ShareHost, c.AdminHost = in.ShareHost, in.AdminHost
			}
			c.Guard = in.Guard
		}
		c.Way, c.Sharing, c.HomeClosed, c.NoRequests, c.Done = in.Way, in.Sharing, in.HomeClosed, in.NoRequests, c.Done || in.Done
		// The devices are approved for the way there was. On a new one nobody would get in, so home stays open.
		if c.Way == settings.Home || c.Way != way || c.Guard != guard || c.AdminHost != host {
			c.HomeClosed = false
		}
		if c.Way == settings.Proxy {
			if !slices.Contains(proxyKinds, in.ProxyKind) {
				return bad("Proxy: caddy, nginx or traefik.")
			}
			if c.Proxy.Kind = in.ProxyKind; c.Proxy.Secret == "" {
				c.Proxy.Secret = store.NewID()
			}
			if c.Guard == settings.Devices && c.CA == nil {
				if c.CA, err = devicecert.NewCA(); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if errors.Is(err, settings.ErrMix) {
		return errMix
	}
	if err != nil {
		return err
	}
	return s.again(w)
}

// r2Fits: a link to R2 works for a while for everybody who has it. That does not go with private shares.
func (s *Server) r2Fits(sharing string) error {
	if sharing == settings.Private && s.cfg.R2.Enabled() {
		return errR2Private
	}
	return nil
}

var errR2Private = &apiError{status: 409, Code: "r2_private", Message: "Private shares and R2 do not go together, because links to R2 work for everybody. Turn R2 off first."}

func (s *Server) getProxyTemplate(w http.ResponseWriter, r *http.Request) error {
	c := s.settings.Get()
	kind := r.PathValue("kind")
	if c.Way != settings.Proxy || !slices.Contains(proxyKinds, kind) {
		return errNotFound
	}
	target := r.FormValue("target")
	if _, _, err := net.SplitHostPort(target); err != nil || strings.ContainsAny(target, " \"'{}\n\\;`$") || len(target) > 200 {
		target = "127.0.0.1:8081"
	}
	return ok(w, map[string]string{"text": proxyTemplate(kind, target, c)})
}

// putLimits: how much stays free, how long unfinished uploads wait.
func (s *Server) putLimits(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ ReserveGB, UploadDays float64 }](w, r, smallBody)
	if err != nil {
		return err
	}
	if !(in.ReserveGB >= 0.1 && in.ReserveGB <= 1e6) || !(in.UploadDays >= 1 && in.UploadDays <= 365) {
		return bad("At least 0.1 GB has to stay free, and unfinished uploads wait 1 to 365 days.")
	}
	if s.job.working() {
		return errCloudBusy
	}
	if err := s.settings.Change(func(c *settings.Settings) error { c.ReserveGB, c.UploadDays = in.ReserveGB, in.UploadDays; return nil }); err != nil {
		return err
	}
	return s.again(w)
}

func (s *Server) putR2(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Endpoint, Bucket, KeyID, Secret string
		MaxGB, MinMB                    float64
	}](w, r, smallBody)
	if err != nil {
		return err
	}
	if slices.Contains(s.cfg.Fixed, "r2") {
		return errFixed
	}
	if s.job.working() {
		return errCloudBusy
	}
	if s.cfg.Sharing == settings.Private {
		return errR2Private
	}
	if !(in.MaxGB > 0 && in.MaxGB <= 1e6) || !(in.MinMB >= 0 && in.MinMB <= 1e6) {
		return bad("The limits for R2 are not possible.")
	}
	old := s.settings.Get().R2
	if in.Secret == "" && old != nil { // it is never shown, so an empty field means: as before
		in.Secret = old.Secret
	}
	c := config.R2{Endpoint: strings.TrimRight(strings.TrimSpace(in.Endpoint), "/"), Bucket: strings.TrimSpace(in.Bucket), KeyID: strings.TrimSpace(in.KeyID), Secret: strings.TrimSpace(in.Secret)}
	if err := config.CheckR2(c); err != nil {
		return bad("The access to R2 is not complete, or the endpoint does not look like https://<account ID>.r2.cloudflarestorage.com.")
	}
	if s.cfg.R2.Enabled() && (c.Bucket != s.cfg.R2.Bucket || c.Endpoint != s.cfg.R2.Endpoint) {
		if have, err := s.store.R2Objects(r.Context()); err != nil {
			return err
		} else if len(have) > 0 {
			return &apiError{status: 409, Code: "r2_copies", Message: "There are still copies in the old bucket. Turn R2 off first, that deletes them."}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := r2.Try(ctx, c, s.r2Transport); err != nil {
		s.log.Warn("trying R2", "error", err)
		return &apiError{status: 422, Code: "r2_access", Message: "R2 does not accept this access, or the bucket does not exist."}
	}
	if err := s.settings.Change(func(x *settings.Settings) error {
		x.R2 = &settings.R2{Endpoint: c.Endpoint, Bucket: c.Bucket, KeyID: c.KeyID, Secret: c.Secret, MaxGB: in.MaxGB, MinMB: in.MinMB}
		return nil
	}); err != nil {
		return err
	}
	return s.again(w)
}

var errFixed = &apiError{status: 409, Code: "fixed", Message: "This is set by an environment variable and can only be changed there."}

// deleteR2 deletes all copies first. The originals are here.
func (s *Server) deleteR2(w http.ResponseWriter, r *http.Request) error {
	if slices.Contains(s.cfg.Fixed, "r2") {
		return errFixed
	}
	if s.job.working() {
		return errCloudBusy
	}
	if s.cfg.R2.Enabled() {
		// Otherwise a copy could still arrive after we have looked. If something goes wrong here, the new start sets it
		// going again.
		s.stopMirror()
		gone := false
		defer func() {
			if !gone && s.stop != nil {
				time.AfterFunc(300*time.Millisecond, s.stop)
			}
		}()
		have, err := s.store.R2Objects(r.Context())
		if err != nil {
			return err
		}
		keys := make([]string, len(have))
		for i, o := range have {
			keys[i] = o.Key
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		if _, err := r2.Wipe(ctx, s.cfg.R2, keys, s.r2Transport, func(int) {}); err != nil {
			s.log.Error("emptying R2", "error", err)
			return &apiError{status: 502, Code: "r2_left_over", Message: "R2 could not be emptied. Nothing was changed, please try again."}
		}
		for _, o := range have {
			if err := s.store.R2Remove(r.Context(), o.FileID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		gone = true
	}
	if err := s.settings.Change(func(c *settings.Settings) error { c.R2 = nil; return nil }); err != nil {
		return err
	}
	return s.again(w)
}

// ─── A look from outside ────────────────────────────────────────────

// getHello proves to our own look from outside that it has found this very server. It says nothing else.
func (s *Server) getHello(w http.ResponseWriter, r *http.Request) error {
	nonce := r.PathValue("nonce")
	if len(nonce) != 26 {
		return errNotFound
	}
	return ok(w, map[string]string{"hello": s.sign("hello", nonce)})
}

type outsideView struct {
	Share string `json:"share"` // ok, unreachable, other, redirect
	Admin string `json:"admin"` // closed, open, unreachable, redirect, none
	To    string `json:"to"`    // where a redirect leads that is not ours
}

// lookFromOutside calls our own addresses the way strangers do.
func (s *Server) lookFromOutside(w http.ResponseWriter, r *http.Request) error {
	v := outsideView{Share: "none", Admin: "none"}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var both sync.WaitGroup
	if u := s.cfg.DeviceURL; u != nil {
		both.Go(func() {
			nonce := store.NewID()
			var hello struct{ Hello string }
			status, to, err := s.outside(ctx, "https://"+u.Host+"/api/hello/"+nonce, &hello)
			switch {
			case err == nil && to != "":
				v.Share, v.To = "redirect", to
			case err != nil:
				v.Share = "unreachable"
			case status == 200 && subtle.ConstantTimeCompare([]byte(hello.Hello), []byte(s.sign("hello", nonce))) == 1:
				v.Share = "ok"
			default:
				v.Share = "other"
			}
		})
	}
	host := s.cfg.AdminURL
	if host == nil {
		host = s.cfg.DeviceURL
	}
	if host != nil {
		both.Go(func() {
			status, to, err := s.outside(ctx, "https://"+host.Host+"/api/admin/status", nil)
			switch {
			case err == nil && to != "":
				v.Admin = "redirect"
			case err != nil:
				v.Admin = "unreachable"
			case status == 200:
				v.Admin = "open"
			case status == 403 || status == 404:
				v.Admin = "closed"
			default:
				v.Admin = "unreachable"
			}
		})
	}
	both.Wait()
	return ok(w, v)
}

// outside asks without cookies and certificate. Names are looked up at Cloudflare over https, because the resolver at
// home may remember for half an hour that a new name does not exist. to is the name a redirect leads to.
func (s *Server) outside(ctx context.Context, address string, out any) (status int, to string, err error) {
	dial := &net.Dialer{Timeout: 6 * time.Second}
	client := &http.Client{
		Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			for _, ip := range resolve(ctx, host) {
				if c, err := dial.DialContext(ctx, network, net.JoinHostPort(ip, port)); err == nil {
					return c, nil
				}
			}
			return dial.DialContext(ctx, network, addr)
		}},
	}
	if s.outsideClient != nil {
		client = s.outsideClient
	}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return 0, "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	if out != nil && res.StatusCode == 200 {
		if json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(out) != nil {
			return 0, "", nil
		}
	}
	if u, err := res.Location(); err == nil && res.StatusCode >= 300 && res.StatusCode < 400 && u.Host != req.URL.Host {
		to = u.Host
	}
	return res.StatusCode, to, nil
}

func resolve(ctx context.Context, host string) []string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://1.1.1.1/dns-query?type=A&name="+url.QueryEscape(host), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/dns-json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var answer struct {
		Answer []struct {
			Type int
			Data string
		}
	}
	json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&answer)
	var out []string
	for _, a := range answer.Answer {
		if a.Type == 1 {
			out = append(out, a.Data)
		}
	}
	return out
}

// ─── Cloudflare ─────────────────────────────────────────────────────

// cloudJob is work at Cloudflare that is going on. The token only lives in it.
type cloudJob struct {
	mu   sync.Mutex
	view cloudView
}

type cloudView struct {
	State string `json:"state"` // idle, working, failed, done
	What  string `json:"what"`  // set-up, refill, remove
	Step  string `json:"step"`
	N     int    `json:"n"`
	Of    int    `json:"of"`
	Error string `json:"error"`
	Left  bool   `json:"left"` // not everything could be taken back
}

func (j *cloudJob) begin(what string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.view.State == "working" {
		return false
	}
	j.view = cloudView{State: "working", What: what}
	return true
}

func (j *cloudJob) working() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.view.State == "working"
}

func (j *cloudJob) step(what string, n, of int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.view.Step, j.view.N, j.view.Of = what, n, of
}

func (j *cloudJob) end(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.view.State = "done"; err != nil {
		j.view.State, j.view.Error = "failed", err.Error()
	}
}

var (
	errCloudBusy = &apiError{status: 409, Code: "cloud_busy", Message: "Something is already being set up at Cloudflare."}
	errToken     = &apiError{status: 422, Code: "cloud_token", Message: "Cloudflare does not accept this token."}
)

func (s *Server) cloud(token string) *cloudflare.Client {
	return &cloudflare.Client{Token: strings.TrimSpace(token), Base: s.cloudBase}
}

func (s *Server) cloudFailed(err error) error {
	if errors.Is(err, cloudflare.ErrToken) {
		return errToken
	}
	s.log.Warn("Cloudflare", "error", err)
	return &apiError{status: 502, Code: "cloud", Message: "Cloudflare did not answer as expected. Please try again."}
}

// toToken leads to the form for a new token. Its real address is far too long for a terminal.
func (s *Server) toToken(w http.ResponseWriter, r *http.Request) error {
	if doorOf(r) != HomeDoor {
		return errNotFound
	}
	http.Redirect(w, r, cloudflare.TokenLink(r.FormValue("devices") != "no"), http.StatusFound)
	return nil
}

func (s *Server) cloudZones(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Token string }](w, r, smallBody)
	if err != nil {
		return err
	}
	zones, err := s.cloud(in.Token).Zones(r.Context())
	if err != nil {
		return s.cloudFailed(err)
	}
	names := make([]string, len(zones))
	for i, z := range zones {
		names[i] = z.Name
	}
	return ok(w, map[string]any{"zones": names})
}

type cloudWish struct {
	Token, Zone, ShareHost, AdminHost, Guard, Sharing, Password string
	NoRequests, HTTP3Off, Done                                  bool
}

func (s *Server) cloudPlan(r *http.Request, in *cloudWish) (*cloudflare.Client, cloudflare.Plan, error) {
	var p cloudflare.Plan
	c := s.cloud(in.Token)
	zones, err := c.Zones(r.Context())
	if err != nil {
		return nil, p, s.cloudFailed(err)
	}
	i := slices.IndexFunc(zones, func(z cloudflare.Zone) bool { return z.Name == in.Zone })
	if i < 0 {
		return nil, p, bad("The token does not know this domain.")
	}
	if in.ShareHost, err = cleanHost(in.ShareHost); err != nil {
		return nil, p, err
	}
	if in.AdminHost, err = cleanHost(in.AdminHost); err != nil {
		return nil, p, err
	}
	if in.Guard != settings.Devices {
		in.AdminHost = ""
	}
	for _, h := range []string{in.ShareHost, in.AdminHost} {
		// The certificate for https that comes for free covers one level below the domain.
		if h == "" && (h == in.ShareHost || in.Guard == settings.Devices) || h != "" && h != in.Zone && (!strings.HasSuffix(h, "."+in.Zone) || strings.Contains(strings.TrimSuffix(h, "."+in.Zone), ".")) {
			return nil, p, bad("The addresses have to be right below the domain, for example files.example.org.")
		}
	}
	p = cloudflare.Plan{Zone: zones[i], ShareHost: in.ShareHost, AdminHost: in.AdminHost, Devices: in.Guard == settings.Devices, HTTP3Off: in.HTTP3Off, Service: "http://" + TunnelTarget}
	return c, p, nil
}

// cloudLook reads what is there and says what would be made. Nothing is changed yet.
func (s *Server) cloudLook(w http.ResponseWriter, r *http.Request) error {
	in, err := read[cloudWish](w, r, smallBody)
	if err != nil {
		return err
	}
	c, p, err := s.cloudPlan(r, in)
	if err != nil {
		return err
	}
	look, err := c.Look(r.Context(), p)
	if err != nil {
		return s.cloudFailed(err)
	}
	return ok(w, look)
}

func (s *Server) getCloud(w http.ResponseWriter, r *http.Request) error {
	s.job.mu.Lock()
	v := s.job.view
	s.job.mu.Unlock()
	if v.State == "" {
		v.State = "idle"
	}
	return ok(w, v)
}

func (s *Server) journal() cloudflare.Journal {
	return cloudflare.Journal{
		Made: func(m settings.Made) error {
			return s.settings.Change(func(c *settings.Settings) error { c.Cloudflare.Made = append(c.Cloudflare.Made, m); return nil })
		},
		Issued: func(i settings.Issued) error {
			return s.settings.Change(func(c *settings.Settings) error { c.Stock = append(c.Stock, i); return nil })
		},
		Step: s.job.step,
	}
}

func (s *Server) forget(m settings.Made) error {
	return s.settings.Change(func(c *settings.Settings) error {
		if c.Cloudflare != nil {
			c.Cloudflare.Made = slices.DeleteFunc(c.Cloudflare.Made, func(x settings.Made) bool { return x == m })
		}
		c.Stock = slices.DeleteFunc(c.Stock, func(i settings.Issued) bool { return m.Kind == "certificate" && i.ID == m.ID })
		return nil
	})
}

// cloudApply makes everything and switches over. If something goes wrong on the way, it takes all of it back.
func (s *Server) cloudApply(w http.ResponseWriter, r *http.Request) error {
	in, err := read[cloudWish](w, r, smallBody)
	if err != nil {
		return err
	}
	if err := s.sure(r, in.Password); err != nil {
		return err
	}
	if now := s.settings.Get(); now.Cloudflare != nil && len(now.Cloudflare.Made) > 0 {
		return &apiError{status: 409, Code: "cloud_left", Message: "There are still things from an earlier setup at Cloudflare. Remove them first."}
	}
	if err := s.r2Fits(in.Sharing); err != nil {
		return err
	}
	c, p, err := s.cloudPlan(r, in)
	if err != nil {
		return err
	}
	look, err := c.Look(r.Context(), p)
	if err != nil {
		return s.cloudFailed(err)
	}
	if len(look.Missing) > 0 || len(look.Taken) > 0 || look.Full {
		return &apiError{status: 409, Code: "cloud_changed", Message: "Something at Cloudflare stands in the way. Please check again."}
	}
	if !s.job.begin("set-up") {
		return errCloudBusy
	}
	if err := s.settings.Change(func(x *settings.Settings) error {
		x.Cloudflare = &settings.CloudData{Account: p.Zone.Account.ID, Zone: p.Zone.ID, ZoneName: p.Zone.Name}
		x.Stock = nil
		return nil
	}); err != nil {
		s.job.end(err)
		return err
	}
	s.work.Go(func() {
		// Not the context of the request, and not that of the server: whoever stops now must not leave half of it behind.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		token, err := c.Apply(ctx, p, s.journal())
		if err == nil {
			err = s.settings.Change(func(x *settings.Settings) error {
				x.Way, x.ShareHost, x.AdminHost, x.Guard, x.Sharing, x.NoRequests, x.HomeClosed = settings.Cloudflare, p.ShareHost, p.AdminHost, in.Guard, in.Sharing, in.NoRequests, false
				x.Done, x.Cloudflare.TunnelToken = x.Done || in.Done, token
				return nil
			})
		}
		if err != nil {
			s.log.Error("setting up Cloudflare", "error", err)
			s.job.step("undo", 0, 0)
			// With time of its own: what failed may have used up the other.
			again, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			undo := c.Remove(again, *s.settings.Get().Cloudflare, s.forget, func(int, int) {})
			if undo != nil {
				s.log.Error("taking back what was made at Cloudflare", "error", undo)
				s.job.mu.Lock()
				s.job.view.Left = true
				s.job.mu.Unlock()
			}
			s.job.end(errors.Join(err, undo))
			return
		}
		s.job.end(nil)
		if s.stop != nil {
			time.AfterFunc(1500*time.Millisecond, s.stop) // the page asks once a second and should still see the end
		}
	})
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (s *Server) cloudRefill(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Token string }](w, r, smallBody)
	if err != nil {
		return err
	}
	now := s.settings.Get()
	if now.Way != settings.Cloudflare || now.Cloudflare == nil {
		return errNotFound
	}
	c := s.cloud(in.Token)
	if _, err := c.Zones(r.Context()); err != nil {
		return s.cloudFailed(err)
	}
	if !s.job.begin("refill") {
		return errCloudBusy
	}
	s.work.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		err := c.Refill(ctx, now.Cloudflare.Zone, cloudflare.Stock, s.journal())
		if err != nil {
			s.log.Error("new certificates", "error", err)
		}
		s.job.end(err)
	})
	w.WriteHeader(http.StatusAccepted)
	return nil
}

// cloudRemove takes back everything we have made at Cloudflare. After that the server is only reachable at home.
func (s *Server) cloudRemove(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Token, Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if err := s.sure(r, in.Password); err != nil {
		return err
	}
	now := s.settings.Get()
	if now.Cloudflare == nil {
		return done(w)
	}
	if doorOf(r) == TunnelDoor {
		return &apiError{status: 409, Code: "only_home", Message: "This cuts the way you came. Please do it from your own network."}
	}
	c := s.cloud(in.Token)
	zones, err := c.Zones(r.Context())
	if err != nil {
		return s.cloudFailed(err)
	}
	if !slices.ContainsFunc(zones, func(z cloudflare.Zone) bool { return z.ID == now.Cloudflare.Zone }) {
		return bad("The token does not know this domain.")
	}
	// Better nothing at all than half of it, so look first whether the token may do everything.
	if lacks, err := c.Lacks(r.Context(), *now.Cloudflare); err != nil {
		return s.cloudFailed(err)
	} else if len(lacks) > 0 {
		return &apiError{status: 422, Code: "cloud_rights", Message: strings.Join(lacks, "; ")}
	}
	if !s.job.begin("remove") {
		return errCloudBusy
	}
	s.work.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if now.Way == settings.Cloudflare && s.connected != nil {
			s.connected.Stop() // a tunnel that is connected cannot be deleted
		}
		err := c.Remove(ctx, *now.Cloudflare, s.forget, func(n, of int) { s.job.step("remove", n, of) })
		if err == nil {
			err = s.settings.Change(func(x *settings.Settings) error {
				if x.Cloudflare, x.Stock = nil, nil; x.Way == settings.Cloudflare {
					x.Way, x.ShareHost, x.AdminHost, x.HomeClosed = settings.Home, "", "", false
				}
				return nil
			})
		} else {
			s.log.Error("removing at Cloudflare", "error", err)
		}
		s.job.end(err)
		if s.stop != nil {
			time.AfterFunc(1500*time.Millisecond, s.stop)
		}
	})
	w.WriteHeader(http.StatusAccepted)
	return nil
}
