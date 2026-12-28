package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// An upload is cut into parts of a fixed size. Each part is written straight to its place in the target file and
// only counts once its checksum matches. After a break the client asks which parts are there and sends the rest.
// At the end the whole file is read back once: that yields its checksum and proves every part on disk.

const maxFile = 5 << 40

// ownUpload finds the upload of the address, if this request may touch it.
func (s *Server) ownUpload(r *http.Request) (*store.Upload, error) {
	u, err := s.store.Upload(r.Context(), r.PathValue("id"))
	if err == nil && !mine(r, u.KeyID) {
		return nil, errNotFound
	}
	return u, err
}

func (s *Server) getUploads(w http.ResponseWriter, r *http.Request) error {
	open, err := s.store.UploadsOf(r.Context(), accountOf(r).ID, "open")
	if err != nil {
		return err
	}
	if open, err = s.store.OwnUploads(r.Context(), open); err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(u store.Upload) bool { return !mine(r, u.KeyID) })
	for i := range open {
		outwardUpload(r, &open[i])
	}
	return ok(w, open)
}

func (s *Server) getUpload(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownUpload(r)
	if err != nil {
		return err
	}
	return ok(w, outwardUpload(r, u))
}

func (s *Server) postUpload(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Folder   *string
		Name     string
		Size     int64
		Modified int64
		Storage  string // where to keep the file, empty: like the default
		Volume   string // which disk, empty: like the folder or the default
		Replace  bool   // take the place of a file with the same name
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if in.Size < 0 || in.Size > maxFile {
		return bad("The size of the file is not right.")
	}
	if !store.ValidChoice(in.Storage) {
		return bad("Storage: server, r2, auto, or empty for the default.")
	}
	if who := accountOf(r); !who.IsAdmin() && in.Storage+in.Volume != "" {
		return errPlace
	}
	if _, known := s.volume(in.Volume); in.Volume != "" && !known {
		return bad("This disk does not exist.")
	}
	parent, err := s.placeFor(r, in.Folder)
	if err != nil {
		return err
	}
	disk, err := s.chooseVolume(r.Context(), in.Volume, parent.folder(), in.Size)
	if err != nil {
		return err
	}
	// Once the upload is entered it needs its file as well, also if the browser goes away in between.
	ctx := context.WithoutCancel(r.Context())
	var u *store.Upload
	err = s.withRoom(ctx, accountOf(r).ID, func() (err error) {
		u, err = s.store.CreateUpload(ctx, keyID(r), parent.folder(), name, in.Size, s.cfg.ChunkSize, in.Modified)
		return err
	})
	if err != nil {
		return overQuota(err)
	}
	err = s.store.SetVolume(ctx, u.ID, disk)
	if err == nil && in.Replace {
		err = s.store.ReplaceOnFinish(ctx, u.ID)
	}
	if err == nil && in.Storage != store.Inherit {
		err = s.store.SetFileChoice(ctx, u.ID, in.Storage)
	}
	if err == nil {
		err = s.prepareFile(u)
	}
	if err != nil {
		s.dropUpload(ctx, u.ID)
		return err
	}
	return ok(w, outwardUpload(r, u))
}

// errPlace: disks and R2 are the business of the admin.
var errPlace = &apiError{status: 403, Code: "forbidden", Message: "The admin decides where files are kept."}

// prepareFile makes the file into which the parts go.
func (s *Server) prepareFile(u *store.Upload) error {
	f, err := os.OpenFile(s.uploadPath(u.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(f.Truncate(u.Size), f.Close())
}

func (s *Server) putPart(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownUpload(r)
	if err != nil {
		return err
	}
	return s.receivePart(w, r, u)
}

var errNotOpen = &apiError{status: 409, Code: "not_open", Message: "This upload does not accept any more parts."}

// partBook knows which parts are being written right now. The same part twice at once would mix the bytes of both on
// disk. And an upload may only be completed when none is on its way: whoever still has the file open could change it
// after it has been checked.
type partBook struct {
	mu   sync.Mutex
	open map[string]map[int64]bool // per upload; closed ones have the key and no map
}

func (b *partBook) begin(id string, idx int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	parts, there := b.open[id]
	if there && parts == nil || parts[idx] {
		return false
	}
	if !there {
		if b.open == nil {
			b.open = map[string]map[int64]bool{}
		}
		parts = map[int64]bool{}
		b.open[id] = parts
	}
	parts[idx] = true
	return true
}

func (b *partBook) end(id string, idx int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if delete(b.open[id], idx); len(b.open[id]) == 0 {
		delete(b.open, id)
	}
}

// close keeps new parts out until reopen. It fails while one is on its way.
func (b *partBook) close(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, there := b.open[id]; there {
		return false
	}
	if b.open == nil {
		b.open = map[string]map[int64]bool{}
	}
	b.open[id] = nil
	return true
}

func (b *partBook) reopen(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.open, id)
}

// receivePart is the same for the owner and for strangers who answer a request. These have to keep moving.
func (s *Server) receivePart(w http.ResponseWriter, r *http.Request, u *store.Upload) error {
	idx, err := strconv.ParseInt(r.PathValue("part"), 10, 64)
	if err != nil || idx < 0 || idx >= u.PartCount() {
		return errNotFound
	}
	if u.State != "open" {
		return errNotOpen
	}
	size := u.PartSize(idx)
	if r.ContentLength >= 0 && r.ContentLength != size {
		return bad("The part has the wrong length.")
	}
	if !s.writing.begin(u.ID, idx) {
		return &apiError{status: 409, Code: "busy", Message: "This part is already being transferred.", Retry: 1}
	}
	defer s.writing.end(u.ID, idx)
	// The upload may have been completed since it was looked up. From here on it cannot.
	if now, err := s.store.Upload(r.Context(), u.ID); err != nil {
		return err
	} else if now.State != "open" {
		return errNotOpen
	}
	arrived, over := s.live.part(u.ID, visitorCountry(r))
	defer over()
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(r.Body, arrived), r.Body}

	f, err := os.OpenFile(s.uploadPath(u.ID), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	patience := stall
	var body io.Reader = http.MaxBytesReader(w, r.Body, size)
	if g := guestOf(r); g != nil {
		patience = guestStall
		body = &mover{body, g, http.NewResponseController(w)}
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(patience))
	sum := sha256.New()
	n, err := io.CopyBuffer(io.NewOffsetWriter(f, idx*u.ChunkSize), io.TeeReader(body, sum), make([]byte, 256<<10))
	if err != nil || n != size {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		return bad("The part did not arrive completely.")
	}
	bodyDone(w, r)
	got := hex.EncodeToString(sum.Sum(nil))
	if want := r.Header.Get("X-Part-Sha256"); want != "" && !strings.EqualFold(want, got) {
		return &apiError{status: 422, Code: "checksum", Message: "The checksum of the part does not match."}
	}
	if err := s.store.AddPart(r.Context(), u.ID, idx, got); err != nil {
		return err
	}
	return ok(w, store.Part{Index: idx, SHA256: got})
}

func (s *Server) completeUpload(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ SHA256 string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	u, err := s.ownUpload(r)
	if err != nil {
		return err
	}
	if err := s.completeParts(r.Context(), u, in.SHA256); err != nil {
		return overQuota(err)
	}
	return writeJSON(w, http.StatusAccepted, outwardUpload(r, u))
}

func (s *Server) completeParts(ctx context.Context, u *store.Upload, sha string) error {
	if u.State == "open" {
		if int64(len(u.Parts)) != u.PartCount() {
			return &apiError{status: 409, Code: "incomplete", Message: "Parts are still missing."}
		}
		if !s.writing.close(u.ID) {
			return &apiError{status: 409, Code: "busy", Message: "A part is still on its way.", Retry: 1}
		}
		defer s.writing.reopen(u.ID)
		// The limit may have become smaller since the upload began.
		if err := s.store.Fits(ctx, u.FolderID); err != nil {
			return err
		}
		if err := s.store.StartFinish(ctx, u.ID, strings.ToLower(sha)); err != nil {
			return err
		}
		u.State = "finishing"
		select {
		case s.finishCh <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *Server) deleteUpload(w http.ResponseWriter, r *http.Request) error {
	u, err := s.ownUpload(r)
	if err != nil {
		return err
	}
	if err := s.dropUpload(r.Context(), u.ID); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) dropUpload(ctx context.Context, id string) error {
	path := s.uploadPath(id)
	if err := s.store.DeleteUpload(ctx, id); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("upload not deleted", "id", id, "error", err)
	}
	return nil
}

// finishUploads checks complete uploads one after the other. Large files take longer than a request may last.
func (s *Server) finishUploads(ctx context.Context) {
	for {
		waiting, err := s.store.Uploads(ctx, "finishing")
		if err != nil && ctx.Err() == nil {
			s.log.Error("finishing uploads", "error", err)
		}
		for _, u := range waiting {
			if err := s.finish(ctx, &u); err != nil && ctx.Err() == nil {
				s.log.Error("finishing an upload", "id", u.ID, "error", err)
				if err := s.store.FailUpload(ctx, u.ID); err != nil {
					s.log.Error("finishing an upload", "id", u.ID, "error", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.finishCh:
		}
	}
}

func (s *Server) finish(ctx context.Context, u *store.Upload) error {
	from, to := s.uploadPath(u.ID), s.blobPath(u.ID)
	f, err := os.Open(from)
	if errors.Is(err, os.ErrNotExist) {
		f, err = os.Open(to) // the server stopped after moving the file
	}
	if err != nil {
		return err
	}
	defer f.Close()
	whole, buf := sha256.New(), make([]byte, 1<<20)
	var damaged []int64
	s.checking.begin(u.ID, nil)
	defer s.checking.end()
	read := int64(0)
	for _, p := range u.Parts {
		part := sha256.New()
		for left := u.PartSize(p.Index); left > 0; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n, err := io.ReadFull(f, buf[:min(left, int64(len(buf)))])
			if err != nil {
				return err
			}
			part.Write(buf[:n])
			whole.Write(buf[:n])
			left -= int64(n)
			read += int64(n)
			s.checking.set(read, u.Size)
		}
		if hex.EncodeToString(part.Sum(nil)) != p.SHA256 {
			damaged = append(damaged, p.Index)
		}
	}
	if len(damaged) > 0 {
		s.log.Warn("asking again for damaged parts", "id", u.ID, "parts", len(damaged))
		return s.store.ReopenUpload(ctx, u.ID, damaged)
	}
	sum := hex.EncodeToString(whole.Sum(nil))
	if u.Expected != "" && u.Expected != sum {
		return errors.New("checksum of the whole file does not match")
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err = s.store.FinishUpload(ctx, u, sum)
	var full *store.QuotaError
	if errors.As(err, &full) { // it stays an upload that has failed, and its bytes stay where those are looked for
		return errors.Join(err, os.Rename(to, from))
	}
	s.mirror.Kick()                        // perhaps it was uploaded with the wish for a copy
	if errors.Is(err, store.ErrNotFound) { // the folder was deleted meanwhile
		return errors.Join(err, os.Remove(to))
	}
	return err
}
