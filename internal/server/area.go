package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"

	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Every account has an area of its own: a folder with everything below it, and shares, tags, keys and trash that are
// entered under its name. The admin has the rest. Nobody gets into the area of another, the admin included, and what
// lies there answers exactly like something that does not exist. The only exception is what somebody has given to others
// on purpose, see given.go, and that has routes of its own.
//
// A management route is only open to the admin unless it says otherwise, and every id in its address has to be named
// with what it stands for. That is checked when the server starts, so a new route cannot forget it. Ids in the body or
// behind the question mark have to be checked by the handler: ownFolder, ownFile and so on.

// right says which accounts may use a route.
type right int

const (
	adminOnly   right = iota
	mayChange         // admin and members
	mayLookOnly       // also those who can only look
)

type owns func(s *Server, r *http.Request, id string) error

// way is a management route.
type way struct {
	pattern string
	level   level
	right   right
	ids     map[string]owns // nil: the handler finds it only within something that was checked
}

type wayRule func(*way)

func members(w *way)  { w.right = mayChange }
func everyone(w *way) { w.right = mayLookOnly }

// its says what {id} in the address is.
func its(check owns) wayRule { return func(w *way) { w.ids["id"] = check } }

// also names further parts of the address that are no ids, or that only count inside of the thing that was checked.
func also(names ...string) wayRule {
	return func(w *way) {
		for _, n := range names {
			w.ids[n] = nil
		}
	}
}

var wildcard = regexp.MustCompile(`\{([^}]+)\}`)

func newWay(pattern string, lv level, rules []wayRule) way {
	w := way{pattern: pattern, level: lv, ids: map[string]owns{}}
	for _, r := range rules {
		r(&w)
	}
	for _, m := range wildcard.FindAllStringSubmatch(pattern, -1) {
		if _, named := w.ids[m[1]]; !named {
			panic("route without an owner check for {" + m[1] + "}: " + pattern)
		}
	}
	return w
}

// allow is asked after somebody has proven who they are, and before anything else happens.
func (s *Server) allow(r *http.Request, w *way) error {
	if w.level == open {
		return nil
	}
	switch u := accountOf(r); {
	case u.IsAdmin():
	case u.Role == store.RoleMember && w.right >= mayChange:
	case u.Role == store.RoleReader && w.right >= mayLookOnly:
	default:
		return errForbidden
	}
	for name, check := range w.ids {
		if check != nil {
			if err := check(s, r, r.PathValue(name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// ─── Who is asking ──────────────────────────────────────────────────

type accountContext struct{}

func withAccount(r *http.Request, u *store.User) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), accountContext{}, u))
}

// accountOf returns the account behind a management request. Without one it is somebody who owns nothing.
func accountOf(r *http.Request) *store.User {
	if u, _ := r.Context().Value(accountContext{}).(*store.User); u != nil {
		return u
	}
	return &store.User{ID: "-", Home: "-"}
}

// ─── Whose is it ────────────────────────────────────────────────────

func hisOwn(r *http.Request, owner string, err error) error {
	if err == nil && owner != accountOf(r).ID {
		return errNotFound
	}
	return err
}

// ownFolder: the top folder of an account is not a folder anyone can name. For the account it is the top level.
func ownFolder(s *Server, r *http.Request, id string) error {
	owner, home, err := s.store.FolderOwner(r.Context(), id)
	if home {
		return errNotFound
	}
	return hisOwn(r, owner, err)
}

func ownFile(s *Server, r *http.Request, id string) error {
	owner, err := s.store.FileOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

func ownUpload(s *Server, r *http.Request, id string) error {
	owner, err := s.store.UploadOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

// ownFileOrUpload: a file has the id of its upload.
func ownFileOrUpload(s *Server, r *http.Request, id string) error {
	err := ownFile(s, r, id)
	if errors.Is(err, store.ErrNotFound) {
		return ownUpload(s, r, id)
	}
	return err
}

func ownShare(s *Server, r *http.Request, id string) error {
	owner, err := s.store.ShareOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

func ownTag(s *Server, r *http.Request, id string) error {
	owner, err := s.store.TagOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

func ownKey(s *Server, r *http.Request, id string) error {
	owner, err := s.store.KeyOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

func ownTrashed(s *Server, r *http.Request, id string) error {
	owner, err := s.store.TrashOwner(r.Context(), id)
	return hisOwn(r, owner, err)
}

func (s *Server) eachOwn(r *http.Request, check owns, ids []string) error {
	for _, id := range ids {
		if err := check(s, r, id); err != nil {
			return err
		}
	}
	return nil
}

// folderFor turns what a request calls a folder into one of ours. Nothing means the top level of the account.
func (s *Server) folderFor(r *http.Request, folder string) (string, error) {
	if folder == "" {
		return accountOf(r).Home, nil
	}
	return folder, ownFolder(s, r, folder)
}

// ─── What is told ───────────────────────────────────────────────────

// outward is the opposite of folderFor: the account does not learn that its top level is a folder.
func outward(r *http.Request, folder *string) *string {
	if folder != nil && *folder == accountOf(r).Home {
		return nil
	}
	return folder
}

func outwardTrail(r *http.Request, trail []store.Folder) []store.Folder {
	home := accountOf(r).Home
	trail = slices.DeleteFunc(trail, func(f store.Folder) bool { return f.ID == home })
	outwardFolders(r, trail)
	return trail
}

func outwardFolders(r *http.Request, list []store.Folder) {
	for i := range list {
		list[i].ParentID = outward(r, list[i].ParentID)
	}
}

func outwardUpload(r *http.Request, u *store.Upload) *store.Upload {
	u.FolderID = outward(r, u.FolderID)
	return u
}

// seenPlace is what the account learns about where a file is kept. Disks and R2 are the business of the admin.
func seenPlace(r *http.Request, p r2.Place) r2.Place {
	if accountOf(r).IsAdmin() {
		return p
	}
	return r2.Place{Effective: store.OnlyServer, State: "server"}
}

// ─── Room ───────────────────────────────────────────────────────────

var errQuota = &apiError{status: 507, Code: "quota", Message: "The storage of this account is not enough for that."}

func overQuota(err error) error {
	var q *store.QuotaError
	if errors.As(err, &q) {
		return errQuota
	}
	return err
}

// makeRoom drops uploads of strangers into this account that have not moved for a while, if that is enough to make the
// missing room. Otherwise anyone with the link of a request could fill the account with files that never come.
func (s *Server) makeRoom(ctx context.Context, owner string, missing int64) (bool, error) {
	idle, err := s.store.IdleGuests(ctx, owner, guestIdleSince())
	if err != nil {
		return false, err
	}
	sum, enough := int64(0), 0
	for sum < missing && enough < len(idle) {
		sum += idle[enough].Size
		enough++
	}
	if sum < missing {
		return false, nil
	}
	for _, u := range idle[:enough] {
		if err := s.dropUpload(ctx, u.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
	}
	return true, nil
}

// withRoom tries once more after making room.
func (s *Server) withRoom(ctx context.Context, owner string, try func() error) error {
	err := try()
	var q *store.QuotaError
	if !errors.As(err, &q) {
		return err
	}
	made, err2 := s.makeRoom(ctx, owner, q.Missing)
	if err2 != nil {
		return err2
	}
	if !made {
		return err
	}
	return try()
}
