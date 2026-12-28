package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Bytes lie on one of several disks. The database knows which, an unknown file is on the main disk. The main disk also
// holds the database and the covers.

func (s *Server) volumes() []config.Volume {
	return append([]config.Volume{{Name: s.cfg.MainName, Dir: s.cfg.DataDir}}, s.cfg.Volumes...)
}

func (s *Server) volume(name string) (config.Volume, bool) {
	for _, v := range s.volumes() {
		if v.Name == name {
			return v, true
		}
	}
	return config.Volume{}, false
}

// dirOf is the directory of the disk that holds the file or the upload.
func (s *Server) dirOf(id string) string {
	name, err := s.store.VolumeOf(context.Background(), id)
	if err != nil {
		s.log.Error("disk not found", "id", id, "error", err)
	}
	if name == "" {
		return s.cfg.DataDir
	}
	if v, known := s.volume(name); known {
		return v.Dir
	}
	// The disk was taken out of the settings. Not the main disk: a file of the same name must never be made up there.
	return filepath.Join(s.cfg.DataDir, "missing", name)
}

func blobIn(dir, id string) string { return filepath.Join(dir, "blobs", id[:2], id) }

func (s *Server) blobPath(id string) string { return blobIn(s.dirOf(id), id) }

func (s *Server) uploadPath(id string) string { return filepath.Join(s.dirOf(id), "uploads", id) }

// openBlob tries again when the file was moved to another disk between looking it up and opening it.
func (s *Server) openBlob(id string) (f *os.File, err error) {
	for range 3 {
		if f, err = os.Open(s.blobPath(id)); !errors.Is(err, os.ErrNotExist) {
			return f, err
		}
	}
	return nil, err
}

// room is what may still be put on the disk, after the reserve and what open uploads have been promised.
func (s *Server) room(ctx context.Context, v config.Volume) (int64, error) {
	free, _, err := freeOn(v.Dir)
	if err != nil {
		return 0, err
	}
	pending, err := s.store.PendingBytes(ctx, v.Name, v.Name == s.cfg.MainName)
	return free - pending - s.cfg.ReserveBytes, err
}

var errNoSpace = &apiError{status: 507, Code: "no_space", Message: "There is not enough free space on the server for that."}

// chooseVolume takes the wish, then the choice of the folder, then the general one. A wish made for this very file is
// not bent. The others give way to the disk with the most room.
func (s *Server) chooseVolume(ctx context.Context, wish, folder string, size int64) (string, error) {
	name := wish
	if name == "" && folder != "" {
		var err error
		if name, err = s.store.FolderVolume(ctx, folder); err != nil {
			return "", err
		}
	}
	if name == "" {
		var err error
		if name, err = s.store.Setting(ctx, "volume"); err != nil {
			return "", err
		}
		name = cmp.Or(name, s.cfg.MainName)
	}
	best, most := "", int64(-1)
	for _, v := range s.volumes() {
		room, err := s.room(ctx, v)
		if err != nil {
			s.log.Error("disk not readable", "disk", v.Name, "error", err)
			continue
		}
		if v.Name == name && room >= size {
			return name, nil
		}
		if room >= size && room > most {
			best, most = v.Name, room
		}
	}
	if wish != "" || best == "" {
		return "", errNoSpace
	}
	return best, nil
}

// ─── Moving ─────────────────────────────────────────────────────────

// movement is the copy that is running right now.
type movement struct {
	mu  sync.Mutex
	now progress
}

type progress struct {
	file       string
	sent, size int64
	began      time.Time
	stop       func()
}

func (m *movement) begin(file string, stop func()) {
	m.mu.Lock()
	m.now = progress{file: file, began: time.Now(), stop: stop}
	m.mu.Unlock()
}

func (m *movement) end() { m.begin("", nil) }

func (m *movement) set(sent, size int64) {
	m.mu.Lock()
	m.now.sent, m.now.size = sent, size
	m.mu.Unlock()
}

func (m *movement) get() progress {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

// cancel stops the copy if it is still about this file.
func (m *movement) cancel(file string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now.file == file && m.now.stop != nil {
		m.now.stop()
	}
}

func (s *Server) kickMoves() {
	select {
	case s.moveCh <- struct{}{}:
	default:
	}
}

func (s *Server) moveFiles(ctx context.Context) {
	for {
		waiting, err := s.store.Moves(ctx)
		if err != nil && ctx.Err() == nil {
			s.log.Error("moving", "error", err)
		}
		for _, m := range waiting {
			if ctx.Err() != nil {
				return
			}
			if m.Error != "" {
				continue
			}
			one, stop := context.WithCancel(ctx)
			s.moving.begin(m.FileID, stop)
			wanted, err := s.store.HasMove(ctx, m) // the list may be old by now
			if wanted {
				err = s.move(one, m)
			}
			stopped := one.Err() != nil
			stop()
			if err != nil && !stopped {
				s.log.Error("moving", "id", m.FileID, "to", m.Target, "error", err)
				reason := "error"
				if errors.Is(err, errNoSpace) || errors.Is(err, syscall.ENOSPC) {
					reason = "no_space"
				} else if errors.Is(err, errDamaged) {
					reason = "checksum"
				}
				if err := s.store.FailMove(ctx, m.FileID, reason); err != nil {
					s.log.Error("moving", "error", err)
				}
			}
			s.moving.end()
		}
		select {
		case <-ctx.Done():
			return
		case <-s.moveCh:
		}
	}
}

var errDamaged = errors.New("checksum of the copy does not match")

// move copies the file, reads the copy back from the disk and only then switches over and removes the old bytes.
func (s *Server) move(ctx context.Context, m store.Move) error {
	f, err := s.store.File(ctx, m.FileID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // the row went with it
	}
	if err != nil {
		return err
	}
	to, known := s.volume(m.Target)
	if !known {
		return errors.New("disk is not set up")
	}
	from := s.blobPath(f.ID)
	target := blobIn(to.Dir, f.ID)
	if from == target {
		return s.store.DropMove(ctx, f.ID)
	}
	room, err := s.room(ctx, to)
	if err != nil {
		return err
	}
	if room < f.Size {
		return errNoSpace
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	part := filepath.Join(to.Dir, "uploads", "move-"+f.ID)
	defer os.Remove(part)
	if err := s.copyChecked(ctx, from, part, f); err != nil {
		return err
	}
	if err := os.Rename(part, target); err != nil {
		return err
	}
	if err := s.store.EndMove(ctx, m); err != nil {
		os.Remove(target)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	// Downloads that are running keep the old file open and end normally.
	return os.Remove(from)
}

func (s *Server) copyChecked(ctx context.Context, from, to string, f *store.File) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	buf := make([]byte, 1<<20)
	// Copying and reading back are each half of the way.
	run := func(r io.Reader, w io.Writer, before int64) error {
		for done := int64(0); ; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n, err := r.Read(buf)
			if n > 0 {
				if _, err := w.Write(buf[:n]); err != nil {
					return err
				}
				done += int64(n)
				s.moving.set((before+done)/2, f.Size)
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	if err := run(in, out, 0); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	dropCache(out)
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	sum := sha256.New()
	if err := run(out, sum, f.Size); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != f.SHA256 {
		return errDamaged
	}
	return nil
}

// ─── Routes ─────────────────────────────────────────────────────────

func (s *Server) readVolume(w http.ResponseWriter, r *http.Request, mayBeEmpty bool) (string, error) {
	in, err := read[struct{ Volume string }](w, r, smallBody)
	if err != nil {
		return "", err
	}
	if _, known := s.volume(in.Volume); !known && !(mayBeEmpty && in.Volume == "") {
		return "", bad("This disk does not exist.")
	}
	return in.Volume, nil
}

func (s *Server) putFileVolume(w http.ResponseWriter, r *http.Request) error {
	name, err := s.readVolume(w, r, false)
	if err != nil {
		return err
	}
	if err := s.store.WantMove(r.Context(), r.PathValue("id"), name); err != nil {
		return err
	}
	s.kickMoves()
	return done(w)
}

// putFolderVolume holds for new files, and on request also for those that are in the folder already.
func (s *Server) putFolderVolume(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.store.Folder(r.Context(), id); err != nil {
		return err
	}
	name, err := s.readVolume(w, r, true)
	if err != nil {
		return err
	}
	if err := s.store.SetFolderVolume(r.Context(), id, name); err != nil {
		return err
	}
	if name != "" && r.URL.Query().Get("all") == "1" {
		files, err := s.store.FilesBelow(r.Context(), id)
		if err != nil {
			return err
		}
		for _, f := range files {
			if err := s.store.WantMove(r.Context(), f.ID, name); err != nil {
				return err
			}
		}
		s.kickMoves()
	}
	return done(w)
}

func (s *Server) putDefaultVolume(w http.ResponseWriter, r *http.Request) error {
	name, err := s.readVolume(w, r, false)
	if err != nil {
		return err
	}
	if err := s.store.SetSetting(r.Context(), "volume", name); err != nil {
		return err
	}
	return done(w)
}

type volumeView struct {
	Name    string `json:"name"`
	Free    int64  `json:"free"` // for new files, without the reserve
	Total   int64  `json:"total"`
	Used    int64  `json:"used"` // by Parcelyard
	Default bool   `json:"default"`
	Error   bool   `json:"error"`
}

func (s *Server) viewVolumes(ctx context.Context) ([]volumeView, error) {
	used, err := s.store.VolumeUse(ctx)
	if err != nil {
		return nil, err
	}
	fallback, err := s.store.Setting(ctx, "volume")
	if err != nil {
		return nil, err
	}
	if fallback == "" {
		fallback = s.cfg.MainName
	}
	out := []volumeView{}
	for _, v := range s.volumes() {
		view := volumeView{Name: v.Name, Used: used[v.Name], Default: v.Name == fallback}
		if v.Name == s.cfg.MainName {
			view.Used += used[""]
		}
		free, total, err := freeOn(v.Dir)
		if err != nil {
			s.log.Error("disk not readable", "disk", v.Name, "error", err)
			view.Error = true
		}
		view.Free, view.Total = max(0, free-s.cfg.ReserveBytes), total
		out = append(out, view)
	}
	return out, nil
}

// ─── Trash and earlier contents ─────────────────────────────────────

const trashLife = 30 * 24 * time.Hour

func (s *Server) getTrash(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.Trash(r.Context(), accountOf(r).ID)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"days": int(trashLife.Hours() / 24), "files": list})
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.Restore(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) purge(ctx context.Context, id string) error {
	gone, err := s.store.Purge(ctx, id)
	if err != nil {
		return err
	}
	s.removeBlobs(gone...)
	return nil
}

func (s *Server) deleteTrashed(w http.ResponseWriter, r *http.Request) error {
	if err := s.purge(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) emptyTrash(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.Trash(r.Context(), accountOf(r).ID)
	if err != nil {
		return err
	}
	for _, t := range list {
		if err := s.purge(r.Context(), t.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return done(w)
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.store.File(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	list, err := s.store.History(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, list)
}

// bringBack answers with the new id of the file.
func (s *Server) bringBack(w http.ResponseWriter, r *http.Request) error {
	earlier := r.PathValue("earlier")
	if err := s.store.BringBack(r.Context(), r.PathValue("id"), earlier); err != nil {
		return err
	}
	s.mirror.Kick()
	return ok(w, map[string]string{"id": earlier})
}
