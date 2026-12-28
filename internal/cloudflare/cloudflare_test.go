package cloudflare

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/cloudflare/fake"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

func setup(t *testing.T) (*fake.Account, *Client, Plan, *settings.CloudData, *[]settings.Issued, Journal) {
	a := fake.New()
	ts := httptest.NewServer(a)
	t.Cleanup(ts.Close)
	c := &Client{Token: "good", Base: ts.URL}
	zones, err := c.Zones(context.Background())
	if err != nil || len(zones) != 1 {
		t.Fatal(zones, err)
	}
	p := Plan{Zone: zones[0], ShareHost: "files.example.org", AdminHost: "files-admin.example.org", Devices: true, HTTP3Off: true, Service: "http://127.0.0.1:8082"}
	d := &settings.CloudData{Account: "acc", Zone: "z"}
	stock := &[]settings.Issued{}
	return a, c, p, d, stock, Journal{
		Made:   func(m settings.Made) error { d.Made = append(d.Made, m); return nil },
		Issued: func(i settings.Issued) error { *stock = append(*stock, i); return nil },
		Step:   func(string, int, int) {},
	}
}

func forget(d *settings.CloudData) func(settings.Made) error {
	return func(m settings.Made) error {
		d.Made = slices.DeleteFunc(d.Made, func(x settings.Made) bool { return x == m })
		return nil
	}
}

func TestSetUpAndRemove(t *testing.T) {
	a, c, p, d, stock, j := setup(t)
	before := a.State()
	look, err := c.Look(context.Background(), p)
	if err != nil || len(look.Missing)+len(look.Taken) != 0 || !look.HTTP3 || look.Others != 1 || look.Full {
		t.Fatalf("%+v %v", look, err)
	}
	if a.State() != before {
		t.Fatal("Looking has changed something")
	}
	token, err := c.Apply(context.Background(), p, j)
	if err != nil || token != "tunnel-token" || len(*stock) != Stock || a.HTTP3 != "off" {
		t.Fatalf("%q %v %d %s", token, err, len(*stock), a.HTTP3)
	}
	if !reflect.DeepEqual(a.Names, []string{"other.example.org", p.AdminHost}) || a.Rules[wafPhase][0]["id"] != "r0" {
		t.Errorf("What belongs to others has changed: %v %v", a.Names, a.Rules)
	}
	rule := a.Rules[wafPhase][1]["expression"].(string)
	for _, part := range []string{`http.host eq "files-admin.example.org"`, "cert_verified", "not cf.tls_client_auth.cert_revoked"} {
		if !strings.Contains(rule, part) {
			t.Errorf("%s is missing in %s", part, rule)
		}
	}
	// The lock has to be there before the address.
	at := func(part string) int {
		return slices.IndexFunc(a.Log, func(l string) bool { return strings.Contains(l, part) })
	}
	if !(at("rulesets/s0/rules") < at("hostname_associations") && at("hostname_associations") < at("cfd_tunnel") && at("cfd_tunnel") < at("dns_records")) {
		t.Errorf("order: %v", a.Log)
	}
	if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err != nil {
		t.Fatal(err)
	}
	if a.State() != before || len(d.Made) != 0 {
		t.Errorf("before %s\nafter  %s\nleft %v", before, a.State(), d.Made)
	}
}

func TestWhateverFailsIsTakenBack(t *testing.T) {
	for _, fail := range []string{"POST /rulesets/s0/rules", "POST /rulesets", "PUT hostname_associations", "POST client_certificates", "PATCH http3", "POST cfd_tunnel", "PUT configurations", "POST dns_records"} {
		a, c, p, d, _, j := setup(t)
		before := a.State()
		a.FailOn = fail
		if _, err := c.Apply(context.Background(), p, j); err == nil {
			t.Fatalf("%s should have failed", fail)
		}
		a.Lock()
		a.FailOn = ""
		a.Unlock()
		if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err != nil {
			t.Errorf("%s: %v", fail, err)
		}
		if a.State() != before {
			t.Errorf("%s\nbefore %s\nafter  %s", fail, before, a.State())
		}
	}
}

func TestRemovingGoesOnAfterAProblem(t *testing.T) {
	a, c, p, d, _, j := setup(t)
	before := a.State()
	if _, err := c.Apply(context.Background(), p, j); err != nil {
		t.Fatal(err)
	}
	a.FailOn = "DELETE dns_records"
	if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err == nil || len(d.Made) != 2 {
		t.Fatalf("%v %v", err, d.Made)
	}
	a.FailOn = ""
	// Somebody has already deleted one of them by hand.
	delete(a.DNS, d.Made[0].ID)
	if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err != nil || a.State() != before {
		t.Errorf("%v\nbefore %s\nafter  %s", err, before, a.State())
	}
}

// The tunnel may not be deleted: everything else still goes, and only the tunnel stays written down.
func TestRemovingGoesOnWithoutARight(t *testing.T) {
	a, c, p, d, _, j := setup(t)
	if _, err := c.Apply(context.Background(), p, j); err != nil {
		t.Fatal(err)
	}
	a.Forbid = []string{"cfd_tunnel"}
	if lacks, err := c.Lacks(context.Background(), *d); err != nil || len(lacks) != 1 {
		t.Error(lacks, err)
	}
	if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err == nil || len(d.Made) != 1 || d.Made[0].Kind != "tunnel" {
		t.Errorf("%v %v", err, d.Made)
	}
	a.Forbid = nil
	if err := c.Remove(context.Background(), *d, forget(d), func(int, int) {}); err != nil || len(d.Made) != 0 {
		t.Errorf("%v %v", err, d.Made)
	}
}

func TestTokenLink(t *testing.T) {
	for devices, want := range map[bool]int{true: 7, false: 3} {
		u, err := url.Parse(TokenLink(devices))
		if err != nil || u.Host != "dash.cloudflare.com" || u.Query().Get("to") != "/:account/api-tokens" {
			t.Fatal(u, err)
		}
		var keys []struct{ Key, Type string }
		if err := json.Unmarshal([]byte(u.Query().Get("permissionGroupKeys")), &keys); err != nil || len(keys) != want {
			t.Errorf("%v %v", keys, err)
		}
	}
	// Whatever is reported as missing has to be in the list people compare with.
	src, err := os.ReadFile("client.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`"((?:Account|Zone), [^"]+, (?:Edit|Read))"`).FindAllStringSubmatch(string(src), -1) {
		if !slices.ContainsFunc(Rights, func(r Right) bool { return r.Name == m[1] }) {
			t.Error(m[1])
		}
	}
}

func TestLookNamesWhatStandsInTheWay(t *testing.T) {
	a, c, p, _, _, _ := setup(t)
	a.DNS["d9"] = p.ShareHost
	a.Rules[wafPhase] = make([]map[string]any, rulesFree)
	a.Forbid = []string{"cfd_tunnel", "client_certificates", "hostname_associations", "http_request_late_transform"}
	look, err := c.Look(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !look.Full || !reflect.DeepEqual(look.Taken, []string{p.ShareHost}) || len(look.Missing) != 3 {
		t.Errorf("%+v", look)
	}
	c.Token = "bad"
	if _, err := c.Zones(context.Background()); !errors.Is(err, ErrToken) {
		t.Error(err)
	}
}
