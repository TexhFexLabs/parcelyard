package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const UpHelp = `parcelyard upload <file|folder|-> [more] [--folder <path>]

Uploads files and whole folders without sharing them. Prints where they are in Parcelyard.
If the upload breaks off, run the same command again: it carries on from there and skips what is already there.

  --folder <path>    Target in Parcelyard, for example Work/Photos. Created if it is missing
  --disk <name>      Which disk, for example ssd or nvme. Otherwise the folder or the default decides
  --replace          Replace files of the same name and keep the earlier state. Otherwise the new one gets a number
  --name <name>      Name for the standard input (-)
  --json             Print the result as JSON, without progress

Symbolic links inside folders are not followed. To share afterwards: parcelyard link <path>
`

const filesAtOnce = 4

// source is a file that is to be sent.
type source struct {
	path   string   // on this computer
	folder []string // in Parcelyard
	name   string
	size   int64
	mod    int64
}

type sentFile struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	New    bool   `json:"new"` // false: was there already
	from   string
}

type failedFile struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type upResult struct {
	Files   []sentFile   `json:"files"`
	Failed  []failedFile `json:"failed"`
	Skipped []string     `json:"skipped"` // symbolic links and the like
}

func Up(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	words, opts, err := Parse(args, "folder disk name", "replace json help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, UpHelp)
		return nil
	}
	if len(words) == 0 {
		return errors.New("Something is missing.\n\n" + UpHelp)
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	if opts["json"] != "" {
		stderr = io.Discard
	}
	base := SplitPath(opts["folder"])
	var files []source
	var folders [][]string // also the empty ones
	var shown []string     // what to print for folders
	res := upResult{Files: []sentFile{}, Failed: []failedFile{}, Skipped: []string{}}
	single := map[int]bool{}
	for _, word := range words {
		if word == "-" {
			f, err := spool(ctx, stdin)
			if err != nil {
				return err
			}
			defer os.Remove(f.path)
			f.folder, f.name = base, opts["name"]
			if f.name == "" {
				f.name = "input-" + time.Now().Format("2006-01-02-150405") + ".bin"
			}
			single[len(files)] = true
			files = append(files, *f)
			continue
		}
		info, err := os.Stat(word)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s is neither a file nor a folder", word)
			}
			single[len(files)] = true
			files = append(files, source{path: word, folder: base, name: filepath.Base(word), size: info.Size(), mod: info.ModTime().UnixMilli()})
			continue
		}
		found, dirs, skipped, err := walk(word, base)
		if err != nil {
			return err
		}
		files, folders, res.Skipped = append(files, found...), append(folders, dirs...), append(res.Skipped, skipped...)
		shown = append(shown, strings.Join(dirs[0], "/")+"/")
	}
	total := int64(0)
	for _, f := range files {
		total += f.size
	}
	note := newOverall(stderr, "Upload", len(files), total)
	for _, s := range res.Skipped {
		note.say(s + " skipped: neither a file nor a folder")
	}
	c := newClient(login)
	if err := c.sendAll(ctx, files, folders, opts["disk"], opts["replace"] != "", note, &res); err != nil {
		if ctx.Err() != nil {
			return errors.New("stopped. The same command carries on from there")
		}
		return err
	}
	note.end()
	if opts["json"] != "" {
		if err := json.NewEncoder(stdout).Encode(res); err != nil {
			return err
		}
	} else {
		byPath := map[string]bool{}
		for i := range files {
			if single[i] {
				byPath[files[i].path] = true
			}
		}
		for _, f := range res.Files {
			if byPath[f.from] {
				fmt.Fprintln(stdout, f.Path)
			}
		}
		for _, s := range shown {
			fmt.Fprintln(stdout, s)
		}
	}
	for _, f := range res.Failed {
		fmt.Fprintf(stderr, "%s: %s\n", f.Path, f.Error)
	}
	if n := len(res.Failed); n > 0 {
		return fmt.Errorf("%d of %d files did not arrive. The same command tries only these again", n, len(files))
	}
	return nil
}

// walk lists a folder without following symbolic links. The folder itself comes first in dirs.
func walk(root string, base []string) (files []source, dirs [][]string, skipped []string, err error) {
	abs, err := filepath.Abs(root)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs) // the one that was named may be a link
	}
	if err != nil {
		return nil, nil, nil, err
	}
	named, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, nil, err
	}
	top := append(append([]string{}, base...), filepath.Base(named))
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		at := append([]string{}, top...)
		if rel != "." {
			at = append(at, strings.Split(filepath.ToSlash(rel), "/")...)
		}
		switch {
		case d.IsDir():
			dirs = append(dirs, at)
		case !d.Type().IsRegular():
			skipped = append(skipped, p)
		default:
			info, err := d.Info()
			if err != nil {
				return err
			}
			files = append(files, source{path: p, folder: at[:len(at)-1], name: d.Name(), size: info.Size(), mod: info.ModTime().UnixMilli()})
		}
		return nil
	})
	return
}

// spool puts a stream into a file, because the server wants to know the size and the checksums first.
func spool(ctx context.Context, in io.Reader) (*source, error) {
	f, err := os.CreateTemp("", "parcelyard-input-")
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(f, readerFunc(func(p []byte) (int, error) {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return in.Read(p)
	}))
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return nil, err
	}
	return &source{path: f.Name(), size: n}, nil // without a date, so that a second try finds the first
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// sendAll sends the files side by side. A file that fails does not stop the others, unless there is no point in going on.
func (c *client) sendAll(ctx context.Context, files []source, folders [][]string, volume string, replace bool, note *overall, res *upResult) error {
	var system struct{ ChunkSize int64 }
	if err := c.call(ctx, http.MethodGet, "/system", nil, &system); err != nil {
		return err
	}
	var open []upload
	if err := c.call(ctx, http.MethodGet, "/uploads", nil, &open); err != nil {
		return err
	}
	ids := map[string]string{"": ""}
	for _, f := range files {
		folders = append(folders, f.folder)
	}
	for _, names := range folders {
		key := strings.Join(names, "/")
		if _, known := ids[key]; known {
			continue
		}
		id, err := c.ensure(ctx, names)
		if err != nil {
			return fmt.Errorf("folder %s: %w", key, err)
		}
		ids[key] = id
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	lanes := newPace()
	todo := make(chan source)
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range filesAtOnce {
		workers.Go(func() {
			for f := range todo {
				sent, err := c.sendOne(ctx, f, ids, system.ChunkSize, open, volume, replace, lanes, note.file(f.size))
				if ctx.Err() != nil {
					continue
				}
				mu.Lock()
				if err != nil {
					res.Failed = append(res.Failed, failedFile{f.path, err.Error()})
				} else {
					res.Files = append(res.Files, *sent)
				}
				mu.Unlock()
				var no *failure
				if errors.As(err, &no) && (no.Status == 401 || no.Status == 403 || no.Status == 507) {
					cancel(fmt.Errorf("%s: %w", f.path, err)) // it would be the same for all others
				}
			}
		})
	}
feed:
	for _, f := range files {
		select {
		case todo <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(todo)
	workers.Wait()
	return context.Cause(ctx)
}

func (c *client) sendOne(ctx context.Context, f source, ids map[string]string, chunk int64, open []upload, volume string, replace bool, lanes *pace, note reporter) (*sentFile, error) {
	data, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	folder := ids[strings.Join(f.folder, "/")]
	t := &task{data: data, name: f.name, size: f.size, modified: f.mod, volume: volume, replace: replace, folder: func() (string, error) { return folder, nil }}
	if len(f.folder) > 0 { // without one, an upload key puts it into its own folder, whose id we do not know
		t.within = &folder
	}
	id, sum, there, err := c.send(ctx, t, chunk, open, lanes, note)
	if err != nil {
		return nil, err
	}
	// The name may have got a number.
	var at remoteFile
	if err := c.call(ctx, http.MethodGet, "/files/"+id, nil, &at); err != nil {
		return nil, err
	}
	return &sentFile{ID: id, Path: path.Join(append(append([]string{}, f.folder...), at.Name)...), Size: f.size, SHA256: sum, New: !there, from: f.path}, nil
}
