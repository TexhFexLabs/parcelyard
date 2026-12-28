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
		"Regel, groß und offen":          {offer(func(o *store.Offer) {}), "auto", "waiting", "auto", ""},
		"Regel, klein":                   {offer(func(o *store.Offer) { o.Size = 49 }), "auto", "server", "auto", Small},
		"Gewünscht, klein":               {offer(func(o *store.Offer) { o.Size = 1; o.Own = "r2" }), "auto", "waiting", "r2", ""},
		"Datei schlägt Freigabe":         {offer(func(o *store.Offer) { o.Own = "server"; o.OfShare = "r2" }), "r2", "server", "server", ""},
		"Freigabe schlägt Vorgabe":       {offer(func(o *store.Offer) { o.OfShare = "r2"; o.Size = 5 }), "server", "waiting", "r2", ""},
		"Vorgabe":                        {offer(func(o *store.Offer) {}), "server", "server", "server", ""},
		"Passwort":                       {offer(func(o *store.Offer) { o.Own = "r2"; o.Password = true }), "auto", "server", "r2", Password},
		"Höchstzahl":                     {offer(func(o *store.Offer) { o.Own = "r2"; o.Limited = true }), "auto", "server", "r2", Limited},
		"Gesperrt":                       {offer(func(o *store.Offer) { o.Locked = true }), "auto", "server", "auto", Locked},
		"Abgelaufen":                     {offer(func(o *store.Offer) { o.Expired = true }), "auto", "server", "auto", Expired},
		"Größer als die Obergrenze":      {offer(func(o *store.Offer) { o.Size = 1001 }), "auto", "server", "auto", TooBig},
		"Ohne Freigabe, Regel":           {offer(func(o *store.Offer) { o.ShareID = "" }), "auto", "server", "auto", Unshared},
		"Ohne Freigabe, Vorgabe R2":      {offer(func(o *store.Offer) { o.ShareID = "" }), "r2", "server", "r2", Unshared},
		"Ohne Freigabe, selbst gewählt":  {offer(func(o *store.Offer) { o.ShareID = ""; o.Own = "r2" }), "auto", "waiting", "r2", ""},
		"Leere Datei":                    {offer(func(o *store.Offer) { o.Size = 0; o.Own = "r2" }), "auto", "server", "r2", Small},
		"Zwei Freigaben, eine mit Wort":  {append(offer(func(o *store.Offer) { o.Password = true }), store.Offer{FileID: "f", ShareID: "t", Size: 100}), "auto", "waiting", "auto", ""},
		"Zwei Freigaben, andere Folge":   {append(offer(func(o *store.Offer) {}), store.Offer{FileID: "f", ShareID: "t", Size: 100, Password: true}), "auto", "waiting", "auto", ""},
		"Eine nur hier, eine mit Regel":  {append(offer(func(o *store.Offer) { o.OfShare = "server" }), store.Offer{FileID: "f", ShareID: "t", Size: 100}), "auto", "waiting", "auto", ""},
		"Eine nur hier, eine mit Grund":  {append(offer(func(o *store.Offer) { o.OfShare = "server" }), store.Offer{FileID: "f", ShareID: "t", Size: 100, Locked: true}), "auto", "server", "auto", Locked},
		"Keine Vorgabe in der Datenbank": {offer(func(o *store.Offer) {}), "", "waiting", "auto", ""},
	} {
		p := makePlan(c.offers, nil, c.fallback, min, max)
		got := p.places["f"]
		if got.State != c.state || got.Effective != c.effective || got.Reason != c.reason || p.keep["f"] != (c.state == "waiting") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// In a share with a password the file comes from here, even if another share brought it into R2.
	p := makePlan([]store.Offer{{FileID: "f", ShareID: "offen", Size: 100}, {FileID: "f", ShareID: "geheim", Size: 100, Password: true}},
		[]store.R2Object{{FileID: "f", Size: 100, State: "ready"}}, "auto", min, max)
	if a, b := p.shared["offen"]["f"], p.shared["geheim"]["f"]; a.State != "ready" || b.State != "server" || b.Reason != Password {
		t.Errorf("Je Freigabe: %+v %+v", a, b)
	}
}

func TestWhoGetsTheRoom(t *testing.T) {
	file := func(id string, size, made int64, own string) store.Offer {
		return store.Offer{FileID: id, ShareID: "s", Size: size, Made: made, Own: own, Current: true}
	}
	offers := []store.Offer{file("alt-gewünscht", 400, 1, "r2"), file("neu-gewünscht", 400, 9, "r2"), file("regel-neu", 300, 8, ""), file("regel-alt", 300, 2, "")}
	p := makePlan(offers, nil, "auto", 50, 1000)
	if !p.keep["alt-gewünscht"] || !p.keep["neu-gewünscht"] || p.keep["regel-neu"] || p.places["regel-neu"].Reason != Ceiling {
		t.Errorf("Wünsche gehen vor: %+v", p.places)
	}
	// There is a copy already. A newer wish does not push it out, it is told that there is no room.
	offers = append(offers, file("noch-neuer", 400, 10, "r2"))
	have := []store.R2Object{{FileID: "alt-gewünscht", State: "ready", Size: 400}, {FileID: "neu-gewünscht", State: "ready", Size: 400}, {FileID: "regel-alt", State: "ready", Size: 300}}
	p = makePlan(offers, have, "auto", 50, 1000)
	if p.keep["noch-neuer"] || p.places["noch-neuer"].Reason != Ceiling || p.places["alt-gewünscht"].State != "ready" {
		t.Errorf("Früherer Wunsch bleibt: %+v", p.places)
	}
	// The newest version comes before the old ones of its share, even if their copies are there and its own is not.
	current, before := file("neue-version", 600, 9, "r2"), file("alte-version", 600, 1, "r2")
	before.Current = false
	q := makePlan([]store.Offer{before, current}, []store.R2Object{{FileID: "alte-version", State: "ready", Size: 600}}, "auto", 50, 1000)
	if !q.keep["neue-version"] || q.keep["alte-version"] || q.places["alte-version"].Reason != Ceiling || q.places["alte-version"].State != "removing" {
		t.Errorf("Neueste Version zuerst: %+v", q.places)
	}
	// A file without a share is no old version. It keeps its place.
	alone := store.Offer{FileID: "ohne-freigabe", Size: 600, Own: "r2", Made: 1}
	q = makePlan([]store.Offer{alone, current}, []store.R2Object{{FileID: "ohne-freigabe", State: "ready", Size: 600}}, "auto", 50, 1000)
	if !q.keep["ohne-freigabe"] || q.places["neue-version"].Reason != Ceiling {
		t.Errorf("Datei ohne Freigabe: %+v", q.places)
	}
	if got := p.places["regel-alt"]; got.State != "removing" || got.Reason != Ceiling {
		t.Errorf("Verdrängte Automatik: %+v", got)
	}
}
