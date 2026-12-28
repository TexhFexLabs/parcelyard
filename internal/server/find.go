package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// kinds sorts files by the ending of their name, for the filter of the search. What is in none of them is "other".
var kinds = map[string][]string{
	"image":    dots("jpg jpeg png gif webp avif heic heif svg bmp tif tiff ico psd raw dng cr2 cr3 nef arw"),
	"video":    dots("mp4 m4v mov webm mkv avi wmv mpg mpeg mts 3gp"),
	"audio":    dots("mp3 m4a aac ogg opus wav flac aiff aif wma mid"),
	"document": dots("pdf doc docx odt rtf xls xlsx ods csv ppt pptx odp epub txt md markdown tex pages numbers key"),
	"code": dots(`json yaml yml toml ini cfg conf xml html htm css scss js mjs ts tsx jsx go rs py rb php java kt swift c h cpp hpp cc cs
		sh bash zsh ps1 bat sql diff patch gradle properties env ipynb`),
	"archive": dots("zip 7z rar tar gz tgz xz bz2 zst br lz4"),
	"program": dots("dmg pkg exe msi msix appx appimage deb rpm flatpak snap apk aab ipa iso img jar bin"),
}

func dots(list string) []string {
	out := strings.Fields(list)
	for i := range out {
		out[i] = "." + out[i]
	}
	return out
}

const hitsPerPage = 200

type hit struct {
	fileView
	Path []store.Step `json:"path"`
}

type folderHit struct {
	store.Folder
	Path []store.Step `json:"path"`
}

// readQuery turns the address into a search.
func (s *Server) readQuery(q url.Values) (*store.Query, error) {
	out := &store.Query{Sort: q.Get("sort"), Desc: q.Get("desc") == "1", Folder: q.Get("folder"), Tags: q["tag"], Limit: hitsPerPage}
	text := strings.ToValidUTF8(q.Get("q"), "")
	if utf8.RuneCountInString(text) > 240 || len(out.Tags) > 20 {
		return nil, bad("The search is too long.")
	}
	out.Words = strings.Fields(text)
	if len(out.Words) > 20 {
		return nil, bad("The search has too many words.")
	}
	for name, to := range map[string]*int64{"min": &out.Min, "max": &out.Max, "from": &out.From, "until": &out.Until} {
		if raw := q.Get(name); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				return nil, bad("This is not a number: " + name)
			}
			*to = v
		}
	}
	if raw := q.Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return nil, bad("This is not a number: offset")
		}
		out.Offset = v
	}
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			return nil, bad("This is not a number: limit")
		}
		out.Limit = min(v, 5000)
	}
	if kind := q.Get("kind"); kind == "other" {
		for _, list := range kinds {
			out.Exts = append(out.Exts, list...)
		}
		out.NotExts = true
	} else if kind != "" {
		if out.Exts = kinds[kind]; out.Exts == nil {
			return nil, bad("This kind does not exist.")
		}
	}
	if out.Volume = q.Get("volume"); out.Volume != "" {
		if _, known := s.volume(out.Volume); !known {
			return nil, bad("This disk does not exist.")
		}
		out.Main = out.Volume == s.cfg.MainName
	}
	return out, nil
}

// getSearch finds files by name and filters. Folders are only looked for by name, no filter fits them.
func (s *Server) getSearch(w http.ResponseWriter, r *http.Request) error {
	ctx, params := r.Context(), r.URL.Query()
	q, err := s.readQuery(params)
	if err != nil {
		return err
	}
	if q.Owner = accountOf(r).ID; q.Owner != "" && q.Volume != "" {
		return errPlace
	}
	if q.Folder != "" {
		if err := ownFolder(s, r, q.Folder); err != nil {
			return err
		}
	}
	files, total, err := s.store.Find(ctx, *q)
	if err != nil {
		return err
	}
	folders := []store.Folder{}
	if len(q.Words) > 0 && q.Offset == 0 && !slices.ContainsFunc([]string{"kind", "min", "max", "from", "until", "volume", "tag"}, func(k string) bool { return params.Get(k) != "" }) {
		if folders, err = s.store.FindFolders(ctx, q.Owner, q.Words, q.Folder, 50); err != nil {
			return err
		}
	}
	views, err := s.viewFiles(r, files)
	if err != nil {
		return err
	}
	way, err := s.store.Paths(ctx)
	if err != nil {
		return err
	}
	home := accountOf(r).Home
	steps := func(folder *string) []store.Step {
		return slices.DeleteFunc(way(folder), func(x store.Step) bool { return x.ID == home })
	}
	hits, places := make([]hit, len(views)), make([]folderHit, len(folders))
	for i, v := range views {
		hits[i] = hit{v, steps(files[i].FolderID)}
	}
	for i, f := range folders {
		places[i] = folderHit{f, steps(f.ParentID)}
		places[i].ParentID = outward(r, f.ParentID)
	}
	return ok(w, map[string]any{"files": hits, "folders": places, "total": total})
}

// getBranches lists the folders below one, for the tree. Files are left out, there may be thousands.
func (s *Server) getBranches(w http.ResponseWriter, r *http.Request) error {
	parent, err := s.folderFor(r, r.URL.Query().Get("parent"))
	if errors.Is(err, store.ErrNotFound) || err == errNotFound {
		return ok(w, []store.Branch{}) // the tree asks for all that was open, and some of it may be gone
	}
	if err != nil {
		return err
	}
	list, err := s.store.Branches(r.Context(), parent)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].ParentID = outward(r, list[i].ParentID)
	}
	return ok(w, list)
}

func (s *Server) getFileShares(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.store.File(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	list, err := s.store.FileShares(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return ok(w, list)
}

// ─── Tags ───────────────────────────────────────────────────────────

// tagColors have a tone for light and dark in styles.scss.
var tagColors = []string{"grey", "red", "amber", "green", "teal", "blue", "violet", "pink"}

type tagInput struct{ Name, Color string }

func readTag(w http.ResponseWriter, r *http.Request) (*tagInput, error) {
	in, err := read[tagInput](w, r, smallBody)
	if err != nil {
		return nil, err
	}
	if in.Name, err = cleanName(in.Name); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Name) > 40 {
		return nil, errName
	}
	if in.Color == "" {
		in.Color = tagColors[0]
	}
	if !slices.Contains(tagColors, in.Color) {
		return nil, bad("Colour: " + strings.Join(tagColors, ", "))
	}
	return in, nil
}

func (s *Server) getTags(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.Tags(r.Context(), accountOf(r).ID)
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *Server) postTag(w http.ResponseWriter, r *http.Request) error {
	in, err := readTag(w, r)
	if err != nil {
		return err
	}
	t, err := s.store.CreateTag(r.Context(), accountOf(r).ID, in.Name, in.Color)
	if err != nil {
		return err
	}
	return ok(w, t)
}

func (s *Server) putTag(w http.ResponseWriter, r *http.Request) error {
	in, err := readTag(w, r)
	if err != nil {
		return err
	}
	if err := s.store.ChangeTag(r.Context(), accountOf(r).ID, r.PathValue("id"), in.Name, in.Color); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteTag(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) tagFiles(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Files, Add, Remove []string }](w, r, jsonMax)
	if err != nil {
		return err
	}
	if len(in.Add)+len(in.Remove) > 200 {
		return bad("That is too many tags at once.")
	}
	if err := errors.Join(s.eachOwn(r, ownTag, in.Add), s.eachOwn(r, ownTag, in.Remove), s.eachOwn(r, ownFile, in.Files)); err != nil {
		return err
	}
	if err := s.store.TagFiles(r.Context(), in.Files, in.Add, in.Remove); err != nil {
		return err
	}
	return done(w)
}

func (s *Server) tidyFound(ctx context.Context) {
	if err := s.store.TidyTags(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
	if err := s.tidyThumbs(ctx); err != nil && ctx.Err() == nil {
		s.log.Error("cleaning up", "error", err)
	}
}
