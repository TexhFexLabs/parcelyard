package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"
)

const (
	// Repo is where releases are. The address of the newest one never changes.
	Repo       = "https://github.com/TexhFexLabs/parcelyard"
	maxArchive = 80 << 20
	maxProgram = 250 << 20
	maxBundle  = 256 << 10
)

// Source fetches releases. Base replaces the address in tests, Root the main key.
type Source struct {
	Base   string
	Root   []byte
	Client *http.Client
}

func (s *Source) base() string {
	if s.Base != "" {
		return s.Base
	}
	return Repo
}

func (s *Source) root() []byte {
	if s.Root != nil {
		return s.Root
	}
	return rootPub
}

func (s *Source) get(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "parcelyard") // and nothing else: neither the version nor who is asking
	c := s.Client
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s answers with %s", req.URL.Host, res.Status)
	}
	return res, nil
}

// Latest is the newest release there is, with its bundle. The signatures have been checked.
func (s *Source) Latest(ctx context.Context) (*Release, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := s.get(ctx, s.base()+"/releases/latest/download/"+bundle)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBundle))
	if err != nil {
		return nil, nil, err
	}
	r, err := open(raw, s.root(), time.Now())
	return r, raw, err
}

// Install fetches the program of a release and puts it into place. Only when everything is there and right does the folder
// get its name, so half of it never runs.
func (s *Source) Install(ctx context.Context, dir string, r *Release, raw []byte, step func(percent int)) error {
	i := -1
	for n, f := range r.Files {
		if f.Arch == arch() {
			i = n
		}
	}
	if i < 0 {
		return fmt.Errorf("there is no program for %s in this release", arch())
	}
	f := r.Files[i]
	if err := os.MkdirAll(at(dir), 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(at(dir), ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "archive")
	if err := s.load(ctx, archive, r.Version, f, step); err != nil {
		return err
	}
	if err := unpack(archive, filepath.Join(work, program)); err != nil {
		return err
	}
	if err := os.Remove(archive); err != nil {
		return err
	}
	if err := sameProgram(filepath.Join(work, program), r); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, bundle), raw, 0o600); err != nil {
		return err
	}
	to := at(dir, r.Version)
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return os.Rename(work, to)
}

func (s *Source) load(ctx context.Context, to, version string, f File, step func(int)) error {
	res, err := s.get(ctx, s.base()+"/releases/download/v"+version+"/"+f.Name)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	h, last, n := sha256.New(), -1, int64(0)
	buf := make([]byte, 128<<10)
	body := io.LimitReader(res.Body, f.Size+1)
	for {
		k, err := body.Read(buf)
		if k > 0 {
			h.Write(buf[:k])
			if _, err := out.Write(buf[:k]); err != nil {
				return err
			}
			if n += int64(k); n <= f.Size {
				if p := int(n * 100 / f.Size); p != last {
					last = p
					step(p)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errors.New("the download is damaged")
	}
	return out.Sync()
}

// unpack takes the one file we want out of the archive, whatever else is in it.
func unpack(archive, to string) error {
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return errors.New("there is no program in the archive")
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || path.Base(h.Name) != program {
			continue
		}
		if h.Size > maxProgram {
			return errors.New("the program is too large")
		}
		out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(t, maxProgram))
		return errors.Join(err, out.Sync(), out.Close())
	}
}

func hashOf(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

// sameProgram compares a program with the one that was signed.
func sameProgram(name string, r *Release) error {
	sum, err := hashOf(name)
	if err != nil {
		return err
	}
	for _, f := range r.Files {
		if f.Arch == arch() && f.Program == sum {
			return nil
		}
	}
	return ErrSignature
}
