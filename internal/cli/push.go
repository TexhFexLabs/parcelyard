package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/text/unicode/norm"
)

const parallel = lanesFirst

type upload struct {
	ID        string
	FolderID  *string
	Name      string
	Size      int64
	ChunkSize int64
	Modified  int64
	State     string
	Parts     []struct {
		Index  int64
		SHA256 string
	}
}

type remoteFile struct {
	ID        string  `json:"id"`
	FolderID  *string `json:"folderId"`
	Name      string  `json:"name"`
	Size      int64   `json:"size"`
	SHA256    string  `json:"sha256"`
	CreatedAt int64   `json:"createdAt"`
	Volume    string  `json:"volume"`
}

type share struct {
	URL      string
	Name     string
	Status   string
	Storage  string
	Versions []struct {
		Label string
		Items []struct {
			Name    string
			Storage place
		}
	}
}

type pushOptions struct {
	files                             []string
	share, version, platform, notesIn string
	folder                            string
	storage                           string
	json                              bool
}

func (c *client) push(ctx context.Context, o pushOptions, out io.Writer, note *progress) (*share, error) {
	type published struct {
		FileID   string  `json:"fileId"`
		Platform *string `json:"platform,omitempty"`
	}
	var files []published
	var system struct {
		ChunkSize int64
		Shares    []struct{ Name string } // only sent to a key that is bound to some
	}
	if err := c.call(ctx, http.MethodGet, "/system", nil, &system); err != nil {
		return nil, err
	}
	if system.Shares != nil && !slices.ContainsFunc(system.Shares, func(s struct{ Name string }) bool { return strings.EqualFold(s.Name, strings.TrimSpace(o.share)) }) {
		return nil, fmt.Errorf("this key is not valid for the share %q. Create a matching one in the settings", o.share)
	}
	lanes := newPace()
	for _, path := range o.files {
		id, err := c.pushFile(ctx, path, system.ChunkSize, o, lanes, note)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		p := published{FileID: id}
		if o.platform != "" {
			p.Platform = &o.platform
			if o.platform == "all" {
				p.Platform = new("")
			}
		}
		files = append(files, p)
	}
	in := map[string]any{"share": o.share, "label": o.version, "files": files}
	if o.notesIn != "" {
		in["notes"] = o.notesIn
	}
	var sh share
	return &sh, c.call(ctx, http.MethodPost, "/publish", in, &sh)
}

func (c *client) pushFile(ctx context.Context, path string, chunk int64, o pushOptions, lanes *pace, note reporter) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("is not a file. Please pack folders first")
	}
	// An earlier try may have left parts on the server.
	var open []upload
	if err := c.call(ctx, http.MethodGet, "/uploads", nil, &open); err != nil {
		return "", err
	}
	t := &task{data: f, name: filepath.Base(path), size: info.Size(), modified: info.ModTime().UnixMilli(), storage: o.storage, folder: func() (string, error) {
		names := []string{o.share}
		if o.version != "" {
			names = append(names, o.version)
		}
		if o.folder != "" {
			names = SplitPath(o.folder)
		}
		return c.ensure(ctx, names)
	}}
	id, _, _, err := c.send(ctx, t, chunk, open, lanes, note)
	return id, err
}

// ensure walks down the folders from the top, makes what is missing and returns the id of the last one.
func (c *client) ensure(ctx context.Context, names []string) (string, error) {
	var folder struct{ ID string }
	err := c.call(ctx, http.MethodPost, "/folders/ensure", map[string]any{"path": names}, &folder)
	return folder.ID, err
}

func SplitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' })
}

// task is one file on its way to the server.
type task struct {
	data           io.ReaderAt
	name           string
	size, modified int64
	storage        string
	volume         string
	replace        bool
	folder         func() (string, error) // called when the file really has to be sent

	// With within set, only a file in this very folder counts as already there.
	within *string
}

func (t *task) here(folder *string) bool {
	return t.within == nil || folder != nil && *folder == *t.within || folder == nil && *t.within == ""
}

// send makes sure the file is on the server. It returns the id there, the checksum, and whether it was there before.
func (c *client) send(ctx context.Context, t *task, chunk int64, open []upload, lanes *pace, note reporter) (id, sum string, there bool, err error) {
	fail := func(err error) (string, string, bool, error) { return "", "", false, err }
	name := norm.NFC.String(t.name) // as the server writes it
	var found *upload
	for i, u := range open {
		if u.Name == name && u.Size == t.size && u.Modified == t.modified && t.here(u.FolderID) {
			found = &open[i]
		}
	}
	if found != nil {
		chunk = found.ChunkSize
	}
	if chunk < 1 {
		return fail(errors.New("the server does not name a part size"))
	}
	note.start("Checksum", name, t.size, 0)
	sum, parts, err := hashFile(ctx, t.data, t.size, chunk, note)
	if err != nil {
		return fail(err)
	}
	var same []remoteFile
	if err := c.call(ctx, http.MethodGet, "/files?sha256="+sum, nil, &same); err != nil {
		return fail(err)
	}
	for _, s := range same {
		if s.Name == name && s.Size == t.size && t.here(s.FolderID) {
			if t.storage != "" {
				if err := c.call(ctx, http.MethodPut, "/files/"+s.ID+"/storage", map[string]string{"storage": t.storage}, nil); err != nil {
					return fail(err)
				}
			}
			note.finish(name + " is already on the server")
			return s.ID, sum, true, nil
		}
	}
	if found == nil {
		folder, err := t.folder()
		if err != nil {
			return fail(err)
		}
		found = &upload{}
		in := map[string]any{"name": name, "size": t.size, "modified": t.modified, "storage": t.storage, "volume": t.volume, "replace": t.replace}
		if folder != "" {
			in["folder"] = folder
		}
		if err := c.call(ctx, http.MethodPost, "/uploads", in, found); err != nil {
			return fail(err)
		}
	} else if t.storage != "" {
		if err := c.call(ctx, http.MethodPut, "/files/"+found.ID+"/storage", map[string]string{"storage": t.storage}, nil); err != nil {
			return fail(err)
		}
	}

	for round := 0; ; round++ {
		if err := c.sendParts(ctx, t.data, found, parts, lanes, note); err != nil {
			return fail(err)
		}
		if err := c.call(ctx, http.MethodPost, "/uploads/"+found.ID+"/complete", map[string]any{"sha256": sum}, nil); err != nil {
			return fail(err)
		}
		note.start("Check", name, t.size, 0)
		for pause := 30 * time.Millisecond; ; pause = min(500*time.Millisecond, pause*3/2) {
			if err := c.call(ctx, http.MethodGet, "/uploads/"+found.ID, nil, found); err != nil {
				return fail(err)
			}
			if found.State != "finishing" {
				break
			}
			select {
			case <-ctx.Done():
				return fail(ctx.Err())
			case <-time.After(pause):
			}
		}
		switch {
		case found.State == "done":
			note.finish(name + " is uploaded and checked")
			return found.ID, sum, false, nil
		case found.State != "open" || round == 3:
			return fail(errors.New("the check on the server failed. Did the file change while it was uploaded?"))
		}
	}
}

func hashFile(ctx context.Context, f io.ReaderAt, size, chunk int64, note reporter) (sum string, parts []string, err error) {
	whole, buf := sha256.New(), make([]byte, 1<<20)
	for off := int64(0); off < size; off += chunk {
		part := sha256.New()
		r := io.NewSectionReader(f, off, min(chunk, size-off))
		for {
			if ctx.Err() != nil {
				return "", nil, ctx.Err()
			}
			n, err := r.Read(buf)
			part.Write(buf[:n])
			whole.Write(buf[:n])
			note.add(int64(n))
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", nil, err
			}
		}
		parts = append(parts, hex.EncodeToString(part.Sum(nil)))
	}
	return hex.EncodeToString(whole.Sum(nil)), parts, nil
}

func (c *client) sendParts(ctx context.Context, f io.ReaderAt, u *upload, parts []string, lanes *pace, note reporter) error {
	there := map[int64]bool{}
	var kept int64
	for _, p := range u.Parts {
		if p.Index < int64(len(parts)) && p.SHA256 == parts[p.Index] {
			there[p.Index] = true
			kept += min(u.ChunkSize, u.Size-p.Index*u.ChunkSize)
		}
	}
	note.start("Upload", u.Name, u.Size, kept)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var running sync.WaitGroup
	for idx := range int64(len(parts)) {
		if there[idx] {
			continue
		}
		if lanes.enter(ctx) != nil {
			break
		}
		running.Go(func() {
			defer lanes.leave()
			if err := c.sendPart(ctx, f, u, idx, parts[idx], lanes, note); err != nil {
				cancel(err)
			}
		})
	}
	running.Wait()
	return context.Cause(ctx)
}

func (c *client) sendPart(ctx context.Context, f io.ReaderAt, u *upload, idx int64, sum string, lanes *pace, note reporter) error {
	size := min(u.ChunkSize, u.Size-idx*u.ChunkSize)
	return retry(ctx, func() error {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		body := &counted{r: io.NewSectionReader(f, idx*u.ChunkSize, size), note: note}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/api/admin/uploads/%s/parts/%d", c.login.Server, u.ID, idx), body)
		if err != nil {
			return err
		}
		req.ContentLength = size
		req.Header.Set("X-Part-Sha256", sum)
		req.Header.Set("Content-Type", "application/octet-stream")
		if err := c.do(req, nil); err != nil {
			note.add(-body.n.Load())
			lanes.stumble()
			return err
		}
		lanes.arrived(size, u.ChunkSize)
		return nil
	})
}

type counted struct {
	r    io.Reader
	n    atomic.Int64
	note reporter
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	c.note.add(int64(n))
	return n, err
}
