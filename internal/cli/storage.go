package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

const StorageHelp = `parcelyard storage <share>              shows where the files of the share are kept
parcelyard storage <share> <choice>     changes the default of the share (needs a key with full rights)

Choice:
  server     Only on the server. Costs nothing, as fast as your line
  r2         Also in Cloudflare R2. Fast from everywhere, costs money per GB and month
  auto       By rule: large files that everyone with the link may download
  default    As set in the settings

The original always stays on the server. A single file while uploading: parcelyard push ... --storage <choice>
`

var storageNames = map[string]string{"server": "only on the server", "r2": "also in R2", "auto": "by rule", "default": "like the default"}

// place mirrors r2.Place.
type place struct {
	Choice    string `json:"choice"`
	Effective string `json:"effective"`
	State     string `json:"state"`
	Percent   int    `json:"percent"`
	Reason    string `json:"reason"`
}

var reasons = map[string]string{
	"off": "R2 is not set up", "unshared": "not shared yet", "password": "the share has a password",
	"limit": "the share has a download limit", "locked": "the share is blocked", "expired": "the share has expired",
	"small": "too small for the rule", "too_big": "larger than the ceiling for R2", "ceiling": "the ceiling for R2 has been reached",
	"error": "the copy does not work right now, Parcelyard keeps trying", "budget": "the writes for this month are used up",
	"reads": "the reads for this month are used up, until then the server delivers",
}

func (p place) text() string {
	why := reasons[p.Reason]
	switch p.State {
	case "ready":
		if why != "" {
			return "is in R2, but " + why
		}
		return "is in R2"
	case "copying":
		return fmt.Sprintf("is being copied to R2, %d %%", p.Percent)
	case "waiting":
		if why != "" {
			return "waits for the copy to R2: " + why
		}
		return "waits for the copy to R2"
	case "removing":
		if why != "" {
			return "is being removed from R2: " + why
		}
		return "is being removed from R2"
	}
	if why != "" {
		return "only on the server: " + why
	}
	return "only on the server"
}

type stored struct {
	Name    string `json:"name"`
	Storage place  `json:"storage"`
}

// files lists the files of one version, or of all with an empty label and more than one version.
func (s *share) files(label string) []stored {
	out := []stored{}
	for _, v := range s.Versions {
		if v.Label != label {
			continue
		}
		for _, it := range v.Items {
			out = append(out, stored{it.Name, it.Storage})
		}
	}
	return out
}

// Storage shows or changes where the files of a share are kept.
func Storage(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) < 1 || len(args) > 2 || strings.HasPrefix(args[0], "-") {
		return errors.New("Something is missing.\n\n" + StorageHelp)
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	c := newClient(login)
	var list []struct{ ID, Name string }
	if err := c.call(ctx, "GET", "/shares", nil, &list); err != nil {
		return err
	}
	id := ""
	for _, s := range list {
		if strings.EqualFold(s.Name, args[0]) {
			id = s.ID
		}
	}
	if id == "" {
		return fmt.Errorf("there is no share %q for this key", args[0])
	}
	if len(args) == 2 {
		choice := args[1]
		if storageNames[choice] == "" {
			return fmt.Errorf("%q is not a choice.\n\n%s", choice, StorageHelp)
		}
		if choice == "default" {
			choice = ""
		}
		if err := c.call(ctx, "PATCH", "/shares/"+id, map[string]string{"storage": choice}, nil); err != nil {
			return err
		}
	}
	var sh share
	if err := c.call(ctx, "GET", "/shares/"+id, nil, &sh); err != nil {
		return err
	}
	name := storageNames[sh.Storage]
	if sh.Storage == "" {
		name = storageNames["default"]
	}
	fmt.Fprintf(stdout, "%s: %s\n", sh.Name, name)
	for _, v := range sh.Versions {
		for _, it := range v.Items {
			fmt.Fprintf(stdout, "%s\t%s\t%s\n", v.Label, it.Name, it.Storage.text())
		}
	}
	return nil
}
