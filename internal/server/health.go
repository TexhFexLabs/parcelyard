package server

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
)

// How the disks are doing. Parcelyard has no rights on devices. A script of the host (deploy/disks.sh) asks them and leaves
// a file, which is only read here. It is checked like everything else that comes from outside.

type diskHealth struct {
	Model       string   `json:"model"`
	Passed      *bool    `json:"passed"`      // the disk's own verdict
	Temperature *float64 `json:"temperature"` // °C
	Wear        *float64 `json:"wear"`        // percent of the life that is used up, may go beyond 100
	Written     *float64 `json:"written"`     // bytes since it was made
	Hours       *float64 `json:"hours"`
	Errors      *float64 `json:"errors"`      // data the disk could not read or write
	Reallocated *float64 `json:"reallocated"` // blocks replaced by spare ones
	State       string   `json:"state"`       // good, warn, bad
	Reasons     []string `json:"reasons"`
}

type healthView struct {
	State string `json:"state"` // off, missing, broken, old, ok
	At    int64  `json:"at"`
	disks map[string]diskHealth
}

const (
	healthMax = 64 << 10
	healthOld = 3 * time.Hour // the timer runs every hour
)

func (s *Server) readHealth() healthView {
	if s.cfg.HealthFile == "" {
		return healthView{State: "off"}
	}
	v, err := parseHealth(s.cfg.HealthFile, time.Now())
	if errors.Is(err, os.ErrNotExist) {
		return healthView{State: "missing"}
	}
	if err != nil {
		s.log.Warn("disk values not readable", "error", err)
		return healthView{State: "broken"}
	}
	return v
}

func parseHealth(path string, now time.Time) (healthView, error) {
	info, err := os.Stat(path)
	if err != nil {
		return healthView{}, err
	}
	if !info.Mode().IsRegular() {
		return healthView{}, errors.New("is not a file")
	}
	f, err := os.Open(path)
	if err != nil {
		return healthView{}, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, healthMax+1))
	if err != nil {
		return healthView{}, err
	}
	if len(raw) > healthMax {
		return healthView{}, errors.New("is too large")
	}
	var in struct {
		Version int
		Time    int64
		Disks   []struct {
			Name string
			diskHealth
		}
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return healthView{}, err
	}
	if in.Version != 1 || in.Time <= 0 || in.Time > now.Add(10*time.Minute).Unix() {
		return healthView{}, errors.New("has an unknown form")
	}
	v := healthView{State: "ok", At: in.Time, disks: map[string]diskHealth{}}
	if now.Sub(time.Unix(in.Time, 0)) > healthOld {
		v.State = "old"
	}
	for _, d := range in.Disks {
		v.disks[d.Name] = judge(d.diskHealth)
	}
	return v, nil
}

// judge drops values that cannot be and says what they mean.
func judge(d diskHealth) diskHealth {
	d.Model = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, d.Model))
	if r := []rune(d.Model); len(r) > 60 {
		d.Model = string(r[:60])
	}
	within := func(v **float64, low, high float64) {
		if *v != nil && !(**v >= low && **v <= high) {
			*v = nil
		}
	}
	within(&d.Temperature, -40, 150)
	within(&d.Wear, 0, 255)
	within(&d.Written, 0, 1e18)
	within(&d.Hours, 0, 1e6)
	within(&d.Errors, 0, 1e15)
	within(&d.Reallocated, 0, 1e15)

	d.State, d.Reasons = "good", []string{}
	say := func(yes bool, state, reason string) {
		if yes {
			d.Reasons = append(d.Reasons, reason)
			if d.State != "bad" {
				d.State = state
			}
		}
	}
	at := func(v *float64, limit float64) bool { return v != nil && *v >= limit }
	say(d.Passed != nil && !*d.Passed, "bad", "failing")
	say(at(d.Errors, 1), "bad", "errors")
	say(at(d.Wear, 100), "bad", "worn")
	say(at(d.Wear, 80) && !at(d.Wear, 100), "warn", "wear")
	say(at(d.Temperature, 70), "warn", "hot")
	say(at(d.Reallocated, 1), "warn", "reallocated")
	return d
}
