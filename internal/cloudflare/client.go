// Package cloudflare sets up the way through a Cloudflare Tunnel, with a token that is used and forgotten.
//
// Whatever it makes is written down at once with its identifier. Only that is ever removed again. Entries and rules of
// others are never changed, with one exception that needs a yes: HTTP/3 for the whole domain.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const api = "https://api.cloudflare.com/client/v4"

type Client struct {
	Token string
	Base  string // for tests
	HTTP  *http.Client
}

// Error is an answer that says no.
type Error struct {
	Status int
	Code   int
	Text   string
}

func (e *Error) Error() string {
	if e.Text == "" {
		return fmt.Sprintf("Cloudflare answers with %d", e.Status)
	}
	return "Cloudflare: " + e.Text
}

func denied(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == 401 || e.Status == 403 || e.Status == 400 && (e.Code == 6003 || e.Code == 9109))
}

func missing(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == 404
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	base := c.Base
	if base == "" {
		base = api
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	var raw []byte
	if in != nil {
		var err error
		if raw, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for n := 0; ; n++ {
		req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("User-Agent", "parcelyard")
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			return errors.New("Cloudflare could not be reached") // the reason might quote the request
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return errors.New("the answer of Cloudflare broke off")
		}
		if res.StatusCode == http.StatusTooManyRequests && n < 5 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(n+1) * 2 * time.Second):
			}
			continue
		}
		var answer struct {
			Success bool
			Errors  []struct {
				Code    int
				Message string
			}
			Result json.RawMessage
		}
		json.Unmarshal(body, &answer)
		if res.StatusCode >= 300 || len(body) > 0 && !answer.Success {
			e := &Error{Status: res.StatusCode}
			var texts []string
			for _, x := range answer.Errors {
				e.Code = x.Code
				texts = append(texts, strings.TrimSpace(x.Message))
			}
			e.Text = strings.Join(texts, ", ")
			return e
		}
		if out == nil || len(answer.Result) == 0 {
			return nil
		}
		return json.Unmarshal(answer.Result, out)
	}
}

type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Plan struct {
		Kind string `json:"legacy_id"` // free, pro, business, enterprise
	} `json:"plan"`
	Account struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"account"`
}

// ErrToken: Cloudflare does not know the token, or it may not see any domain.
var ErrToken = errors.New("Cloudflare does not accept this token")

// Zones are the domains the token may work on.
func (c *Client) Zones(ctx context.Context) ([]Zone, error) {
	var zones []Zone
	if err := c.call(ctx, "GET", "/zones?status=active&per_page=50", nil, &zones); denied(err) {
		return nil, ErrToken
	} else if err != nil {
		return nil, err
	}
	return zones, nil
}

type Plan struct {
	Zone      Zone
	ShareHost string
	AdminHost string // empty if there is no administration from outside on a name of its own
	Devices   bool   // with client certificates
	HTTP3Off  bool   // the owner agreed to turn it off for the whole domain
	Service   string // where the tunnel leads
}

func (p Plan) hosts() []string {
	if p.AdminHost == "" || p.AdminHost == p.ShareHost {
		return []string{p.ShareHost}
	}
	return []string{p.ShareHost, p.AdminHost}
}

// Look is what is there before anything is changed.
type Look struct {
	Missing []string `json:"missing"` // rights the token does not have
	Taken   []string `json:"taken"`   // names that already exist
	HTTP3   bool     `json:"http3"`   // is on
	Others  int      `json:"others"`  // other DNS entries of the domain, which HTTP/3 concerns as well
	Full    bool     `json:"full"`    // no room for another rule
}

const rulesFree = 5 // custom rules per domain on the free plan

// Look only reads. It tells what stands in the way.
func (c *Client) Look(ctx context.Context, p Plan) (*Look, error) {
	l := &Look{Missing: []string{}, Taken: []string{}}
	need := func(right string, err error) error {
		if denied(err) {
			l.Missing = append(l.Missing, right)
			return nil
		}
		return err
	}
	z := "/zones/" + p.Zone.ID
	var records []struct{ Name string }
	if err := need("Zone, DNS, Edit", c.call(ctx, "GET", z+"/dns_records?per_page=500", nil, &records)); err != nil {
		return nil, err
	}
	for _, r := range records {
		mine := false
		for _, h := range p.hosts() {
			if strings.EqualFold(r.Name, h) {
				l.Taken, mine = append(l.Taken, h), true
			}
		}
		if !mine {
			l.Others++
		}
	}
	if err := need("Account, Cloudflare Tunnel, Edit", c.call(ctx, "GET", "/accounts/"+p.Zone.Account.ID+"/cfd_tunnel?per_page=1", nil, nil)); err != nil {
		return nil, err
	}
	if !p.Devices {
		return l, nil
	}
	for _, x := range []struct{ right, phase string }{{"Zone, Zone WAF, Edit", wafPhase}, {"Zone, Transform Rules, Edit", headerPhase}} {
		set, err := c.entry(ctx, p.Zone.ID, x.phase)
		if err := need(x.right, err); err != nil {
			return nil, err
		}
		if x.phase == wafPhase && set != nil && (p.Zone.Plan.Kind == "free" || p.Zone.Plan.Kind == "") && len(set.Rules) >= rulesFree {
			l.Full = true
		}
	}
	if err := need("Zone, SSL and Certificates, Edit", c.call(ctx, "GET", z+"/certificate_authorities/hostname_associations", nil, nil)); err != nil {
		return nil, err
	}
	var h3 struct{ Value string }
	if err := need("Zone, Zone Settings, Edit", c.call(ctx, "GET", z+"/settings/http3", nil, &h3)); err != nil {
		return nil, err
	}
	l.HTTP3 = h3.Value == "on"
	return l, nil
}

const (
	wafPhase    = "http_request_firewall_custom"
	headerPhase = "http_request_late_transform"
)

type ruleSet struct {
	ID    string
	Rules []struct{ ID, Ref string }
}

// entry returns the rules of a phase, or nil if there are none yet.
func (c *Client) entry(ctx context.Context, zone, phase string) (*ruleSet, error) {
	set := &ruleSet{}
	err := c.call(ctx, "GET", "/zones/"+zone+"/rulesets/phases/"+phase+"/entrypoint", nil, set)
	if missing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return set, nil
}

func quoted(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = `"` + n + `"`
	}
	return strings.Join(out, " ")
}

func esc(s string) string { return url.PathEscape(s) }
