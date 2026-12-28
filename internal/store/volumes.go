package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ─── Disks ──────────────────────────────────────────────────────────

// VolumeOf names the disk on which the bytes lie. Empty means the main disk.
func (s *Store) VolumeOf(ctx context.Context, id string) (volume string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT volume FROM file_volumes WHERE file_id = ?", id).Scan(&volume)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return volume, err
}

func (s *Store) SetVolume(ctx context.Context, id, volume string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO file_volumes VALUES (?, ?) ON CONFLICT DO UPDATE SET volume = excluded.volume", id, volume)
	return wrap(err)
}

// ForgetBytes drops the row once the bytes are gone.
func (s *Store) ForgetBytes(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM file_volumes WHERE file_id = ?", id)
	_, err2 := s.db.ExecContext(ctx, "DELETE FROM file_dates WHERE file_id = ?", id)
	return errors.Join(err, err2)
}

// Volumes tells for every file that is not on the main disk where it is.
func (s *Store) Volumes(ctx context.Context) (map[string]string, error) {
	return s.pairs(ctx, "SELECT file_id, volume FROM file_volumes")
}

func (s *Store) pairs(ctx context.Context, query string, args ...any) (map[string]string, error) {
	rows, err := list(ctx, s.db, func(scan func(...any) error, p *[2]string) error { return scan(&p[0], &p[1]) }, query, args...)
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r[0]] = r[1]
	}
	return out, err
}

// FolderVolume is the choice of the nearest folder upwards that has one.
func (s *Store) FolderVolume(ctx context.Context, folder string) (volume string, err error) {
	err = s.db.QueryRowContext(ctx, `WITH RECURSIVE up (id, depth) AS (
		SELECT ?, 0 UNION ALL SELECT f.parent_id, up.depth + 1 FROM folders f JOIN up ON f.id = up.id WHERE f.parent_id IS NOT NULL AND up.depth < 100
	) SELECT v.volume FROM up JOIN folder_volumes v ON v.folder_id = up.id ORDER BY up.depth LIMIT 1`, folder).Scan(&volume)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return volume, err
}

func (s *Store) SetFolderVolume(ctx context.Context, folder, volume string) error {
	if volume == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM folder_volumes WHERE folder_id = ?", folder)
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO folder_volumes VALUES (?, ?) ON CONFLICT DO UPDATE SET volume = excluded.volume", folder, volume)
	return wrap(err)
}

// FilesBelow lists the files in a folder and in everything under it.
func (s *Store) FilesBelow(ctx context.Context, folder string) ([]File, error) {
	return list(ctx, s.db, scanFile, `WITH RECURSIVE down (id) AS (
		SELECT id FROM folders WHERE id = ? UNION ALL SELECT c.id FROM folders c JOIN down ON c.parent_id = down.id
	) `+fileCols+" WHERE f.folder_id IN (SELECT id FROM down)", folder)
}

// Move is a file on its way to another disk.
type Move struct {
	FileID string `json:"fileId"`
	Target string `json:"target"`
	Error  string `json:"error"`
}

func (s *Store) WantMove(ctx context.Context, file, target string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO moves VALUES (?, ?, '', ?) ON CONFLICT DO UPDATE SET target = excluded.target, error = ''", file, target, now())
	return wrap(err)
}

func (s *Store) Moves(ctx context.Context) ([]Move, error) {
	return list(ctx, s.db, func(scan func(...any) error, m *Move) error { return scan(&m.FileID, &m.Target, &m.Error) },
		"SELECT file_id, target, error FROM moves ORDER BY created_at, file_id")
}

func (s *Store) FailMove(ctx context.Context, file, reason string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE moves SET error = ? WHERE file_id = ?", reason, file)
	return err
}

func (s *Store) DropMove(ctx context.Context, file string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM moves WHERE file_id = ?", file)
	return err
}

// EndMove switches to the copy. It fails if the file was deleted or the wish has changed meanwhile, then the copy is waste.
func (s *Store) EndMove(ctx context.Context, m Move) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "DELETE FROM moves WHERE file_id = ? AND target = ?", m.FileID, m.Target); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO file_volumes VALUES (?, ?) ON CONFLICT DO UPDATE SET volume = excluded.volume", m.FileID, m.Target)
		return err
	})
}

// VolumeUse is what Parcelyard itself keeps on each disk, with the trash and earlier contents. The main disk has an empty name.
func (s *Store) VolumeUse(ctx context.Context) (map[string]int64, error) {
	type use struct {
		volume string
		bytes  int64
	}
	rows, err := list(ctx, s.db, func(scan func(...any) error, u *use) error { return scan(&u.volume, &u.bytes) },
		`SELECT ifnull(v.volume, ''), sum(b.size) FROM (
			SELECT id, size FROM files UNION ALL SELECT id, size FROM trash UNION ALL SELECT id, size FROM file_history
		) b LEFT JOIN file_volumes v ON v.file_id = b.id GROUP BY 1`)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.volume] = r.bytes
	}
	return out, err
}

// ─── Trash ──────────────────────────────────────────────────────────

type Trashed struct {
	ID        string   `json:"id"`
	Batch     string   `json:"batch"`
	Path      []string `json:"path"` // names of the folders it lay in
	Name      string   `json:"name"`
	Size      int64    `json:"size"`
	DeletedAt int64    `json:"deletedAt"`
	sha       string
	created   int64
}

const trashCols = "SELECT id, batch, path, name, size, sha256, created_at, deleted_at FROM trash"

func scanTrash(scan func(...any) error, t *Trashed) error {
	var raw string
	if err := scan(&t.ID, &t.Batch, &raw, &t.Name, &t.Size, &t.sha, &t.created, &t.DeletedAt); err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), &t.Path)
}

func trashFile(ctx context.Context, tx *sql.Tx, id, batch string) error {
	f, err := one(ctx, tx, scanFile, fileCols+" WHERE f.id = ?", id)
	if err != nil {
		return err
	}
	names, owner := []string{}, ""
	if f.FolderID != nil {
		if owner, _, err = folderOwner(ctx, tx, *f.FolderID); err != nil {
			return err
		}
		if names, err = list(ctx, tx, func(scan func(...any) error, v *string) error { return scan(v) }, `WITH RECURSIVE up (id, parent, name, depth) AS (
			SELECT id, parent_id, name, 0 FROM folders WHERE id = ?
			UNION ALL SELECT p.id, p.parent_id, p.name, up.depth + 1 FROM folders p JOIN up ON p.id = up.parent WHERE up.depth < 100
		) SELECT name FROM up WHERE id NOT IN (SELECT folder_id FROM users) ORDER BY depth DESC`, *f.FolderID); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO trash VALUES (?, ?, ?, ?, ?, ?, ?, ?)", f.ID, batch, string(raw), f.Name, f.Size, f.SHA256, f.CreatedAt, now()); err != nil {
		return wrap(err)
	}
	if err := own(ctx, tx, "trash_owners", id, owner); err != nil {
		return err
	}
	return exec(ctx, tx, "DELETE FROM files WHERE id = ?", id)
}

// TrashFile takes the file out of its folder and out of all shares. Its bytes stay until the trash is emptied.
func (s *Store) TrashFile(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return trashFile(ctx, tx, id, id) })
}

// TrashFolder puts everything in the folder into the trash and removes the folders.
func (s *Store) TrashFolder(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return trashFolder(ctx, tx, id) })
}

func trashFolder(ctx context.Context, tx *sql.Tx, id string) error {
	const tree = `WITH RECURSIVE down (id, depth) AS (
		SELECT id, 0 FROM folders WHERE id = ? UNION ALL SELECT f.id, down.depth + 1 FROM folders f JOIN down ON f.parent_id = down.id
	) `
	folders, err := list(ctx, tx, scanString, tree+"SELECT id FROM down ORDER BY depth DESC", id)
	if err != nil {
		return err
	}
	if len(folders) == 0 {
		return ErrNotFound
	}
	files, err := list(ctx, tx, scanString, tree+"SELECT id FROM files WHERE folder_id IN (SELECT id FROM down)", id)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := trashFile(ctx, tx, f, id); err != nil {
			return err
		}
	}
	for _, f := range folders {
		if _, err := tx.ExecContext(ctx, "DELETE FROM folders WHERE id = ?", f); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Trash(ctx context.Context, owner string) ([]Trashed, error) {
	return list(ctx, s.db, scanTrash, trashCols+" WHERE ifnull((SELECT o.user_id FROM trash_owners o WHERE o.trash_id = trash.id), '') = ? ORDER BY deleted_at DESC, name COLLATE NOCASE", owner)
}

// Restore brings a file back to where it was. Folders that are gone are made again, a taken name gets a number.
func (s *Store) Restore(ctx context.Context, id string) error {
	t, err := one(ctx, s.db, scanTrash, trashCols+" WHERE id = ?", id)
	if err != nil {
		return err
	}
	var home string // empty for the admin
	err = s.db.QueryRowContext(ctx, "SELECT ifnull((SELECT u.folder_id FROM trash_owners o JOIN users u ON u.id = o.user_id WHERE o.trash_id = ?), '')", id).Scan(&home)
	if err != nil {
		return err
	}
	folder, err := s.EnsureFolder(ctx, home, t.Path)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "DELETE FROM trash WHERE id = ?", id); err != nil {
			return err
		}
		var parent *string
		if folder != "" {
			parent = &folder
		}
		return insertFile(ctx, tx, t.ID, parent, t.Name, t.Size, t.sha, t.created, nil)
	})
}

// Purge forgets a file in the trash for good and returns the ids of the bytes that nobody needs any more.
func (s *Store) Purge(ctx context.Context, id string) (gone []string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := exec(ctx, tx, "DELETE FROM trash WHERE id = ?", id); err != nil {
			return err
		}
		gone, err = list(ctx, tx, func(scan func(...any) error, v *string) error { return scan(v) }, "DELETE FROM file_history WHERE file_id = ? RETURNING id", id)
		gone = append(gone, id)
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM file_tags WHERE file_id = ?", id)
		}
		return err
	})
	return gone, err
}

func (s *Store) TrashedBefore(ctx context.Context, before int64) ([]string, error) {
	return list(ctx, s.db, func(scan func(...any) error, v *string) error { return scan(v) }, "SELECT id FROM trash WHERE deleted_at < ?", before)
}

// ─── Earlier contents ───────────────────────────────────────────────

// KeptVersions is how many earlier contents of a file are kept.
const KeptVersions = 10

type Earlier struct {
	ID         string `json:"id"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	CreatedAt  int64  `json:"createdAt"`
	ReplacedAt int64  `json:"replacedAt"`
}

func (s *Store) History(ctx context.Context, file string) ([]Earlier, error) {
	return list(ctx, s.db, func(scan func(...any) error, e *Earlier) error {
		return scan(&e.ID, &e.Size, &e.SHA256, &e.CreatedAt, &e.ReplacedAt)
	}, "SELECT id, size, sha256, created_at, replaced_at FROM file_history WHERE file_id = ? ORDER BY replaced_at DESC, rowid DESC", file)
}

func (s *Store) ReplaceOnFinish(ctx context.Context, upload string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO upload_replaces VALUES (?) ON CONFLICT DO NOTHING", upload)
	return wrap(err)
}

// replaceFile puts the upload in the place of the file with the same name. An upload key may only replace its own files.
func replaceFile(ctx context.Context, tx *sql.Tx, u *Upload, sha string) error {
	var old string
	err := tx.QueryRowContext(ctx, "SELECT id FROM files WHERE folder_id IS ? AND name = ? AND (? IS NULL OR key_id = ?)", u.FolderID, u.Name, u.KeyID, u.KeyID).Scan(&old)
	if err != nil {
		return wrap(err)
	}
	return swap(ctx, tx, old, u.ID, u.Size, sha, now(), u.KeyID)
}

// swap makes the bytes called id the content of the file called old. The file takes over that id, because the id names
// the bytes on disk, and everything that points to the file follows.
func swap(ctx context.Context, tx *sql.Tx, old, id string, size int64, sha string, created int64, key *string) error {
	var folder *string
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT folder_id, name FROM files WHERE id = ?", old).Scan(&folder, &name); err != nil {
		return wrap(err)
	}
	steps := []struct {
		query string
		args  []any
	}{
		{"INSERT INTO file_history SELECT id, ?, size, sha256, created_at, ? FROM files WHERE id = ?", []any{id, now(), old}},
		{"UPDATE file_history SET file_id = ? WHERE file_id = ?", []any{id, old}},
		// Two files cannot have the same name, so the old one steps aside first.
		{"UPDATE files SET name = ? WHERE id = ?", []any{"\x00" + old, old}},
		{"INSERT INTO files VALUES (?, ?, ?, ?, ?, ?, ?)", []any{id, folder, name, size, sha, created, key}},
		{"UPDATE version_files SET file_id = ? WHERE file_id = ?", []any{id, old}},
		{"INSERT INTO file_choices SELECT ?, choice FROM file_choices WHERE file_id = ? ON CONFLICT DO NOTHING", []any{id, old}},
		{"UPDATE file_tags SET file_id = ? WHERE file_id = ?", []any{id, old}},
		{"UPDATE given SET file_id = ? WHERE file_id = ?", []any{id, old}},
		{"DELETE FROM files WHERE id = ?", []any{old}},
	}
	for _, st := range steps {
		if _, err := tx.ExecContext(ctx, st.query, st.args...); err != nil {
			return wrap(err)
		}
	}
	return nil
}

// BringBack makes an earlier content the current one. The current one becomes an earlier one. The file has a new id then.
func (s *Store) BringBack(ctx context.Context, file, earlier string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var e Earlier
		err := tx.QueryRowContext(ctx, "DELETE FROM file_history WHERE id = ? AND file_id = ? RETURNING size, sha256, created_at", earlier, file).Scan(&e.Size, &e.SHA256, &e.CreatedAt)
		if err != nil {
			return wrap(err)
		}
		var key *string
		if err := tx.QueryRowContext(ctx, "SELECT key_id FROM files WHERE id = ?", file).Scan(&key); err != nil {
			return wrap(err)
		}
		return swap(ctx, tx, file, earlier, e.Size, e.SHA256, e.CreatedAt, key)
	})
}

// DropOldHistory forgets what is beyond the limit and returns the ids of those bytes.
func (s *Store) DropOldHistory(ctx context.Context) ([]string, error) {
	return list(ctx, s.db, func(scan func(...any) error, v *string) error { return scan(v) }, `DELETE FROM file_history WHERE id IN (
		SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY file_id ORDER BY replaced_at DESC, rowid DESC) AS n FROM file_history) WHERE n > ?
	) RETURNING id`, KeptVersions)
}
