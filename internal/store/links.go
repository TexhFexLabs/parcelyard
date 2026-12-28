package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Link is one way to a share, with rules and a count of its own. The first one has the id of the share.
type Link struct {
	ID            string `json:"id"`
	ShareID       string `json:"-"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	PasswordHash  string `json:"-"`
	HasPassword   bool   `json:"hasPassword"`
	ExpiresAt     *int64 `json:"expiresAt"`
	MaxDownloads  *int64 `json:"maxDownloads"`
	DownloadCount int64  `json:"downloadCount"`
	Locked        bool   `json:"locked"`
	Status        string `json:"status"` // like that of a share
	CreatedAt     int64  `json:"createdAt"`
}

const linkCols = `SELECT id, share_id, slug, name, password_hash, expires_at, max_downloads, download_count, locked, created_at FROM share_links`

func scanLink(scan func(...any) error, l *Link) error {
	return scan(&l.ID, &l.ShareID, &l.Slug, &l.Name, &l.PasswordHash, &l.ExpiresAt, &l.MaxDownloads, &l.DownloadCount, &l.Locked, &l.CreatedAt)
}

// judge works out the state. closed: the whole share is.
func (l *Link) judge(closed bool) {
	l.HasPassword = l.PasswordHash != ""
	switch {
	case l.Locked || closed:
		l.Status = "locked"
	case l.ExpiresAt != nil && *l.ExpiresAt <= time.Now().Unix():
		l.Status = "expired"
	case l.MaxDownloads != nil && l.DownloadCount >= *l.MaxDownloads:
		l.Status = "exhausted"
	default:
		l.Status = "open"
	}
}

func (s *Share) first() Link {
	l := Link{ID: s.ID, ShareID: s.ID, Slug: s.Slug, Name: s.FirstName, PasswordHash: s.PasswordHash, ExpiresAt: s.ExpiresAt,
		MaxDownloads: s.MaxDownloads, DownloadCount: s.DownloadCount, Locked: s.FirstLocked, CreatedAt: s.CreatedAt}
	l.judge(s.Locked || s.Barred)
	return l
}

// join adds those of the links that belong to the share. A share counts as open as long as one of them is.
func (s *Share) join(links []Link) {
	for _, l := range links {
		if l.ShareID == s.ID {
			l.judge(s.Locked || s.Barred)
			s.Links = append(s.Links, l)
			if l.Status == "open" {
				s.Status = "open"
			}
		}
	}
}

// Link finds a link of the share by its id.
func (s *Share) Link(id string) *Link {
	for i := range s.Links {
		if s.Links[i].ID == id {
			return &s.Links[i]
		}
	}
	return nil
}

// OpenLink finds the share and the link behind a public address.
func (s *Store) OpenLink(ctx context.Context, slug string) (*Share, *Link, error) {
	sh, err := s.ShareBySlug(ctx, slug)
	if err == nil {
		return sh, &sh.Links[0], nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}
	l, err := one(ctx, s.db, scanLink, linkCols+" WHERE slug = ?", slug)
	if err != nil {
		return nil, nil, err
	}
	if sh, err = s.Share(ctx, l.ShareID); err != nil {
		return nil, nil, err
	}
	if l = sh.Link(l.ID); l == nil {
		return nil, nil, ErrNotFound
	}
	return sh, l, nil
}

var ErrTooMany = errors.New("too many")

const maxLinks = 200

func (s *Store) CreateLink(ctx context.Context, share, name string) (id string, err error) {
	id = NewID()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM share_links WHERE share_id = ?", share).Scan(&n); err != nil {
			return err
		}
		if n >= maxLinks {
			return ErrTooMany
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO share_links (id, share_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)", id, share, NewID(), name, now())
		return wrap(err)
	})
	return id, err
}

// UpdateLink writes what can be changed about the link. The first one is kept with its share.
func (s *Store) UpdateLink(ctx context.Context, sh *Share, l *Link) error {
	if l.ID == sh.ID {
		sh.Slug, sh.FirstName, sh.PasswordHash, sh.ExpiresAt, sh.MaxDownloads, sh.FirstLocked = l.Slug, l.Name, l.PasswordHash, l.ExpiresAt, l.MaxDownloads, l.Locked
		return s.UpdateShare(ctx, sh)
	}
	return exec(ctx, s.db, "UPDATE share_links SET slug = ?, name = ?, password_hash = ?, expires_at = ?, max_downloads = ?, locked = ? WHERE id = ? AND share_id = ?",
		l.Slug, l.Name, l.PasswordHash, l.ExpiresAt, l.MaxDownloads, l.Locked, l.ID, sh.ID)
}

func (s *Store) ResetLink(ctx context.Context, sh *Share, id string) error {
	if id == sh.ID {
		return s.ResetDownloads(ctx, id)
	}
	return exec(ctx, s.db, "UPDATE share_links SET download_count = 0 WHERE id = ? AND share_id = ?", id, sh.ID)
}

func (s *Store) DeleteLink(ctx context.Context, share, id string) error {
	return exec(ctx, s.db, "DELETE FROM share_links WHERE id = ? AND share_id = ?", id, share)
}

// ─── Shared folders ─────────────────────────────────────────────────

// Everything that is asked for in a shared folder has to pass one of these. They follow the folders as they are right
// now, so what is moved out of the shared folder is out of reach at once.

const upward = `WITH RECURSIVE up (id) AS (
	SELECT ?1 UNION SELECT f.parent_id FROM folders f JOIN up ON f.id = up.id WHERE f.parent_id IS NOT NULL
) SELECT EXISTS (SELECT 1 FROM up WHERE id = ?2)`

// FolderInside reports whether the folder is root or lies somewhere below it.
func (s *Store) FolderInside(ctx context.Context, root, folder string) (yes bool, err error) {
	if root == "" || folder == "" {
		return false, nil
	}
	err = s.db.QueryRowContext(ctx, upward, folder, root).Scan(&yes)
	return yes, err
}

// FileInside returns the file, if it lies somewhere below root.
func (s *Store) FileInside(ctx context.Context, root, id string) (*Item, error) {
	var folder *string
	it := Item{ID: id, FileID: id}
	err := s.db.QueryRowContext(ctx, `SELECT f.folder_id, f.name, f.size, f.sha256, ifnull(c.choice, '') FROM files f
		LEFT JOIN file_choices c ON c.file_id = f.id WHERE f.id = ?`, id).Scan(&folder, &it.Name, &it.Size, &it.SHA256, &it.Storage)
	if err != nil {
		return nil, wrap(err)
	}
	if folder == nil {
		return nil, ErrNotFound
	}
	inside, err := s.FolderInside(ctx, root, *folder)
	if err == nil && !inside {
		err = ErrNotFound
	}
	return &it, err
}

// TreeFile is a file somewhere below a folder. Path has the names of the folders in between.
type TreeFile struct {
	ID, Path, Name string
	Size, Created  int64
}

const treeBelow = `WITH RECURSIVE down (id, path, depth) AS (
	SELECT id, '', 0 FROM folders WHERE id = ?
	UNION ALL SELECT c.id, down.path || c.name || '/', down.depth + 1 FROM folders c JOIN down ON ifnull(c.parent_id, '') = down.id WHERE down.depth < 100
) `

// Tree lists the files below a folder, and as entries without an id the folders, so that empty ones are not lost.
func (s *Store) Tree(ctx context.Context, folder string) ([]TreeFile, error) {
	return list(ctx, s.db, func(scan func(...any) error, f *TreeFile) error {
		return scan(&f.ID, &f.Path, &f.Name, &f.Size, &f.Created)
	},
		treeBelow+`SELECT '', path, '', 0, 0 FROM down WHERE path <> '' UNION ALL
		SELECT f.id, down.path, f.name, f.size, f.created_at FROM down JOIN files f ON ifnull(f.folder_id, '') = down.id ORDER BY 2, 3`, folder)
}

// FolderFiles lists the first files right in the folder.
func (s *Store) FolderFiles(ctx context.Context, folder string, limit int) ([]File, error) {
	return list(ctx, s.db, func(scan func(...any) error, f *File) error {
		return scan(&f.ID, &f.Name, &f.Size, &f.SHA256, &f.CreatedAt)
	},
		"SELECT id, name, size, sha256, created_at FROM files WHERE ifnull(folder_id, '') = ? ORDER BY name COLLATE NOCASE LIMIT ?", folder, limit)
}

func (s *Store) CountFiles(ctx context.Context, folder string) (n int, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM files WHERE ifnull(folder_id, '') = ?", folder).Scan(&n)
	return
}

// FolderSum counts the files below a folder.
func (s *Store) FolderSum(ctx context.Context, folder string) (files, bytes int64, err error) {
	err = s.db.QueryRowContext(ctx, treeBelow+"SELECT count(*), ifnull(sum(f.size), 0) FROM down JOIN files f ON ifnull(f.folder_id, '') = down.id", folder).Scan(&files, &bytes)
	return
}

// ─── Requests ───────────────────────────────────────────────────────

var ErrFull = errors.New("request takes no more")

// Received is what came in through a request, with what is still on its way.
type Received struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
	Open  int64 `json:"open"`
}

const receivedCols = `SELECT count(*), ifnull(sum(r.size), 0), count(u.id) FROM request_uploads r
	LEFT JOIN uploads u ON u.id = r.upload_id AND u.state <> 'done' WHERE r.share_id = ?`

func (s *Store) Received(ctx context.Context, share string) (r Received, err error) {
	err = s.db.QueryRowContext(ctx, receivedCols, share).Scan(&r.Files, &r.Bytes, &r.Open)
	return
}

// ReceivedBy counts the files per link.
func (s *Store) ReceivedBy(ctx context.Context, share string) (map[string]int64, error) {
	type row struct {
		link string
		n    int64
	}
	rows, err := list(ctx, s.db, func(scan func(...any) error, r *row) error { return scan(&r.link, &r.n) },
		"SELECT link_id, count(*) FROM request_uploads WHERE share_id = ? GROUP BY link_id", share)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.link] = r.n
	}
	return out, err
}

// ForgetReceived starts counting anew. What is on its way still counts.
func (s *Store) ForgetReceived(ctx context.Context, share string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM request_uploads WHERE share_id = ? AND NOT EXISTS
		(SELECT 1 FROM uploads u WHERE u.id = upload_id AND u.state <> 'done')`, share)
	return err
}

// CreateRequestUpload starts an upload of a stranger, if the limits of the request leave room for it. open is how many may
// be unfinished. The token is the only proof that an upload belongs to someone.
func (s *Store) CreateRequestUpload(ctx context.Context, sh *Share, link, name string, size, chunk, modified int64, volume string, open int64) (u *Upload, token string, err error) {
	if sh.Kind != "request" || sh.FolderID == nil {
		return nil, "", ErrNotFound
	}
	id := NewID()
	token = NewID()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var r Received
		if err := tx.QueryRowContext(ctx, receivedCols, sh.ID).Scan(&r.Files, &r.Bytes, &r.Open); err != nil {
			return err
		}
		if r.Files >= sh.MaxFiles || size > sh.MaxTotal-r.Bytes || r.Open >= open {
			return ErrFull
		}
		if err := fits(ctx, tx, sh.FolderID, size); err != nil {
			return err
		}
		t := now()
		if _, err := tx.ExecContext(ctx, `INSERT INTO uploads (id, folder_id, name, size, chunk_size, modified, state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 'open', ?, ?)`, id, *sh.FolderID, name, size, chunk, modified, t, t); err != nil {
			return wrap(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO file_volumes VALUES (?, ?)", id, volume); err != nil {
			return wrap(err)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO request_uploads VALUES (?, ?, ?, ?, ?, ?)", id, sh.ID, link, Hash(token), size, t)
		return wrap(err)
	})
	if err != nil {
		return nil, "", err
	}
	u, err = s.Upload(ctx, id)
	return u, token, err
}

// RequestUpload finds an upload that was started through this link with this token.
func (s *Store) RequestUpload(ctx context.Context, share, link, id, token string) (*Upload, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM request_uploads WHERE upload_id = ? AND share_id = ? AND link_id = ? AND token_hash = ?",
		id, share, link, Hash(token)).Scan(&n)
	if err != nil {
		return nil, wrap(err)
	}
	return s.Upload(ctx, id)
}

// IdleRequestUploads names unfinished uploads that nobody has touched since the given time, the longest first. An empty
// share means all of them.
func (s *Store) IdleRequestUploads(ctx context.Context, share string, before int64) ([]string, error) {
	return list(ctx, s.db, func(scan func(...any) error, v *string) error { return scan(v) },
		`SELECT u.id FROM uploads u JOIN request_uploads r ON r.upload_id = u.id
		WHERE u.state IN ('open', 'failed') AND u.updated_at < ? AND (? = '' OR r.share_id = ?) ORDER BY u.updated_at`, before, share, share)
}

// OwnUploads drops from the list what strangers are sending.
func (s *Store) OwnUploads(ctx context.Context, all []Upload) ([]Upload, error) {
	foreign, err := s.pairs(ctx, "SELECT upload_id, share_id FROM request_uploads r WHERE EXISTS (SELECT 1 FROM uploads u WHERE u.id = r.upload_id)")
	out := []Upload{}
	for _, u := range all {
		if _, yes := foreign[u.ID]; !yes {
			out = append(out, u)
		}
	}
	return out, err
}

// ─── Sums ───────────────────────────────────────────────────────────

type ValueSums struct {
	Value string `json:"value"`
	Sums
}

// StatsBy sums up the last days by link, country or device.
func (s *Store) StatsBy(ctx context.Context, owner, kind, share string, days int) ([]ValueSums, error) {
	from := time.Now().AddDate(0, 0, 1-days).Format(time.DateOnly)
	return list(ctx, s.db, func(scan func(...any) error, v *ValueSums) error {
		return scan(&v.Value, &v.Views, &v.Downloads, &v.Bytes)
	},
		`SELECT value, sum(views), sum(downloads), sum(bytes) FROM stats_by WHERE day >= ? AND kind = ? AND (? = '' OR share_id = ?)
		AND `+fmt.Sprintf(shareOf, "share_id")+` GROUP BY value ORDER BY 3 DESC, 2 DESC, 1`, from, kind, share, share, owner)
}

// QuickShare makes a share for files that are there already. If the name is taken, it gets a number.
func (s *Store) QuickShare(ctx context.Context, owner, want string, expires int64, items []NewItem) (string, error) {
	want = strings.TrimSpace(want)
	id, err := "", ErrExists
	for name, n := want, 2; errors.Is(err, ErrExists) && n < 10_000; n++ {
		id, err = s.CreateShare(ctx, owner, name)
		name = numbered(want, n)
	}
	if err != nil {
		return "", err
	}
	sh, err := s.Share(ctx, id)
	if err == nil {
		sh.ExpiresAt = &expires
		err = s.UpdateShare(ctx, sh)
	}
	if err == nil {
		_, err = s.PutVersion(ctx, "", id, "", nil, items)
	}
	if err != nil {
		return "", errors.Join(err, s.DeleteShare(ctx, id))
	}
	return id, nil
}

func numbered(name string, n int) string { return name + " (" + strconv.Itoa(n) + ")" }

// TouchUpload sets when the upload last moved.
func (s *Store) TouchUpload(ctx context.Context, id string, at int64) error {
	return exec(ctx, s.db, "UPDATE uploads SET updated_at = ? WHERE id = ?", at, id)
}
