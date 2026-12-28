package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// A folder as a share. Visitors name folders and files by their ids, and every single one is looked up from below: it
// counts only if the shared folder is above it at this moment. See store.FolderInside.

const maxListed = 2000 // files in one answer, the rest is in the archive

type publicPlace struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items int    `json:"items,omitempty"`
}

type publicFolder struct {
	Path    []publicPlace `json:"path"` // starts with the shared folder itself, which has the name of the share
	Folders []publicPlace `json:"folders"`
	Files   []publicFile  `json:"files"`
	Count   int64         `json:"count"` // with everything below
	Bytes   int64         `json:"bytes"`
	More    int           `json:"more,omitempty"` // files that are not listed
	Zip     string        `json:"zip,omitempty"`
}

func (s *Server) publicFolder(ctx context.Context, sh *store.Share, l *store.Link, id string) (*publicFolder, error) {
	trail, err := s.store.FolderPath(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &publicFolder{Path: []publicPlace{}, Folders: []publicPlace{}, Files: []publicFile{}}
	for _, f := range trail { // what lies above the shared folder is nobody's business
		if f.ID == *sh.FolderID {
			out.Path = append(out.Path, publicPlace{ID: f.ID, Name: sh.Name})
		} else if len(out.Path) > 0 {
			out.Path = append(out.Path, publicPlace{ID: f.ID, Name: f.Name})
		}
	}
	if len(out.Path) == 0 {
		return nil, errNotFound
	}
	folders, err := s.store.Folders(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		out.Folders = append(out.Folders, publicPlace{f.ID, f.Name, f.Items})
	}
	files, err := s.store.FolderFiles(ctx, id, maxListed)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		p := publicItem(l, &store.Item{ID: f.ID, Name: f.Name, Size: f.Size, SHA256: f.SHA256})
		p.CreatedAt = f.CreatedAt
		out.Files = append(out.Files, p)
	}
	if len(files) == maxListed {
		all, err := s.store.CountFiles(ctx, id)
		if err != nil {
			return nil, err
		}
		out.More = all - maxListed
	}
	if out.Count, out.Bytes, err = s.store.FolderSum(ctx, id); err != nil {
		return nil, err
	}
	if out.Count > 0 {
		out.Zip = "/d/" + l.Slug + "/zip/" + id + "/" + url.PathEscape(out.Path[len(out.Path)-1].Name+".zip")
	}
	return out, nil
}

// sharedFolder is the folder of the address, if it lies in the share.
func (s *Server) sharedFolder(r *http.Request, sh *store.Share) (string, error) {
	id := r.PathValue("folder")
	if sh.Kind != "folder" || sh.FolderID == nil {
		return "", errNotFound
	}
	inside, err := s.store.FolderInside(r.Context(), *sh.FolderID, id)
	if err == nil && !inside {
		err = errNotFound
	}
	return id, err
}

func (s *Server) viewFolder(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	id, err := s.sharedFolder(r, sh)
	if err != nil {
		return err
	}
	out, err := s.publicFolder(r.Context(), sh, l, id)
	if err != nil {
		return err
	}
	return ok(w, out)
}

// downloadZip hands out a folder with everything in it. It counts as one download.
func (s *Server) downloadZip(w http.ResponseWriter, r *http.Request) error {
	return s.explain(w, r, s.startZip(w, r))
}

func (s *Server) startZip(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	id, err := s.sharedFolder(r, sh)
	if err != nil {
		return err
	}
	name := sh.Name
	if id != *sh.FolderID {
		f, err := s.store.Folder(ctx, id)
		if err != nil {
			return err
		}
		name = f.Name
	}
	tree, err := s.store.Tree(ctx, id)
	if err != nil {
		return err
	}
	entries := make([]zipEntry, 0, len(tree)+1)
	files := 0
	for _, f := range tree {
		e := zipEntry{name: name + "/" + f.Path + f.Name, id: f.ID, size: f.Size, modified: f.Created}
		if f.ID == "" {
			e.modified = sh.CreatedAt
		} else {
			files++
		}
		if len(e.name) > big16 {
			return bad("A path is too long for a ZIP.")
		}
		entries = append(entries, e)
	}
	if files == 0 {
		return errNotFound
	}
	root, looked := *sh.FolderID, time.Now()
	return s.sendZip(w, r, sh, l, "zip-"+id, name, entries, func(ctx context.Context, e zipEntry) error {
		// This may take hours. What was locked or moved out of the folder in the meantime stays here.
		if time.Since(looked) > 5*time.Second {
			now, link, err := s.store.OpenLink(ctx, l.Slug)
			if err != nil {
				return err
			}
			if link.Status == "locked" || now.FolderID == nil {
				return errLocked
			}
			root, looked = *now.FolderID, time.Now()
		}
		_, err := s.store.FileInside(ctx, root, e.id)
		return err
	})
}

// sendZip counts the archive as one download and streams it. allowed is asked again before each file.
func (s *Server) sendZip(w http.ResponseWriter, r *http.Request, sh *store.Share, l *store.Link, item, name string, entries []zipEntry, allowed func(context.Context, zipEntry) error) error {
	ctx := r.Context()
	size, _ := writeZip(nil, entries, nil)
	h := w.Header()
	head := func() {
		h.Set("Content-Type", "application/zip")
		h.Set("Content-Disposition", r2.Attachment(name+".zip"))
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
		h.Set("Content-Length", strconv.FormatInt(size, 10))
		h.Set("Accept-Ranges", "none")
	}
	if r.Method == http.MethodHead {
		head()
		return nil
	}
	s.sending.Add(1)
	defer s.sending.Done()
	b, err := s.book(w, r, sh, l, item, size, size)
	if err != nil {
		return err
	}
	head()
	out := &counter{ResponseWriter: w, guest: guestOf(r), run: b.run, out: &s.live.out}
	out.watch = func() *sending {
		x := s.watchSending(w, r, "")
		x.mu.Lock()
		defer x.mu.Unlock()
		x.name, x.share, x.size, x.named, x.owner = name+".zip", sh.Name, size, true, sh.Owner
		return x
	}
	defer func() { s.live.sent(out.live) }()
	_, err = writeZip(out, entries, func(e zipEntry) (io.ReadCloser, error) {
		if err := allowed(ctx, e); err != nil {
			return nil, err
		}
		return s.openBlob(e.id)
	})
	s.settle(ctx, b, out.n)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, errLeave) && !errors.Is(err, store.ErrNotFound) && !errors.Is(err, errLocked) {
			s.log.Error("ZIP broken off", "error", err)
		}
		panic(http.ErrAbortHandler) // half an archive must not look like a whole one
	}
	return nil
}

// downloadAll hands out all files of one version together. It counts as one download, like the archive of a folder.
func (s *Server) downloadAll(w http.ResponseWriter, r *http.Request) error {
	return s.explain(w, r, s.startAll(w, r))
}

func (s *Server) startAll(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	find := func(sh *store.Share) *store.Version {
		for i := range sh.Versions {
			if sh.Versions[i].ID == r.PathValue("version") {
				return &sh.Versions[i]
			}
		}
		return nil
	}
	v := find(sh)
	if v == nil || len(v.Items) < 2 {
		return errNotFound
	}
	name := zipName(sh, v)
	taken := map[string]bool{}
	entries := make([]zipEntry, 0, len(v.Items))
	for _, it := range v.Items {
		// Files from different folders may have the same name.
		file, ext := it.Name, path.Ext(it.Name)
		for n := 2; taken[strings.ToLower(file)]; n++ {
			file = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(it.Name, ext), n, ext)
		}
		taken[strings.ToLower(file)] = true
		entries = append(entries, zipEntry{name: name + "/" + file, id: it.FileID, size: it.Size, modified: v.CreatedAt})
	}
	return s.sendZip(w, r, sh, l, "zip-"+v.ID, name, entries, func(ctx context.Context, e zipEntry) error {
		now, link, err := s.store.OpenLink(ctx, l.Slug)
		if err != nil {
			return err
		}
		if link.Status == "locked" {
			return errLocked
		}
		if v := find(now); v == nil || !slices.ContainsFunc(v.Items, func(it store.Item) bool { return it.FileID == e.id }) {
			return store.ErrNotFound
		}
		return nil
	})
}

func zipName(sh *store.Share, v *store.Version) string {
	return strings.TrimSpace(sh.Name + " " + v.Label)
}
