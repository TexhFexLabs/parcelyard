package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"
)

// SQLite only knows the letters A to Z when it ignores case. These functions are used in queries, never in the schema,
// so any version of Parcelyard can still open the database.
func init() {
	text := func(fn func(string) string) func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			s, _ := args[0].(string)
			return fn(s), nil
		}
	}
	sqlite.MustRegisterDeterministicScalarFunction("parcelyard_fold", 1, text(Fold))
	sqlite.MustRegisterDeterministicScalarFunction("parcelyard_ext", 1, text(func(s string) string { return strings.ToLower(path.Ext(s)) }))
}

// Fold makes names comparable: no difference between capital and small letters, nor between ways to write an umlaut.
func Fold(s string) string { return norm.NFC.String(strings.ToLower(norm.NFC.String(s))) }

// ─── Searching ──────────────────────────────────────────────────────

// Query describes a search. Empty fields do not limit it.
type Query struct {
	Owner       string   // only what belongs to this account
	Words       []string // all of them must be in the name
	Exts        []string // with the dot, small letters
	NotExts     bool     // everything but Exts
	Min, Max    int64    // bytes, Max 0 means no limit
	From, Until int64    // Unix seconds
	Volume      string
	Main        bool // Volume is the main disk
	Tags        []string
	Folder      string // with everything below
	Sort        string // name, size or date
	Desc        bool
	Limit       int
	Offset      int
}

const alsoBelow = `, down (id) AS (
	SELECT id FROM folders WHERE id = ? UNION SELECT c.id FROM folders c JOIN down ON c.parent_id = down.id
) `

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func anys(list []string) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}

func byWords(words []string) (cond string, args []any) {
	for _, w := range words {
		cond += " AND instr(parcelyard_fold(f.name), ?) > 0"
		args = append(args, Fold(w))
	}
	return
}

// Find returns one page of the hits and how many there are in all.
func (s *Store) Find(ctx context.Context, q Query) (files []File, total int64, err error) {
	cond, args := byWords(q.Words)
	add := func(more string, a ...any) { cond += " AND " + more; args = append(args, a...) }
	if len(q.Exts) > 0 {
		not := ""
		if q.NotExts {
			not = "NOT "
		}
		add("parcelyard_ext(f.name) "+not+"IN ("+marks(len(q.Exts))+")", anys(q.Exts)...)
	}
	if q.Min > 0 {
		add("f.size >= ?", q.Min)
	}
	if q.Max > 0 {
		add("f.size <= ?", q.Max)
	}
	if q.From > 0 {
		add("f.created_at >= ?", q.From)
	}
	if q.Until > 0 {
		add("f.created_at <= ?", q.Until)
	}
	if q.Volume != "" {
		add("ifnull((SELECT v.volume FROM file_volumes v WHERE v.file_id = f.id), CASE WHEN ? THEN ? END) = ?", q.Main, q.Volume, q.Volume)
	}
	for _, t := range q.Tags {
		add("EXISTS (SELECT 1 FROM file_tags x WHERE x.file_id = f.id AND x.tag_id = ?)", t)
	}
	with := area
	cond += " AND " + inArea(q.Owner, "f.folder_id")
	if q.Folder != "" {
		with += alsoBelow
		args = append([]any{q.Folder}, args...)
		cond += " AND f.folder_id IN (SELECT id FROM down)"
	}
	args = append([]any{q.Owner}, args...)
	if err := s.db.QueryRowContext(ctx, with+" SELECT count(*) FROM files f WHERE true"+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	dir := ""
	if q.Desc {
		dir = " DESC"
	}
	order := map[string]string{"size": "f.size" + dir + ", f.name COLLATE NOCASE", "date": "f.created_at" + dir + ", f.name COLLATE NOCASE"}[q.Sort]
	if order == "" {
		order = "f.name COLLATE NOCASE" + dir
	}
	order = " ORDER BY " + order + ", f.id"
	// The page is cut out first, so that shares are counted only for what is shown.
	files, err = list(ctx, s.db, scanFile, with+fileCols+" WHERE f.id IN (SELECT f.id FROM files f WHERE true"+cond+order+" LIMIT ? OFFSET ?)"+order,
		append(args, q.Limit, q.Offset)...)
	return files, total, err
}

// FindFolders looks for folders by name, in the whole tree or below one of them.
func (s *Store) FindFolders(ctx context.Context, owner string, words []string, folder string, limit int) ([]Folder, error) {
	cond, args := byWords(words)
	with := area
	cond += " AND " + inArea(owner, "f.id") + notHome
	if folder != "" {
		with += alsoBelow
		args = append([]any{folder}, append(args, folder)...)
		cond += " AND f.id IN (SELECT id FROM down) AND f.id <> ?"
	}
	args = append([]any{owner}, args...)
	return list(ctx, s.db, scanFolder, with+" "+folderCols+" WHERE true"+cond+" ORDER BY f.name COLLATE NOCASE LIMIT ?", append(args, limit)...)
}

// Step is one folder on the way to a file.
type Step struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	parent sql.NullString
}

// Paths returns for any folder the way to it from the top. It reads the whole tree once, that is cheaper than one
// question for every hit.
func (s *Store) Paths(ctx context.Context) (func(folder *string) []Step, error) {
	all, err := list(ctx, s.db, func(scan func(...any) error, x *Step) error { return scan(&x.ID, &x.Name, &x.parent) }, "SELECT id, name, parent_id FROM folders")
	if err != nil {
		return nil, err
	}
	by := make(map[string]Step, len(all))
	for _, x := range all {
		by[x.ID] = x
	}
	return func(folder *string) []Step {
		out := []Step{}
		if folder == nil {
			return out
		}
		for x, known := by[*folder]; known && len(out) < 100; x, known = by[x.parent.String] {
			out = append(out, x)
		}
		slices.Reverse(out)
		return out
	}, nil
}

// Branch is a folder in the tree beside the files.
type Branch struct {
	Folder
	Folders int `json:"folders"` // directly below
}

func (s *Store) Branches(ctx context.Context, parent string) ([]Branch, error) {
	return list(ctx, s.db, func(scan func(...any) error, b *Branch) error {
		return scan(&b.ID, &b.ParentID, &b.Name, &b.CreatedAt, &b.Folders)
	}, `SELECT f.id, f.parent_id, f.name, f.created_at, (SELECT count(*) FROM folders c WHERE c.parent_id = f.id)
		FROM folders f WHERE f.parent_id IS ?`+notHome+` ORDER BY f.name COLLATE NOCASE`, null(parent))
}

// FileShare is a version of a share that offers a file.
type FileShare struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// FileShares lists the shares that hand out the file, by a version or because it lies in a shared folder.
func (s *Store) FileShares(ctx context.Context, file string) ([]FileShare, error) {
	return list(ctx, s.db, func(scan func(...any) error, x *FileShare) error {
		err := scan(&x.ID, &x.Name, &x.Version)
		x.Name = plainName(x.Name)
		return err
	},
		`WITH RECURSIVE up (id, depth) AS (
			SELECT folder_id, 0 FROM files WHERE id = ?1
			UNION ALL SELECT f.parent_id, up.depth + 1 FROM folders f JOIN up ON f.id = up.id WHERE f.parent_id IS NOT NULL AND up.depth < 100
		) SELECT id, name, label FROM (
			SELECT s.id, s.name, v.label, v.seq FROM version_files vf JOIN versions v ON v.id = vf.version_id JOIN shares s ON s.id = v.share_id WHERE vf.file_id = ?1
			UNION ALL SELECT s.id, s.name, '', 0 FROM share_more m JOIN shares s ON s.id = m.share_id WHERE m.kind = 'folder' AND m.folder_id IN (SELECT id FROM up)
		) ORDER BY name, seq DESC`, file)
}

// KnownBytes lists the ids of everything that lies on the disks: files, the trash and earlier contents.
func (s *Store) KnownBytes(ctx context.Context) (map[string]bool, error) {
	ids, err := list(ctx, s.db, func(scan func(...any) error, v *string) error { return scan(v) },
		"SELECT id FROM files UNION ALL SELECT id FROM trash UNION ALL SELECT id FROM file_history")
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// ─── Tags ───────────────────────────────────────────────────────────

type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	Files int    `json:"files"`
}

const tagCols = `SELECT t.id, t.name, t.color, (SELECT count(*) FROM file_tags x JOIN files f ON f.id = x.file_id WHERE x.tag_id = t.id) FROM tags t`

func scanTag(scan func(...any) error, t *Tag) error {
	err := scan(&t.ID, &t.Name, &t.Color, &t.Files)
	t.Name = plainName(t.Name)
	return err
}

func (s *Store) Tags(ctx context.Context, owner string) ([]Tag, error) {
	return list(ctx, s.db, scanTag, tagCols+" WHERE ifnull((SELECT o.user_id FROM tag_owners o WHERE o.tag_id = t.id), '') = ? ORDER BY t.name", owner)
}

func (s *Store) CreateTag(ctx context.Context, owner, name, color string) (*Tag, error) {
	id := NewID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO tags VALUES (?, ?, ?, ?)", id, ownedName(owner, name), color, now()); err != nil {
			return wrap(err)
		}
		return own(ctx, tx, "tag_owners", id, owner)
	})
	if err != nil {
		return nil, err
	}
	return one(ctx, s.db, scanTag, tagCols+" WHERE t.id = ?", id)
}

func (s *Store) ChangeTag(ctx context.Context, owner, id, name, color string) error {
	return exec(ctx, s.db, "UPDATE tags SET name = ?, color = ? WHERE id = ?", ownedName(owner, name), color, id)
}

func (s *Store) DeleteTag(ctx context.Context, id string) error {
	return exec(ctx, s.db, "DELETE FROM tags WHERE id = ?", id)
}

// TagFiles puts tags on files and takes others off, all or nothing.
func (s *Store) TagFiles(ctx context.Context, files, add, remove []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, f := range files {
			var there bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM files WHERE id = ?)", f).Scan(&there); err != nil {
				return err
			}
			if !there {
				return ErrNotFound
			}
			for _, t := range add {
				if _, err := tx.ExecContext(ctx, "INSERT INTO file_tags VALUES (?, ?) ON CONFLICT DO NOTHING", f, t); err != nil {
					return wrap(err)
				}
			}
			for _, t := range remove {
				if _, err := tx.ExecContext(ctx, "DELETE FROM file_tags WHERE file_id = ? AND tag_id = ?", f, t); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// FileTags tells for every file that has any which tags it has.
func (s *Store) FileTags(ctx context.Context) (map[string][]string, error) {
	rows, err := list(ctx, s.db, func(scan func(...any) error, p *[2]string) error { return scan(&p[0], &p[1]) },
		"SELECT x.file_id, x.tag_id FROM file_tags x JOIN tags t ON t.id = x.tag_id ORDER BY t.name")
	out := map[string][]string{}
	for _, r := range rows {
		out[r[0]] = append(out[r[0]], r[1])
	}
	return out, err
}

// TidyTags drops what is left of files that are gone. Normally Purge has done that already.
func (s *Store) TidyTags(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM file_tags WHERE file_id NOT IN (SELECT id FROM files UNION ALL SELECT id FROM trash)")
	return err
}
