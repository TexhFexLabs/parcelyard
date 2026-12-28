// Package config reads the server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

type Config struct {
	Addr           string
	DataDir        string
	MainName       string   // name of the disk that holds DataDir
	Volumes        []Volume // further disks
	OutsideAddr    string   // where a proxy of the owner comes in
	Way            string   // see package settings, also for the next ones
	ShareURL       *url.URL // where links lead, nil: wherever the owner is right now
	AdminURL       *url.URL // the administration from outside, nil: there is none
	DeviceURL      *url.URL // where new devices fetch their certificate, for everybody
	Guard          string
	HomeClosed     bool
	Sharing        string
	NoRequests     bool
	ProxySecret    string
	Made           int // things at Cloudflare that exist because of us
	TunnelToken    string
	Updates        string        // ask, auto or off, as long as nothing else is chosen
	Fixed          []string      // settings that come from the environment, so the web interface cannot change them
	ReserveBytes   int64         // disk space that always stays free
	ChunkSize      int64         // size of one upload part
	UploadTTL      time.Duration // unfinished uploads are dropped after this
	R2             R2
	AccessTeam     string // https://<team>.cloudflareaccess.com
	AccessAudience string
	HealthFile     string // written by deploy/disks.sh on the host, empty: none
}

// Volume is another disk for files.
type Volume struct{ Name, Dir string }

type R2 struct {
	Endpoint  string
	Bucket    string
	KeyID     string
	Secret    string
	MaxBytes  int64 // storage ceiling, in decimal bytes as Cloudflare bills them
	MinBytes  int64 // smaller files are always served from here
	MaxReads  int64 // class B operations per month
	MaxWrites int64 // class A operations per month
}

func (r R2) Enabled() bool { return r.Bucket != "" }

// Load reads the environment and then what was chosen in the web interface. The environment wins.
func Load() (*Config, *settings.File, error) {
	c, err := load(os.Getenv)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err := settings.Open(c.DataDir)
	if err != nil {
		return nil, nil, err
	}
	c.Apply(f.Get())
	return c, f, nil
}

func (c *Config) fixed(name string) bool { return slices.Contains(c.Fixed, name) }

// Name is how this server is called, for confirming things.
func (c *Config) Name() string {
	if c.ShareURL != nil {
		return c.ShareURL.Host
	}
	return "parcelyard"
}

// Apply takes over the settings where the environment says nothing.
func (c *Config) Apply(s settings.Settings) {
	c.Way, c.Guard, c.HomeClosed, c.Sharing, c.NoRequests, c.ProxySecret = s.Way, s.Guard, s.HomeClosed, s.Sharing, s.NoRequests, s.Proxy.Secret
	c.ShareURL, c.AdminURL, c.DeviceURL, c.TunnelToken = nil, nil, nil, ""
	at := func(host string) *url.URL {
		if host == "" {
			return nil
		}
		return &url.URL{Scheme: "https", Host: host}
	}
	switch s.Way {
	case settings.Tailscale:
		c.ShareURL, c.AdminURL = at(s.ShareHost), at(s.ShareHost)
	case settings.Proxy, settings.Cloudflare:
		c.ShareURL = at(s.ShareHost)
		c.DeviceURL = c.ShareURL
		switch s.Guard {
		case settings.Devices:
			c.AdminURL = at(s.AdminHost)
		case settings.Nothing:
			if c.AdminURL = at(s.AdminHost); c.AdminURL == nil {
				c.AdminURL = c.ShareURL
			}
		}
		if s.Sharing == settings.Private {
			c.ShareURL = c.AdminURL
		}
		if s.Way == settings.Cloudflare && s.Cloudflare != nil {
			c.TunnelToken = s.Cloudflare.TunnelToken
		}
	}
	if s.Cloudflare != nil {
		c.Made = len(s.Cloudflare.Made)
	}
	if s.ReserveGB > 0 && !c.fixed("reserve") {
		c.ReserveBytes = int64(s.ReserveGB * 1e9)
	}
	if s.UploadDays > 0 && !c.fixed("uploadDays") {
		c.UploadTTL = time.Duration(s.UploadDays * 24 * float64(time.Hour))
	}
	if s.R2 != nil && !c.fixed("r2") {
		c.R2.Endpoint, c.R2.Bucket, c.R2.KeyID, c.R2.Secret = s.R2.Endpoint, s.R2.Bucket, s.R2.KeyID, s.R2.Secret
		if s.R2.MaxGB > 0 {
			c.R2.MaxBytes = int64(s.R2.MaxGB * 1e9)
		}
		if s.R2.MinMB > 0 {
			c.R2.MinBytes = int64(s.R2.MinMB * 1e6)
		}
	}
}

// CheckR2 tells whether the access to R2 can be right at all.
func CheckR2(r R2) error {
	u, err := url.Parse(r.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("the endpoint has to look like https://<account ID>.r2.cloudflarestorage.com")
	}
	if r.Bucket == "" || r.KeyID == "" || r.Secret == "" {
		return errors.New("bucket, access key and secret key belong together")
	}
	return nil
}

func load(env func(string) string) (*Config, error) {
	var errs []error
	str := func(key, def string) string {
		if v := strings.TrimSpace(env(key)); v != "" {
			return v
		}
		return def
	}
	num := func(key string, def, min, max float64) float64 {
		raw := str(key, "")
		if raw == "" {
			return def
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(v >= min && v <= max) {
			errs = append(errs, fmt.Errorf("%s: %q is not a number from %g to %g", key, raw, min, max))
			return def
		}
		return v
	}

	c := &Config{
		Addr:        str("PARCELYARD_ADDR", ":8080"),
		OutsideAddr: str("PARCELYARD_OUTSIDE_ADDR", ":8081"),
		Way:         settings.Home, Guard: settings.Devices, Sharing: settings.Link,
		DataDir:      str("PARCELYARD_DATA", "data"),
		ReserveBytes: int64(num("PARCELYARD_RESERVE_GB", 5, 0, 1e6) * 1e9),
		// Cloudflare refuses request bodies over 100 MB on the free plan.
		ChunkSize: int64(num("PARCELYARD_CHUNK_MB", 16, 1, 90)) << 20,
		UploadTTL: time.Duration(num("PARCELYARD_UPLOAD_DAYS", 7, 1, 365)*24) * time.Hour,
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		errs = append(errs, err)
	}
	c.DataDir = abs
	c.MainName = str("PARCELYARD_MAIN_NAME", "server")
	c.HealthFile = str("PARCELYARD_HEALTH", "")
	seen := map[string]bool{c.MainName: true, "r2": true}
	for _, raw := range strings.FieldsFunc(str("PARCELYARD_VOLUMES", ""), func(r rune) bool { return r == ',' || r == ' ' }) {
		name, dir, found := strings.Cut(raw, "=")
		if !found || name == "" || !filepath.IsAbs(dir) || seen[name] {
			errs = append(errs, fmt.Errorf("PARCELYARD_VOLUMES: %q, expected name=/path and every name only once", raw))
			continue
		}
		seen[name] = true
		c.Volumes = append(c.Volumes, Volume{name, filepath.Clean(dir)})
	}

	for name, key := range map[string]string{"reserve": "PARCELYARD_RESERVE_GB", "uploadDays": "PARCELYARD_UPLOAD_DAYS", "r2": "PARCELYARD_R2_BUCKET"} {
		if str(key, "") != "" {
			c.Fixed = append(c.Fixed, name)
		}
	}
	c.Updates = settings.UpdatesAsk
	if v := str("PARCELYARD_UPDATES", ""); v != "" {
		c.Updates = v
		c.Fixed = append(c.Fixed, "updates")
		if v != settings.UpdatesAsk && v != settings.UpdatesAuto && v != settings.UpdatesOff {
			errs = append(errs, errors.New("PARCELYARD_UPDATES: ask, auto or off"))
		}
	}
	slices.Sort(c.Fixed)

	c.R2 = R2{
		Endpoint:  str("PARCELYARD_R2_ENDPOINT", ""),
		Bucket:    str("PARCELYARD_R2_BUCKET", ""),
		KeyID:     str("PARCELYARD_R2_KEY_ID", ""),
		Secret:    str("PARCELYARD_R2_SECRET", ""),
		MaxBytes:  int64(num("PARCELYARD_R2_MAX_GB", 9, 0, 1e6) * 1e9),
		MinBytes:  int64(num("PARCELYARD_R2_MIN_MB", 50, 0, 1e6) * 1e6),
		MaxReads:  int64(num("PARCELYARD_R2_MAX_READS", 1e6, 0, 1e12)),
		MaxWrites: int64(num("PARCELYARD_R2_MAX_WRITES", 1e5, 0, 1e12)),
	}
	if c.R2.Enabled() {
		if err := CheckR2(c.R2); err != nil {
			errs = append(errs, fmt.Errorf("PARCELYARD_R2_...: %w", err))
		}
	}

	team := strings.TrimRight(str("PARCELYARD_ACCESS_TEAM", ""), "/")
	if team != "" && !strings.Contains(team, "://") {
		if !strings.Contains(team, ".") {
			team += ".cloudflareaccess.com"
		}
		team = "https://" + team
	}
	c.AccessTeam, c.AccessAudience = team, str("PARCELYARD_ACCESS_AUD", "")
	if (c.AccessTeam == "") != (c.AccessAudience == "") {
		errs = append(errs, errors.New("PARCELYARD_ACCESS_TEAM and PARCELYARD_ACCESS_AUD belong together: set both or leave both empty"))
	}
	return c, errors.Join(errs...)
}
