// Package fake stands in for Cloudflare in tests.
package fake

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const wafPhase = "http_request_firewall_custom"

// Account is a stand-in for Cloudflare. It behaves the way the real one did when all of this was tried by hand.
type Account struct {
	sync.Mutex
	n         int
	DNS       map[string]string // id to name
	Tunnels   map[string]string
	Connected bool
	Names     []string
	Rules     map[string][]map[string]any // by phase
	Sets      map[string]string           // phase to id
	Certs     map[string]bool
	HTTP3     string
	FailOn    string   // method and part of the path that answers with an error
	Forbid    []string // parts of paths the token may not use
	Log       []string
	key       *ecdsa.PrivateKey
}

// New makes one that already holds a few things of somebody else. Its token is "good", its domain example.org.
func New() *Account {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return &Account{DNS: map[string]string{"d0": "www.example.org"}, Tunnels: map[string]string{"t0": "other"}, Names: []string{"other.example.org"},
		Rules: map[string][]map[string]any{wafPhase: {{"id": "r0", "description": "of somebody else"}}}, Sets: map[string]string{wafPhase: "s0"}, Certs: map[string]bool{}, HTTP3: "on", key: key}
}

func (a *Account) id(kind string) string { a.n++; return fmt.Sprintf("%s%d", kind, a.n) }

func (a *Account) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.Lock()
	defer a.Unlock()
	line := r.Method + " " + r.URL.Path
	if r.Method != "GET" {
		a.Log = append(a.Log, line)
	}
	no := func(status, code int, text string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []any{map[string]any{"code": code, "message": text}}})
	}
	yes := func(v any) { json.NewEncoder(w).Encode(map[string]any{"success": true, "result": v}) }
	if r.Header.Get("Authorization") != "Bearer good" {
		no(403, 9109, "Invalid access token")
		return
	}
	for _, f := range a.Forbid {
		if strings.Contains(r.URL.Path, f) {
			no(403, 10000, "Authentication error")
			return
		}
	}
	if m, part, _ := strings.Cut(a.FailOn, " "); part != "" && r.Method == m && strings.Contains(r.URL.Path, part) {
		no(500, 1, "broken")
		return
	}
	var in map[string]any
	json.NewDecoder(r.Body).Decode(&in)
	part := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := part[len(part)-1]
	phaseOf := func(id string) string {
		for p, s := range a.Sets {
			if s == id {
				return p
			}
		}
		return ""
	}
	set := func(phase string) map[string]any { return map[string]any{"id": a.Sets[phase], "rules": a.Rules[phase]} }
	switch {
	case line == "GET /zones":
		yes([]any{map[string]any{"id": "z", "name": "example.org", "account": map[string]any{"id": "acc", "name": "me"}}})
	case line == "GET /zones/z/dns_records":
		out := []any{}
		for _, n := range a.DNS {
			out = append(out, map[string]any{"name": n})
		}
		yes(out)
	case line == "POST /zones/z/dns_records":
		id := a.id("d")
		a.DNS[id] = in["name"].(string)
		yes(map[string]any{"id": id})
	case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/zones/z/dns_records/"):
		if _, there := a.DNS[last]; !there {
			no(404, 81044, "Record does not exist.")
			return
		}
		delete(a.DNS, last)
		yes(nil)
	case line == "GET /accounts/acc/cfd_tunnel":
		yes([]any{})
	case line == "POST /accounts/acc/cfd_tunnel":
		for _, n := range a.Tunnels {
			if n == in["name"] {
				no(409, 1013, "You already have a tunnel with this name.")
				return
			}
		}
		id := a.id("t")
		a.Tunnels[id], a.Connected = in["name"].(string), true
		yes(map[string]any{"id": id, "token": "tunnel-token"})
	case strings.HasSuffix(r.URL.Path, "/configurations"):
		yes(nil)
	case r.Method == "DELETE" && last == "connections":
		a.Connected = false
		yes(nil)
	case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/accounts/acc/cfd_tunnel/"):
		if a.Connected {
			no(400, 1022, "Cannot delete tunnel because it has active connections")
			return
		}
		delete(a.Tunnels, last)
		yes(nil)
	case strings.HasSuffix(r.URL.Path, "/entrypoint"):
		phase := part[len(part)-2]
		if a.Sets[phase] == "" {
			no(404, 10003, "could not find entrypoint ruleset")
			return
		}
		yes(set(phase))
	case line == "POST /zones/z/rulesets":
		phase := in["phase"].(string)
		if a.Sets[phase] != "" {
			no(400, 1, "exists")
			return
		}
		rule := in["rules"].([]any)[0].(map[string]any)
		rule["id"] = a.id("r")
		a.Sets[phase], a.Rules[phase] = a.id("s"), []map[string]any{rule}
		yes(set(phase))
	case r.Method == "POST" && last == "rules":
		phase := phaseOf(part[3])
		in["id"] = a.id("r")
		a.Rules[phase] = append(a.Rules[phase], in)
		yes(set(phase))
	case r.Method == "DELETE" && len(part) == 6 && part[4] == "rules":
		phase := phaseOf(part[3])
		a.Rules[phase] = slices.DeleteFunc(a.Rules[phase], func(x map[string]any) bool { return x["id"] == last })
		yes(nil)
	case r.Method == "GET" && part[2] == "rulesets":
		yes(set(phaseOf(last)))
	case r.Method == "DELETE" && part[2] == "rulesets":
		phase := phaseOf(last)
		delete(a.Sets, phase)
		delete(a.Rules, phase)
		w.WriteHeader(204)
	case r.Method == "GET" && last == "hostname_associations":
		yes(map[string]any{"hostnames": a.Names})
	case r.Method == "PUT" && last == "hostname_associations":
		a.Names = nil
		for _, n := range in["hostnames"].([]any) {
			a.Names = append(a.Names, n.(string))
		}
		yes(nil)
	case line == "POST /zones/z/client_certificates":
		b, _ := pem.Decode([]byte(in["csr"].(string)))
		csr, err := x509.ParseCertificateRequest(b.Bytes)
		if err != nil {
			no(400, 1, err.Error())
			return
		}
		t := &x509.Certificate{SerialNumber: big.NewInt(int64(a.n)), Subject: pkix.Name{CommonName: csr.Subject.CommonName}, NotAfter: time.Now().Add(time.Hour)}
		der, _ := x509.CreateCertificate(rand.Reader, t, t, csr.PublicKey, a.key)
		id := a.id("c")
		a.Certs[id] = true
		yes(map[string]any{"id": id, "certificate": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))})
	case r.Method == "DELETE" && strings.Contains(r.URL.Path, "/client_certificates/"):
		if !a.Certs[last] {
			no(400, 1, "already revoked")
			return
		}
		delete(a.Certs, last)
		yes(nil)
	case line == "GET /zones/z/settings/http3":
		yes(map[string]any{"value": a.HTTP3})
	case line == "PATCH /zones/z/settings/http3":
		a.HTTP3 = in["value"].(string)
		yes(nil)
	default:
		no(400, 0, "unexpected: "+line)
	}
}

// State is everything there is, to compare.
func (a *Account) State() any {
	a.Lock()
	defer a.Unlock()
	raw, _ := json.Marshal([]any{a.DNS, a.Tunnels, a.Names, a.Rules, a.Sets, a.Certs, a.HTTP3})
	return string(raw)
}
