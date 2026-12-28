package store

import (
	"context"
	"database/sql"
	"errors"
)

// Where a file is kept. The original always stays here.
const (
	Inherit    = ""       // like the share, or like the default
	OnlyServer = "server" // never in R2
	AlsoR2     = "r2"     // a copy in R2, whatever its size
	Automatic  = "auto"   // a copy in R2 if the rule for size and access says so
)

func ValidChoice(c string) bool {
	return c == Inherit || c == OnlyServer || c == AlsoR2 || c == Automatic
}

// SetFileChoice also works for an upload that is still running, because the file gets the same id.
func (s *Store) SetFileChoice(ctx context.Context, id, choice string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM files WHERE id = ?1) + (SELECT count(*) FROM uploads WHERE id = ?1)", id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return setChoice(ctx, tx, "file_choices", "file_id", id, choice)
	})
}

func (s *Store) SetShareChoice(ctx context.Context, id, choice string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// use_r2 is what the previous version reads.
		if err := exec(ctx, tx, "UPDATE shares SET use_r2 = ? WHERE id = ?", choice != OnlyServer, id); err != nil {
			return err
		}
		return setChoice(ctx, tx, "share_choices", "share_id", id, choice)
	})
}

func setChoice(ctx context.Context, tx *sql.Tx, table, column, id, choice string) error {
	var err error
	if choice == Inherit {
		_, err = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+column+" = ?", id)
	} else {
		_, err = tx.ExecContext(ctx, "INSERT INTO "+table+" VALUES (?, ?) ON CONFLICT DO UPDATE SET choice = excluded.choice", id, choice)
	}
	return wrap(err)
}

// DefaultChoice holds for everything without a choice of its own.
func (s *Store) DefaultChoice(ctx context.Context) (string, error) {
	c, err := s.Setting(ctx, "storage")
	if c == Inherit {
		c = Automatic
	}
	return c, err
}

func (s *Store) SetDefaultChoice(ctx context.Context, choice string) error {
	if choice == Inherit || !ValidChoice(choice) {
		return errors.New("no default")
	}
	return s.SetSetting(ctx, "storage", choice)
}

// Offer is one file behind one link of a share, with everything that decides whether R2 may hand it out. A file without a share has
// one offer with an empty ShareID.
type Offer struct {
	FileID, ShareID          string
	Size                     int64
	Own, OfShare             string // choices
	Password, Limited        bool
	Locked, Expired, Current bool // Current: in the newest version of the share
	Made, Seq                int64
}

func (s *Store) Offers(ctx context.Context) ([]Offer, error) {
	return list(ctx, s.db, func(scan func(...any) error, o *Offer) error {
		return scan(&o.FileID, &o.ShareID, &o.Size, &o.Own, &o.OfShare, &o.Password, &o.Limited, &o.Locked, &o.Expired, &o.Current, &o.Made, &o.Seq)
	}, `WITH RECURSIVE down (share, id) AS (
			SELECT share_id, folder_id FROM share_more WHERE kind = 'folder' AND folder_id IS NOT NULL
			UNION SELECT d.share, c.id FROM folders c JOIN down d ON ifnull(c.parent_id, '') = d.id
		), offered (file, share, current, made, seq) AS MATERIALIZED (
			SELECT vf.file_id, v.share_id, v.seq = (SELECT max(seq) FROM versions WHERE share_id = v.share_id), v.created_at, v.seq
				FROM version_files vf JOIN versions v ON v.id = vf.version_id
			UNION ALL SELECT f.id, d.share, 1, f.created_at, 0 FROM down d JOIN files f ON ifnull(f.folder_id, '') = d.id
		), barred (share) AS MATERIALIZED (
			SELECT o.share_id FROM share_owners o JOIN users u ON u.id = o.user_id WHERE u.shares_locked = 1
		), links (share, password, limited, locked, expired) AS MATERIALIZED (
			SELECT id, password_hash <> '', max_downloads IS NOT NULL, locked OR id IN (SELECT share FROM barred), ifnull(expires_at <= ?1, 0) FROM shares
			UNION ALL SELECT l.share_id, l.password_hash <> '', l.max_downloads IS NOT NULL, l.locked OR ifnull(m.halted, 0) OR l.share_id IN (SELECT share FROM barred), ifnull(l.expires_at <= ?1, 0)
				FROM share_links l LEFT JOIN share_more m ON m.share_id = l.share_id
		)
		SELECT f.id, ifnull(o.share, ''), f.size, ifnull(fc.choice, ''), ifnull(sc.choice, ''),
			ifnull(l.password, 0), ifnull(l.limited, 0), ifnull(l.locked, 0), ifnull(l.expired, 0),
			ifnull(o.current, 0), ifnull(o.made, f.created_at), ifnull(o.seq, 0)
		FROM files f LEFT JOIN file_choices fc ON fc.file_id = f.id
			LEFT JOIN offered o ON o.file = f.id LEFT JOIN links l ON l.share = o.share
			LEFT JOIN share_choices sc ON sc.share_id = o.share`, now())
}
