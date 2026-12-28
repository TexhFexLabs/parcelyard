package server

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type fileView struct {
	store.File
	Preview  string   `json:"preview"`
	Platform string   `json:"platform"`
	Storage  r2.Place `json:"storage"`
	Volume   string   `json:"volume"`
	Move     *moving  `json:"move,omitempty"`
	Thumb    bool     `json:"thumb"`
	Tags     []string `json:"tags,omitempty"` // ids, never for an upload key
}

// moving tells about a file on its way to another disk.
type moving struct {
	Target  string `json:"target"`
	Percent int    `json:"percent"`
	Error   string `json:"error"`
}

func (s *Server) viewFiles(r *http.Request, files []store.File) ([]fileView, error) {
	ctx := r.Context()
	tags, err := s.store.FileTags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fileView, len(files))
	for i, f := range files {
		out[i] = fileView{File: f, Preview: previewKind(f.Name), Platform: guessPlatform(f.Name), Storage: seenPlace(r, r2.Place{}), Thumb: hasThumb(f.Name), Tags: tags[f.ID]}
		out[i].FolderID = outward(r, f.FolderID)
	}
	// Where the bytes are is only for the admin. Finding out means looking at every file there is, not just at these.
	if !accountOf(r).IsAdmin() || len(files) == 0 {
		return out, nil
	}
	places, err := s.mirror.Places(ctx, s.store)
	if err != nil {
		return nil, err
	}
	disks, err := s.store.Volumes(ctx)
	if err != nil {
		return nil, err
	}
	moves, err := s.store.Moves(ctx)
	if err != nil {
		return nil, err
	}
	under := map[string]*moving{}
	now := s.moving.get()
	for _, m := range moves {
		under[m.FileID] = &moving{Target: m.Target, Error: m.Error}
		if m.FileID == now.file && now.size > 0 {
			under[m.FileID].Percent = int(min(99, now.sent*100/now.size))
		}
	}
	for i, f := range files {
		out[i].Storage, out[i].Volume, out[i].Move = places.Files[f.ID], cmp.Or(disks[f.ID], s.cfg.MainName), under[f.ID]
	}
	return out, nil
}

func (s *Server) getBrowse(w http.ResponseWriter, r *http.Request) error {
	ctx, id := r.Context(), r.URL.Query().Get("folder")
	trail := []store.Folder{}
	id, err := s.folderFor(r, id)
	if err != nil {
		return err
	}
	if id != "" {
		if trail, err = s.store.FolderPath(ctx, id); err != nil {
			return err
		}
		if len(trail) == 0 {
			return errNotFound
		}
	}
	folders, err := s.store.Folders(ctx, id)
	if err != nil {
		return err
	}
	outwardFolders(r, folders)
	files, err := s.store.Files(ctx, id)
	if err != nil {
		return err
	}
	views, err := s.viewFiles(r, files)
	if err != nil {
		return err
	}
	// Which of them others on this server may look at. The ids of others never show up here.
	all, err := s.store.GivenIDs(ctx)
	if err != nil {
		return err
	}
	given := []string{}
	for _, f := range folders {
		if all[f.ID] {
			given = append(given, f.ID)
		}
	}
	for _, f := range files {
		if all[f.ID] {
			given = append(given, f.ID)
		}
	}
	return ok(w, map[string]any{"path": outwardTrail(r, trail), "folders": folders, "files": views, "given": given})
}

func (s *Server) findFiles(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var files []store.File
	var err error
	if sha := q.Get("sha256"); sha != "" {
		files, err = s.store.FilesBySHA(r.Context(), accountOf(r).ID, sha)
		files = slices.DeleteFunc(files, func(f store.File) bool { return !mine(r, f.KeyID) })
	} else if uploadKeyOf(r) != nil {
		return errForbidden
	} else {
		files, err = s.store.SearchFiles(r.Context(), accountOf(r).ID, strings.TrimSpace(q.Get("q")))
	}
	if err != nil {
		return err
	}
	views, err := s.viewFiles(r, files)
	if err != nil {
		return err
	}
	hideTags(r, views)
	return ok(w, views)
}

// hideTags: an upload key sees its own files, but not how the owner has sorted them.
func hideTags(r *http.Request, views []fileView) {
	if uploadKeyOf(r) != nil {
		for i := range views {
			views[i].Tags = nil
		}
	}
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.File(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if !mine(r, f.KeyID) {
		return errNotFound
	}
	views, err := s.viewFiles(r, []store.File{*f})
	if err != nil {
		return err
	}
	hideTags(r, views)
	return ok(w, views[0])
}

type storageInput struct{ Storage string }

func readChoice(w http.ResponseWriter, r *http.Request) (string, error) {
	in, err := read[storageInput](w, r, smallBody)
	if err != nil {
		return "", err
	}
	if !store.ValidChoice(in.Storage) {
		return "", bad("Storage: server, r2, auto, or empty for the default.")
	}
	return in.Storage, nil
}

// putFileStorage also takes the id of an upload that is still running.
func (s *Server) putFileStorage(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var maker *string
	f, err := s.store.File(r.Context(), id)
	if err == nil {
		maker = f.KeyID
	} else if maker, err = s.store.UploadKey(r.Context(), id); err != nil {
		return err
	}
	if !mine(r, maker) {
		return errNotFound
	}
	choice, err := readChoice(w, r)
	if err != nil {
		return err
	}
	if err := s.store.SetFileChoice(r.Context(), id, choice); err != nil {
		return err
	}
	s.mirror.Kick()
	if f == nil {
		return ok(w, r2.Place{Choice: choice, State: "server"})
	}
	places, err := s.mirror.Places(r.Context(), s.store)
	if err != nil {
		return err
	}
	return ok(w, places.Files[id])
}

func (s *Server) putDefaultStorage(w http.ResponseWriter, r *http.Request) error {
	choice, err := readChoice(w, r)
	if err != nil {
		return err
	}
	if choice == store.Inherit {
		return bad("The default itself needs a choice.")
	}
	if err := s.store.SetDefaultChoice(r.Context(), choice); err != nil {
		return err
	}
	s.mirror.Kick()
	return done(w)
}

func (s *Server) downloadFile(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.File(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if at, err := s.store.Modified(r.Context(), f.ID); err != nil {
		return err
	} else if at > 0 {
		w.Header().Set("X-Modified", strconv.FormatInt(at, 10))
	}
	attach(w, f.Name, f.SHA256)
	_, err = s.sendFile(w, r, f.ID, f.SHA256)
	return err
}

func (s *Server) previewFile(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.File(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.sendPreview(w, r, f.ID, f.Name, f.SHA256)
}

// place is a change of name, of folder or of both. A null folder means the top level.
type place struct {
	Name   *string
	Folder *string
	Move   bool
}

func (p *place) folder() string {
	if p.Folder == nil {
		return ""
	}
	return *p.Folder
}

func (s *Server) patchFile(w http.ResponseWriter, r *http.Request) error {
	return s.patchPlace(w, r, func(name string) error { return s.store.RenameFile(r.Context(), r.PathValue("id"), name) },
		func(folder string) error { return s.store.MoveFile(r.Context(), r.PathValue("id"), folder) })
}

func (s *Server) patchFolder(w http.ResponseWriter, r *http.Request) error {
	return s.patchPlace(w, r, func(name string) error { return s.store.RenameFolder(r.Context(), r.PathValue("id"), name) },
		func(folder string) error {
			err := s.store.MoveFolder(r.Context(), r.PathValue("id"), folder)
			if err == store.ErrCycle {
				return bad("A folder cannot be inside itself.")
			}
			return err
		})
}

func (s *Server) patchPlace(w http.ResponseWriter, r *http.Request, rename, move func(string) error) error {
	in, err := read[place](w, r, jsonMax)
	if err != nil {
		return err
	}
	if in.Name != nil {
		name, err := cleanName(*in.Name)
		if err != nil {
			return err
		}
		if err := rename(name); err != nil {
			return err
		}
	}
	if in.Move {
		target, err := s.folderFor(r, in.folder())
		if err != nil {
			return err
		}
		if err := move(target); err != nil {
			return err
		}
		s.mirror.Kick() // it may have left a shared folder
	}
	return done(w)
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) error {
	return s.trash(w, r, s.store.TrashFile, []string{r.PathValue("id")}, nil)
}

// trash deletes, and with ?shares=1 also the shares that have nothing left to offer because of it. Each request looks
// after its own delete, so of several at once the last one finds the share empty.
func (s *Server) trash(w http.ResponseWriter, r *http.Request, remove func(context.Context, string) error, files, folders []string) error {
	ctx := r.Context()
	var touched []store.Touched
	if r.URL.Query().Get("shares") == "1" {
		var err error
		if touched, err = s.touches(r, files, folders); err != nil {
			return err
		}
	}
	if err := remove(ctx, r.PathValue("id")); err != nil {
		return err
	}
	for _, t := range touched {
		empty, err := s.store.Hollow(ctx, t.ID)
		if err == nil && empty {
			err = s.endShare(ctx, t.ID)
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	s.mirror.Kick()
	return done(w)
}

// touches leaves out shares of other accounts. There should be none, but nothing here may ever name or end one.
func (s *Server) touches(r *http.Request, files, folders []string) ([]store.Touched, error) {
	list, err := s.store.Touches(r.Context(), files, folders)
	if err != nil {
		return nil, err
	}
	out := []store.Touched{}
	for _, t := range list {
		if err := ownShare(s, r, t.ID); err == nil {
			out = append(out, t)
		} else if !errors.Is(err, errNotFound) && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return out, nil
}

// postDeletion tells beforehand which shares a deletion would touch.
func (s *Server) postDeletion(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Files, Folders []string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	if len(in.Files)+len(in.Folders) > 20000 {
		return bad("That is too many at once.")
	}
	if err := errors.Join(s.eachOwn(r, ownFile, in.Files), s.eachOwn(r, ownFolder, in.Folders)); err != nil {
		return err
	}
	list, err := s.touches(r, in.Files, in.Folders)
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) error {
	return s.trash(w, r, s.store.TrashFolder, nil, []string{r.PathValue("id")})
}

func (s *Server) removeBlobs(ids ...string) {
	for _, id := range ids {
		s.removeThumb(id)
		if err := os.Remove(s.blobPath(id)); err != nil {
			s.log.Error("file not deleted", "id", id, "error", err)
			continue
		}
		if err := s.store.ForgetBytes(context.Background(), id); err != nil {
			s.log.Error("file not deleted", "id", id, "error", err)
		}
	}
	if len(ids) > 0 {
		s.mirror.Kick()
	}
}

func (s *Server) postFolder(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Parent *string
		Name   string
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	in2 := place{Folder: in.Parent}
	parent, err := s.folderFor(r, in2.folder())
	if err != nil {
		return err
	}
	f, err := s.store.CreateFolder(r.Context(), parent, name)
	if err != nil {
		return err
	}
	f.ParentID = outward(r, f.ParentID)
	return ok(w, f)
}

// placeFor returns the folder a request may put things into. An upload key has one folder of its own and stays in it.
func (s *Server) placeFor(r *http.Request, folder *string) (*place, error) {
	k := uploadKeyOf(r)
	if k == nil {
		p := place{Folder: folder}
		id, err := s.folderFor(r, p.folder())
		return &place{Folder: &id}, err
	}
	own, err := s.store.KeyFolder(r.Context(), k.ID)
	if err != nil || folder == nil {
		return &place{Folder: &own}, err
	}
	trail, err := s.store.FolderPath(r.Context(), *folder)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(trail, func(f store.Folder) bool { return f.ID == own }) {
		return nil, errNotFound
	}
	return &place{Folder: folder}, nil
}

func (s *Server) ensureFolder(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct {
		Parent *string
		Path   []string
	}](w, r, jsonMax)
	if err != nil {
		return err
	}
	if len(in.Path) == 0 || len(in.Path) > 40 {
		return errName
	}
	for i := range in.Path {
		if in.Path[i], err = cleanName(in.Path[i]); err != nil {
			return err
		}
	}
	parent, err := s.placeFor(r, in.Parent)
	if err != nil {
		return err
	}
	id, err := s.store.EnsureFolder(r.Context(), parent.folder(), in.Path)
	if err != nil {
		return err
	}
	return ok(w, map[string]string{"id": id})
}

func (s *Server) getSystem(w http.ResponseWriter, r *http.Request) error {
	if k := uploadKeyOf(r); k != nil {
		return ok(w, map[string]any{"chunkSize": s.cfg.ChunkSize, "publicUrl": s.shareOrigin(r), "shares": k.Shares})
	}
	if u := accountOf(r); !u.IsAdmin() {
		return s.getOwnSystem(w, r, u)
	}
	files, used, err := s.store.Usage(r.Context())
	if err != nil {
		return err
	}
	disks, err := s.viewVolumes(r.Context())
	if err != nil {
		return err
	}
	free := int64(0) // the most room for a single file
	for _, v := range disks {
		free = max(free, v.Free)
	}
	storage, err := s.store.DefaultChoice(r.Context())
	if err != nil {
		return err
	}
	mirror, err := s.mirror.Status(r.Context())
	if !mirror.Enabled {
		mirror.MinBytes = s.cfg.R2.MinBytes // for the text that explains the choices
	}
	if err != nil {
		return err
	}
	return ok(w, map[string]any{
		"files": files, "used": used, "free": free, "volumes": disks, "chunkSize": s.cfg.ChunkSize, "r2": mirror, "storage": storage,
		"publicUrl": s.shareOrigin(r), "access": s.access != nil,
	})
}

// getOwnSystem tells an account about its own room. Nothing about disks and R2, and nothing that shows what others use.
func (s *Server) getOwnSystem(w http.ResponseWriter, r *http.Request, u *store.User) error {
	files, used, err := s.store.OwnUsage(r.Context(), u.ID)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{
		"files": files, "used": used, "quota": u.Quota, "free": max(0, u.Quota-used), "volumes": []volumeView{}, "chunkSize": s.cfg.ChunkSize,
		"r2": r2.Status{}, "storage": store.OnlyServer, "publicUrl": s.shareOrigin(r), "access": s.access != nil,
	})
}
