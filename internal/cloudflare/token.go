package cloudflare

import (
	"encoding/json"
	"net/url"
)

// Right is a permission the token needs. The IDs are the same in every account, see
// https://developers.cloudflare.com/fundamentals/api/how-to/account-owned-token-template/
type Right struct {
	Name    string `json:"name"` // the way Look names it when it is missing
	ID      string `json:"-"`
	Devices bool   `json:"devices"` // only for approved devices
}

var Rights = []Right{
	{"Account, Cloudflare Tunnel, Edit", "c07321b023e944ff818fec44d8203567", false},
	{"Zone, Zone, Read", "c8fed203ed3043cba015a93ad1616f1f", false},
	{"Zone, DNS, Edit", "4755a26eedb94da69e1066d98aa820be", false},
	{"Zone, SSL and Certificates, Edit", "c03055bc037c4ea9afb9a9f104b7b721", true},
	{"Zone, Zone WAF, Edit", "fb6778dc191143babbfaa57993f1d275", true},
	{"Zone, Transform Rules, Edit", "0ac90a90249747bca6b047d97f0803e9", true},
	{"Zone, Zone Settings, Edit", "3030687196b94b638145a3953da2b699", true},
}

// TokenLink opens the form for a new token at Cloudflare with everything filled in. It creates nothing by itself.
func TokenLink(devices bool) string {
	type key struct {
		Key  string `json:"key"`
		Type string `json:"type"` // has no effect next to an ID, but has to be there
	}
	var keys []key
	for _, r := range Rights {
		if devices || !r.Devices {
			keys = append(keys, key{r.ID, "edit"})
		}
	}
	raw, _ := json.Marshal(keys)
	return "https://dash.cloudflare.com/?to=/:account/api-tokens&permissionGroupKeys=" + url.QueryEscape(string(raw)) + "&name=Parcelyard"
}
