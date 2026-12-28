package r2

import (
	"cmp"
	"context"
	"slices"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Place tells where a file is kept and why.
type Place struct {
	Choice    string `json:"choice"`    // made for this file, empty: none
	Effective string `json:"effective"` // what holds: server, r2 or auto
	State     string `json:"state"`     // server, waiting, copying, ready, removing
	Percent   int    `json:"percent"`
	Reason    string `json:"reason"` // why there is no copy, or why it is not used
}

// Reasons.
const (
	Off      = "off"      // R2 is not set up
	Unshared = "unshared" // nobody could load it anyway
	Password = "password"
	Limited  = "limit"
	Locked   = "locked"
	Expired  = "expired"
	Small    = "small"   // below the size from which the rule uses R2
	TooBig   = "too_big" // larger than the whole ceiling
	Ceiling  = "ceiling" // no room left
	Failed   = "error"   // copying does not work right now
	Budget   = "budget"  // no writes left this month
	Reads    = "reads"   // there is a copy, but no reads are left this month
)

// Resolve applies the order: the file itself, then its share, then the default.
func Resolve(own, ofShare, fallback string) string {
	return cmp.Or(own, ofShare, fallback, store.Automatic)
}

// verdict says for one offer whether R2 should hand it out, and otherwise why not.
func verdict(o store.Offer, fallback string, minBytes int64) (choice string, wanted bool, reason string) {
	choice = Resolve(o.Own, o.OfShare, fallback)
	switch {
	case choice == store.OnlyServer:
		return choice, false, ""
	case o.ShareID == "" && o.Own != store.AlsoR2:
		return choice, false, Unshared
	// R2 gives a file to everyone with the link. It cannot ask for a password and does not count.
	case o.Password:
		return choice, false, Password
	case o.Limited:
		return choice, false, Limited
	case o.Locked:
		return choice, false, Locked
	case o.Expired:
		return choice, false, Expired
	case o.Size == 0 || choice == store.Automatic && o.Size < minBytes:
		return choice, false, Small
	}
	return choice, true, ""
}

// plan is the whole picture: which files belong into R2, in the order of copying, and what to tell about each file.
type plan struct {
	order  []store.R2Object
	keep   map[string]bool
	places map[string]Place            // per file
	shared map[string]map[string]Place // per share and file
}

func (m *Mirror) plan(ctx context.Context) (*plan, error) {
	offers, err := m.store.Offers(ctx)
	if err != nil {
		return nil, err
	}
	fallback, err := m.store.DefaultChoice(ctx)
	if err != nil {
		return nil, err
	}
	have, err := m.store.R2Objects(ctx)
	if err != nil {
		return nil, err
	}
	return makePlan(offers, have, fallback, m.cfg.MinBytes, m.cfg.MaxBytes), nil
}

func makePlan(offers []store.Offer, have []store.R2Object, fallback string, minBytes, maxBytes int64) *plan {
	type candidate struct {
		store.Offer
		rank int
	}
	p := &plan{keep: map[string]bool{}, places: map[string]Place{}, shared: map[string]map[string]Place{}}
	state := map[string]string{}
	for _, o := range have {
		state[o.FileID] = o.State
	}
	wanted := map[string]candidate{}
	better := func(a, b candidate) int { // the first one is copied first
		current := func(c candidate) int {
			if c.Current {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(current(a), current(b)), cmp.Compare(b.Made, a.Made), cmp.Compare(b.Seq, a.Seq), cmp.Compare(a.FileID, b.FileID))
	}
	for _, o := range offers {
		choice, want, reason := verdict(o, fallback, minBytes)
		place := Place{Choice: o.Own, Effective: choice, State: "server", Reason: reason}
		if o.ShareID != "" {
			if p.shared[o.ShareID] == nil {
				p.shared[o.ShareID] = map[string]Place{}
			}
			// Several links to the same file: one that may use R2 is enough to have a copy. MayServe asks about each.
			if old, seen := p.shared[o.ShareID][o.FileID]; !seen || old.Reason != "" && want {
				p.shared[o.ShareID][o.FileID] = place
			}
		}
		// A file in several shares: one that may use R2 is enough. Otherwise say why, not "only here".
		if old, seen := p.places[o.FileID]; !seen || old.Reason != "" && want || old.Effective == store.OnlyServer {
			if _, chosen := wanted[o.FileID]; !chosen {
				p.places[o.FileID] = place
			}
		}
		if !want {
			continue
		}
		// What someone asked for comes before what the rule fills in. Among the wishes, old versions of a share make way
		// for everything else, and a copy that is there comes before a new one. So a new wish is refused if there is no
		// room, instead of quietly undoing an earlier one.
		c := candidate{o, 4}
		if choice == store.AlsoR2 {
			c.rank = 0
			if o.ShareID != "" && !o.Current {
				c.rank = 2
			}
			if state[o.FileID] != "ready" && state[o.FileID] != "uploading" {
				c.rank++
			}
		}
		if old, seen := wanted[o.FileID]; !seen || better(c, old) < 0 {
			wanted[o.FileID] = c
			p.places[o.FileID] = place
		}
	}
	sorted := make([]candidate, 0, len(wanted))
	for _, c := range wanted {
		sorted = append(sorted, c)
	}
	slices.SortFunc(sorted, better)
	sum := int64(0)
	for _, c := range sorted {
		place := p.places[c.FileID]
		switch {
		case c.Size > maxBytes:
			place.Reason = TooBig
		case sum+c.Size > maxBytes:
			place.Reason = Ceiling
		default:
			p.keep[c.FileID] = true
			sum += c.Size
			p.order = append(p.order, store.R2Object{FileID: c.FileID, Size: c.Size})
			place.State = "waiting"
		}
		p.places[c.FileID] = place
	}
	for id, st := range state {
		place, known := p.places[id]
		if !known {
			continue
		}
		switch {
		case st == "deleting" || !p.keep[id]:
			place.State = "removing"
		case st == "ready":
			place.State = "ready"
		case st == "uploading":
			place.State = "copying"
		}
		p.places[id] = place
	}
	// A share that may use R2 shares the state of the file. The others keep their own reason.
	for _, files := range p.shared {
		for id, place := range files {
			if place.Reason == "" && place.Effective != store.OnlyServer {
				all := p.places[id]
				all.Effective = place.Effective
				files[id] = all
			}
		}
	}
	return p
}

// Places tells about all files, and per share about its files. Without R2 everything is only here.
type Places struct {
	Files  map[string]Place
	Shares map[string]map[string]Place
}

func (m *Mirror) Places(ctx context.Context, st *store.Store) (*Places, error) {
	if m == nil {
		offers, err := st.Offers(ctx)
		if err != nil {
			return nil, err
		}
		fallback, err := st.DefaultChoice(ctx)
		if err != nil {
			return nil, err
		}
		out := &Places{map[string]Place{}, map[string]map[string]Place{}}
		for _, o := range offers {
			place := Place{Choice: o.Own, Effective: Resolve(o.Own, o.OfShare, fallback), State: "server"}
			if place.Effective != store.OnlyServer {
				place.Reason = Off
			}
			out.Files[o.FileID] = place
			if o.ShareID != "" {
				if out.Shares[o.ShareID] == nil {
					out.Shares[o.ShareID] = map[string]Place{}
				}
				out.Shares[o.ShareID][o.FileID] = place
			}
		}
		return out, nil
	}
	p, err := m.plan(ctx)
	if err != nil {
		return nil, err
	}
	_, _, reads, err := m.store.R2Usage(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	copying, sent, size, problem := m.copying, m.sent.Load(), m.size, m.problem
	m.mu.Unlock()
	finish := func(id string, place Place) Place {
		switch place.State {
		case "copying":
			if id == copying && size > 0 {
				place.Percent = int(min(99, sent*100/size))
			}
		case "waiting":
			place.Reason = problem
		case "ready":
			if reads >= m.cfg.MaxReads {
				place.Reason = Reads
			}
		}
		return place
	}
	for id, place := range p.places {
		p.places[id] = finish(id, place)
	}
	for _, files := range p.shared {
		for id, place := range files {
			files[id] = finish(id, place)
		}
	}
	return &Places{p.places, p.shared}, nil
}

// MayServe reports whether this link of the share may send its visitors to R2 for the file.
func (m *Mirror) MayServe(o store.Offer, fallback string) bool {
	if m == nil {
		return false
	}
	_, wanted, _ := verdict(o, fallback, m.cfg.MinBytes)
	return wanted
}
