package server

import (
	"errors"
	"net/http"
	"slices"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Accounts can let each other look at files and folders, without a link and without the public. Whoever gets something may
// look at it and download it, nothing else. This is the only way into the area of another account, and it ends exactly
// where the given folder ends.

const maxGiven = 200

type person struct {
	ID   string `json:"id"` // admin for the owner of the server
	Name string `json:"name"`
	Role string `json:"role"`
}

// getPeople names the others on this server. Only for those who may give something away.
func (s *Server) getPeople(w http.ResponseWriter, r *http.Request) error {
	me := accountOf(r)
	users, err := s.store.Users(r.Context())
	if err != nil {
		return err
	}
	out := []person{}
	if !me.IsAdmin() {
		out = append(out, person{store.ToAdmin, "", store.RoleAdmin})
	}
	for _, u := range users {
		if u.ID != me.ID && !u.Locked {
			out = append(out, person{u.ID, u.Name, u.Role})
		}
	}
	return ok(w, out)
}

func (s *Server) getFileGiven(w http.ResponseWriter, r *http.Request) error {
	return s.sendGiven(w, r, "file")
}
func (s *Server) getFolderGiven(w http.ResponseWriter, r *http.Request) error {
	return s.sendGiven(w, r, "folder")
}

func (s *Server) sendGiven(w http.ResponseWriter, r *http.Request, kind string) error {
	to, err := s.store.GivenOf(r.Context(), kind, r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"to": append([]string{}, to...)})
}

func (s *Server) putFileGiven(w http.ResponseWriter, r *http.Request) error {
	return s.give(w, r, "file")
}
func (s *Server) putFolderGiven(w http.ResponseWriter, r *http.Request) error {
	return s.give(w, r, "folder")
}

var errNobody = &apiError{status: 400, Code: "no_account", Message: "One of these accounts does not exist any more."}

func (s *Server) give(w http.ResponseWriter, r *http.Request, kind string) error {
	in, err := read[struct{ To []string }](w, r, smallBody)
	if err != nil {
		return err
	}
	me := accountOf(r)
	slices.Sort(in.To)
	to := slices.Compact(in.To)
	if len(to) > maxGiven || slices.Contains(to, me.Me()) {
		return errNobody
	}
	if slices.Contains(to, store.ToAll) {
		to = []string{store.ToAll} // the others are among them
	}
	if err := s.store.Give(r.Context(), kind, r.PathValue("id"), to); errors.Is(err, store.ErrNobody) {
		return errNobody
	} else if err != nil {
		return err
	}
	return done(w)
}

// ─── For those who get something ────────────────────────────────────

func givenFile(s *Server, r *http.Request, id string) error {
	return s.store.GivenFile(r.Context(), accountOf(r).Me(), id)
}

func givenFolder(s *Server, r *http.Request, id string) error {
	_, err := s.store.GivenFolder(r.Context(), accountOf(r).Me(), id)
	return err
}

type givenView struct {
	store.Given
	Preview string `json:"preview"`
	Thumb   bool   `json:"thumb"`
	URL     string `json:"url,omitempty"`
}

const givenAt = "/api/admin/given/files/"

// getGiven lists what others let this account look at. others says whether there is anybody to share with at all.
func (s *Server) getGiven(w http.ResponseWriter, r *http.Request) error {
	me := accountOf(r)
	items, err := s.store.GivenTo(r.Context(), me.Me())
	if err != nil {
		return err
	}
	out := make([]givenView, len(items))
	for i, g := range items {
		out[i] = givenView{Given: g}
		if g.Kind == "file" {
			out[i].Preview, out[i].Thumb, out[i].URL = previewKind(g.Name), hasThumb(g.Name), givenAt+g.ID+"/download"
		}
	}
	others := !me.IsAdmin()
	if !others {
		names, err := s.store.UserNames(r.Context())
		if err != nil {
			return err
		}
		others = len(names) > 0
	}
	return ok(w, map[string]any{"items": out, "others": others})
}

// getGivenFolder has the form of a shared folder on the public page, so both are shown by the same part of the interface.
func (s *Server) getGivenFolder(w http.ResponseWriter, r *http.Request) error {
	ctx, id := r.Context(), r.PathValue("id")
	top, err := s.store.GivenFolder(ctx, accountOf(r).Me(), id)
	if err != nil {
		return err
	}
	trail, err := s.store.FolderPath(ctx, id)
	if err != nil {
		return err
	}
	out := &publicFolder{Path: []publicPlace{}, Folders: []publicPlace{}, Files: []publicFile{}}
	for _, f := range trail {
		if f.ID == top || len(out.Path) > 0 {
			out.Path = append(out.Path, publicPlace{ID: f.ID, Name: f.Name})
		}
	}
	folders, err := s.store.Folders(ctx, id)
	if err != nil {
		return err
	}
	for _, f := range folders {
		out.Folders = append(out.Folders, publicPlace{f.ID, f.Name, f.Items})
	}
	files, err := s.store.FolderFiles(ctx, id, maxListed)
	if err != nil {
		return err
	}
	for _, f := range files {
		out.Files = append(out.Files, publicFile{ID: f.ID, Name: f.Name, Size: f.Size, SHA256: f.SHA256, Platform: guessPlatform(f.Name),
			Preview: previewKind(f.Name), Thumb: hasThumb(f.Name), URL: givenAt + f.ID + "/download", CreatedAt: f.CreatedAt})
	}
	if len(files) == maxListed {
		all, err := s.store.CountFiles(ctx, id)
		if err != nil {
			return err
		}
		out.More = all - maxListed
	}
	if out.Count, out.Bytes, err = s.store.FolderSum(ctx, id); err != nil {
		return err
	}
	return ok(w, out)
}
