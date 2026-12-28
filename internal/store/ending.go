package store

import (
	"context"
	"strings"
	"time"
)

// Touched is a share that hands out something which is about to be deleted.
type Touched struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Ends bool   `json:"ends"` // nothing would be left in it
}

// Touches tells which shares lose something when these files and folders are deleted. The first link of a share with
// several is not told apart, they all lead to the same files.
func (s *Store) Touches(ctx context.Context, files, folders []string) ([]Touched, error) {
	in := func(list []string) (string, []any) {
		args := make([]any, len(list))
		for i, v := range list {
			args[i] = v
		}
		return "(" + strings.TrimSuffix(strings.Repeat("?,", len(list)), ",") + ")", args
	}
	folderMarks, args := in(folders)
	fileMarks, more := in(files)
	return list(ctx, s.db, func(scan func(...any) error, t *Touched) error {
		err := scan(&t.ID, &t.Name, &t.Ends)
		t.Name = plainName(t.Name)
		return err
	},
		`WITH RECURSIVE down (id) AS (
			SELECT id FROM folders WHERE id IN `+folderMarks+` UNION SELECT c.id FROM folders c JOIN down ON c.parent_id = down.id
		), gone (id, folder) AS (
			SELECT id, folder_id FROM files WHERE id IN `+fileMarks+` OR folder_id IN (SELECT id FROM down)
		), up (id) AS (
			SELECT folder FROM gone WHERE folder IS NOT NULL UNION SELECT f.parent_id FROM folders f JOIN up ON f.id = up.id WHERE f.parent_id IS NOT NULL
		) SELECT s.id, s.name, CASE ifnull(m.kind, 'files')
				WHEN 'files' THEN NOT EXISTS (SELECT 1 FROM version_files vf JOIN versions v ON v.id = vf.version_id WHERE v.share_id = s.id AND vf.file_id NOT IN (SELECT id FROM gone))
				ELSE m.folder_id IN (SELECT id FROM down) END
			FROM shares s LEFT JOIN share_more m ON m.share_id = s.id
			WHERE EXISTS (SELECT 1 FROM version_files vf JOIN versions v ON v.id = vf.version_id WHERE v.share_id = s.id AND vf.file_id IN (SELECT id FROM gone))
				OR m.folder_id IN (SELECT id FROM down) OR (m.kind = 'folder' AND m.folder_id IN (SELECT id FROM up))
			ORDER BY 3 DESC, s.name COLLATE NOCASE`, append(args, more...)...)
}

// Hollow reports whether a share has nothing to offer any more.
func (s *Store) Hollow(ctx context.Context, share string) (empty bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT CASE ifnull(m.kind, 'files')
			WHEN 'files' THEN NOT EXISTS (SELECT 1 FROM version_files vf JOIN versions v ON v.id = vf.version_id WHERE v.share_id = s.id)
			ELSE m.folder_id IS NULL END
		FROM shares s LEFT JOIN share_more m ON m.share_id = s.id WHERE s.id = ?`, share).Scan(&empty)
	return empty, wrap(err)
}

// Recent is what happened with a share in the last days. Days has the downloads of each day, the oldest first.
type Recent struct {
	Sums
	Days []int64 `json:"days"`
}

func (s *Store) RecentByShare(ctx context.Context, days int) (map[string]*Recent, error) {
	type row struct {
		share, day string
		Sums
	}
	from := time.Now().AddDate(0, 0, 1-days)
	rows, err := list(ctx, s.db, func(scan func(...any) error, r *row) error {
		return scan(&r.share, &r.day, &r.Views, &r.Downloads, &r.Bytes)
	}, "SELECT share_id, day, sum(views), sum(downloads), sum(bytes) FROM stats WHERE day >= ? GROUP BY share_id, day", from.Format(time.DateOnly))
	at := make(map[string]int, days)
	for i := range days {
		at[from.AddDate(0, 0, i).Format(time.DateOnly)] = i
	}
	out := map[string]*Recent{}
	for _, r := range rows {
		x := out[r.share]
		if x == nil {
			x = &Recent{Days: make([]int64, days)}
			out[r.share] = x
		}
		x.Views, x.Downloads, x.Bytes = x.Views+r.Views, x.Downloads+r.Downloads, x.Bytes+r.Bytes
		if i, known := at[r.day]; known {
			x.Days[i] = r.Downloads
		}
	}
	return out, err
}
