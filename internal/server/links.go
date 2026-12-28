package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// ─── Several links to one share ─────────────────────────────────────

type linkView struct {
	store.Link
	URL      string `json:"url"`
	Received int64  `json:"received"` // files that came in through this link
}

// fillView adds what is not kept with the share itself. An upload key learns nothing about further links and folders.
func (s *Server) fillView(r *http.Request, v *shareView) error {
	ctx := r.Context()
	links := v.Share.Links
	if uploadKeyOf(r) != nil {
		links = links[:1]
	}
	by := map[string]int64{}
	var err error
	if v.Kind == "request" {
		got, err := s.store.Received(ctx, v.ID)
		if err != nil {
			return err
		}
		v.Received = &got
		if by, err = s.store.ReceivedBy(ctx, v.ID); err != nil {
			return err
		}
	}
	v.Links = make([]linkView, len(links))
	for i, l := range links {
		v.Links[i] = linkView{l, s.shareOrigin(r) + "/s/" + l.Slug, by[l.ID]}
	}
	if v.FolderID == nil || uploadKeyOf(r) != nil {
		return nil
	}
	trail, err := s.store.FolderPath(ctx, *v.FolderID)
	if err != nil {
		return err
	}
	for _, f := range outwardTrail(r, trail) {
		v.FolderPath = append(v.FolderPath, f.Name)
	}
	if v.Kind == "folder" {
		v.FileCount, v.TotalSize, err = s.store.FolderSum(ctx, *v.FolderID)
	}
	v.FolderID = outward(r, v.FolderID)
	return err
}

// linkInput: what is missing stays as it is. An empty password, or a zero for the other rules, takes the rule away.
type linkInput struct {
	Name           *string
	Password       *string
	ExpiresAt      *int64
	MaxDownloads   *int64
	Locked         *bool
	ResetDownloads bool
}

func (s *Server) applyLink(ctx context.Context, sh *store.Share, l *store.Link, in *linkInput) (err error) {
	defer func() {
		if err == nil {
			err = s.fits(l.PasswordHash)
		}
	}()
	if in.Name != nil {
		if l.Name = strings.TrimSpace(*in.Name); l.Name != "" {
			if l.Name, err = cleanName(l.Name); err != nil {
				return err
			}
		}
	}
	if in.Password != nil {
		if l.PasswordHash, err = hashSharePassword(ctx, *in.Password); err != nil {
			return err
		}
	}
	rule(&l.ExpiresAt, in.ExpiresAt)
	rule(&l.MaxDownloads, in.MaxDownloads)
	if in.Locked != nil {
		l.Locked = *in.Locked
	}
	if err := s.store.UpdateLink(ctx, sh, l); err != nil {
		return err
	}
	if in.ResetDownloads {
		return s.store.ResetLink(ctx, sh, l.ID)
	}
	return nil
}

// linkOf finds the share and the link of a management address. The first link has the id of the share.
func (s *Server) linkOf(r *http.Request) (*store.Share, *store.Link, error) {
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, nil, err
	}
	l := sh.Link(r.PathValue("link"))
	if l == nil {
		return nil, nil, errNotFound
	}
	return sh, l, nil
}

func (s *Server) postLink(w http.ResponseWriter, r *http.Request) error {
	in, err := read[linkInput](w, r, jsonMax)
	if err != nil {
		return err
	}
	ctx, share := r.Context(), r.PathValue("id")
	id, err := s.store.CreateLink(ctx, share, "")
	if errors.Is(err, store.ErrTooMany) {
		return bad("A share cannot have more links.")
	}
	if err != nil {
		return err
	}
	sh, err := s.store.Share(ctx, share)
	if err == nil {
		if l := sh.Link(id); l == nil {
			err = errNotFound
		} else {
			err = s.applyLink(ctx, sh, l, in)
		}
	}
	if err != nil {
		return errors.Join(err, s.store.DeleteLink(ctx, share, id))
	}
	return s.answerShare(w, r, share)
}

func (s *Server) patchLink(w http.ResponseWriter, r *http.Request) error {
	in, err := read[linkInput](w, r, jsonMax)
	if err != nil {
		return err
	}
	sh, l, err := s.linkOf(r)
	if err != nil {
		return err
	}
	if err := s.applyLink(r.Context(), sh, l, in); err != nil {
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

// renewLink makes the old address worthless.
func (s *Server) renewLink(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.linkOf(r)
	if err != nil {
		return err
	}
	l.Slug = store.NewID()
	if err := s.store.UpdateLink(r.Context(), sh, l); err != nil {
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.linkOf(r)
	if err != nil {
		return err
	}
	if l.ID == sh.ID {
		return &apiError{status: 409, Code: "first_link", Message: "The first link belongs to the share. It can be blocked or renewed."}
	}
	if err := s.store.DeleteLink(r.Context(), sh.ID, l.ID); err != nil {
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

// ─── Folder, look and limits of a share ─────────────────────────────

type moreInput struct {
	Folder                      *string
	Accent                      *string // like #ff5a36, empty for the usual one
	Text                        *string // Markdown
	MaxFile, MaxTotal, MaxFiles *int64
	ResetReceived               bool
}

var colour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func (s *Server) applyMore(r *http.Request, sh *store.Share, in *moreInput) (err error) {
	if in.Folder != nil {
		if sh.Kind == "files" {
			return bad("This share is made of versions and has no folder.")
		}
		if err := ownFolder(s, r, *in.Folder); err != nil {
			return err
		}
		sh.FolderID = in.Folder
	}
	if in.Accent != nil {
		if sh.Accent = strings.ToLower(*in.Accent); sh.Accent != "" && !colour.MatchString(sh.Accent) {
			return bad("The colour has to look like #ff5a36.")
		}
	}
	if in.Text != nil {
		if sh.Text, err = cleanText(*in.Text); err != nil {
			return err
		}
	}
	for _, l := range []struct {
		target  *int64
		v       *int64
		highest int64
	}{{&sh.MaxFile, in.MaxFile, maxFile}, {&sh.MaxTotal, in.MaxTotal, 1 << 50}, {&sh.MaxFiles, in.MaxFiles, 100_000}} {
		if l.v == nil {
			continue
		}
		// Without an end, strangers could fill the disk.
		if sh.Kind != "request" || *l.v < 1 || *l.v > l.highest {
			return bad("A request needs limits per file, for everything together and for the number.")
		}
		*l.target = *l.v
	}
	if in.ResetReceived {
		return s.store.ForgetReceived(r.Context(), sh.ID)
	}
	return nil
}

// ─── Quick link ─────────────────────────────────────────────────────

const quickLife = 7 * 24 * time.Hour

// postQuickShare makes a share out of files that have just been uploaded. It runs out by itself.
func (s *Server) postQuickShare(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Files []string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	if len(in.Files) == 0 || len(in.Files) > 200 {
		return bad("A quick link needs 1 to 200 files.")
	}
	if err := s.fits(""); err != nil {
		return err
	}
	var items []store.NewItem
	var name string
	for i, id := range in.Files {
		if err := ownFile(s, r, id); err != nil {
			return err
		}
		f, err := s.store.File(r.Context(), id)
		if err != nil {
			return err
		}
		if i == 0 {
			name = cmp.Or(strings.TrimSuffix(f.Name, path.Ext(f.Name)), f.Name)
		}
		items = append(items, store.NewItem{FileID: f.ID, Platform: guessPlatform(f.Name)})
	}
	if len(items) > 1 {
		name = fmt.Sprintf("%s and %d more", name, len(items)-1)
	}
	if len(name) > 200 {
		name = strings.ToValidUTF8(name[:200], "")
	}
	id, err := s.store.QuickShare(r.Context(), accountOf(r).ID, name, time.Now().Add(quickLife).Unix(), items)
	if err != nil {
		return err
	}
	return s.answerShare(w, r, id)
}
