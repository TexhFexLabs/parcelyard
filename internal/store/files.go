package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"
)

type Folder struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parentId"`
	Name      string  `json:"name"`
	CreatedAt int64   `json:"createdAt"`
	Items     int     `json:"items"`
}

type File struct {
	ID        string  `json:"id"`
	FolderID  *string `json:"folderId"`
	Name      string  `json:"name"`
	Size      int64   `json:"size"`
	SHA256    string  `json:"sha256"`
	CreatedAt int64   `json:"createdAt"`
	Shares    int     `json:"shares"` // number of shares that offer this file
	KeyID     *string `json:"-"`      // the API key that brought it
}

const (
	folderCols = `SELECT f.id, f.parent_id, f.name, f.created_at,
		(SELECT count(*) FROM folders c WHERE c.parent_id = f.id) + (SELECT count(*) FROM files x WHERE x.folder_id = f.id) FROM folders f`
	fileCols = `SELECT f.id, f.folder_id, f.name, f.size, f.sha256, f.created_at,
		(SELECT count(DISTINCT v.share_id) FROM version_files vf JOIN versions v ON v.id = vf.version_id WHERE vf.file_id = f.id), f.key_id FROM files f`
)

func scanFolder(scan func(...any) error, f *Folder) error {
	return scan(&f.ID, &f.ParentID, &f.Name, &f.CreatedAt, &f.Items)
}

func scanFile(scan func(...any) error, f *File) error {
	return scan(&f.ID, &f.FolderID, &f.Name, &f.Size, &f.SHA256, &f.CreatedAt, &f.Shares, &f.KeyID)
}

func (s *Store) Folder(ctx context.Context, id string) (*Folder, error) {
	return one(ctx, s.db, scanFolder, folderCols+" WHERE f.id = ?", id)
}

func (s *Store) File(ctx context.Context, id string) (*File, error) {
	return one(ctx, s.db, scanFile, fileCols+" WHERE f.id = ?", id)
}

// notHome leaves out the folders of accounts. They lie at the top level, but are nobody's business there.
const notHome = " AND f.id NOT IN (SELECT folder_id FROM users)"

func (s *Store) Folders(ctx context.Context, parent string) ([]Folder, error) {
	return list(ctx, s.db, scanFolder, folderCols+" WHERE f.parent_id IS ?"+notHome+" ORDER BY f.name COLLATE NOCASE", null(parent))
}

func (s *Store) Files(ctx context.Context, folder string) ([]File, error) {
	return list(ctx, s.db, scanFile, fileCols+" WHERE f.folder_id IS ? ORDER BY f.name COLLATE NOCASE", null(folder))
}

func (s *Store) SearchFiles(ctx context.Context, owner, term string) ([]File, error) {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
	return list(ctx, s.db, scanFile, area+fileCols+` WHERE f.name LIKE ? ESCAPE '\' AND `+inArea(owner, "f.folder_id")+" ORDER BY f.created_at DESC LIMIT 100", owner, "%"+esc+"%")
}

// FolderPath lists the folders from the top down to id.
func (s *Store) FolderPath(ctx context.Context, id string) ([]Folder, error) {
	return list(ctx, s.db, scanFolder, `WITH RECURSIVE up (id, parent, depth) AS (
		SELECT id, parent_id, 0 FROM folders WHERE id = ?
		UNION ALL SELECT p.id, p.parent_id, up.depth + 1 FROM folders p JOIN up ON p.id = up.parent WHERE up.depth < 100
	) SELECT f.id, f.parent_id, f.name, f.created_at, 0 FROM up JOIN folders f ON f.id = up.id ORDER BY up.depth DESC`, id)
}

func (s *Store) CreateFolder(ctx context.Context, parent, name string) (*Folder, error) {
	id := NewID()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO folders VALUES (?, ?, ?, ?)", id, null(parent), name, now()); err != nil {
		return nil, wrap(err)
	}
	return s.Folder(ctx, id)
}

// EnsureFolder walks the names from parent and creates what is missing.
func (s *Store) EnsureFolder(ctx context.Context, parent string, names []string) (string, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, name := range names {
			var id string
			err := tx.QueryRowContext(ctx, "SELECT id FROM folders WHERE parent_id IS ? AND name = ?", null(parent), name).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				id = NewID()
				_, err = tx.ExecContext(ctx, "INSERT INTO folders VALUES (?, ?, ?, ?)", id, null(parent), name, now())
			}
			if err != nil {
				return wrap(err)
			}
			parent = id
		}
		return nil
	})
	return parent, err
}

// KeyFolder returns the one folder in which an upload key may put things. It is made on first use, and always anew, so
// that a key never gets into a folder that was there before.
func (s *Store) KeyFolder(ctx context.Context, key string) (id string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var folder sql.NullString
		var name string
		var home *string // top level of the account the key belongs to
		if err := tx.QueryRowContext(ctx, `SELECT k.folder_id, k.name, (SELECT u.folder_id FROM key_owners o JOIN users u ON u.id = o.user_id WHERE o.key_id = k.id)
			FROM api_keys k WHERE k.id = ?`, key).Scan(&folder, &name, &home); err != nil {
			return wrap(err)
		}
		if id = folder.String; id != "" {
			return nil
		}
		id = NewID()
		for n, try := 2, name; ; n++ {
			res, err := tx.ExecContext(ctx, "INSERT INTO folders VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING", id, home, try, now())
			if err != nil {
				return err
			}
			if rows, _ := res.RowsAffected(); rows == 1 {
				break
			}
			try = fmt.Sprintf("%s (%d)", name, n)
		}
		return exec(ctx, tx, "UPDATE api_keys SET folder_id = ? WHERE id = ?", id, key)
	})
	return id, err
}

func (s *Store) RenameFolder(ctx context.Context, id, name string) error {
	return exec(ctx, s.db, "UPDATE folders SET name = ? WHERE id = ?", name, id)
}

var ErrCycle = errors.New("folder would lie inside itself")

func (s *Store) MoveFolder(ctx context.Context, id, parent string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if parent != "" {
			var inside int
			err := tx.QueryRowContext(ctx, `WITH RECURSIVE up (id) AS (
				SELECT ? UNION SELECT f.parent_id FROM folders f JOIN up ON f.id = up.id WHERE f.parent_id IS NOT NULL
			) SELECT count(*) FROM up WHERE id = ?`, parent, id).Scan(&inside)
			if err != nil {
				return err
			}
			if inside > 0 {
				return ErrCycle
			}
		}
		return exec(ctx, tx, "UPDATE folders SET parent_id = ? WHERE id = ?", null(parent), id)
	})
}

func (s *Store) RenameFile(ctx context.Context, id, name string) error {
	return exec(ctx, s.db, "UPDATE files SET name = ? WHERE id = ?", name, id)
}

func (s *Store) MoveFile(ctx context.Context, id, folder string) error {
	return exec(ctx, s.db, "UPDATE files SET folder_id = ? WHERE id = ?", null(folder), id)
}

// Usage returns the number of files and their total size.
func (s *Store) Usage(ctx context.Context) (files, bytes int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT count(*), ifnull(sum(size), 0) FROM files").Scan(&files, &bytes)
	return
}

// ─── Uploads ────────────────────────────────────────────────────────

type Upload struct {
	ID        string  `json:"id"`
	FolderID  *string `json:"folderId"`
	Name      string  `json:"name"`
	Size      int64   `json:"size"`
	ChunkSize int64   `json:"chunkSize"`
	Modified  int64   `json:"modified"`
	Expected  string  `json:"-"`
	State     string  `json:"state"`
	CreatedAt int64   `json:"createdAt"`
	UpdatedAt int64   `json:"updatedAt"`
	Parts     []Part  `json:"parts"`
	KeyID     *string `json:"-"`
}

type Part struct {
	Index  int64  `json:"index"`
	SHA256 string `json:"sha256"`
}

// PartCount is the number of parts the file is cut into. An empty file has none.
func (u *Upload) PartCount() int64 { return (u.Size + u.ChunkSize - 1) / u.ChunkSize }

// PartSize is the exact length of one part.
func (u *Upload) PartSize(idx int64) int64 { return min(u.ChunkSize, u.Size-idx*u.ChunkSize) }

const uploadCols = "SELECT id, folder_id, name, size, chunk_size, modified, expected_sha256, state, created_at, updated_at, key_id FROM uploads"

func scanUpload(scan func(...any) error, u *Upload) error {
	return scan(&u.ID, &u.FolderID, &u.Name, &u.Size, &u.ChunkSize, &u.Modified, &u.Expected, &u.State, &u.CreatedAt, &u.UpdatedAt, &u.KeyID)
}

func (s *Store) withParts(ctx context.Context, u *Upload) (err error) {
	u.Parts, err = list(ctx, s.db, func(scan func(...any) error, p *Part) error { return scan(&p.Index, &p.SHA256) },
		"SELECT idx, sha256 FROM upload_parts WHERE upload_id = ? ORDER BY idx", u.ID)
	return
}

// CreateUpload fails with a QuotaError if the account of the folder has no room for it.
func (s *Store) CreateUpload(ctx context.Context, key, folder, name string, size, chunk, modified int64) (*Upload, error) {
	id, t := NewID(), now()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if folder != "" {
			if err := fits(ctx, tx, &folder, size); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO uploads (id, folder_id, name, size, chunk_size, modified, state, created_at, updated_at, key_id)
			VALUES (?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`, id, null(folder), name, size, chunk, modified, t, t, null(key))
		return wrap(err)
	})
	if err != nil {
		return nil, err
	}
	return s.Upload(ctx, id)
}

func (s *Store) Upload(ctx context.Context, id string) (*Upload, error) {
	u, err := one(ctx, s.db, scanUpload, uploadCols+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	return u, s.withParts(ctx, u)
}

// Uploads lists the uploads in the given state, oldest first.
func (s *Store) Uploads(ctx context.Context, state string) ([]Upload, error) {
	us, err := list(ctx, s.db, scanUpload, uploadCols+" WHERE state = ? ORDER BY created_at", state)
	for i := range us {
		if err == nil {
			err = s.withParts(ctx, &us[i])
		}
	}
	return us, err
}

// UploadKey returns the API key that started the upload, if any.
func (s *Store) UploadKey(ctx context.Context, id string) (key *string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT key_id FROM uploads WHERE id = ?", id).Scan(&key)
	return key, wrap(err)
}

func (s *Store) AddPart(ctx context.Context, id string, idx int64, sha string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "UPDATE uploads SET updated_at = ? WHERE id = ? AND state = 'open'", now(), id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO upload_parts VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET sha256 = excluded.sha256", id, idx, sha)
		return err
	})
}

// StartFinish hands the upload to the background check. No further parts are accepted.
func (s *Store) StartFinish(ctx context.Context, id, expected string) error {
	return exec(ctx, s.db, "UPDATE uploads SET state = 'finishing', expected_sha256 = ?, updated_at = ? WHERE id = ? AND state = 'open'", expected, now(), id)
}

// ReopenUpload drops damaged parts so that the client sends them again.
func (s *Store) ReopenUpload(ctx context.Context, id string, damaged []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, idx := range damaged {
			if _, err := tx.ExecContext(ctx, "DELETE FROM upload_parts WHERE upload_id = ? AND idx = ?", id, idx); err != nil {
				return err
			}
		}
		return exec(ctx, tx, "UPDATE uploads SET state = 'open', updated_at = ? WHERE id = ?", now(), id)
	})
}

func (s *Store) FailUpload(ctx context.Context, id string) error {
	return exec(ctx, s.db, "UPDATE uploads SET state = 'failed', updated_at = ? WHERE id = ?", now(), id)
}

// FinishUpload turns the upload into a file with the same id. If the name is taken, the new file either gets a number, or
// it takes the place of the old one, whose content is kept as an earlier one.
func (s *Store) FinishUpload(ctx context.Context, u *Upload, sha string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// The upload itself is counted already, with its full size.
		if err := fits(ctx, tx, u.FolderID, 0); err != nil {
			return err
		}
		var replace bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM upload_replaces WHERE upload_id = ?)", u.ID).Scan(&replace); err != nil {
			return err
		}
		if replace {
			if err := replaceFile(ctx, tx, u, sha); err == nil {
				return exec(ctx, tx, "UPDATE uploads SET state = 'done', updated_at = ? WHERE id = ?", now(), u.ID)
			} else if !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		if err := insertFile(ctx, tx, u.ID, u.FolderID, u.Name, u.Size, sha, now(), u.KeyID); err != nil {
			return err
		}
		return exec(ctx, tx, "UPDATE uploads SET state = 'done', updated_at = ? WHERE id = ?", now(), u.ID)
	})
}

// insertFile gives the file a number if its name is taken.
func insertFile(ctx context.Context, tx *sql.Tx, id string, folder *string, want string, size int64, sha string, created int64, key *string) error {
	name, ext := want, path.Ext(want)
	for n := 2; ; n++ {
		res, err := tx.ExecContext(ctx, "INSERT INTO files VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING", id, folder, name, size, sha, created, key)
		if err != nil {
			return wrap(err)
		}
		if rows, _ := res.RowsAffected(); rows == 1 {
			return nil
		}
		if n > 9999 {
			return ErrExists
		}
		name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(want, ext), n, ext)
	}
}

func (s *Store) DeleteUpload(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM uploads WHERE id = ? AND state <> 'finishing'", id)
}

// StaleUploads returns the ids of uploads nobody has touched since the given time.
func (s *Store) StaleUploads(ctx context.Context, before int64) ([]string, error) {
	return list(ctx, s.db, func(scan func(...any) error, v *string) error { return scan(v) },
		"SELECT id FROM uploads WHERE updated_at < ? AND state <> 'finishing'", before)
}

// PendingBytes is what open uploads still need on this disk. The main disk also has those without a row.
func (s *Store) PendingBytes(ctx context.Context, volume string, main bool) (n int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT ifnull(sum(max(0, u.size - u.chunk_size * (SELECT count(*) FROM upload_parts p WHERE p.upload_id = u.id))), 0)
		FROM uploads u LEFT JOIN file_volumes v ON v.file_id = u.id WHERE u.state = 'open' AND (v.volume = ? OR (? AND v.volume IS NULL))`, volume, main).Scan(&n)
	return
}

// Backup writes a consistent copy of the database while the server is running.
func (s *Store) Backup(ctx context.Context, target string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", target)
	return err
}

// FilesBySHA finds files with exactly this content.
func (s *Store) FilesBySHA(ctx context.Context, owner, sha string) ([]File, error) {
	return list(ctx, s.db, scanFile, area+fileCols+" WHERE f.sha256 = ? AND "+inArea(owner, "f.folder_id")+" ORDER BY f.created_at", owner, sha)
}
