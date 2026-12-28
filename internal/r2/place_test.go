package r2

import (
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

func TestPlaces(t *testing.T) {
	const min, max = 50, 1000
	offer := func(change func(*store.Offer)) []store.Offer {
		o := store.Offer{FileID: "f", ShareID: "s", Size: 100, Current: true}
		change(&o)
		return []store.Offer{o}
	}
	for name, c := range map[string]struct {
		offers           []store.Offer
		fallback         string
		state, effective string
		reason           string
	}{
		"rule, large and open":           {offer(func(o *store.Offer) {}), "auto", "waiting", "auto", ""},
		"rule, small":                    {offer(func(o *store.Offer) { o.Size = 49 }), "auto", "server", "auto", Small},
		"wanted, small":                  {offer(func(o *store.Offer) { o.Size = 1; o.Own = "r2" }), "auto", "waiting", "r2", ""},
		"file beats share":               {offer(func(o *store.Offer) { o.Own = "server"; o.OfShare = "r2" }), "r2", "server", "server", ""},
		"share beats default":            {offer(func(o *store.Offer) { o.OfShare = "r2"; o.Size = 5 }), "server", "waiting", "r2", ""},
		"default":                        {offer(func(o *store.Offer) {}), "server", "server", "server", ""},
		"password":                       {offer(func(o *store.Offer) { o.Own = "r2"; o.Password = true }), "auto", "server", "r2", Password},
		"limit":                          {offer(func(o *store.Offer) { o.Own = "r2"; o.Limited = true }), "auto", "server", "r2", Limited},
		"locked":                         {offer(func(o *store.Offer) { o.Locked = true }), "auto", "server", "auto", Locked},
		"expired":                        {offer(func(o *store.Offer) { o.Expired = true }), "auto", "server", "auto", Expired},
		"above the ceiling":              {offer(func(o *store.Offer) { o.Size = 1001 }), "auto", "server", "auto", TooBig},
		"no share, rule":                 {offer(func(o *store.Offer) { o.ShareID = "" }), "auto", "server", "auto", Unshared},
		"no share, default R2":           {offer(func(o *store.Offer) { o.ShareID = "" }), "r2", "server", "r2", Unshared},
		"no share, own choice":           {offer(func(o *store.Offer) { o.ShareID = ""; o.Own = "r2" }), "auto", "waiting", "r2", ""},
		"empty file":                     {offer(func(o *store.Offer) { o.Size = 0; o.Own = "r2" }), "auto", "server", "r2", Small},
		"two shares, one with password":  {append(offer(func(o *store.Offer) { o.Password = true }), store.Offer{FileID: "f", ShareID: "t", Size: 100}), "auto", "waiting", "auto", ""},
		"two shares, other order":        {append(offer(func(o *store.Offer) {}), store.Offer{FileID: "f", ShareID: "t", Size: 100, Password: true}), "auto", "waiting", "auto", ""},
		"one only here, one by rule":     {append(offer(func(o *store.Offer) { o.OfShare = "server" }), store.Offer{FileID: "f", ShareID: "t", Size: 100}), "auto", "waiting", "auto", ""},
		"one only here, one with reason": {append(offer(func(o *store.Offer) { o.OfShare = "server" }), store.Offer{FileID: "f", ShareID: "t", Size: 100, Locked: true}), "auto", "server", "auto", Locked},
		"no default in the database":     {offer(func(o *store.Offer) {}), "", "waiting", "auto", ""},
	} {
		p := makePlan(c.offers, nil, c.fallback, min, max)
		got := p.places["f"]
		if got.State != c.state || got.Effective != c.effective || got.Reason != c.reason || p.keep["f"] != (c.state == "waiting") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// In a share with a password the file comes from here, even if another share brought it into R2.
	p := makePlan([]store.Offer{{FileID: "f", ShareID: "open", Size: 100}, {FileID: "f", ShareID: "secret", Size: 100, Password: true}},
		[]store.R2Object{{FileID: "f", Size: 100, State: "ready"}}, "auto", min, max)
	if a, b := p.shared["open"]["f"], p.shared["secret"]["f"]; a.State != "ready" || b.State != "server" || b.Reason != Password {
		t.Errorf("per share: %+v %+v", a, b)
	}
}

func TestWhoGetsTheRoom(t *testing.T) {
	file := func(id string, size, made int64, own string) store.Offer {
		return store.Offer{FileID: id, ShareID: "s", Size: size, Made: made, Own: own, Current: true}
	}
	offers := []store.Offer{file("old-wanted", 400, 1, "r2"), file("new-wanted", 400, 9, "r2"), file("rule-new", 300, 8, ""), file("rule-old", 300, 2, "")}
	p := makePlan(offers, nil, "auto", 50, 1000)
	if !p.keep["old-wanted"] || !p.keep["new-wanted"] || p.keep["rule-new"] || p.places["rule-new"].Reason != Ceiling {
		t.Errorf("wishes come first: %+v", p.places)
	}
	// There is a copy already. A newer wish does not push it out, it is told that there is no room.
	offers = append(offers, file("even-newer", 400, 10, "r2"))
	have := []store.R2Object{{FileID: "old-wanted", State: "ready", Size: 400}, {FileID: "new-wanted", State: "ready", Size: 400}, {FileID: "rule-old", State: "ready", Size: 300}}
	p = makePlan(offers, have, "auto", 50, 1000)
	if p.keep["even-newer"] || p.places["even-newer"].Reason != Ceiling || p.places["old-wanted"].State != "ready" {
		t.Errorf("earlier wish stays: %+v", p.places)
	}
	// The newest version comes before the old ones of its share, even if their copies are there and its own is not.
	current, before := file("new-version", 600, 9, "r2"), file("old-version", 600, 1, "r2")
	before.Current = false
	q := makePlan([]store.Offer{before, current}, []store.R2Object{{FileID: "old-version", State: "ready", Size: 600}}, "auto", 50, 1000)
	if !q.keep["new-version"] || q.keep["old-version"] || q.places["old-version"].Reason != Ceiling || q.places["old-version"].State != "removing" {
		t.Errorf("newest version first: %+v", q.places)
	}
	// A file without a share is no old version. It keeps its place.
	alone := store.Offer{FileID: "no-share", Size: 600, Own: "r2", Made: 1}
	q = makePlan([]store.Offer{alone, current}, []store.R2Object{{FileID: "no-share", State: "ready", Size: 600}}, "auto", 50, 1000)
	if !q.keep["no-share"] || q.places["new-version"].Reason != Ceiling {
		t.Errorf("file without share: %+v", q.places)
	}
	if got := p.places["rule-old"]; got.State != "removing" || got.Reason != Ceiling {
		t.Errorf("pushed out automatic copy: %+v", got)
	}
}
