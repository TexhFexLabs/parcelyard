package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// A request lets strangers put files into one folder. They see the limits and what they sent themselves, nothing else:
// not the name of the folder, not the other files, and not even that a name was taken. Every upload has a secret of its
// own. It goes back to the browser that started it, and only who knows it may go on, ask or cancel.

const (
	guestStall      = time.Minute      // a part that does not move for so long is given up
	guestUploadLife = 24 * time.Hour   // an unfinished upload may rest for so long
	guestIdle       = 30 * time.Minute // from then on it makes way for a new one
	guestOpen       = 50               // unfinished uploads per request
)

var errFull = &apiError{status: 409, Code: "request_full", Message: "Nothing more fits in here. The agreed amount has been reached."}

func guestIdleSince() int64 { return time.Now().Add(-guestIdle).Unix() }

// guestQuota: that the account behind the request is full is nobody's business. Here nothing fits in any more.
func guestQuota(err error) error {
	if overQuota(err) == errQuota {
		return errFull
	}
	return err
}

// mover lets the part go on as long as bytes arrive.
type mover struct {
	io.Reader
	guest *auth.Guest
	ctl   *http.ResponseController
}

func (m *mover) Read(p []byte) (int, error) {
	n, err := m.Reader.Read(p)
	if n > 0 && !m.guest.Move(func() { m.ctl.SetReadDeadline(time.Now().Add(guestStall)) }) {
		return 0, errLeave
	}
	return n, err
}

type publicRequest struct {
	MaxFile  int64 `json:"maxFile"`
	MaxTotal int64 `json:"maxTotal"`
	MaxFiles int64 `json:"maxFiles"`
	Files    int64 `json:"files"` // how many more fit in
	Bytes    int64 `json:"bytes"`
}

func (s *Server) publicRequest(ctx context.Context, sh *store.Share) (*publicRequest, error) {
	got, err := s.store.Received(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	return &publicRequest{sh.MaxFile, sh.MaxTotal, sh.MaxFiles, max(0, sh.MaxFiles-got.Files), max(0, sh.MaxTotal-got.Bytes)}, nil
}

// guestUpload is what the sender gets to know.
type guestUpload struct {
	ID        string       `json:"id"`
	Token     string       `json:"token,omitempty"` // only in the first answer
	Name      string       `json:"name"`
	Size      int64        `json:"size"`
	ChunkSize int64        `json:"chunkSize"`
	Modified  int64        `json:"modified"`
	State     string       `json:"state"`
	Parts     []store.Part `json:"parts"`
	SHA256    string       `json:"sha256,omitempty"`
}

func viewGuestUpload(u *store.Upload) guestUpload {
	return guestUpload{ID: u.ID, Name: u.Name, Size: u.Size, ChunkSize: u.ChunkSize, Modified: u.Modified, State: u.State, Parts: u.Parts}
}

// openRequest checks the link before anything of the request is read.
func (s *Server) openRequest(r *http.Request) (*store.Share, *store.Link, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && s.origins.Check(r) != nil {
		return nil, nil, errForbidden
	}
	sh, l, err := s.openShare(r)
	if err != nil {
		return nil, nil, err
	}
	if sh.Kind != "request" || sh.FolderID == nil {
		return nil, nil, errNotFound
	}
	return sh, l, nil
}

func (s *Server) ownRequestUpload(r *http.Request) (*store.Upload, error) {
	sh, l, err := s.openRequest(r)
	if err != nil {
		return nil, err
	}
	token := r.Header.Get("X-Upload-Token")
	if token == "" {
		return nil, errNotFound
	}
	return s.store.RequestUpload(r.Context(), sh.ID, l.ID, r.PathValue("id"), token)
}

func (s *Server) postRequestUpload(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.openRequest(r)
	if err != nil {
		return err
	}
	in, err := read[struct {
		Name     string
		Size     int64
		Modified int64
	}](w, r, smallBody)
	if err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if in.Size < 0 {
		return bad("The size of the file is not right.")
	}
	if in.Size > sh.MaxFile {
		return &apiError{status: 413, Code: "too_big", Message: "This file is larger than allowed here."}
	}
	if wait := s.bringIP.Take(s.visitor(r)); wait > 0 {
		return tooMany(wait)
	}
	ctx := r.Context()
	disk, err := s.chooseVolume(ctx, "", *sh.FolderID, in.Size)
	if err != nil {
		return err
	}
	var u *store.Upload
	var token string
	for tries := 0; ; tries++ {
		err = s.withRoom(ctx, sh.Owner, func() (err error) {
			u, token, err = s.store.CreateRequestUpload(ctx, sh, l.ID, name, in.Size, s.cfg.ChunkSize, in.Modified, disk, guestOpen)
			return err
		})
		if !errors.Is(err, store.ErrFull) {
			break
		}
		// Nobody can keep the request full with uploads that do not move: they make way, the oldest first.
		idle, err := s.store.IdleRequestUploads(ctx, sh.ID, guestIdleSince())
		if err != nil {
			return err
		}
		if len(idle) == 0 || tries >= guestOpen {
			return errFull
		}
		if err := s.dropUpload(ctx, idle[0]); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	if err != nil {
		return guestQuota(err)
	}
	if err := s.prepareFile(u); err != nil {
		s.dropUpload(context.WithoutCancel(ctx), u.ID)
		return err
	}
	view := viewGuestUpload(u)
	view.Token = token
	return ok(w, view)
}

func (s *Server) getRequestUpload(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownRequestUpload(r)
	if err != nil {
		return err
	}
	view := viewGuestUpload(u)
	if u.State == "done" {
		// It is what they sent, so its checksum is no secret to them. The file may be gone or replaced by now.
		if f, err := s.store.File(r.Context(), u.ID); err == nil {
			view.SHA256 = f.SHA256
		}
	}
	return ok(w, view)
}

func (s *Server) putRequestPart(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownRequestUpload(r)
	if err != nil {
		return err
	}
	return s.receivePart(w, r, u)
}

func (s *Server) completeRequestUpload(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownRequestUpload(r)
	if err != nil {
		return err
	}
	in, err := read[struct{ SHA256 string }](w, r, smallBody)
	if err != nil {
		return err
	}
	if err := s.completeParts(r.Context(), u, in.SHA256); err != nil {
		return guestQuota(err)
	}
	return writeJSON(w, http.StatusAccepted, viewGuestUpload(u))
}

// deleteRequestUpload cancels what is not finished. What has arrived belongs to the owner.
func (s *Server) deleteRequestUpload(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownRequestUpload(r)
	if err != nil {
		return err
	}
	if u.State != "open" && u.State != "failed" {
		return &apiError{status: 409, Code: "not_open", Message: "This upload has already arrived."}
	}
	if err := s.dropUpload(r.Context(), u.ID); err != nil {
		return err
	}
	return done(w)
}
