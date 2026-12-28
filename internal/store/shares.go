package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Share struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Cover         string `json:"cover"` // changes with every new picture, empty without one
	PasswordHash  string `json:"-"`
	HasPassword   bool   `json:"hasPassword"`
	ExpiresAt     *int64 `json:"expiresAt"`
	MaxDownloads  *int64 `json:"maxDownloads"`
	DownloadCount int64  `json:"downloadCount"`
	Locked        bool   `json:"locked"`
	Storage       string `json:"storage"` // choice for files without one of their own
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	Status        string `json:"status"` // open, locked, expired, exhausted

	Kind     string  `json:"kind"` // files, folder, request
	FolderID *string `json:"folderId"`
	Accent   string  `json:"accent"` // colour of the page like #ff5a36, empty: the usual one
	Text     string  `json:"text"`   // Markdown
	MaxFile  int64   `json:"maxFile"`
	MaxTotal int64   `json:"maxTotal"`
	MaxFiles int64   `json:"maxFiles"`

	// The rules above are those of the first link. Locked closes the whole share, FirstLocked only that link.
	FirstName   string `json:"-"`
	FirstLocked bool   `json:"-"`
	Links       []Link `json:"-"` // the first one is always there
	Owner       string `json:"-"` // id of the account, empty for the admin
	Barred      bool   `json:"-"` // the admin has closed all shares of that account

	VersionCount int    `json:"versionCount"`
	Latest       string `json:"latest"`
	TotalSize    int64  `json:"totalSize"`

	Versions []Version `json:"versions,omitempty"`
}

type Version struct {
	ID        string `json:"id"`
	ShareID   string `json:"-"`
	Label     string `json:"label"`
	Notes     string `json:"notes"`
	CreatedAt int64  `json:"createdAt"`
	Items     []Item `json:"items"`
}

// Item is a file offered in a version.
type Item struct {
	ID        string `json:"id"`
	VersionID string `json:"-"`
	FileID    string `json:"fileId"`
	Platform  string `json:"platform"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Storage   string `json:"-"` // choice for this file
}

const shareCols = `SELECT s.id, s.slug, s.name, s.description, s.cover, s.password_hash, s.expires_at, s.max_downloads, s.download_count,
	s.locked, ifnull((SELECT choice FROM share_choices c WHERE c.share_id = s.id), ''), s.created_at, s.updated_at,
	(SELECT count(*) FROM versions v WHERE v.share_id = s.id),
	ifnull((SELECT v.label FROM versions v WHERE v.share_id = s.id ORDER BY v.seq DESC LIMIT 1), ''),
	ifnull((SELECT sum(f.size) FROM version_files vf JOIN files f ON f.id = vf.file_id
		WHERE vf.version_id = (SELECT v.id FROM versions v WHERE v.share_id = s.id ORDER BY v.seq DESC LIMIT 1)), 0),
	ifnull(m.kind, 'files'), m.folder_id, ifnull(m.accent, ''), ifnull(m.body, ''), ifnull(m.max_file, 0), ifnull(m.max_total, 0),
	ifnull(m.max_files, 0), ifnull(m.link_name, ''), ifnull(m.halted, 0), ifnull(m.first_locked, 0), ifnull(o.user_id, ''), ifnull(u.shares_locked, 0)
	FROM shares s LEFT JOIN share_more m ON m.share_id = s.id LEFT JOIN share_owners o ON o.share_id = s.id LEFT JOIN users u ON u.id = o.user_id`

// shareOf is the condition for a column share_id. It takes the owner.
const shareOf = "ifnull((SELECT o.user_id FROM share_owners o WHERE o.share_id = %s), '') = ?"

func scanShare(scan func(...any) error, s *Share) error {
	var halted, before bool
	err := scan(&s.ID, &s.Slug, &s.Name, &s.Description, &s.Cover, &s.PasswordHash, &s.ExpiresAt, &s.MaxDownloads, &s.DownloadCount,
		&s.FirstLocked, &s.Storage, &s.CreatedAt, &s.UpdatedAt, &s.VersionCount, &s.Latest, &s.TotalSize,
		&s.Kind, &s.FolderID, &s.Accent, &s.Text, &s.MaxFile, &s.MaxTotal, &s.MaxFiles, &s.FirstName, &halted, &before, &s.Owner, &s.Barred)
	s.Name = plainName(s.Name)
	// A closed share also has its first link locked, for the previous version. first_locked remembers how it was before.
	if s.Locked = halted; halted {
		s.FirstLocked = before
	}
	s.HasPassword = s.PasswordHash != ""
	s.Links = []Link{s.first()}
	s.Status = s.Links[0].Status
	return err
}

func (s *Store) Shares(ctx context.Context, owner string) ([]Share, error) {
	shares, err := list(ctx, s.db, scanShare, shareCols+" WHERE ifnull(o.user_id, '') = ? ORDER BY s.updated_at DESC, s.name", owner)
	if err != nil {
		return nil, err
	}
	links, err := list(ctx, s.db, scanLink, linkCols+" ORDER BY created_at, rowid")
	for i := range shares {
		shares[i].join(links)
	}
	return shares, err
}

func (s *Store) Share(ctx context.Context, id string) (*Share, error) {
	return s.fullShare(ctx, "s.id = ?", id)
}

func (s *Store) ShareBySlug(ctx context.Context, slug string) (*Share, error) {
	return s.fullShare(ctx, "s.slug = ?", slug)
}

func (s *Store) ShareByName(ctx context.Context, owner, name string) (*Share, error) {
	return s.fullShare(ctx, "s.name = ?", ownedName(owner, name))
}

func (s *Store) fullShare(ctx context.Context, where, arg string) (*Share, error) {
	sh, err := one(ctx, s.db, scanShare, shareCols+" WHERE "+where, arg)
	if err != nil {
		return nil, err
	}
	links, err := list(ctx, s.db, scanLink, linkCols+" WHERE share_id = ? ORDER BY created_at, rowid", sh.ID)
	if err != nil {
		return nil, err
	}
	sh.join(links)
	sh.Versions, err = list(ctx, s.db, func(scan func(...any) error, v *Version) error {
		v.Items = []Item{}
		return scan(&v.ID, &v.ShareID, &v.Label, &v.Notes, &v.CreatedAt)
	}, "SELECT id, share_id, label, notes, created_at FROM versions WHERE share_id = ? ORDER BY seq DESC", sh.ID)
	if err != nil {
		return nil, err
	}
	items, err := list(ctx, s.db, func(scan func(...any) error, i *Item) error {
		return scan(&i.ID, &i.VersionID, &i.FileID, &i.Platform, &i.Name, &i.Size, &i.SHA256, &i.Storage)
	}, `SELECT vf.id, vf.version_id, vf.file_id, vf.platform, f.name, f.size, f.sha256, ifnull(c.choice, '')
		FROM version_files vf JOIN versions v ON v.id = vf.version_id JOIN files f ON f.id = vf.file_id
		LEFT JOIN file_choices c ON c.file_id = f.id WHERE v.share_id = ? ORDER BY vf.seq`, sh.ID)
	if err != nil {
		return nil, err
	}
	for i := range sh.Versions {
		for _, it := range items {
			if it.VersionID == sh.Versions[i].ID {
				sh.Versions[i].Items = append(sh.Versions[i].Items, it)
			}
		}
	}
	return sh, nil
}

// Item finds a file of the share by the id used in download links.
func (s *Share) Item(id string) *Item {
	for i := range s.Versions {
		for j := range s.Versions[i].Items {
			if s.Versions[i].Items[j].ID == id {
				return &s.Versions[i].Items[j]
			}
		}
	}
	return nil
}

func (s *Store) CreateShare(ctx context.Context, owner, name string) (id string, err error) {
	id = NewID()
	return id, s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO shares (id, slug, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", id, NewID(), ownedName(owner, name), now(), now()); err != nil {
			return wrap(err)
		}
		return own(ctx, tx, "share_owners", id, owner)
	})
}

// UpdateShare writes the editable columns of sh.
func (s *Store) UpdateShare(ctx context.Context, sh *Share) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		err := exec(ctx, tx, `UPDATE shares SET slug = ?, name = ?, description = ?, cover = ?, password_hash = ?, expires_at = ?, max_downloads = ?,
			locked = ?, updated_at = ? WHERE id = ?`,
			sh.Slug, ownedName(sh.Owner, sh.Name), sh.Description, sh.Cover, sh.PasswordHash, sh.ExpiresAt, sh.MaxDownloads, sh.Locked || sh.FirstLocked, now(), sh.ID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO share_more (share_id, kind, folder_id, link_name, halted, first_locked, accent, body, max_file, max_total, max_files)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET kind = excluded.kind, folder_id = excluded.folder_id,
			link_name = excluded.link_name, halted = excluded.halted, first_locked = excluded.first_locked, accent = excluded.accent, body = excluded.body,
			max_file = excluded.max_file, max_total = excluded.max_total, max_files = excluded.max_files`,
			sh.ID, sh.Kind, sh.FolderID, sh.FirstName, sh.Locked, sh.FirstLocked, sh.Accent, sh.Text, sh.MaxFile, sh.MaxTotal, sh.MaxFiles)
		return wrap(err)
	})
}

func (s *Store) ResetDownloads(ctx context.Context, id string) error {
	return exec(ctx, s.db, "UPDATE shares SET download_count = 0 WHERE id = ?", id)
}

// DeleteShare also gives up the copies in R2 that the share has handed out. A signed link names the copy, so it is dead
// once that is gone. A copy that is wanted for another reason is made anew under another name.
func (s *Store) DeleteShare(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return deleteShare(ctx, tx, id) })
}

func deleteShare(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE r2_objects SET state = 'deleting' WHERE state = 'ready' AND file_id IN
		(SELECT vf.file_id FROM version_files vf JOIN versions v ON v.id = vf.version_id WHERE v.share_id = ?1
		UNION SELECT f.id FROM files f WHERE f.folder_id IN (WITH RECURSIVE down (id) AS (
			SELECT folder_id FROM share_more WHERE share_id = ?1 AND kind = 'folder'
			UNION SELECT c.id FROM folders c JOIN down ON ifnull(c.parent_id, '') = down.id) SELECT id FROM down))`, id)
	if err != nil {
		return err
	}
	return exec(ctx, tx, "DELETE FROM shares WHERE id = ?", id)
}

var ErrForeign = errors.New("made by someone else")

type NewItem struct {
	FileID   string `json:"fileId"`
	Platform string `json:"platform"`
}

// PutVersion adds files to the version with this label and creates the version if needed. A file with the same
// name in that version is replaced, so publishing twice gives the same result. With a key, only versions that this
// key made itself can be changed.
func (s *Store) PutVersion(ctx context.Context, key, share, label string, notes *string, items []NewItem) (id string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var maker sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT id, key_id FROM versions WHERE share_id = ? AND label = ?", share, label).Scan(&id, &maker)
		if err == nil && key != "" && maker.String != key {
			return ErrForeign
		}
		if errors.Is(err, sql.ErrNoRows) {
			id = NewID()
			_, err = tx.ExecContext(ctx, `INSERT INTO versions VALUES (?, ?, ?, '', (SELECT ifnull(max(seq), 0) + 1 FROM versions WHERE share_id = ?), ?, ?)`,
				id, share, label, share, now(), null(key))
		}
		if err != nil {
			return wrap(err)
		}
		if notes != nil {
			if err := exec(ctx, tx, "UPDATE versions SET notes = ? WHERE id = ?", *notes, id); err != nil {
				return err
			}
		}
		for _, it := range items {
			_, err := tx.ExecContext(ctx, `DELETE FROM version_files WHERE version_id = ? AND file_id IN
				(SELECT f.id FROM files f WHERE f.name = (SELECT name FROM files WHERE id = ?))`, id, it.FileID)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO version_files VALUES (?, ?, ?, ?, (SELECT ifnull(max(seq), 0) + 1 FROM version_files WHERE version_id = ?))`,
				NewID(), id, it.FileID, it.Platform, id)
			if err != nil {
				return wrap(err)
			}
		}
		return exec(ctx, tx, "UPDATE shares SET updated_at = ? WHERE id = ?", now(), share)
	})
	return id, err
}

// UpdateVersion only touches versions of the given share. So do the functions below.
func (s *Store) UpdateVersion(ctx context.Context, share, id, label, notes string) error {
	return exec(ctx, s.db, "UPDATE versions SET label = ?, notes = ? WHERE id = ? AND share_id = ?", label, notes, id, share)
}

func (s *Store) DeleteVersion(ctx context.Context, share, id string) error {
	return exec(ctx, s.db, "DELETE FROM versions WHERE id = ? AND share_id = ?", id, share)
}

func (s *Store) SetPlatform(ctx context.Context, share, item, platform string) error {
	return exec(ctx, s.db, "UPDATE version_files SET platform = ? WHERE id = ? AND version_id IN (SELECT id FROM versions WHERE share_id = ?)", platform, item, share)
}

func (s *Store) DeleteItem(ctx context.Context, share, item string) error {
	return exec(ctx, s.db, "DELETE FROM version_files WHERE id = ? AND version_id IN (SELECT id FROM versions WHERE share_id = ?)", item, share)
}

// ─── Downloads ──────────────────────────────────────────────────────

var (
	ErrExhausted = errors.New("no downloads left")
	ErrSpent     = errors.New("ticket does not cover this")
)

const ticketLife = 12 * time.Hour

// Visit says what is counted where. Country and Device may be empty: not known.
type Visit struct {
	Share, Link, Item string // no Link means the first one
	Country, Device   string
}

// ticketTable: tickets for versions behind the first link are where they always were. The others name their link.
func ticketTable(item string) string {
	if strings.Contains(item, "/") {
		return "link_tickets"
	}
	return "tickets"
}

// TicketItem is what a ticket is good for.
func (v Visit) TicketItem(kind string) string {
	// An archive is no single file, so its ticket cannot lie in the table that refers to them.
	if kind == "files" && !strings.HasPrefix(v.Item, "zip-") && (v.Link == "" || v.Link == v.Share) {
		return v.Item
	}
	return cmp.Or(v.Link, v.Share) + "/" + v.Item
}

// StartDownload counts one download, unless the limit is reached. For a share with a limit it also returns a ticket
// for resuming, from which the first bytes are already taken. Other shares need no row, so nobody can fill the database.
func (s *Store) StartDownload(ctx context.Context, v Visit, item string, size, first int64, limited bool) (ticket string, err error) {
	table, id := "share_links", v.Link
	if id == "" || id == v.Share {
		table, id = "shares", v.Share
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		err := exec(ctx, tx, "UPDATE "+table+" SET download_count = download_count + 1 WHERE id = ? AND (max_downloads IS NULL OR download_count < max_downloads)", id)
		if errors.Is(err, ErrNotFound) {
			return ErrExhausted
		}
		if err != nil {
			return err
		}
		if err := addStat(ctx, tx, v, 0, 1, 0); err != nil || !limited {
			return err
		}
		ticket = NewID()
		// What a broken connection swallowed has to be sent again. Half the size is too little for a second copy.
		_, err = tx.ExecContext(ctx, "INSERT INTO "+ticketTable(item)+" (token_hash, item_id, bytes_left, held, expires_at) VALUES (?, ?, ?, ?, ?)",
			Hash(ticket), item, size+min(size/2, 64<<20)-first, first, time.Now().Add(ticketLife).Unix())
		return wrap(err)
	})
	return ticket, err
}

// TakeBytes reserves bytes on the ticket before they are sent. Requests at the same moment cannot use them twice.
func (s *Store) TakeBytes(ctx context.Context, ticket, item string, n int64) error {
	err := exec(ctx, s.db, "UPDATE "+ticketTable(item)+" SET bytes_left = bytes_left - ?1, held = held + ?1 WHERE token_hash = ?2 AND item_id = ?3 AND bytes_left >= ?1 AND expires_at > ?4",
		n, Hash(ticket), item, now())
	if errors.Is(err, ErrNotFound) {
		return ErrSpent
	}
	return err
}

// TicketLeft is what the ticket still covers, without what running transfers hold.
func (s *Store) TicketLeft(ctx context.Context, ticket, item string) (n int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT bytes_left FROM "+ticketTable(item)+" WHERE token_hash = ? AND item_id = ? AND expires_at > ?", Hash(ticket), item, now()).Scan(&n)
	return n, wrap(err)
}

// SettleBytes ends a reservation and gives back what was not sent.
func (s *Store) SettleBytes(ctx context.Context, ticket string, reserved, unsent int64) error {
	for _, table := range []string{"tickets", "link_tickets"} {
		if _, err := s.db.ExecContext(ctx, "UPDATE "+table+" SET bytes_left = bytes_left + ?, held = held - ? WHERE token_hash = ?", unsent, reserved, Hash(ticket)); err != nil {
			return err
		}
	}
	return nil
}

// ReleaseHeld gives back what was reserved when the server crashed. Only for the start, when nothing is being sent.
func (s *Store) ReleaseHeld(ctx context.Context) error {
	for _, table := range []string{"tickets", "link_tickets"} {
		if _, err := s.db.ExecContext(ctx, "UPDATE "+table+" SET bytes_left = bytes_left + held, held = 0 WHERE held <> 0"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AddBytes(ctx context.Context, v Visit, n int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return addStat(ctx, tx, v, 0, 0, n) })
}

func (s *Store) AddView(ctx context.Context, v Visit) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return addStat(ctx, tx, v, 1, 0, 0) })
}

func addStat(ctx context.Context, tx *sql.Tx, v Visit, views, downloads, bytes int64) error {
	day := time.Now().Format(time.DateOnly)
	_, err := tx.ExecContext(ctx, `INSERT INTO stats VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET
		views = views + excluded.views, downloads = downloads + excluded.downloads, bytes = bytes + excluded.bytes`,
		day, v.Share, v.Item, views, downloads, bytes)
	for _, by := range [][2]string{{"link", cmp.Or(v.Link, v.Share)}, {"country", v.Country}, {"device", v.Device}} {
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO stats_by VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET
				views = views + excluded.views, downloads = downloads + excluded.downloads, bytes = bytes + excluded.bytes`,
				day, v.Share, by[0], by[1], views, downloads, bytes)
		}
	}
	return wrap(err)
}

type Sums struct {
	Views     int64 `json:"views"`
	Downloads int64 `json:"downloads"`
	Bytes     int64 `json:"bytes"`
}

type DaySums struct {
	Day string `json:"day"`
	Sums
}

type ShareSums struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sums
}

// Stats sums up the last days, per day and per share. An empty share means all of the account.
func (s *Store) Stats(ctx context.Context, owner, share string, days int) ([]DaySums, []ShareSums, error) {
	from := time.Now().AddDate(0, 0, 1-days)
	const sums = "ifnull(sum(views), 0), ifnull(sum(downloads), 0), ifnull(sum(bytes), 0)"
	found, err := list(ctx, s.db, func(scan func(...any) error, d *DaySums) error { return scan(&d.Day, &d.Views, &d.Downloads, &d.Bytes) },
		"SELECT day, "+sums+" FROM stats WHERE day >= ? AND (? = '' OR share_id = ?) AND "+fmt.Sprintf(shareOf, "share_id")+" GROUP BY day", from.Format(time.DateOnly), share, share, owner)
	if err != nil {
		return nil, nil, err
	}
	byDay := make([]DaySums, days)
	for i := range byDay {
		byDay[i].Day = from.AddDate(0, 0, i).Format(time.DateOnly)
		for _, f := range found {
			if f.Day == byDay[i].Day {
				byDay[i] = f
			}
		}
	}
	byShare, err := list(ctx, s.db, func(scan func(...any) error, d *ShareSums) error {
		err := scan(&d.ID, &d.Name, &d.Views, &d.Downloads, &d.Bytes)
		d.Name = plainName(d.Name)
		return err
	}, "SELECT s.id, s.name, "+sums+` FROM shares s JOIN stats t ON t.share_id = s.id AND t.day >= ?
		WHERE (? = '' OR s.id = ?) AND `+fmt.Sprintf(shareOf, "s.id")+` GROUP BY s.id ORDER BY sum(downloads) DESC, sum(views) DESC, s.name`, from.Format(time.DateOnly), share, share, owner)
	return byDay, byShare, err
}

// ─── R2 ─────────────────────────────────────────────────────────────

type R2Object struct {
	FileID string
	Key    string
	Size   int64
	State  string
}

func (s *Store) R2Objects(ctx context.Context) ([]R2Object, error) {
	return list(ctx, s.db, func(scan func(...any) error, o *R2Object) error { return scan(&o.FileID, &o.Key, &o.Size, &o.State) },
		"SELECT file_id, object_key, size, state FROM r2_objects ORDER BY created_at")
}

func (s *Store) R2Ready(ctx context.Context, file string) (key string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT object_key FROM r2_objects WHERE file_id = ? AND state = 'ready'", file).Scan(&key)
	return key, wrap(err)
}

func (s *Store) R2Add(ctx context.Context, o R2Object) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO r2_objects VALUES (?, ?, ?, ?, ?)", o.FileID, o.Key, o.Size, o.State, now())
	return wrap(err)
}

func (s *Store) R2SetState(ctx context.Context, file, state string) error {
	return exec(ctx, s.db, "UPDATE r2_objects SET state = ? WHERE file_id = ?", state, file)
}

func (s *Store) R2Remove(ctx context.Context, file string) error {
	return exec(ctx, s.db, "DELETE FROM r2_objects WHERE file_id = ?", file)
}

// R2Spend books operations for this month and refuses when a limit would be passed.
func (s *Store) R2Spend(ctx context.Context, writes, reads, maxWrites, maxReads int64) error {
	month := time.Now().UTC().Format("2006-01")
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO r2_usage (month) VALUES (?) ON CONFLICT DO NOTHING", month); err != nil {
			return err
		}
		err := exec(ctx, tx, "UPDATE r2_usage SET writes = writes + ?, reads = reads + ? WHERE month = ? AND writes + ? <= ? AND reads + ? <= ?",
			writes, reads, month, writes, maxWrites, reads, maxReads)
		if errors.Is(err, ErrNotFound) {
			return ErrExhausted
		}
		return err
	})
}

func (s *Store) R2Usage(ctx context.Context) (bytes, writes, reads int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT (SELECT ifnull(sum(size), 0) FROM r2_objects),
		ifnull((SELECT writes FROM r2_usage WHERE month = ?1), 0), ifnull((SELECT reads FROM r2_usage WHERE month = ?1), 0)`,
		time.Now().UTC().Format("2006-01")).Scan(&bytes, &writes, &reads)
	return
}
