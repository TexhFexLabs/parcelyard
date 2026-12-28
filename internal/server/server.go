// Package server answers all requests: the management API, the public shares and the web interface.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type Server struct {
	cfg     *config.Config
	store   *store.Store
	log     *slog.Logger
	mux     *http.ServeMux
	mirror  *r2.Mirror
	access  *auth.Access
	origins *http.CrossOriginProtection
	secret  []byte // signs the cookies that open password protected shares

	ways   []way    // every management route, see allow
	others []string // and all the rest, for the test that knows them all

	userIP, userAll *auth.Limiter // like loginIP and loginAll, for all other accounts together
	queue, turn     chan struct{} // see queued

	loginIP, loginAll, shareIP, shareAll, friendAll, freshIP, bringIP *auth.Limiter
	rooms                                                             rooms

	used          usedChallenges
	sending       sync.WaitGroup
	running       transfers
	pace          atomic.Int64 // bytes per second that the way out has shown lately
	cards         cards
	writing       partBook // parts being received right now
	live          liveBook
	checking      movement // the upload that is being read back
	gauge         gauge
	finishCh      chan struct{}
	moveCh        chan struct{}
	moving        movement
	alive         aliveBook
	thumbing      chan struct{} // held while a small picture is made
	guestThumbing chan struct{} // held by the one stranger whose picture is next
	work          sync.WaitGroup
	settings      *settings.File
	stop          func()
	connected     Ways
	job           cloudJob
	run           string
	updates       updates
	stopMirror    func() // ends copying to R2 until the next start
	r2Transport   http.RoundTripper
	cloudBase     string // for tests, like the next one
	outsideClient *http.Client
}

type Options struct {
	Config      *config.Config
	Store       *store.Store
	Log         *slog.Logger
	R2Transport http.RoundTripper // for tests
	Settings    *settings.File
	// Stop is called when the server has to stop: to start again with other settings, or because everything is to be
	// deleted, see package wipe.
	Stop func()
	// Version is the one that is running, dev if somebody has built it themselves.
	Version string
	Ways    Ways // how it is going with the ways to the outside
}

func New(ctx context.Context, o Options) (*Server, error) {
	if o.Settings == nil {
		var err error
		if o.Settings, err = settings.Open(o.Config.DataDir); err != nil {
			return nil, err
		}
	}
	s := &Server{
		cfg: o.Config, store: o.Store, log: o.Log, mux: http.NewServeMux(),
		origins: http.NewCrossOriginProtection(), finishCh: make(chan struct{}, 1), moveCh: make(chan struct{}, 1), thumbing: make(chan struct{}, 1), guestThumbing: make(chan struct{}, 1),
		loginIP: auth.NewLimiter(5, time.Hour, 10*time.Minute), loginAll: auth.NewLimiter(50, 30*time.Second, time.Minute),
		userIP: auth.NewLimiter(5, time.Hour, 10*time.Minute), userAll: auth.NewLimiter(50, 30*time.Second, time.Minute),
		queue: make(chan struct{}, 8), turn: make(chan struct{}, 1),
		shareIP: auth.NewLimiter(8, 15*time.Minute, 5*time.Minute), shareAll: auth.NewLimiter(50, 30*time.Second, time.Minute),
		friendAll: auth.NewLimiter(50, 30*time.Second, time.Minute),
		freshIP:   auth.NewLimiter(200, time.Minute, 3*time.Second), // new downloads per address
		bringIP:   auth.NewLimiter(200, time.Minute, 3*time.Second), // new uploads for requests per address
		rooms:     newRooms(), settings: o.Settings, run: store.NewID(), stop: o.Stop, connected: o.Ways, r2Transport: o.R2Transport,
	}
	s.updates.own = o.Version
	if s.cfg.MainName == "" {
		s.cfg.MainName = "server"
	}
	for _, v := range s.volumes() {
		for _, dir := range []string{"blobs", "uploads"} {
			if err := os.MkdirAll(filepath.Join(v.Dir, dir), 0o700); err != nil {
				return nil, err
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(s.cfg.DataDir, "covers"), 0o700); err != nil {
		return nil, err
	}
	for _, u := range []*url.URL{s.cfg.ShareURL, s.cfg.AdminURL} {
		if u != nil {
			if err := s.origins.AddTrustedOrigin(u.Scheme + "://" + u.Host); err != nil {
				return nil, err
			}
		}
	}
	secret, err := s.store.Setting(ctx, "cookie_secret")
	if err == nil && secret == "" {
		secret = store.NewID() + store.NewID()
		err = s.store.SetSetting(ctx, "cookie_secret", secret)
	}
	if err != nil {
		return nil, err
	}
	s.secret = []byte(secret)
	if s.cfg.AccessTeam != "" {
		s.access = &auth.Access{Team: s.cfg.AccessTeam, Audience: s.cfg.AccessAudience}
	}
	if s.mirror, err = r2.New(s.cfg.R2, s.store, s.blobPath, s.log, o.R2Transport); err != nil {
		return nil, err
	}
	// Transfers that a crash cut off will not end any more.
	if err := s.store.ReleaseHeld(ctx); err != nil {
		return nil, err
	}
	s.routes()
	return s, nil
}

// Start runs the background work until ctx ends. Wait returns when it has stopped.
func (s *Server) Start(ctx context.Context) {
	copying, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	s.stopMirror = func() { cancel(); <-stopped }
	s.work.Go(func() { defer close(stopped); defer cancel(); s.mirror.Run(copying) })
	s.work.Go(func() { s.finishUploads(ctx) })
	s.work.Go(func() { s.moveFiles(ctx) })
	s.work.Go(func() { s.watchSpace(ctx) })
	s.work.Go(func() { s.watchWipe(ctx) })
	s.updates.ctx = ctx
	s.work.Go(func() { s.watchUpdates(ctx) })
	s.work.Go(func() {
		for {
			s.tidy(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	})
}

func (s *Server) Wait() { s.work.Wait() }

// Sent waits until every download that has ended is booked, but not for ever.
func (s *Server) Sent(limit time.Duration) {
	done := make(chan struct{})
	go func() { s.sending.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (s *Server) tidy(ctx context.Context) {
	if err := s.store.Tidy(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
	stale, err := s.store.StaleUploads(ctx, time.Now().Add(-s.cfg.UploadTTL).Unix())
	if err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
	// What strangers left unfinished goes sooner, because it takes up the room of the request.
	idle, err := s.store.IdleRequestUploads(ctx, "", time.Now().Add(-guestUploadLife).Unix())
	if err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
	for _, id := range append(stale, idle...) {
		s.dropUpload(ctx, id)
	}
	// Leftovers of uploads whose folder was deleted.
	for _, v := range s.volumes() {
		dir := filepath.Join(v.Dir, "uploads")
		parts, _ := os.ReadDir(dir)
		for _, p := range parts {
			info, err := p.Info()
			if err != nil || time.Since(info.ModTime()) < time.Hour {
				continue
			}
			// Copies that are read back from the disk, see move and tree.go. For a large file that takes hours.
			if strings.Contains(p.Name(), "-") && time.Since(info.ModTime()) < 24*time.Hour {
				continue
			}
			if _, err := s.store.Upload(ctx, p.Name()); errors.Is(err, store.ErrNotFound) {
				os.Remove(filepath.Join(dir, p.Name()))
			}
		}
	}
	old, err := s.store.TrashedBefore(ctx, time.Now().Add(-trashLife).Unix())
	for _, id := range old {
		err = errors.Join(err, s.purge(ctx, id))
	}
	gone, err2 := s.store.DropOldHistory(ctx)
	s.removeBlobs(gone...)
	if err = errors.Join(err, err2); err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
	if err := s.tidyHandovers(); err != nil {
		s.log.Error("cleaning up", "error", err)
	}
	s.tidyFound(ctx)
}

// level says who may call a management route.
type level int

const (
	open      level = iota // before signing in
	uploadKey              // signed in, or any API key; an upload key only reaches its own things, see uploadKeyOf
	fullKey                // signed in, or an API key with full rights
	signedIn               // signed in with the browser only
)

type handler func(http.ResponseWriter, *http.Request) error

// admin adds a management route. Without a rule only the admin may use it, see area.go.
func (s *Server) admin(pattern string, lv level, h handler, rules ...wayRule) {
	way := newWay(pattern, lv, rules)
	s.ways = append(s.ways, way)
	method, path, _ := strings.Cut(pattern, " ")
	s.mux.Handle(method+" /api/admin"+path, route(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r, err := s.authorize(r, lv)
		if err != nil || lv == open {
			var guest *auth.Guest
			if r, guest = s.enter(w, r, s.rooms.admin); guest == nil {
				return
			}
			defer guest.Leave()
		}
		if err == nil {
			err = s.allow(r, &way)
		}
		if err == nil {
			err = h(w, r)
		}
		if err != nil {
			s.fail(w, r, err)
		}
	}))
}

func (s *Server) public(pattern string, room *auth.Room, h handler) {
	s.others = append(s.others, pattern)
	ofShare := strings.Contains(pattern, "{slug}")
	s.mux.Handle(pattern, route(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		r, guest := s.enter(w, r, room)
		if guest == nil {
			return
		}
		defer guest.Leave()
		var err error
		if ofShare {
			err = s.mayShare(r)
		}
		if err == nil {
			err = h(w, r)
		}
		if err != nil {
			s.fail(w, r, err)
		}
	}))
}

func (s *Server) routes() {
	s.admin("GET /status", open, s.getStatus)
	s.admin("POST /setup", open, s.postSetup)
	s.admin("POST /login", open, s.postLogin)
	s.admin("POST /login/passkey/begin", open, s.beginPasskeyLogin)
	s.admin("POST /login/passkey/finish", open, s.finishPasskeyLogin)
	s.admin("POST /logout", open, s.postLogout)
	s.admin("POST /invite", open, s.lookAtInvite)
	s.admin("POST /invite/accept", open, s.acceptInvite)
	s.admin("POST /invite/passkey/begin", open, s.beginInvitePasskey)
	s.admin("POST /invite/passkey/finish", open, s.finishInvitePasskey)

	s.admin("GET /account", signedIn, s.getAccount, everyone)
	s.admin("PUT /password", signedIn, s.putPassword, everyone)
	s.admin("DELETE /sessions", signedIn, s.deleteSessions, everyone)
	s.admin("POST /passkeys/begin", signedIn, s.beginPasskey, everyone)
	s.admin("POST /passkeys/finish", signedIn, s.finishPasskey, everyone)
	s.admin("DELETE /passkeys/{id}", signedIn, s.deletePasskey, everyone, also("id"))
	s.admin("POST /keys", signedIn, s.postKey, members)
	s.admin("DELETE /keys/{id}", signedIn, s.deleteKey, everyone, its(ownKey))
	s.admin("GET /system", uploadKey, s.getSystem, everyone)
	s.admin("GET /wipe", signedIn, s.getWipe)

	s.admin("GET /connection", signedIn, s.getConnection)
	s.admin("PUT /connection", signedIn, s.putConnection)
	s.admin("GET /connection/template/{kind}", signedIn, s.getProxyTemplate, also("kind"))
	s.admin("POST /connection/outside", signedIn, s.lookFromOutside)
	s.admin("PUT /limits", signedIn, s.putLimits)
	s.admin("PUT /r2", signedIn, s.putR2)
	s.admin("DELETE /r2", signedIn, s.deleteR2)
	s.admin("GET /update", signedIn, s.getUpdate)
	s.admin("PUT /update", signedIn, s.putUpdate)
	s.admin("POST /update/check", signedIn, s.postUpdateCheck)
	s.admin("POST /update/install", signedIn, s.postUpdateInstall)
	s.admin("GET /cloudflare", signedIn, s.getCloud)
	s.admin("POST /cloudflare/zones", signedIn, s.cloudZones)
	s.admin("POST /cloudflare/look", signedIn, s.cloudLook)
	s.admin("POST /cloudflare/apply", signedIn, s.cloudApply)
	s.admin("POST /cloudflare/certificates", signedIn, s.cloudRefill)
	s.admin("POST /cloudflare/remove", signedIn, s.cloudRemove)
	s.admin("GET /devices", signedIn, s.getDevices)
	s.admin("POST /devices", signedIn, s.postDevice)
	s.admin("GET /devices/{id}/link", signedIn, s.getDeviceLink, also("id"))
	s.admin("POST /devices/{id}/block", signedIn, s.blockDevice, also("id"))
	s.admin("DELETE /devices/{id}", signedIn, s.deleteDevice, also("id"))
	s.admin("POST /wipe", signedIn, s.postWipe)

	s.admin("GET /users", signedIn, s.getUsers)
	s.admin("POST /users", signedIn, s.postUser)
	s.admin("PATCH /users/{id}", signedIn, s.patchUser, also("id"))
	s.admin("DELETE /users/{id}", signedIn, s.deleteUser, also("id"))
	s.admin("POST /users/{id}/invite", signedIn, s.postInvite, also("id"))
	s.admin("DELETE /users/{id}/invite", signedIn, s.deleteInvite, also("id"))

	s.admin("GET /browse", fullKey, s.getBrowse, everyone)
	s.admin("GET /files", uploadKey, s.findFiles, everyone)
	s.admin("GET /files/{id}", uploadKey, s.getFile, everyone, its(ownFile))
	s.admin("GET /files/{id}/download", fullKey, s.downloadFile, everyone, its(ownFile))
	s.admin("GET /files/{id}/preview", fullKey, s.previewFile, everyone, its(ownFile))
	s.admin("PATCH /files/{id}", fullKey, s.patchFile, members, its(ownFile))
	s.admin("PUT /files/{id}/storage", uploadKey, s.putFileStorage, its(ownFileOrUpload))
	s.admin("PUT /storage", fullKey, s.putDefaultStorage)
	s.admin("PUT /volume", fullKey, s.putDefaultVolume)
	s.admin("PUT /files/{id}/volume", fullKey, s.putFileVolume, its(ownFile))
	s.admin("PUT /folders/{id}/volume", fullKey, s.putFolderVolume, its(ownFolder))
	s.admin("GET /files/{id}/history", fullKey, s.getHistory, everyone, its(ownFile))
	s.admin("POST /files/{id}/history/{earlier}", fullKey, s.bringBack, members, its(ownFile), also("earlier"))
	s.admin("POST /deletion", fullKey, s.postDeletion, members)
	s.admin("GET /trash", fullKey, s.getTrash, members)
	s.admin("DELETE /trash", fullKey, s.emptyTrash, members)
	s.admin("POST /trash/{id}/restore", fullKey, s.restore, members, its(ownTrashed))
	s.admin("DELETE /trash/{id}", fullKey, s.deleteTrashed, members, its(ownTrashed))
	s.admin("DELETE /files/{id}", fullKey, s.deleteFile, members, its(ownFile))
	s.admin("GET /files/{id}/thumb", fullKey, s.thumbFile, everyone, its(ownFile))
	s.admin("GET /files/{id}/wave", fullKey, s.waveFile, everyone, its(ownFile))
	s.admin("GET /files/{id}/shares", fullKey, s.getFileShares, members, its(ownFile))
	s.admin("POST /files/tags", fullKey, s.tagFiles, members)
	s.admin("GET /search", fullKey, s.getSearch, everyone)
	s.admin("GET /tags", fullKey, s.getTags, everyone)
	s.admin("POST /tags", fullKey, s.postTag, members)
	s.admin("PUT /tags/{id}", fullKey, s.putTag, members, its(ownTag))
	s.admin("DELETE /tags/{id}", fullKey, s.deleteTag, members, its(ownTag))
	s.admin("GET /folders", fullKey, s.getBranches, everyone)
	s.admin("POST /folders", fullKey, s.postFolder, members)
	s.admin("POST /folders/ensure", uploadKey, s.ensureFolder, members)
	s.admin("PATCH /folders/{id}", fullKey, s.patchFolder, members, its(ownFolder))
	s.admin("DELETE /folders/{id}", fullKey, s.deleteFolder, members, its(ownFolder))

	s.admin("GET /people", fullKey, s.getPeople, members)
	s.admin("GET /files/{id}/given", fullKey, s.getFileGiven, members, its(ownFile))
	s.admin("PUT /files/{id}/given", fullKey, s.putFileGiven, members, its(ownFile))
	s.admin("GET /folders/{id}/given", fullKey, s.getFolderGiven, members, its(ownFolder))
	s.admin("PUT /folders/{id}/given", fullKey, s.putFolderGiven, members, its(ownFolder))
	s.admin("GET /given", fullKey, s.getGiven, everyone)
	s.admin("GET /given/folders/{id}", fullKey, s.getGivenFolder, everyone, its(givenFolder))
	s.admin("GET /given/files/{id}/download", fullKey, s.downloadFile, everyone, its(givenFile))
	s.admin("GET /given/files/{id}/preview", fullKey, s.previewFile, everyone, its(givenFile))
	s.admin("GET /given/files/{id}/thumb", fullKey, s.thumbFile, everyone, its(givenFile))
	s.admin("GET /given/files/{id}/wave", fullKey, s.waveFile, everyone, its(givenFile))

	s.admin("GET /uploads", uploadKey, s.getUploads, members)
	s.admin("POST /uploads", uploadKey, s.postUpload, members)
	s.admin("GET /uploads/{id}", uploadKey, s.getUpload, members, its(ownUpload))
	s.admin("PUT /uploads/{id}/parts/{part}", uploadKey, s.putPart, members, its(ownUpload), also("part"))
	s.admin("POST /uploads/{id}/complete", uploadKey, s.completeUpload, members, its(ownUpload))
	s.admin("DELETE /uploads/{id}", uploadKey, s.deleteUpload, members, its(ownUpload))

	s.admin("GET /shares", uploadKey, s.getShares, members)
	s.admin("POST /shares", fullKey, s.postShare, members)
	s.admin("GET /shares/{id}", uploadKey, s.getShare, members, its(ownShare))
	s.admin("PATCH /shares/{id}", fullKey, s.patchShare, members, its(ownShare))
	s.admin("DELETE /shares/{id}", fullKey, s.deleteShare, members, its(ownShare))
	s.admin("POST /shares/{id}/new-link", fullKey, s.newLink, members, its(ownShare))
	s.admin("POST /shares/quick", fullKey, s.postQuickShare, members)
	s.admin("POST /shares/{id}/links", fullKey, s.postLink, members, its(ownShare))
	s.admin("PATCH /shares/{id}/links/{link}", fullKey, s.patchLink, members, its(ownShare), also("link"))
	s.admin("DELETE /shares/{id}/links/{link}", fullKey, s.deleteLink, members, its(ownShare), also("link"))
	s.admin("POST /shares/{id}/links/{link}/new-link", fullKey, s.renewLink, members, its(ownShare), also("link"))
	s.admin("GET /shares/{id}/cover", uploadKey, s.getCover, members, its(ownShare))
	s.admin("PUT /shares/{id}/cover", fullKey, s.putCover, members, its(ownShare))
	s.admin("DELETE /shares/{id}/cover", fullKey, s.deleteCover, members, its(ownShare))
	s.admin("POST /shares/{id}/versions", fullKey, s.postVersion, members, its(ownShare))
	s.admin("PATCH /shares/{id}/versions/{version}", fullKey, s.patchVersion, members, its(ownShare), also("version"))
	s.admin("DELETE /shares/{id}/versions/{version}", fullKey, s.deleteVersion, members, its(ownShare), also("version"))
	s.admin("PATCH /shares/{id}/items/{item}", fullKey, s.patchItem, members, its(ownShare), also("item"))
	s.admin("DELETE /shares/{id}/items/{item}", fullKey, s.deleteItem, members, its(ownShare), also("item"))
	s.admin("POST /publish", uploadKey, s.publish, members)
	s.admin("GET /stats", fullKey, s.getStats, members)

	s.admin("GET /storage", fullKey, s.getSpace)
	s.admin("GET /transfers", fullKey, s.getTransfers)
	s.admin("DELETE /transfers/{kind}/{id}", fullKey, s.stopTransfer, also("kind", "id"))
	s.admin("PUT /home-line", fullKey, s.putHomeLine)
	s.admin("POST /speed/volumes/{name}", fullKey, s.measureVolume, also("name"))
	s.admin("POST /speed/r2", fullKey, s.measureR2)
	s.admin("POST /speed/line", fullKey, s.startLine)
	s.admin("GET /speed/line/{run}/down", fullKey, s.lineDown, also("run"))
	s.admin("POST /speed/line/{run}/up", fullKey, s.lineUp, also("run"))
	s.admin("POST /speed/line/{run}/end", fullKey, s.endLine, also("run"))

	s.public("GET /api/hello/{nonce}", s.rooms.pages, s.getHello)
	s.public("GET /api/device/{token}", s.rooms.pages, s.viewHandover)
	s.public("GET /cloudflare-token", s.rooms.pages, s.toToken)
	s.public("POST /api/device/{token}", s.rooms.unlock, s.openHandover)
	s.public("GET /api/device/{token}/{ticket}/{form}", s.rooms.pages, s.fetchHandover)

	s.public("GET /api/share/{slug}", s.rooms.pages, s.viewShare)
	s.public("POST /api/share/{slug}/unlock", s.rooms.unlock, s.unlockShare)
	s.public("GET /api/share/{slug}/cover", s.rooms.pictures, s.viewCover)
	s.public("GET /api/share/{slug}/files/{item}/preview", s.rooms.pictures, s.viewPreview)
	s.public("GET /api/share/{slug}/files/{item}/thumb", s.rooms.pictures, s.viewThumb)
	s.public("GET /api/share/{slug}/files/{item}/wave", s.rooms.pictures, s.viewWave)
	s.public("GET /d/{slug}/{item}/{name}", s.rooms.downloads, s.download)
	s.public("GET /api/share/{slug}/card", s.rooms.pictures, s.viewCard)
	s.public("GET /api/share/{slug}/folders/{folder}", s.rooms.pages, s.viewFolder)
	s.public("GET /d/{slug}/zip/{folder}/{name}", s.rooms.downloads, s.downloadZip)
	s.public("GET /d/{slug}/all/{version}/{name}", s.rooms.downloads, s.downloadAll)
	s.public("GET /api/status", s.rooms.pages, s.getPublicStatus)
	s.public("POST /api/share/{slug}/uploads", s.rooms.requests, s.postRequestUpload)
	s.public("GET /api/share/{slug}/uploads/{id}", s.rooms.requests, s.getRequestUpload)
	s.public("PUT /api/share/{slug}/uploads/{id}/parts/{part}", s.rooms.incoming, s.putRequestPart)
	s.public("POST /api/share/{slug}/uploads/{id}/complete", s.rooms.requests, s.completeRequestUpload)
	s.public("DELETE /api/share/{slug}/uploads/{id}", s.rooms.requests, s.deleteRequestUpload)
	s.public("GET /api/progress/{number}", s.rooms.pages, s.getProgress)
	s.mux.Handle("GET /healthz", route(s.health))
	s.public("GET /api/", s.rooms.pages, func(http.ResponseWriter, *http.Request) error { return errNotFound })
	s.public("GET /", s.rooms.pages, s.page)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if _, err := s.store.Setting(r.Context(), "cookie_secret"); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Write([]byte("ok\n"))
}

// authorize checks the way in, Cloudflare Access (if set up), then the API key or the session.
func (s *Server) authorize(r *http.Request, lv level) (*http.Request, error) {
	if err := s.mayAdmin(r); err != nil {
		return r, err
	}
	if s.access != nil && doorOf(r) == TunnelDoor {
		if err := s.access.Check(r); err != nil {
			return r, errAccess
		}
	}
	if raw := r.Header.Get("Authorization"); raw != "" {
		secret, ok := strings.CutPrefix(raw, "Bearer ")
		if !ok || lv == open || lv == signedIn {
			return r, errUnauthorized
		}
		key, err := s.store.CheckAPIKey(r.Context(), secret)
		if errors.Is(err, store.ErrNotFound) {
			return r, errUnauthorized
		}
		if err != nil {
			return r, err
		}
		if key.Scope != "full" {
			if lv == fullKey {
				return r, errForbidden
			}
			r = withKey(r, key)
		}
		return withAccount(r, key.User), nil
	}
	// From here on the browser's cookie counts, so foreign pages must be kept out.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if s.origins.Check(r) != nil || r.Header.Get("X-Parcelyard") == "" {
			return r, errForbidden
		}
	}
	if lv == open {
		return r, nil
	}
	if u := s.signedIn(r); u != nil {
		return withAccount(r, u), nil
	}
	return r, errUnauthorized
}

func cookieName(r *http.Request, name string) string {
	if secure(r) {
		return "__Host-" + name
	}
	return name
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, name, value string, life time.Duration, site http.SameSite) {
	c := &http.Cookie{Name: cookieName(r, name), Value: value, Path: "/", HttpOnly: true, Secure: secure(r), SameSite: site, MaxAge: int(life.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) cookie(r *http.Request, name string) string {
	c, err := r.Cookie(cookieName(r, name))
	if err != nil {
		return ""
	}
	return c.Value
}

// signedIn returns the account of the browser, or nil.
func (s *Server) signedIn(r *http.Request) *store.User {
	token := s.cookie(r, "parcelyard_session")
	if token == "" {
		return nil
	}
	u, err := s.store.SessionUser(r.Context(), token)
	if err != nil {
		return nil
	}
	return u
}

// ─── Answers ────────────────────────────────────────────────────────

type apiError struct {
	status  int
	Code    string `json:"error"`
	Message string `json:"message"`
	Retry   int    `json:"retryAfter,omitempty"`
}

func (e *apiError) Error() string { return e.Code }

var (
	errNotFound     = &apiError{status: 404, Code: "not_found", Message: "Not found."}
	errExists       = &apiError{status: 409, Code: "exists", Message: "This name already exists here."}
	errUnauthorized = &apiError{status: 401, Code: "unauthorized", Message: "Not signed in, or the API key is not valid."}
	errForbidden    = &apiError{status: 403, Code: "forbidden", Message: "You are not allowed to do that."}
	errCertificate  = &apiError{status: 403, Code: "certificate", Message: "This device has no client certificate for the administration."}
	errAccess       = &apiError{status: 403, Code: "access", Message: "Cloudflare Access did not confirm this request."}
	errWrong        = &apiError{status: 403, Code: "wrong_password", Message: "The password is not correct."}
	errName         = &apiError{status: 400, Code: "bad_name", Message: "This name is not possible."}
)

func bad(message string) error { return &apiError{status: 400, Code: "bad_request", Message: message} }

func tooMany(wait time.Duration) error {
	return &apiError{status: 429, Code: "too_many", Message: "Too many attempts. Please wait.", Retry: int(wait.Seconds()) + 1}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	switch {
	case errors.As(err, &ae):
	case errors.Is(err, store.ErrNotFound), errors.Is(err, os.ErrNotExist):
		ae = errNotFound
	case errors.Is(err, store.ErrExists):
		ae = errExists
	case errors.Is(err, context.Canceled):
		return
	default:
		// The route pattern, not the path: links to shares do not belong into a log.
		s.log.Error("request failed", "route", r.Pattern, "error", err)
		ae = &apiError{status: 500, Code: "internal", Message: "Internal error. The log has the details."}
	}
	if r.ContentLength != 0 {
		// Do not wait long for a body nobody wants any more.
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(time.Second))
	}
	if ae.Retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(ae.Retry))
	}
	writeJSON(w, ae.status, ae)
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) // the visitor has gone if this fails
	return nil
}

func ok(w http.ResponseWriter, v any) error { return writeJSON(w, http.StatusOK, v) }

func done(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// read decodes a JSON body of limited size. Everything that can be refused without the body has to be checked before.
func read[T any](w http.ResponseWriter, r *http.Request, limit int64) (*T, error) {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); ct != "application/json" {
		return nil, &apiError{status: 415, Code: "bad_request", Message: "JSON is expected."}
	}
	if r.ContentLength > limit {
		return nil, &apiError{status: 413, Code: "bad_request", Message: "The request is too large."}
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	v := new(T)
	if err := d.Decode(v); err != nil {
		return nil, bad("The request is not valid JSON: " + err.Error())
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, bad("The request is not valid JSON.")
	}
	bodyDone(w, r)
	return v, nil
}
