package cloudflare

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

// Stock is how many certificates are made ahead. Afterwards there is no token any more to ask for another one.
const Stock = 10

// Journal is told of everything the moment it exists, so it can be removed even after a crash.
type Journal struct {
	Made   func(settings.Made) error
	Issued func(settings.Issued) error
	Step   func(what string, n, of int) // rules, names, certificates, http3, tunnel, dns
}

// Apply makes everything. The lock comes first and the address last, so the administration is never open in between.
// It returns the token for the tunnel.
func (c *Client) Apply(ctx context.Context, p Plan, j Journal) (tunnelToken string, err error) {
	z := "/zones/" + p.Zone.ID
	if p.Devices {
		j.Step("rules", 0, 2)
		verified := "cf.tls_client_auth.cert_verified and not cf.tls_client_auth.cert_revoked"
		if err := c.addRule(ctx, p.Zone.ID, wafPhase, map[string]any{
			"action": "block", "description": "Parcelyard: only approved devices", "enabled": true,
			"expression": fmt.Sprintf(`(http.host eq "%s" and not (%s))`, p.AdminHost, verified),
		}, j); err != nil {
			return "", err
		}
		j.Step("rules", 1, 2)
		// Set for everybody, also empty: whatever a visitor sends along under this name is gone.
		if err := c.addRule(ctx, p.Zone.ID, headerPhase, map[string]any{
			"action": "rewrite", "description": "Parcelyard: which device", "enabled": true,
			"expression": fmt.Sprintf(`(http.host in {%s})`, quoted(p.hosts())),
			"action_parameters": map[string]any{"headers": map[string]any{
				"X-Parcelyard-Device": map[string]string{"operation": "set", "expression": "cf.tls_client_auth.cert_fingerprint_sha256"},
			}},
		}, j); err != nil {
			return "", err
		}
		j.Step("names", 0, 1)
		// This list can only be written as a whole, so what is there already goes along.
		names, err := c.certNames(ctx, p.Zone.ID)
		if err != nil {
			return "", err
		}
		if !slices.Contains(names, p.AdminHost) {
			if err := c.call(ctx, "PUT", z+"/certificate_authorities/hostname_associations", map[string]any{"hostnames": append(names, p.AdminHost)}, nil); err != nil {
				return "", err
			}
			if err := j.Made(settings.Made{Kind: "name", ID: p.AdminHost, Note: p.AdminHost}); err != nil {
				return "", err
			}
		}
		if err := c.Refill(ctx, p.Zone.ID, Stock, j); err != nil {
			return "", err
		}
		if p.HTTP3Off {
			j.Step("http3", 0, 1)
			var before struct{ Value string }
			if err := c.call(ctx, "GET", z+"/settings/http3", nil, &before); err != nil {
				return "", err
			}
			if before.Value == "on" {
				if err := c.call(ctx, "PATCH", z+"/settings/http3", map[string]string{"value": "off"}, nil); err != nil {
					return "", err
				}
				if err := j.Made(settings.Made{Kind: "http3", ID: "http3", Note: "on"}); err != nil {
					return "", err
				}
			}
		}
	}

	j.Step("tunnel", 0, 1)
	account := "/accounts/" + p.Zone.Account.ID + "/cfd_tunnel"
	var tunnel struct{ ID, Token string }
	name := "parcelyard-" + strings.ReplaceAll(p.ShareHost, ".", "-")
	err = c.call(ctx, "POST", account, map[string]string{"name": name, "config_src": "cloudflare"}, &tunnel)
	var e *Error
	if errors.As(err, &e) && e.Code == 1013 { // the name is taken, for example by an earlier attempt
		err = c.call(ctx, "POST", account, map[string]string{"name": name + time.Now().Format("-20060102-150405"), "config_src": "cloudflare"}, &tunnel)
	}
	if err != nil {
		return "", err
	}
	if err := j.Made(settings.Made{Kind: "tunnel", ID: tunnel.ID, Note: name}); err != nil {
		return "", err
	}
	if tunnel.Token == "" {
		if err := c.call(ctx, "GET", account+"/"+esc(tunnel.ID)+"/token", nil, &tunnel.Token); err != nil {
			return "", err
		}
	}
	ingress := []map[string]string{}
	for _, h := range p.hosts() {
		ingress = append(ingress, map[string]string{"hostname": h, "service": p.Service})
	}
	ingress = append(ingress, map[string]string{"service": "http_status:404"})
	if err := c.call(ctx, "PUT", account+"/"+esc(tunnel.ID)+"/configurations", map[string]any{"config": map[string]any{"ingress": ingress}}, nil); err != nil {
		return "", err
	}

	for i, h := range p.hosts() {
		j.Step("dns", i, len(p.hosts()))
		var record struct{ ID string }
		if err := c.call(ctx, "POST", z+"/dns_records", map[string]any{
			"type": "CNAME", "name": h, "content": tunnel.ID + ".cfargotunnel.com", "proxied": true, "ttl": 1, "comment": "Parcelyard",
		}, &record); err != nil {
			return "", err
		}
		if err := j.Made(settings.Made{Kind: "dns", ID: record.ID, Note: h}); err != nil {
			return "", err
		}
	}
	return tunnel.Token, nil
}

// Refill makes more certificates for later devices. The keys never leave this server.
func (c *Client) Refill(ctx context.Context, zone string, count int, j Journal) error {
	for i := range count {
		j.Step("certificates", i, count)
		csr, key, err := devicecert.Request(fmt.Sprintf("%s-%02d", time.Now().Format("060102"), i+1))
		if err != nil {
			return err
		}
		var made struct{ ID, Certificate string }
		if err := c.call(ctx, "POST", "/zones/"+zone+"/client_certificates", map[string]any{"csr": csr, "validity_days": devicecert.Days}, &made); err != nil {
			return err
		}
		if err := j.Made(settings.Made{Kind: "certificate", ID: made.ID}); err != nil {
			return err
		}
		if _, err := devicecert.Print(made.Certificate); err != nil {
			return err
		}
		if err := j.Issued(settings.Issued{Pair: settings.Pair{Cert: made.Certificate, Key: key}, ID: made.ID}); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) certNames(ctx context.Context, zone string) ([]string, error) {
	var now struct{ Hostnames []string }
	err := c.call(ctx, "GET", "/zones/"+zone+"/certificate_authorities/hostname_associations", nil, &now)
	return now.Hostnames, err
}

// addRule adds one rule behind those that are there. Writing the whole set would delete the rules of others.
func (c *Client) addRule(ctx context.Context, zone, phase string, rule map[string]any, j Journal) error {
	ref := "parcelyard_" + fmt.Sprint(time.Now().UnixNano())
	rule["ref"] = ref
	set, err := c.entry(ctx, zone, phase)
	if err != nil {
		return err
	}
	after := &ruleSet{}
	if set == nil {
		err = c.call(ctx, "POST", "/zones/"+zone+"/rulesets", map[string]any{"name": "Parcelyard", "kind": "zone", "phase": phase, "rules": []any{rule}}, after)
	} else {
		err = c.call(ctx, "POST", "/zones/"+zone+"/rulesets/"+esc(set.ID)+"/rules", rule, after)
	}
	if err != nil {
		return err
	}
	if set == nil {
		if err := j.Made(settings.Made{Kind: "ruleset", ID: after.ID}); err != nil {
			return err
		}
	}
	for _, r := range after.Rules {
		if r.Ref == ref {
			return j.Made(settings.Made{Kind: "rule", ID: r.ID, In: after.ID, Note: fmt.Sprint(rule["description"])})
		}
	}
	return errors.New("Cloudflare did not name the new rule")
}

// Lacks names the permissions the token does not have but needs to take back d. It only reads.
func (c *Client) Lacks(ctx context.Context, d settings.CloudData) ([]string, error) {
	z := "/zones/" + d.Zone
	has := func(kinds ...string) bool {
		return slices.ContainsFunc(d.Made, func(m settings.Made) bool { return slices.Contains(kinds, m.Kind) })
	}
	var out []string
	for _, x := range []struct {
		right, path string
		needed      bool
	}{
		{"Account, Cloudflare Tunnel, Edit", "/accounts/" + d.Account + "/cfd_tunnel?per_page=1", has("tunnel")},
		{"Zone, DNS, Edit", z + "/dns_records?per_page=5", has("dns")},
		{"Zone, SSL and Certificates, Edit", z + "/certificate_authorities/hostname_associations", has("certificate", "name")},
		{"Zone, Zone WAF, Edit", z + "/rulesets/phases/" + wafPhase + "/entrypoint", has("rule")},
		{"Zone, Transform Rules, Edit", z + "/rulesets/phases/" + headerPhase + "/entrypoint", has("rule")},
		{"Zone, Zone Settings, Edit", z + "/settings/http3", has("http3")},
	} {
		if !x.needed {
			continue
		}
		if err := c.call(ctx, "GET", x.path, nil, nil); denied(err) {
			out = append(out, x.right)
		} else if err != nil && !missing(err) {
			return nil, err
		}
	}
	return out, nil
}

// Remove takes back what was made, the address first and the lock last. What is already gone counts as removed. It
// returns what is left when something goes wrong.
func (c *Client) Remove(ctx context.Context, d settings.CloudData, gone func(settings.Made) error, step func(n, of int)) error {
	z := "/zones/" + d.Zone
	order := []string{"dns", "tunnel", "certificate", "http3", "name", "rule", "ruleset"}
	list := slices.Clone(d.Made)
	slices.SortStableFunc(list, func(a, b settings.Made) int { return slices.Index(order, a.Kind) - slices.Index(order, b.Kind) })
	var problems []error
	for i, m := range list {
		step(i, len(list))
		var err error
		switch m.Kind {
		case "dns":
			err = c.call(ctx, "DELETE", z+"/dns_records/"+esc(m.ID), nil, nil)
		case "tunnel":
			at := "/accounts/" + d.Account + "/cfd_tunnel/" + esc(m.ID)
			if err = c.call(ctx, "DELETE", at+"/connections", nil, nil); err == nil || missing(err) {
				err = c.call(ctx, "DELETE", at, nil, nil)
			}
		case "certificate":
			err = c.call(ctx, "DELETE", z+"/client_certificates/"+esc(m.ID), nil, nil)
			var e *Error
			if errors.As(err, &e) && e.Status == 400 { // revoked before
				err = nil
			}
		case "http3":
			err = c.call(ctx, "PATCH", z+"/settings/http3", map[string]string{"value": m.Note}, nil)
		case "name":
			var names []string
			if names, err = c.certNames(ctx, d.Zone); err == nil && slices.Contains(names, m.ID) {
				left := slices.DeleteFunc(names, func(n string) bool { return n == m.ID })
				err = c.call(ctx, "PUT", z+"/certificate_authorities/hostname_associations", map[string]any{"hostnames": append([]string{}, left...)}, nil)
			}
		case "rule":
			err = c.call(ctx, "DELETE", z+"/rulesets/"+esc(m.In)+"/rules/"+esc(m.ID), nil, nil)
		case "ruleset":
			// Only if nobody else has put a rule into it in the meantime.
			set := &ruleSet{}
			if err = c.call(ctx, "GET", z+"/rulesets/"+esc(m.ID), nil, set); err == nil && len(set.Rules) == 0 {
				err = c.call(ctx, "DELETE", z+"/rulesets/"+esc(m.ID), nil, nil)
			}
		}
		if err != nil && !missing(err) {
			// The rest can still go. What is left stays written down.
			problems = append(problems, fmt.Errorf("%s: %w", m.Kind, err))
			continue
		}
		if err := gone(m); err != nil {
			return err
		}
	}
	return errors.Join(problems...)
}
