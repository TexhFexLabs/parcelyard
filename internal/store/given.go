package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// Files and folders that accounts show each other, see 011_given.sql.

const (
	ToAll   = "all"
	ToAdmin = "admin"
)

// Me is how an account is called in the table: the admin has no id.
func (u *User) Me() string {
	if u.IsAdmin() {
		return ToAdmin
	}
	return u.ID
}

// Given is one thing somebody else lets this account look at.
type Given struct {
	ID        string `json:"id"` // of the file or the folder
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256,omitempty"`
	Items     int64  `json:"items"`     // in the folder
	From      string `json:"from"`      // name of the account, empty for the admin
	CreatedAt int64  `json:"createdAt"` // since when
	Owner     string `json:"-"`
	Blocked   bool   `json:"-"`
}

// givenRows finds the owner on the way up. The top folder of an account belongs to it, everything else is the admin's.
const givenRows = `WITH RECURSIVE seen (kind, id, since) AS (
		SELECT CASE WHEN file_id IS NULL THEN 'folder' ELSE 'file' END, ifnull(file_id, folder_id), min(created_at) FROM given
		WHERE to_whom IN ('all', ?1) GROUP BY 1, 2
	), up (kind, id, at) AS (
		SELECT s.kind, s.id, CASE s.kind WHEN 'file' THEN (SELECT folder_id FROM files WHERE id = s.id) ELSE s.id END FROM seen s
		UNION SELECT up.kind, up.id, f.parent_id FROM up JOIN folders f ON f.id = up.at
	), owners (kind, id, user_id, name, blocked) AS (
		SELECT up.kind, up.id, u.id, u.name, u.locked OR u.shares_locked FROM up JOIN users u ON u.folder_id = up.at
	) SELECT s.id, s.kind, ifnull(f.name, d.name), ifnull(f.size, 0), ifnull(f.sha256, ''),
		(SELECT count(*) FROM files x WHERE x.folder_id = d.id) + (SELECT count(*) FROM folders x WHERE x.parent_id = d.id),
		ifnull(o.name, ''), s.since, ifnull(o.user_id, 'admin'), ifnull(o.blocked, 0)
	FROM seen s LEFT JOIN files f ON s.kind = 'file' AND f.id = s.id LEFT JOIN folders d ON s.kind = 'folder' AND d.id = s.id
	LEFT JOIN owners o ON o.kind = s.kind AND o.id = s.id ORDER BY s.since DESC, 3`

// GivenTo lists what others let this account look at. What it owns itself is left out, and what comes from an account
// that is locked.
func (s *Store) GivenTo(ctx context.Context, me string) ([]Given, error) {
	all, err := list(ctx, s.db, func(scan func(...any) error, g *Given) error {
		return scan(&g.ID, &g.Kind, &g.Name, &g.Size, &g.SHA256, &g.Items, &g.From, &g.CreatedAt, &g.Owner, &g.Blocked)
	}, givenRows, me)
	return slices.DeleteFunc(all, func(g Given) bool { return g.Owner == me || g.Blocked }), err
}

// GivenFolder tells whether the account may look into the folder because somebody has given it that one or one above.
// top is the uppermost of them: what lies above it is nobody's business.
func (s *Store) GivenFolder(ctx context.Context, me, folder string) (top string, err error) {
	if err := s.givenBy(ctx, me, folder); err != nil {
		return "", err
	}
	err = s.db.QueryRowContext(ctx, `WITH RECURSIVE up (id, parent, n) AS (
		SELECT id, parent_id, 0 FROM folders WHERE id = ?1 UNION SELECT p.id, p.parent_id, up.n + 1 FROM folders p JOIN up ON p.id = up.parent
	) SELECT up.id FROM up JOIN given g ON g.folder_id = up.id WHERE g.to_whom IN ('all', ?2) ORDER BY up.n DESC LIMIT 1`, folder, me).Scan(&top)
	return top, wrap(err)
}

// GivenFile is nil if the account may read the file, because of itself or because of a folder above.
func (s *Store) GivenFile(ctx context.Context, me, file string) error {
	var folder *string
	var direct bool
	err := s.db.QueryRowContext(ctx, `SELECT f.folder_id, EXISTS (SELECT 1 FROM given g WHERE g.file_id = f.id AND g.to_whom IN ('all', ?2))
		FROM files f WHERE f.id = ?1`, file, me).Scan(&folder, &direct)
	if err != nil {
		return wrap(err)
	}
	if direct {
		if folder == nil {
			return s.givenBy(ctx, me, "")
		}
		return s.givenBy(ctx, me, *folder)
	}
	if folder == nil {
		return ErrNotFound
	}
	_, err = s.GivenFolder(ctx, me, *folder)
	return err
}

// givenBy refuses what belongs to the account itself, and everything from one that is locked.
func (s *Store) givenBy(ctx context.Context, me, folder string) error {
	owner := ""
	if folder != "" {
		var err error
		if owner, _, err = s.FolderOwner(ctx, folder); err != nil {
			return err
		}
	}
	if owner == "" {
		if me == ToAdmin {
			return ErrNotFound
		}
		return nil
	}
	if owner == me {
		return ErrNotFound
	}
	u, err := s.User(ctx, owner)
	if err == nil && (u.Locked || u.SharesLocked) {
		return ErrNotFound
	}
	return err
}

// GivenOf tells to whom a file or folder has been given.
func (s *Store) GivenOf(ctx context.Context, kind, id string) ([]string, error) {
	return list(ctx, s.db, scanString, "SELECT to_whom FROM given WHERE "+givenColumn(kind)+" = ? ORDER BY created_at, to_whom", id)
}

func givenColumn(kind string) string {
	if kind == "folder" {
		return "folder_id"
	}
	return "file_id"
}

var ErrNobody = errors.New("no such account")

// Give replaces the list of those who may look at a file or folder. Whoever stays keeps the date.
func (s *Store) Give(ctx context.Context, kind, id string, to []string) error {
	column := givenColumn(kind)
	return s.tx(ctx, func(tx *sql.Tx) error {
		before, err := list(ctx, tx, scanString, "SELECT to_whom FROM given WHERE "+column+" = ?", id)
		if err != nil {
			return err
		}
		for _, who := range before {
			if !slices.Contains(to, who) {
				if err := exec(ctx, tx, "DELETE FROM given WHERE "+column+" = ? AND to_whom = ?", id, who); err != nil {
					return err
				}
			}
		}
		for _, who := range to {
			if slices.Contains(before, who) {
				continue
			}
			if who != ToAll && who != ToAdmin {
				if err := tx.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", who).Scan(new(int)); errors.Is(err, sql.ErrNoRows) {
					return ErrNobody
				} else if err != nil {
					return err
				}
			}
			if err := exec(ctx, tx, "INSERT INTO given (id, "+column+", to_whom, created_at) VALUES (?, ?, ?, ?)", NewID(), id, who, now()); err != nil {
				return err
			}
		}
		return nil
	})
}

// GivenIDs are all files and folders that somebody may look at, for a sign in the list.
func (s *Store) GivenIDs(ctx context.Context) (map[string]bool, error) {
	ids, err := list(ctx, s.db, scanString, "SELECT DISTINCT ifnull(file_id, folder_id) FROM given")
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
