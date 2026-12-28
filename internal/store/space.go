package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ─── What lies where ────────────────────────────────────────────────

// Space is what Parcelyard keeps in one place, in bytes.
type Space struct {
	Files   int64 `json:"files"`
	Trash   int64 `json:"trash"`
	Earlier int64 `json:"earlier"`
	Uploads int64 `json:"uploads"` // parts of uploads that are not finished
}

func (s Space) Sum() int64 { return s.Files + s.Trash + s.Earlier + s.Uploads }

// SpaceUse tells it for every disk. The main disk has an empty name.
func (s *Store) SpaceUse(ctx context.Context) (map[string]Space, error) {
	type row struct {
		volume, kind string
		bytes        int64
	}
	rows, err := list(ctx, s.db, func(scan func(...any) error, r *row) error { return scan(&r.volume, &r.kind, &r.bytes) },
		`SELECT ifnull(v.volume, ''), b.kind, sum(b.size) FROM (
			SELECT id, size, 'files' AS kind FROM files UNION ALL SELECT id, size, 'trash' FROM trash UNION ALL SELECT id, size, 'earlier' FROM file_history
			UNION ALL SELECT u.id, min(u.size, u.chunk_size * (SELECT count(*) FROM upload_parts p WHERE p.upload_id = u.id)), 'uploads'
				FROM uploads u WHERE u.state IN ('open', 'finishing', 'failed')
		) b LEFT JOIN file_volumes v ON v.file_id = b.id GROUP BY 1, 2`)
	out := map[string]Space{}
	for _, r := range rows {
		sp := out[r.volume]
		switch r.kind {
		case "files":
			sp.Files = r.bytes
		case "trash":
			sp.Trash = r.bytes
		case "earlier":
			sp.Earlier = r.bytes
		case "uploads":
			sp.Uploads = r.bytes
		}
		out[r.volume] = sp
	}
	return out, err
}

// Count is how much there is of the things people care about.
type Count struct{ Files, Shares, Accounts int64 }

func (s *Store) Everything(ctx context.Context) (n Count, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM files) + (SELECT count(*) FROM trash) + (SELECT count(*) FROM file_history),
		(SELECT count(*) FROM shares), (SELECT count(*) FROM users)`).Scan(&n.Files, &n.Shares, &n.Accounts)
	return n, wrap(err)
}

// Large is one of the largest files of a place.
type Large struct {
	Place    string  `json:"-"`
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	FolderID *string `json:"folderId"`
	Folder   string  `json:"folder"`
	Size     int64   `json:"size"`
}

func scanLarge(scan func(...any) error, l *Large) error {
	return scan(&l.Place, &l.ID, &l.Name, &l.FolderID, &l.Folder, &l.Size)
}

// Largest lists the n largest files of every disk that belong to the admin. The main disk has an empty name.
func (s *Store) Largest(ctx context.Context, n int) ([]Large, error) {
	return list(ctx, s.db, scanLarge, area+` SELECT volume, id, name, folder_id, folder, size FROM (
			SELECT ifnull(v.volume, '') AS volume, f.id, f.name, f.folder_id, ifnull(d.name, '') AS folder, f.size,
				row_number() OVER (PARTITION BY ifnull(v.volume, '') ORDER BY f.size DESC, f.id) AS n
			FROM files f LEFT JOIN file_volumes v ON v.file_id = f.id LEFT JOIN folders d ON d.id = f.folder_id
				WHERE `+inArea("", "f.folder_id")+`
		) WHERE n <= ? ORDER BY volume, size DESC, id`, "", n)
}

// LargestInR2 lists the n largest copies in R2, again only those of the admin.
func (s *Store) LargestInR2(ctx context.Context, n int) ([]Large, error) {
	return list(ctx, s.db, scanLarge, area+` SELECT 'r2', f.id, f.name, f.folder_id, ifnull(d.name, ''), f.size
		FROM r2_objects o JOIN files f ON f.id = o.file_id LEFT JOIN folders d ON d.id = f.folder_id WHERE o.state = 'ready' AND `+inArea("", "f.folder_id")+" ORDER BY f.size DESC, f.id LIMIT ?", "", n)
}

type SpaceDay struct {
	Place string `json:"-"`
	Day   string `json:"day"`
	Used  int64  `json:"used"`
	Other int64  `json:"other"`
	Free  int64  `json:"free"`
}

// NoteSpace keeps one point per day. The last one of the day counts.
func (s *Store) NoteSpace(ctx context.Context, d SpaceDay) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO space_days (day, place, used, other, free) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET used = excluded.used, other = excluded.other, free = excluded.free`, d.Day, d.Place, d.Used, d.Other, d.Free)
	return err
}

func (s *Store) SpaceDays(ctx context.Context, days int) ([]SpaceDay, error) {
	return list(ctx, s.db, func(scan func(...any) error, d *SpaceDay) error {
		return scan(&d.Place, &d.Day, &d.Used, &d.Other, &d.Free)
	},
		"SELECT place, day, used, other, free FROM space_days WHERE day >= ? ORDER BY place, day", time.Now().AddDate(0, 0, 1-days).Format(time.DateOnly))
}

// ─── Speed ──────────────────────────────────────────────────────────

// Speed is one measurement, in bytes per second. Up goes towards the place, Down comes from there.
type Speed struct {
	Place string `json:"place"`
	At    int64  `json:"at"`
	Up    int64  `json:"up"`
	Down  int64  `json:"down"`
}

const keptSpeeds = 20

func (s *Store) AddSpeed(ctx context.Context, place string, up, down int64) (*Speed, error) {
	v := &Speed{Place: place, At: now(), Up: up, Down: down}
	return v, s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO speeds VALUES (?, ?, ?, ?) ON CONFLICT DO UPDATE SET up = excluded.up, down = excluded.down", place, v.At, up, down); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM speeds WHERE place = ?1 AND at NOT IN (SELECT at FROM speeds WHERE place = ?1 ORDER BY at DESC LIMIT ?2)", place, keptSpeeds)
		return err
	})
}

// Speeds lists what was measured, the newest first.
func (s *Store) Speeds(ctx context.Context) ([]Speed, error) {
	return list(ctx, s.db, func(scan func(...any) error, v *Speed) error { return scan(&v.Place, &v.At, &v.Up, &v.Down) },
		"SELECT place, at, up, down FROM speeds ORDER BY at DESC, place")
}

// NoteLine remembers the fastest real download of a day.
func (s *Store) NoteLine(ctx context.Context, best int64) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO line_days VALUES (?, ?) ON CONFLICT DO UPDATE SET best = max(best, excluded.best)", time.Now().Format(time.DateOnly), best)
	return err
}

// BestLine is the fastest real download of the last days, 0 if there was none.
func (s *Store) BestLine(ctx context.Context, days int) (best int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT ifnull(max(best), 0) FROM line_days WHERE day >= ?", time.Now().AddDate(0, 0, 1-days).Format(time.DateOnly)).Scan(&best)
	return
}

// TidySpace forgets points nobody looks at any more.
func (s *Store) TidySpace(ctx context.Context) error {
	old := time.Now().AddDate(-2, 0, 0).Format(time.DateOnly)
	_, err := s.db.ExecContext(ctx, "DELETE FROM space_days WHERE day < ?", old)
	_, err2 := s.db.ExecContext(ctx, "DELETE FROM line_days WHERE day < ?", old)
	return errors.Join(err, err2)
}

// ─── Whole trees ────────────────────────────────────────────────────

// Modified is the date the content had at its origin, in milliseconds, or 0.
func (s *Store) Modified(ctx context.Context, file string) (at int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT modified FROM file_dates WHERE file_id = ?", file).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at, err
}

type DatedFile struct {
	File
	Modified int64 // milliseconds, 0 if unknown
}

// WholeTree returns all folders and files as they are at one moment.
func (s *Store) WholeTree(ctx context.Context) (folders []Folder, files []DatedFile, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if folders, err = list(ctx, tx, func(scan func(...any) error, f *Folder) error { return scan(&f.ID, &f.ParentID, &f.Name, &f.CreatedAt) },
			"SELECT id, parent_id, name, created_at FROM folders ORDER BY name, id"); err != nil {
			return err
		}
		files, err = list(ctx, tx, func(scan func(...any) error, f *DatedFile) error {
			return scan(&f.ID, &f.FolderID, &f.Name, &f.Size, &f.SHA256, &f.CreatedAt, &f.Modified)
		}, `SELECT f.id, f.folder_id, f.name, f.size, f.sha256, f.created_at, ifnull(d.modified, 0)
			FROM files f LEFT JOIN file_dates d ON d.file_id = f.id ORDER BY f.name, f.id`)
		return err
	})
	// The folders of accounts get names that a disk and a person can deal with.
	taken := map[string]bool{}
	for _, f := range folders {
		taken[f.Name] = taken[f.Name] || f.ParentID == nil
	}
	for i := range folders {
		if f := &folders[i]; f.ParentID == nil && strings.Contains(f.Name, nameMark) {
			f.Name = plainName(f.Name)
			for want, n := f.Name, 2; taken[f.Name]; n++ {
				f.Name = numbered(want, n)
			}
			taken[f.Name] = true
		}
	}
	return folders, files, err
}

// AddFile enters a file whose bytes already lie on the disk. If the name is taken it gets a number. It returns the name.
func (s *Store) AddFile(ctx context.Context, id, folder, name string, size int64, sha string, modified int64, volume string) (string, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var parent *string
		if folder != "" {
			parent = &folder
		}
		if err := insertFile(ctx, tx, id, parent, name, size, sha, now(), nil); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO file_volumes VALUES (?, ?) ON CONFLICT DO UPDATE SET volume = excluded.volume", id, volume); err != nil {
			return err
		}
		if modified > 0 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO file_dates VALUES (?, ?) ON CONFLICT DO UPDATE SET modified = excluded.modified", id, modified); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, "SELECT name FROM files WHERE id = ?", id).Scan(&name)
	})
	return name, err
}

// HasMove reports whether the wish still stands.
func (s *Store) HasMove(ctx context.Context, m Move) (yes bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM moves WHERE file_id = ? AND target = ?)", m.FileID, m.Target).Scan(&yes)
	return
}

// OpenUpload is an upload on its way, without the list of its parts.
type OpenUpload struct {
	ID, Name  string
	Size      int64
	Arrived   int64
	Finishing bool
}

func (s *Store) OpenUploads(ctx context.Context) ([]OpenUpload, error) {
	return list(ctx, s.db, func(scan func(...any) error, u *OpenUpload) error {
		return scan(&u.ID, &u.Name, &u.Size, &u.Arrived, &u.Finishing)
	}, `SELECT u.id, u.name, u.size, min(u.size, u.chunk_size * (SELECT count(*) FROM upload_parts p WHERE p.upload_id = u.id)), u.state = 'finishing'
		FROM uploads u WHERE u.state IN ('open', 'finishing') ORDER BY u.created_at, u.id`)
}
