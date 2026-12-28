// Package settings keeps what is chosen in the web interface, and the secrets that go with it. They are in a file of their
// own next to the database, so backups of the database hold no secrets. Environment variables win over it, see config.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// How others reach the server.
const (
	Home       = "home"       // not at all, only the own network
	Proxy      = "proxy"      // through a proxy of the owner, for example Caddy
	Cloudflare = "cloudflare" // through a tunnel that Parcelyard sets up
	Tailscale  = "tailscale"  // through Tailscale Funnel, without a domain
)

// How the owner reaches the administration from outside. Signing in comes on top.
const (
	Devices = "devices" // only approved devices, by a client certificate
	Inside  = "inside"  // not from outside at all
	Nothing = "nothing" // no second lock
)

// Who may open shares.
const (
	Link     = "link"     // whoever has the link
	Password = "password" // link and password
	Private  = "private"  // only who gets to the administration as well
	Off      = "off"      // nobody
)

// What happens when there is a newer version.
const (
	UpdatesAsk  = "ask"  // look once an hour and tell the owner
	UpdatesAuto = "auto" // install it as well
	UpdatesOff  = "off"  // do not even look
)

type Settings struct {
	Done       bool       `json:"done"` // the assistant is through
	Way        string     `json:"way"`
	ShareHost  string     `json:"shareHost"` // names without scheme
	AdminHost  string     `json:"adminHost"`
	Guard      string     `json:"guard"`
	HomeClosed bool       `json:"homeClosed"` // no administration at the door for home either
	Sharing    string     `json:"sharing"`
	NoRequests bool       `json:"noRequests"` // nobody may send files in
	ReserveGB  float64    `json:"reserveGB"`  // 0: the default
	UploadDays float64    `json:"uploadDays"`
	Updates    string     `json:"updates,omitempty"` // empty: ask
	R2         *R2        `json:"r2,omitempty"`
	Proxy      ProxyData  `json:"proxy"`
	Cloudflare *CloudData `json:"cloudflare,omitempty"`
	CA         *Pair      `json:"ca,omitempty"`    // issues certificates for devices behind an own proxy
	Stock      []Issued   `json:"stock,omitempty"` // certificates from Cloudflare that no device has yet
	Handovers  []Handover `json:"handovers,omitempty"`
}

type R2 struct {
	Endpoint, Bucket, KeyID, Secret string
	MaxGB, MinMB                    float64
}

type ProxyData struct {
	Kind   string `json:"kind"`   // caddy, nginx or traefik, only to show the right template again
	Secret string `json:"secret"` // what the proxy sends along, so nobody can go around it
}

// CloudData is what exists at Cloudflare because of us.
type CloudData struct {
	Account     string `json:"account"`
	Zone        string `json:"zone"`
	ZoneName    string `json:"zoneName"`
	TunnelToken string `json:"tunnelToken"`
	Made        []Made `json:"made"` // in the order it was made
}

// Made is one thing at Cloudflare. What is written down here can be removed again, and nothing else ever is.
type Made struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	In   string `json:"in,omitempty"`   // the rule set of a rule
	Note string `json:"note,omitempty"` // a name for people, or an earlier value
}

// Pair is a certificate with its key, both PEM.
type Pair struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

type Issued struct {
	Pair
	ID string `json:"id"` // at Cloudflare
}

// Handover is a certificate on its way to a device. It is dropped as soon as the device has shown it.
type Handover struct {
	Device   string `json:"device"`
	Token    string `json:"token"`
	Password string `json:"password"`
	Pair
	Until   int64  `json:"until"`
	Tries   int    `json:"tries"`
	Ticket  string `json:"ticket,omitempty"`
	Fetched int64  `json:"fetched,omitempty"` // when it was downloaded first
}

func Default() Settings {
	return Settings{Way: Home, Guard: Devices, Sharing: Link}
}

const file = "settings.json"

// File guards the settings on the disk. Every change is written at once and completely, or not at all.
type File struct {
	mu   sync.Mutex
	path string
	now  Settings
}

func Open(dir string) (*File, error) {
	f := &File{path: filepath.Join(dir, file), now: Default()}
	raw, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &f.now); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", f.path, err)
	}
	return f, f.now.check()
}

// Get returns a copy that may be kept.
func (f *File) Get() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now.clone()
}

// Change works on a copy. An error from change leaves everything as it was.
func (f *File) Change(change func(*Settings) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	// The command line may have changed the file in the meantime, see "parcelyard open-home".
	if raw, err := os.ReadFile(f.path); err == nil {
		var now Settings
		if err := json.Unmarshal(raw, &now); err != nil {
			return fmt.Errorf("%s is damaged: %w", f.path, err)
		}
		f.now = now
	}
	next := f.now.clone()
	if err := change(&next); err != nil {
		return err
	}
	if err := next.check(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".settings-") // has the mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(raw, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return err
	}
	f.now = next
	return nil
}

func (s Settings) clone() Settings {
	raw, _ := json.Marshal(s)
	var c Settings
	json.Unmarshal(raw, &c)
	return c
}

// ErrMix is a combination that makes no sense or would leave something open that should not be.
var ErrMix = errors.New("these choices do not go together")

func one(v string, of ...string) bool {
	for _, x := range of {
		if v == x {
			return true
		}
	}
	return false
}

func (s Settings) check() error {
	switch {
	case !one(s.Way, Home, Proxy, Cloudflare, Tailscale), !one(s.Guard, Devices, Inside, Nothing), !one(s.Sharing, Link, Password, Private, Off):
		return ErrMix
	case s.ReserveGB < 0 || s.UploadDays < 0, !one(s.Updates, "", UpdatesAsk, UpdatesAuto, UpdatesOff):
		return ErrMix
	case s.Way == Home:
		if s.HomeClosed {
			return ErrMix // no way in would be left
		}
		return nil
	case s.Way == Tailscale:
		return nil // the network of the owner is the second lock
	case s.ShareHost == "":
		return ErrMix
	case s.Guard == Devices:
		// Browsers are asked for a certificate per name. With only one name they would be asked on the page that is to
		// bring the certificate, and remember a wrong one.
		if s.AdminHost == "" || s.AdminHost == s.ShareHost {
			return ErrMix
		}
	case s.Guard == Inside:
		if s.HomeClosed || s.Sharing == Private {
			return ErrMix
		}
	case s.Guard == Nothing:
		if s.Sharing == Private {
			return ErrMix // private is what the second lock protects
		}
	}
	return nil
}
