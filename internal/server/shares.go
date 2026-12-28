package server

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type shareView struct {
	*store.Share
	URL      string        `json:"url"`
	Versions []versionView `json:"versions,omitempty"`

	Links      []linkView      `json:"links"`
	FolderPath []string        `json:"folderPath,omitempty"`
	FileCount  int64           `json:"fileCount"`
	Received   *store.Received `json:"received,omitempty"`
	Recent     *store.Recent   `json:"recent,omitempty"` // only in the list
}

type versionView struct {
	store.Version
	Items []itemView `json:"items"`
}

type itemView struct {
	store.Item
	Storage r2.Place `json:"storage"`
}

func (s *Server) viewOf(r *http.Request, sh *store.Share, places *r2.Places) shareView {
	v := shareView{Share: sh, URL: s.shareOrigin(r) + "/s/" + sh.Slug}
	for _, version := range sh.Versions {
		items := make([]itemView, len(version.Items))
		for i, it := range version.Items {
			items[i] = itemView{it, seenPlace(r, places.Shares[sh.ID][it.FileID])}
		}
		v.Versions = append(v.Versions, versionView{version, items})
	}
	return v
}

func (s *Server) getShares(w http.ResponseWriter, r *http.Request) error {
	shares, err := s.store.Shares(r.Context(), accountOf(r).ID)
	if err != nil {
		return err
	}
	recent, err := s.store.RecentByShare(r.Context(), 30)
	if err != nil {
		return err
	}
	out := []shareView{}
	for i := range shares {
		if mayPublish(r, shares[i].ID) {
			v := s.viewOf(r, &shares[i], nil)
			if err := s.fillView(r, &v); err != nil {
				return err
			}
			v.Recent = recent[v.ID]
			out = append(out, v)
		}
	}
	return ok(w, out)
}

// answerShare sends the current state of a share. Every change ends here, so R2 is compared as well.
func (s *Server) answerShare(w http.ResponseWriter, r *http.Request, id string) error {
	sh, err := s.store.Share(r.Context(), id)
	if err != nil {
		return err
	}
	if r.Method != http.MethodGet {
		s.mirror.Kick()
	}
	places, err := s.mirror.Places(r.Context(), s.store)
	if err != nil {
		return err
	}
	v := s.viewOf(r, sh, places)
	if err := s.fillView(r, &v); err != nil {
		return err
	}
	return ok(w, v)
}

func (s *Server) getShare(w http.ResponseWriter, r *http.Request) error {
	if !mayPublish(r, r.PathValue("id")) {
		return errNotFound
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

// shareInput holds the changeable settings. What is missing stays as it is. An empty password, or a zero for the
// date or the number, removes the rule.
type shareInput struct {
	Name           *string
	Description    *string
	Password       *string
	ExpiresAt      *int64
	MaxDownloads   *int64
	Locked         *bool
	Storage        *string // choice for all files without one of their own
	ResetDownloads bool
	moreInput
}

var (
	errNeedsPassword = &apiError{status: 400, Code: "needs_password", Message: "Shares need a password here."}
	errSharingOff    = &apiError{status: 409, Code: "sharing_off", Message: "Sharing is turned off in the settings."}
	errNoRequests    = &apiError{status: 409, Code: "requests_off", Message: "Upload requests are turned off in the settings."}
)

// fits checks a link against what the settings allow at most.
func (s *Server) fits(passwordHash string) error {
	switch {
	case s.cfg.Sharing == settings.Off:
		return errSharingOff
	case s.cfg.Sharing == settings.Password && passwordHash == "":
		return errNeedsPassword
	}
	return nil
}

func (s *Server) apply(r *http.Request, sh *store.Share, in *shareInput) (err error) {
	defer func() {
		if err == nil {
			err = s.fits(sh.PasswordHash)
		}
	}()
	if in.Name != nil {
		if sh.Name, err = cleanName(*in.Name); err != nil {
			return err
		}
	}
	if in.Description != nil {
		if sh.Description, err = cleanText(*in.Description); err != nil {
			return err
		}
	}
	if in.Password != nil {
		if sh.PasswordHash, err = hashSharePassword(r.Context(), *in.Password); err != nil {
			return err
		}
	}
	rule(&sh.ExpiresAt, in.ExpiresAt)
	rule(&sh.MaxDownloads, in.MaxDownloads)
	if err := s.applyMore(r, sh, &in.moreInput); err != nil {
		return err
	}
	if in.Locked != nil {
		sh.Locked = *in.Locked
	}
	if in.Storage != nil && !store.ValidChoice(*in.Storage) {
		return bad("Storage: server, r2, auto, or empty for the default.")
	}
	if in.Storage != nil && *in.Storage != store.Inherit && !accountOf(r).IsAdmin() {
		return errPlace
	}
	if in.ResetDownloads {
		if err := s.store.ResetDownloads(r.Context(), sh.ID); err != nil {
			return err
		}
	}
	if err := s.store.UpdateShare(r.Context(), sh); err != nil {
		return err
	}
	if in.Storage != nil {
		return s.store.SetShareChoice(r.Context(), sh.ID, *in.Storage)
	}
	return nil
}

// rule changes a limit. Zero takes it away.
func rule(target **int64, v *int64) {
	if v != nil {
		if *target = v; *v <= 0 {
			*target = nil
		}
	}
}

func hashSharePassword(ctx context.Context, password string) (string, error) {
	if password == "" {
		return "", nil
	}
	if utf8.RuneCountInString(password) < 10 || len(password) > 500 {
		return "", &apiError{status: 400, Code: "weak_share_password", Message: "The password needs at least 10 characters."}
	}
	if auth.LooksGenerated(password) {
		return auth.HashGenerated(password), nil
	}
	return auth.HashShare(ctx, password)
}

func cleanText(t string) (string, error) {
	t = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(t, "\r\n", "\n"), ""))
	if utf8.RuneCountInString(t) > 10000 {
		return "", bad("The text is too long.")
	}
	return t, nil
}

type versionInput struct {
	Label string
	Notes *string
	Files []struct {
		FileID   string
		Platform *string // missing: read it off the file name
	}
}

func (s *Server) putVersion(r *http.Request, share string, in *versionInput) error {
	if sh, err := s.store.Share(r.Context(), share); err != nil {
		return err
	} else if sh.Kind != "files" {
		return &apiError{status: 409, Code: "wrong_kind", Message: "This share shows a folder and has no versions."}
	}
	label := ""
	if strings.TrimSpace(in.Label) != "" {
		var err error
		if label, err = cleanName(in.Label); err != nil {
			return err
		}
	}
	if in.Notes != nil {
		notes, err := cleanText(*in.Notes)
		if err != nil {
			return err
		}
		in.Notes = &notes
	}
	if len(in.Files) == 0 || len(in.Files) > 200 {
		return bad("A version needs 1 to 200 files.")
	}
	var items []store.NewItem
	for _, f := range in.Files {
		if err := ownFile(s, r, f.FileID); err != nil {
			return err
		}
		file, err := s.store.File(r.Context(), f.FileID)
		if err != nil {
			return err
		}
		if !mine(r, file.KeyID) {
			return errNotFound
		}
		platform := guessPlatform(file.Name)
		if f.Platform != nil {
			platform = *f.Platform
		}
		if !platforms[platform] {
			return bad("Unknown operating system.")
		}
		items = append(items, store.NewItem{FileID: file.ID, Platform: platform})
	}
	_, err := s.store.PutVersion(r.Context(), keyID(r), share, label, in.Notes, items)
	if errors.Is(err, store.ErrForeign) {
		return &apiError{status: 403, Code: "forbidden", Message: "This version was not made by this key and stays as it is."}
	}
	return err
}

func (s *Server) postShare(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		shareInput
		Kind    string // files, folder or request
		Version versionInput
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	if in.Name == nil {
		return errName
	}
	name, err := cleanName(*in.Name)
	if err != nil {
		return err
	}
	if in.Kind = cmp.Or(in.Kind, "files"); in.Kind != "files" && in.Kind != "folder" && in.Kind != "request" {
		return bad("A share shows files, shows a folder, or accepts files.")
	}
	if in.Kind == "request" && s.cfg.NoRequests {
		return errNoRequests
	}
	id, err := s.store.CreateShare(r.Context(), accountOf(r).ID, name)
	if err != nil {
		return err
	}
	sh, err := s.store.Share(r.Context(), id)
	if err == nil {
		sh.Kind = in.Kind
		if sh.Kind == "request" {
			sh.MaxFile, sh.MaxTotal, sh.MaxFiles = 5e9, 20e9, 100
		}
		err = s.apply(r, sh, &in.shareInput)
	}
	if err == nil && sh.Kind != "files" && sh.FolderID == nil {
		err = bad("That needs a folder.")
	}
	if err == nil && sh.Kind == "files" {
		err = s.putVersion(r, id, &in.Version)
	}
	if err != nil {
		return errors.Join(err, s.store.DeleteShare(r.Context(), id))
	}
	return s.answerShare(w, r, id)
}

func (s *Server) patchShare(w http.ResponseWriter, r *http.Request) error {
	in, err := read[shareInput](w, r, jsonMax)
	if err != nil {
		return err
	}
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := s.apply(r, sh, in); err != nil {
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

func (s *Server) deleteShare(w http.ResponseWriter, r *http.Request) error {
	if err := s.endShare(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) endShare(ctx context.Context, id string) error {
	sh, err := s.store.Share(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteShare(ctx, sh.ID); err != nil {
		return err
	}
	s.removeCover(sh.Cover)
	s.mirror.Kick()
	return nil
}

// newLink makes the old address worthless.
func (s *Server) newLink(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	sh.Slug = store.NewID()
	if err := s.store.UpdateShare(r.Context(), sh); err != nil {
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

func (s *Server) postVersion(w http.ResponseWriter, r *http.Request) error {
	in, err := read[versionInput](w, r, jsonMax)
	if err != nil {
		return err
	}
	if err := s.putVersion(r, r.PathValue("id"), in); err != nil {
		return err
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

func (s *Server) patchVersion(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Label, Notes string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	if in.Label != "" {
		if in.Label, err = cleanName(in.Label); err != nil {
			return err
		}
	}
	if in.Notes, err = cleanText(in.Notes); err != nil {
		return err
	}
	if err := s.store.UpdateVersion(r.Context(), r.PathValue("id"), r.PathValue("version"), in.Label, in.Notes); err != nil {
		return err
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

func (s *Server) deleteVersion(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteVersion(r.Context(), r.PathValue("id"), r.PathValue("version")); err != nil {
		return err
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

func (s *Server) patchItem(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Platform string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	if !platforms[in.Platform] {
		return bad("Unknown operating system.")
	}
	if err := s.store.SetPlatform(r.Context(), r.PathValue("id"), r.PathValue("item"), in.Platform); err != nil {
		return err
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteItem(r.Context(), r.PathValue("id"), r.PathValue("item")); err != nil {
		return err
	}
	return s.answerShare(w, r, r.PathValue("id"))
}

// publish is made for scripts: it adds a version to the share with this name and creates the share if needed.
// Doing it twice gives the same result.
func (s *Server) publish(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		versionInput
		Share string
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	name, err := cleanName(in.Share)
	if err != nil {
		return err
	}
	sh, err := s.store.ShareByName(r.Context(), accountOf(r).ID, name)
	created := errors.Is(err, store.ErrNotFound)
	// The same answer for a share that exists and one that does not: the key has no business knowing.
	if uploadKeyOf(r) != nil && (created || err == nil && !mayPublish(r, sh.ID)) {
		return &apiError{status: 403, Code: "forbidden", Message: "This key is not valid for the share “" + name + "”."}
	}
	if created {
		if err := s.fits(""); err != nil {
			return err
		}
		var id string
		if id, err = s.store.CreateShare(r.Context(), accountOf(r).ID, name); err == nil {
			sh, err = s.store.Share(r.Context(), id)
		}
	}
	if err != nil {
		return err
	}
	if err := s.putVersion(r, sh.ID, &in.versionInput); err != nil {
		if created {
			err = errors.Join(err, s.store.DeleteShare(r.Context(), sh.ID))
		}
		return err
	}
	return s.answerShare(w, r, sh.ID)
}

func (s *Server) getStats(w http.ResponseWriter, r *http.Request) error {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 366 {
		days = 30
	}
	share := r.URL.Query().Get("share")
	byDay, byShare, err := s.store.Stats(r.Context(), accountOf(r).ID, share, days)
	if err != nil {
		return err
	}
	out := map[string]any{"days": byDay, "shares": byShare}
	for name, kind := range map[string]string{"links": "link", "countries": "country", "devices": "device"} {
		if out[name], err = s.store.StatsBy(r.Context(), accountOf(r).ID, kind, share, days); err != nil {
			return err
		}
	}
	return ok(w, out)
}

// ─── Cover picture ──────────────────────────────────────────────────

const maxCover = 8 << 20

var coverTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

func (s *Server) coverPath(id string) string { return filepath.Join(s.cfg.DataDir, "covers", id) }

func (s *Server) removeCover(id string) {
	if id != "" {
		if err := os.Remove(s.coverPath(id)); err != nil {
			s.log.Error("cover not deleted", "error", err)
		}
	}
}

func (s *Server) sendCover(w http.ResponseWriter, r *http.Request, sh *store.Share) error {
	if sh.Cover == "" {
		return errNotFound
	}
	f, err := os.Open(s.coverPath(sh.Cover))
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	kind := http.DetectContentType(head[:n])
	if !coverTypes[kind] {
		return errNotFound
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+sh.Cover+`"`)
	http.ServeContent(&counter{ResponseWriter: w, guest: guestOf(r)}, r, "", time.Time{}, f)
	return nil
}

func (s *Server) getCover(w http.ResponseWriter, r *http.Request) error {
	if !mayPublish(r, r.PathValue("id")) {
		return errNotFound
	}
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.sendCover(w, r, sh)
}

func (s *Server) putCover(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(stall))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCover))
	bodyDone(w, r)
	if err != nil {
		return bad("The picture is too large. 8 MB at most.")
	}
	if !coverTypes[http.DetectContentType(data)] {
		return bad("The cover has to be JPEG, PNG or WebP.")
	}
	old := sh.Cover
	sh.Cover = store.NewID()
	if err := os.WriteFile(s.coverPath(sh.Cover), data, 0o600); err != nil {
		return err
	}
	if err := s.store.UpdateShare(r.Context(), sh); err != nil {
		s.removeCover(sh.Cover)
		return err
	}
	s.removeCover(old)
	return s.answerShare(w, r, sh.ID)
}

func (s *Server) deleteCover(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.store.Share(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	old := sh.Cover
	sh.Cover = ""
	if err := s.store.UpdateShare(r.Context(), sh); err != nil {
		return err
	}
	s.removeCover(old)
	return s.answerShare(w, r, sh.ID)
}
