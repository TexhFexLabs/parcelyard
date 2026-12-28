// Package wipe deletes everything Parcelyard has stored, for a fresh start or for good.
//
// The wish is a small file next to the database. Whoever may write there may ask, the web interface or the command on
// the server. The server sees it, stops, and the work happens while nothing else is running. A crash in between does no
// harm: the file is still there and it goes on. R2 comes first. As long as something may be left there, nothing on the
// server is touched.
package wipe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/ways"
)

type Mode string

const (
	Reset     Mode = "reset"     // empty afterwards, ready to be set up again
	Uninstall Mode = "uninstall" // empty afterwards, and it stays that way
)

func (m Mode) Valid() bool { return m == Reset || m == Uninstall }

type Order struct {
	Mode Mode `json:"mode"`
	// SetupCode is the value of the setting for the first password after a reset. The code itself is not in it.
	SetupCode string `json:"setupCode,omitempty"`
}

const (
	orderFile   = "wipe.json"
	problemFile = "wipe-problem.txt"
	removedFile = "removed"
	// Database is the name of the database in the data folder.
	Database = "parcelyard.db"
)

// ErrR2Off means that there are copies in R2, but no way to get there any more.
var ErrR2Off = errors.New("there are copies in R2, but R2 is no longer set up. Enter the access again, otherwise they would stay there")

// Ask leaves the wish. The server notices it within seconds.
func Ask(dir string, o Order) error {
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, problemFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return write(dir, orderFile, raw)
}

func write(dir, name string, data []byte) error {
	tmp := filepath.Join(dir, name+".new")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}

// Pending returns the wish, or nil if there is none.
func Pending(dir string) (*Order, error) {
	raw, err := os.ReadFile(filepath.Join(dir, orderFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o := &Order{}
	if err := json.Unmarshal(raw, o); err != nil || !o.Mode.Valid() {
		return nil, fmt.Errorf("%s is damaged. Delete it to go on", filepath.Join(dir, orderFile))
	}
	return o, nil
}

// GiveUp takes the wish back and keeps the reason, so the web interface can show it.
func GiveUp(dir string, why error) error {
	return errors.Join(write(dir, problemFile, []byte(why.Error())), os.Remove(filepath.Join(dir, orderFile)))
}

// Problem is the reason why the last attempt was given up, or empty.
func Problem(dir string) string {
	raw, _ := os.ReadFile(filepath.Join(dir, problemFile))
	return strings.TrimSpace(string(raw))
}

// Removed reports whether Parcelyard has been uninstalled from this folder.
func Removed(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, removedFile))
	return err == nil
}

// Welcome lifts that again.
func Welcome(dir string) error {
	err := os.Remove(filepath.Join(dir, removedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

type Step struct {
	What string `json:"what"` // r2, files, end
	Gone int    `json:"gone"`
}

// Run does the work. The server must not be running. It returns what is in the folders and was not made by Parcelyard,
// that stays. An error before anything on the server was deleted is Untouched.
func Run(ctx context.Context, cfg *config.Config, o *Order, transport http.RoundTripper, step func(Step)) (left []string, err error) {
	db := filepath.Join(cfg.DataDir, Database)
	if _, err := os.Stat(db); err == nil {
		keys, err := copies(ctx, db)
		if err != nil {
			return nil, Untouched{err}
		}
		switch {
		case cfg.R2.Enabled():
			step(Step{"r2", 0})
			if _, err := r2.Wipe(ctx, cfg.R2, keys, transport, func(n int) { step(Step{"r2", n}) }); err != nil {
				return nil, Untouched{err}
			}
		case len(keys) > 0:
			return nil, Untouched{ErrR2Off}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, Untouched{err}
	}

	// Otherwise the device would stay behind in the owner's Tailscale network. If that fails, it shows there as offline.
	if err := ways.Leave(ctx, filepath.Join(cfg.DataDir, "tailscale")); err != nil && ctx.Err() != nil {
		return nil, err
	}

	gone := 0
	drop := func(path string) error {
		return filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || d.IsDir() {
				return err
			}
			gone++
			if gone%50 == 1 {
				step(Step{"files", gone})
			}
			return errors.Join(os.Remove(p), ctx.Err())
		})
	}
	folders := append([]config.Volume{{Dir: cfg.DataDir}}, cfg.Volumes...)
	ours := map[string]bool{}
	for i, v := range folders {
		names := []string{"blobs", "uploads"}
		if i == 0 {
			names = append(names, "covers", "thumbs", "missing", "backups", "import.lock", "settings.json", "tailscale")
			if o.Mode == Uninstall {
				names = append(names, "app") // newer versions, see package update
			}
		}
		for _, name := range names {
			path := filepath.Join(v.Dir, name)
			if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s is a symbolic link, please have a look yourself", path)
			}
			if err := drop(path); err != nil {
				return nil, err
			}
			if err := os.RemoveAll(path); err != nil { // the empty folders
				return nil, err
			}
			ours[path] = true
		}
	}
	// The database goes last. Until then every further attempt knows what there was.
	step(Step{"end", gone})
	for _, end := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(db + end); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if o.Mode == Reset && o.SetupCode != "" {
		st, err := store.Open(db)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(st.SetSetting(ctx, "setup_code", o.SetupCode), st.Close()); err != nil {
			return nil, err
		}
	}
	if o.Mode == Uninstall {
		if err := write(cfg.DataDir, removedFile, []byte("Parcelyard has been uninstalled from this folder. It can be deleted.\n")); err != nil {
			return nil, err
		}
	}
	os.Remove(filepath.Join(cfg.DataDir, problemFile))
	for _, v := range folders {
		entries, err := os.ReadDir(v.Dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range entries {
			if name := e.Name(); name != orderFile && name != removedFile && !strings.HasPrefix(name, Database) && name != "lost+found" {
				left = append(left, filepath.Join(v.Dir, name))
			}
		}
	}
	return left, os.Remove(filepath.Join(cfg.DataDir, orderFile))
}

// Untouched wraps an error that came before anything on the server was deleted.
type Untouched struct{ error }

func (u Untouched) Unwrap() error { return u.error }

// copies are the keys of everything the database knows to be in R2.
func copies(ctx context.Context, db string) ([]string, error) {
	st, err := store.Open(db)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	have, err := st.R2Objects(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(have))
	for _, o := range have {
		keys = append(keys, o.Key)
	}
	return keys, nil
}
