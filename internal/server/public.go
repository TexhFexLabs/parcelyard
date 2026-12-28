package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/ui"
)

const unlockLife = 12 * time.Hour

var (
	errLocked    = &apiError{status: 403, Code: "locked", Message: "This share is blocked."}
	errExpired   = &apiError{status: 410, Code: "expired", Message: "This share has expired."}
	errExhausted = &apiError{status: 410, Code: "exhausted", Message: "The maximum number of downloads has been reached."}
	errPassword  = &apiError{status: 401, Code: "password", Message: "This share needs a password."}
)

// unlocked reports whether the visitor has given the password. That ends when the password changes.
func (s *Server) unlocked(r *http.Request, l *store.Link) bool {
	if l.PasswordHash == "" {
		return true
	}
	hash, good := s.unseal("share "+l.ID, s.cookie(r, "parcelyard_share_"+l.ID))
	return good && hash == store.Hash(l.PasswordHash)
}

// openShare finds the share of a public link and applies the rules of that link, except for the download limit.
func (s *Server) openShare(r *http.Request) (*store.Share, *store.Link, error) {
	sh, l, err := s.store.OpenLink(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, nil, err
	}
	switch l.Status {
	case "locked":
		return nil, nil, errLocked
	case "expired":
		return nil, nil, errExpired
	}
	if s.cfg.Sharing == settings.Password && l.PasswordHash == "" || s.cfg.NoRequests && sh.Kind == "request" {
		return nil, nil, errLocked
	}
	if !s.unlocked(r, l) {
		return sh, l, errPassword
	}
	return sh, l, nil
}

// itemOf finds what a visitor asks for by its id. In a shared folder that is the file itself, as long as it lies there.
func (s *Server) itemOf(ctx context.Context, sh *store.Share, id string) (*store.Item, error) {
	switch {
	case sh.Kind == "files":
		if it := sh.Item(id); it != nil {
			return it, nil
		}
	case sh.Kind == "folder" && sh.FolderID != nil:
		return s.store.FileInside(ctx, *sh.FolderID, id)
	}
	return nil, errNotFound
}

type publicFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Platform string `json:"platform"`
	Preview  string `json:"preview"`
	Thumb    bool   `json:"thumb,omitempty"` // there may be a small picture
	URL      string `json:"url"`

	CreatedAt int64 `json:"createdAt,omitempty"`
}

func publicItem(l *store.Link, it *store.Item) publicFile {
	f := publicFile{ID: it.ID, Name: it.Name, Size: it.Size, SHA256: it.SHA256, Platform: it.Platform,
		URL: "/d/" + l.Slug + "/" + it.ID + "/" + url.PathEscape(it.Name)}
	if l.MaxDownloads == nil { // a preview would get around the limit
		f.Preview, f.Thumb = previewKind(it.Name), hasThumb(it.Name)
	}
	return f
}

type publicVersion struct {
	Label     string       `json:"label"`
	Notes     string       `json:"notes"`
	CreatedAt int64        `json:"createdAt"`
	Files     []publicFile `json:"files"`
	Zip       string       `json:"zip,omitempty"` // all of them together, if there are several
}

func (s *Server) viewShare(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	versions := []publicVersion{}
	for _, v := range sh.Versions {
		if len(v.Items) == 0 {
			continue
		}
		pv := publicVersion{Label: v.Label, Notes: v.Notes, CreatedAt: v.CreatedAt}
		for i := range v.Items {
			pv.Files = append(pv.Files, publicItem(l, &v.Items[i]))
		}
		if len(v.Items) > 1 {
			pv.Zip = "/d/" + l.Slug + "/all/" + v.ID + "/" + url.PathEscape(zipName(sh, &v)+".zip")
		}
		versions = append(versions, pv)
	}
	out := map[string]any{"kind": sh.Kind, "name": sh.Name, "description": sh.Description, "cover": sh.Cover, "accent": sh.Accent, "text": sh.Text,
		"expiresAt": l.ExpiresAt, "versions": versions}
	if l.MaxDownloads != nil && sh.Kind != "request" {
		out["remaining"] = max(0, *l.MaxDownloads-l.DownloadCount)
	}
	if l.PasswordHash != "" {
		out["protected"] = true // other devices cannot fetch the files by themselves
	}
	if pace := s.pace.Load(); pace > 0 {
		out["pace"] = pace
	}
	switch {
	case sh.FolderID == nil:
	case sh.Kind == "folder":
		if out["folder"], err = s.publicFolder(r.Context(), sh, l, *sh.FolderID); err != nil {
			return err
		}
	case sh.Kind == "request":
		if out["request"], err = s.publicRequest(r.Context(), sh); err != nil {
			return err
		}
	}
	if u := s.signedIn(r); u == nil || u.ID != sh.Owner { // the owner looking at it is no visit
		if err := s.store.AddView(r.Context(), s.visit(r, sh, l, "")); err != nil {
			return err
		}
	}
	return ok(w, out)
}

func (s *Server) unlockShare(w http.ResponseWriter, r *http.Request) error {
	if s.origins.Check(r) != nil {
		return errForbidden
	}
	_, l, err := s.openShare(r)
	if err == nil {
		return done(w)
	}
	if !errors.Is(err, errPassword) {
		return err
	}
	in, err := read[struct{ Password string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if err := s.checkSharePassword(r, l, in.Password); err != nil {
		return err
	}
	// Whoever was in here before is counted apart from now on, also when this cookie has run out.
	id, known := s.friend(r, l)
	if !known {
		id = store.NewID()
	}
	s.setCookie(w, r, "parcelyard_friend_"+l.ID, s.seal(friendOf(l), id, deviceLife), deviceLife, http.SameSiteLaxMode)
	s.setCookie(w, r, "parcelyard_share_"+l.ID, s.seal("share "+l.ID, store.Hash(l.PasswordHash), unlockLife), unlockLife, http.SameSiteLaxMode)
	return done(w)
}

// friendOf names the purpose of the cookie for those who knew the password. It holds the password's hash, so a new
// password makes strangers of everybody.
func friendOf(l *store.Link) string { return "friend " + l.ID + " " + store.Hash(l.PasswordHash) }

func (s *Server) friend(r *http.Request, l *store.Link) (id string, known bool) {
	return s.unseal(friendOf(l), s.cookie(r, "parcelyard_friend_"+l.ID))
}

// checkSharePassword knows two kinds. A generated password cannot be guessed, so it needs no limit, and without a limit
// nobody can use one up to keep friends out. A password someone thought up is protected by a limit for everybody. Those
// who have been in with this password have a limit of their own, so strangers cannot use it up.
func (s *Server) checkSharePassword(r *http.Request, l *store.Link, password string) error {
	if auth.Generated(l.PasswordHash) {
		if !auth.CheckGenerated(l.PasswordHash, password) {
			return errWrong
		}
		return nil
	}
	visitor := s.visitor(r)
	all := s.shareAll
	if id, known := s.friend(r, l); known {
		visitor, all = "friend "+id, s.friendAll
	}
	return s.limited(s.shareIP, all, l.ID, visitor, func() (bool, error) {
		if len(password) > 500 {
			return false, nil
		}
		return auth.CheckPassword(r.Context(), l.PasswordHash, password)
	})
}

func (s *Server) viewCover(w http.ResponseWriter, r *http.Request) error {
	sh, _, err := s.openShare(r)
	if err != nil {
		return err
	}
	return s.sendCover(w, r, sh)
}

// seen finds a file for looking at it in the page.
func (s *Server) seen(r *http.Request) (*store.Item, error) {
	it, _, err := s.seenThrough(r)
	return it, err
}

// seenThrough also tells whether the link alone is enough to see it, without a password.
func (s *Server) seenThrough(r *http.Request) (it *store.Item, open bool, err error) {
	sh, l, err := s.openShare(r)
	if err != nil {
		return nil, false, err
	}
	if l.MaxDownloads != nil {
		return nil, false, errNotFound
	}
	it, err = s.itemOf(r.Context(), sh, r.PathValue("item"))
	return it, s.presentable(l), err
}

func (s *Server) viewThumb(w http.ResponseWriter, r *http.Request) error {
	it, err := s.seen(r)
	if err != nil {
		return err
	}
	return s.sendThumb(w, r, it.FileID, it.Name)
}

func (s *Server) viewWave(w http.ResponseWriter, r *http.Request) error {
	it, err := s.seen(r)
	if err != nil {
		return err
	}
	return s.sendWave(w, r, it.FileID, it.Name)
}

func (s *Server) viewPreview(w http.ResponseWriter, r *http.Request) error {
	it, open, err := s.seenThrough(r)
	if err != nil {
		return err
	}
	if kind := previewKind(it.Name); open && (kind == "audio" || kind == "video") {
		// A Chromecast fetches the file by itself, from a page of its own. Anyone with this link could do the same.
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	}
	return s.sendPreview(w, r, it.FileID, it.Name, it.SHA256)
}

// download hands out a file. A download counts when it starts. The browser gets a cookie with it, so resuming after
// a break, or trying again within a few hours, does not count a second time.
func (s *Server) download(w http.ResponseWriter, r *http.Request) error {
	return s.explain(w, r, s.startDownload(w, r))
}

// explain sends someone who clicked an old link to the page of the share, which tells what is wrong.
func (s *Server) explain(w http.ResponseWriter, r *http.Request, err error) error {
	if err != nil && strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/s/"+url.PathEscape(r.PathValue("slug")), http.StatusSeeOther)
		return nil
	}
	return err
}

func (s *Server) startDownload(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	it, err := s.itemOf(ctx, sh, r.PathValue("item"))
	if err != nil {
		return err
	}
	if r.Method == http.MethodHead {
		attach(w, it.Name, it.SHA256)
		_, err := s.sendFile(w, r, it.FileID, it.SHA256)
		return err
	}
	n, probe := s.plan(w, r, it.Size, it.SHA256)
	if n == 0 && it.Size > 0 || probe {
		// Nothing new for the browser, a range behind the end, or only a look at the first bytes: that is no download.
		attach(w, it.Name, it.SHA256)
		_, err := s.sendFile(w, r, it.FileID, it.SHA256)
		return err
	}
	s.sending.Add(1)
	defer s.sending.Done()

	b, err := s.book(w, r, sh, l, it.ID, it.Size, n)
	if err != nil {
		return err
	}
	// Only what anyone with this link may have goes over R2. Rules that need counting are kept here.
	fallback, err := s.store.DefaultChoice(ctx)
	if err != nil {
		s.settle(ctx, b, 0)
		return err
	}
	if s.mirror.MayServe(store.Offer{FileID: it.FileID, ShareID: sh.ID, Size: it.Size, Own: it.Storage, OfShare: sh.Storage, Password: l.PasswordHash != "", Limited: b.limited}, fallback) {
		life := unlockLife
		if l.ExpiresAt != nil {
			life = time.Until(time.Unix(*l.ExpiresAt, 0))
		}
		if link := s.mirror.Link(ctx, it.FileID, it.Name, life); link != "" {
			if b.fresh {
				if err := s.store.AddBytes(ctx, b.visit, it.Size); err != nil {
					return err
				}
			}
			http.Redirect(w, r, link, http.StatusFound)
			return nil
		}
	}
	attach(w, it.Name, it.SHA256)
	sent, err := s.sendWatched(w, r, it.FileID, it.SHA256, b.run)
	s.settle(ctx, b, sent)
	return err
}

// plan works out how many bytes the answer will have, before anything is counted. It leaves only those headers in the
// request that it understands, so that the answer cannot turn out larger. A probe asks for the first two bytes at most,
// which are the same every time.
func (s *Server) plan(w http.ResponseWriter, r *http.Request, size int64, sha string) (n int64, probe bool) {
	tag, h := `"`+sha+`"`, r.Header
	for _, name := range []string{"If-Match", "If-Modified-Since", "If-Unmodified-Since"} {
		h.Del(name)
	}
	if h.Get("If-None-Match") == tag {
		return 0, false
	}
	h.Del("If-None-Match")
	if cond := h.Get("If-Range"); cond != "" && cond != tag {
		h.Del("Range")
	}
	h.Del("If-Range")
	first, last, good := strings.Cut(strings.TrimPrefix(h.Get("Range"), "bytes="), "-")
	if !strings.HasPrefix(h.Get("Range"), "bytes=") || !good || size == 0 {
		h.Del("Range")
		return size, false
	}
	from, err1 := strconv.ParseUint(first, 10, 63)
	to, err2 := strconv.ParseUint(last, 10, 63)
	start, end := int64(from), int64(to)
	switch {
	case first == "" && err2 == nil: // the last bytes
		start, end = max(0, size-end), size-1
		if to == 0 {
			return 0, false
		}
	case err1 == nil && last == "":
		end = size - 1
	case err1 != nil || err2 != nil || end < start: // several ranges or nonsense: the whole file
		h.Del("Range")
		return size, false
	}
	if start >= size {
		return 0, false
	}
	end = min(end, size-1)
	h.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	return end - start + 1, start == 0 && end <= 1 && size > 2
}

// ─── Web interface ──────────────────────────────────────────────────

var indexHTML = sync.OnceValue(func() string {
	b, err := fs.ReadFile(ui.Files(), "index.html")
	if err != nil {
		return ""
	}
	return string(b)
})

// page serves the files of the web interface. Every other path gets its start page, which then routes by itself.
func (s *Server) page(w http.ResponseWriter, r *http.Request) error {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if info, err := fs.Stat(ui.Files(), name); err == nil && !info.IsDir() && name != "index.html" {
		if ui.Hashed(name) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		http.ServeFileFS(w, r, ui.Files(), name)
		return nil
	}
	if path.Ext(name) != "" && !strings.HasPrefix(name, "s/") {
		http.NotFound(w, r)
		return nil
	}
	if name == "admin" || strings.HasPrefix(name, "admin/") {
		if err := s.mayAdmin(r); err != nil {
			s.closed(w, r, err)
			return nil
		}
	}
	index := indexHTML()
	if index == "" {
		http.Error(w, "The web interface is not built in. First: make ui", http.StatusNotImplemented)
		return nil
	}
	nonce := rand.Text()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'nonce-"+nonce+"'; img-src 'self' blob: data:; "+
		"media-src 'self'; font-src 'self'; connect-src 'self'; frame-src 'self'; manifest-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
	title, meta := "Parcelyard", ""
	if slug, found := strings.CutPrefix(name, "s/"); found && s.mayShare(r) == nil {
		title, meta = s.shareMeta(r, slug)
	}
	out := strings.NewReplacer("PARCELYARD_NONCE", nonce, "<title>Parcelyard</title>", "<title>"+html.EscapeString(title)+"</title>"+meta).Replace(index)
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(out))
	return nil
}

// shareMeta gives messengers something to show for a link, unless a rule keeps strangers out.
func (s *Server) shareMeta(r *http.Request, slug string) (title, meta string) {
	sh, l, err := s.store.OpenLink(r.Context(), slug)
	if err != nil || !s.presentable(l) {
		return "Parcelyard", ""
	}
	tag := func(name, value string) string {
		return `<meta property="og:` + name + `" content="` + html.EscapeString(value) + `">`
	}
	meta = tag("title", sh.Name) + tag("site_name", "Parcelyard") + tag("type", "website") + tag("url", s.shareOrigin(r)+"/s/"+l.Slug)
	if first, _, _ := strings.Cut(sh.Description, "\n"); first != "" {
		meta += tag("description", first)
	}
	if sh.Cover != "" {
		meta += tag("image", s.shareOrigin(r)+"/api/share/"+l.Slug+"/cover?v="+sh.Cover)
	} else if card, err := s.cardOf(r.Context(), sh); err == nil {
		meta += tag("image", s.shareOrigin(r)+"/api/share/"+l.Slug+"/card?v="+card.key()) + tag("image:type", "image/png") + tag("image:width", "1200") + tag("image:height", "630")
	}
	return sh.Name, meta + `<meta name="twitter:card" content="summary_large_image">`
}

// presentable: anyone who has the link may see what is behind it right now.
func (s *Server) presentable(l *store.Link) bool {
	return l.Status == "open" && l.PasswordHash == "" && s.cfg.Sharing != settings.Password
}
