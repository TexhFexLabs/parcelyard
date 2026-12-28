package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Devices get a client certificate through a link and a password. The link is shown as a QR code, the password beside it.
// Both can be looked at again until the device has been here once. After that nothing of the key is left on the server.

const (
	handoverLife  = 24 * time.Hour
	handoverTries = 5
	fetchLife     = 15 * time.Minute // for loading the file again after the first time
)

var deviceKinds = []string{"iphone", "android", "mac", "windows", "linux", "cli"}

var (
	errNoStock  = &apiError{status: 409, Code: "no_stock", Message: "There is no certificate left. Enter a Cloudflare token to get new ones."}
	errNoDevice = &apiError{status: 409, Code: "no_devices", Message: "Devices only need a certificate if the administration can be reached from outside with approved devices."}
	errHandover = &apiError{status: 404, Code: "bad_device_link", Message: "This link is not valid, or no longer."}
)

type deviceView struct {
	store.Device
	State   string `json:"state"`   // waiting, ready, blocked
	Current bool   `json:"current"` // the one that is asking
}

func (s *Server) getDevices(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.Devices(r.Context())
	if err != nil {
		return err
	}
	here, err := s.deviceAt(r)
	if err != nil {
		return err
	}
	out := make([]deviceView, len(list))
	for i, d := range list {
		v := deviceView{Device: d, State: "ready", Current: here != nil && here.ID == d.ID}
		if d.BlockedAt != nil {
			v.State = "blocked"
		} else if d.SetUpAt == nil {
			v.State = "waiting"
		}
		out[i] = v
	}
	now := s.settings.Get()
	return ok(w, map[string]any{"devices": out, "needed": s.devicesNeeded(), "stock": len(now.Stock), "cloudflare": now.Way == settings.Cloudflare})
}

func (s *Server) devicesNeeded() bool {
	return (s.cfg.Way == settings.Proxy || s.cfg.Way == settings.Cloudflare) && s.cfg.Guard == settings.Devices
}

func (s *Server) postDevice(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Name, Kind, Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return errName
	}
	if !slices.Contains(deviceKinds, in.Kind) {
		return bad("Kind: iphone, android, mac, windows, linux or cli.")
	}
	if !s.devicesNeeded() {
		return errNoDevice
	}
	// An open browser must not be enough to let in another device for good.
	if !s.localTool(r) {
		if err := s.checkAdminPassword(r, in.Password); err != nil {
			return err
		}
	}
	var h settings.Handover
	d := &store.Device{Name: in.Name, Kind: in.Kind}
	err = s.settings.Change(func(c *settings.Settings) error {
		if c.Way == settings.Cloudflare {
			if len(c.Stock) == 0 {
				return errNoStock
			}
			h.Pair, d.CertID = c.Stock[0].Pair, c.Stock[0].ID
			c.Stock = c.Stock[1:]
		} else {
			if c.CA == nil {
				ca, err := devicecert.NewCA()
				if err != nil {
					return err
				}
				c.CA = ca
			}
			var err error
			if h.Pair, err = devicecert.Issue(c.CA, in.Name); err != nil {
				return err
			}
		}
		var err error
		if d.Fingerprint, err = devicecert.Print(h.Cert); err != nil {
			return err
		}
		if err := s.store.AddDevice(r.Context(), d); err != nil {
			return err
		}
		h.Device, h.Token, h.Password, h.Until = d.ID, store.NewID(), auth.MakeCode(), time.Now().Add(handoverLife).Unix()
		c.Handovers = append(c.Handovers, h)
		return nil
	})
	if err != nil {
		return err
	}
	return ok(w, s.handoverView(r, &h, d))
}

func (s *Server) handoverView(r *http.Request, h *settings.Handover, d *store.Device) map[string]any {
	return map[string]any{"device": d, "url": address(s.cfg.DeviceURL, r) + "/device/" + h.Token, "password": h.Password, "expiresAt": h.Until, "fetched": h.Fetched > 0}
}

// getDeviceLink shows link and password once more, as long as the device has not been set up.
func (s *Server) getDeviceLink(w http.ResponseWriter, r *http.Request) error {
	d, err := s.store.Device(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	for _, h := range s.settings.Get().Handovers {
		if h.Device == d.ID && time.Now().Unix() < h.Until && h.Tries < handoverTries {
			return ok(w, s.handoverView(r, &h, d))
		}
	}
	return errHandover
}

func (s *Server) dropHandover(id string) error {
	return s.settings.Change(func(c *settings.Settings) error {
		c.Handovers = slices.DeleteFunc(c.Handovers, func(h settings.Handover) bool { return h.Device == id })
		return nil
	})
}

func (s *Server) notMyself(r *http.Request, id string) error {
	if here, err := s.deviceAt(r); err != nil {
		return err
	} else if here != nil && here.ID == id {
		return &apiError{status: 409, Code: "own_device", Message: "This is the device you are using right now."}
	}
	return nil
}

func (s *Server) blockDevice(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if err := s.notMyself(r, id); err != nil {
		return err
	}
	if err := errors.Join(s.store.BlockDevice(r.Context(), id), s.dropHandover(id)); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if err := s.notMyself(r, id); err != nil {
		return err
	}
	if err := errors.Join(s.store.DeleteDevice(r.Context(), id), s.dropHandover(id)); err != nil {
		return err
	}
	return done(w)
}

// arrived notes that a device was here, and forgets its key when it is the first time.
func (s *Server) arrived(ctx context.Context, d *store.Device) {
	first, err := s.store.SeeDevice(ctx, d)
	if err == nil && first {
		err = s.dropHandover(d.ID)
	}
	if err != nil && ctx.Err() == nil {
		s.log.Error("noting a device", "error", err)
	}
}

// ─── The page behind the link, for everybody ────────────────────────

// handover finds what the link stands for. The token has 128 random bits, nobody guesses it.
func (s *Server) handover(r *http.Request) (*settings.Handover, *store.Device, error) {
	token := r.PathValue("token")
	for _, h := range s.settings.Get().Handovers {
		if subtle.ConstantTimeCompare([]byte(h.Token), []byte(token)) != 1 {
			continue
		}
		late := h.Fetched > 0 && time.Since(time.Unix(h.Fetched, 0)) > fetchLife
		if time.Now().Unix() >= h.Until || h.Tries >= handoverTries || late {
			break
		}
		d, err := s.store.Device(r.Context(), h.Device)
		if err != nil {
			return nil, nil, err
		}
		return &h, d, nil
	}
	return nil, nil, errHandover
}

func (s *Server) viewHandover(w http.ResponseWriter, r *http.Request) error {
	_, d, err := s.handover(r)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"name": d.Name, "kind": d.Kind})
}

func (s *Server) openHandover(w http.ResponseWriter, r *http.Request) error {
	if _, _, err := s.handover(r); err != nil {
		return err
	}
	in, err := read[struct{ Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	given := strings.ToLower(strings.Map(func(c rune) rune {
		if c == ' ' || c == '-' {
			return -1
		}
		return c
	}, in.Password))
	var h settings.Handover
	left := 0
	err = s.settings.Change(func(c *settings.Settings) error {
		for i := range c.Handovers {
			x := &c.Handovers[i]
			if x.Token != r.PathValue("token") {
				continue
			}
			if x.Tries >= handoverTries {
				return errHandover
			}
			if subtle.ConstantTimeCompare([]byte(given), []byte(x.Password)) == 1 {
				if x.Ticket == "" {
					x.Ticket = store.NewID()
				}
				h = *x
			} else {
				x.Tries++
			}
			left = handoverTries - x.Tries
			return nil
		}
		return errHandover
	})
	if err != nil {
		return err
	}
	if h.Ticket == "" {
		if left == 0 {
			return errHandover
		}
		return errWrong
	}
	test := address(s.cfg.AdminURL, r) + "/admin"
	return ok(w, map[string]any{"ticket": h.Ticket, "password": h.Password, "test": test})
}

// fetchHandover hands out the file, in the form the device wants.
func (s *Server) fetchHandover(w http.ResponseWriter, r *http.Request) error {
	h, d, err := s.handover(r)
	if err != nil {
		return err
	}
	if h.Ticket == "" || subtle.ConstantTimeCompare([]byte(h.Ticket), []byte(r.PathValue("ticket"))) != 1 {
		return errHandover
	}
	var body []byte
	kind, name := "application/x-pkcs12", "parcelyard.p12"
	switch form := r.PathValue("form"); {
	case form == "pem": // for the command line
		body, kind, name = []byte(h.Cert+h.Key), "application/x-pem-file", "parcelyard.pem"
	case form == "p12" || form == "profile":
		if body, err = devicecert.P12(h.Pair, h.Password); err != nil {
			return err
		}
		if form == "profile" {
			host := r.Host
			if s.cfg.AdminURL != nil {
				host = s.cfg.AdminURL.Host
			}
			body, kind, name = devicecert.Profile(body, d.Name, host), "application/x-apple-aspen-config", "parcelyard.mobileconfig"
		}
	default:
		return errNotFound
	}
	if r.Method == http.MethodGet {
		if err := s.settings.Change(func(c *settings.Settings) error {
			for i := range c.Handovers {
				if x := &c.Handovers[i]; x.Token == h.Token && x.Fetched == 0 {
					x.Fetched = time.Now().Unix()
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(body)
	return nil
}

// tidyHandovers forgets keys nobody came for.
func (s *Server) tidyHandovers() error {
	now := time.Now().Unix()
	old := func(h settings.Handover) bool {
		return now >= h.Until || h.Tries >= handoverTries || h.Fetched > 0 && now-h.Fetched > int64(fetchLife.Seconds())
	}
	if !slices.ContainsFunc(s.settings.Get().Handovers, old) {
		return nil
	}
	return s.settings.Change(func(c *settings.Settings) error {
		c.Handovers = slices.DeleteFunc(c.Handovers, old)
		return nil
	})
}
