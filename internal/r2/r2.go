// Package r2 keeps copies of files in Cloudflare R2, always below a fixed storage ceiling. Which files, the owner
// decides, see place.go.
package r2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

const (
	prefix   = "parcelyard/"
	partSize = 64 << 20
	// LinkLife is how long a signed link stays valid. A running download is not cut off when it ends.
	LinkLife = 15 * time.Minute
)

type Mirror struct {
	cfg   config.R2
	core  *minio.Core
	store *store.Store
	path  func(fileID string) string
	clean chan struct{}
	fill  chan struct{}
	log   *slog.Logger

	step sync.Mutex // held while a plan is made and written down, not while a file is copied

	mu       sync.Mutex
	errors   map[string]string // last problem of cleaning and of copying
	problem  string            // reason for files that wait, see Place
	copying  string            // file on its way right now
	size     int64
	sent     atomic.Int64
	since    time.Time
	stopCopy context.CancelFunc
	partSize int64
	swept    time.Time
}

// New returns nil when R2 is not set up. All methods work on a nil Mirror.
func New(cfg config.R2, st *store.Store, path func(string) string, log *slog.Logger, transport http.RoundTripper) (*Mirror, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	core, err := connect(cfg, transport)
	if err != nil {
		return nil, err
	}
	return &Mirror{cfg: cfg, core: core, store: st, path: path, clean: make(chan struct{}, 1), fill: make(chan struct{}, 1), log: log, partSize: partSize, errors: map[string]string{}}, nil
}

func connect(cfg config.R2, transport http.RoundTripper) (*minio.Core, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	return minio.NewCore(u.Host, &minio.Options{
		Creds: credentials.NewStaticV4(cfg.KeyID, cfg.Secret, ""), Secure: true, Transport: transport,
		Region: "auto", BucketLookup: minio.BucketLookupPath,
		MaxRetries: 1, // every request is counted, so retries happen here and not inside the library
	})
}

// Kick asks for a new comparison, for example after a share has changed.
func (m *Mirror) Kick() {
	if m == nil {
		return
	}
	poke(m.clean)
	poke(m.fill)
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// Run cleans up and copies until ctx ends. Both run apart: what must go, goes at once, even while a large file is
// being copied.
func (m *Mirror) Run(ctx context.Context) {
	if m == nil {
		return
	}
	if err := m.Clean(ctx); err != nil { // first of all, copies that broke off with the last stop
		m.note(ctx, "clean", err)
	}
	var both sync.WaitGroup
	both.Go(func() {
		for {
			m.note(ctx, "clean", m.Clean(ctx))
			if !pause(ctx, m.clean, 5*time.Minute) {
				return
			}
		}
	})
	both.Go(func() {
		for failed := 0; ; {
			more, err := m.Fill(ctx)
			m.note(ctx, "copy", err)
			if err != nil {
				// No quick repetition: every attempt costs write operations.
				if !pause(ctx, nil, min(10*time.Minute, 15*time.Second<<failed)) {
					return
				}
				failed = min(failed+1, 6)
				continue
			}
			failed = 0
			if !more && !pause(ctx, m.fill, 5*time.Minute) {
				return
			}
		}
	})
	both.Wait()
}

func pause(ctx context.Context, wake <-chan struct{}, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-wake:
	case <-time.After(d):
	}
	return true
}

func (m *Mirror) note(ctx context.Context, what string, err error) {
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.errors, what)
	if what == "copy" {
		m.problem = ""
	}
	if err != nil {
		if what == "copy" {
			if m.problem = Failed; errors.Is(err, errBudget) {
				m.problem = Budget
			}
		}
		m.errors[what] = err.Error()
		m.log.Warn("R2", "error", err)
	}
}

var errBudget = errors.New("monthly limit for writes reached")

func (m *Mirror) write(ctx context.Context) error {
	if err := m.store.R2Spend(ctx, 1, 0, m.cfg.MaxWrites, m.cfg.MaxReads); err != nil {
		if errors.Is(err, store.ErrExhausted) {
			return errBudget
		}
		return err
	}
	return nil
}

// Clean removes what no longer belongs into R2 and stops a copy that nobody wants any more.
func (m *Mirror) Clean(ctx context.Context) error {
	m.step.Lock()
	defer m.step.Unlock()
	p, err := m.plan(ctx)
	if err != nil {
		return err
	}
	have, err := m.store.R2Objects(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, o := range have {
		m.mu.Lock()
		running := m.copying == o.FileID
		if running && !p.keep[o.FileID] {
			m.stopCopy() // Fill marks it for deletion and calls us again
		}
		m.mu.Unlock()
		if running || p.keep[o.FileID] && o.State == "ready" {
			continue
		}
		// The row stays until the object is really gone, because it still takes up space.
		err := m.store.R2SetState(ctx, o.FileID, "deleting")
		if err == nil {
			err = m.remove(ctx, o.Key)
		}
		if err == nil {
			err = m.store.R2Remove(ctx, o.FileID)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("deleting: %w", err))
			continue
		}
		poke(m.fill)
	}
	if len(problems) == 0 && time.Since(m.swept) > 24*time.Hour {
		if err := m.sweep(ctx); err != nil {
			return fmt.Errorf("cleaning up: %w", err)
		}
		m.swept = time.Now()
	}
	return errors.Join(problems...)
}

func (m *Mirror) remove(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return m.core.RemoveObject(ctx, m.cfg.Bucket, key, minio.RemoveObjectOptions{})
}

// Fill copies at most one file. It returns true if there may be more to do.
func (m *Mirror) Fill(ctx context.Context) (more bool, err error) {
	o, copyCtx, err := m.next(ctx)
	if err != nil || o == nil {
		return false, err
	}
	err = m.copy(copyCtx, *o)
	stopped := copyCtx.Err() != nil

	m.step.Lock()
	defer m.step.Unlock()
	m.mu.Lock()
	m.stopCopy()
	m.copying = ""
	m.mu.Unlock()
	// Also when the server is stopping, or the next start would find a copy in between.
	after := context.WithoutCancel(ctx)
	if err != nil || stopped {
		if e := m.store.R2SetState(after, o.FileID, "deleting"); e != nil {
			return false, e
		}
		poke(m.clean)
		if stopped {
			return ctx.Err() == nil, nil
		}
		return false, fmt.Errorf("Hochladen: %w", err)
	}
	poke(m.clean) // the share may have changed at the last moment
	return true, m.store.R2SetState(after, o.FileID, "ready")
}

// next picks the file to copy and writes it down. Its context ends when Clean stops the copy.
func (m *Mirror) next(ctx context.Context) (*store.R2Object, context.Context, error) {
	m.step.Lock()
	defer m.step.Unlock()
	p, err := m.plan(ctx)
	if err != nil {
		return nil, nil, err
	}
	have, err := m.store.R2Objects(ctx)
	if err != nil {
		return nil, nil, err
	}
	present, stored := map[string]bool{}, int64(0)
	for _, o := range have {
		present[o.FileID] = true
		stored += o.Size
	}
	for _, w := range p.order {
		if present[w.FileID] {
			continue
		}
		if stored+w.Size > m.cfg.MaxBytes {
			return nil, nil, nil // Clean makes room first and wakes us
		}
		w.Key, w.State = prefix+store.NewID(), "uploading"
		if err := m.store.R2Add(ctx, w); err != nil {
			return nil, nil, err
		}
		copyCtx, stop := context.WithCancel(ctx)
		m.mu.Lock()
		m.copying, m.size, m.stopCopy, m.since = w.FileID, w.Size, stop, time.Now()
		m.sent.Store(0)
		m.mu.Unlock()
		return &w, copyCtx, nil
	}
	return nil, nil, nil
}

func (m *Mirror) copy(ctx context.Context, o store.R2Object) error {
	f, err := os.Open(m.path(o.FileID))
	if err != nil {
		return err
	}
	defer f.Close()
	opts := minio.PutObjectOptions{ContentType: "application/octet-stream", CacheControl: "private, no-store"}
	if err := m.write(ctx); err != nil {
		return err
	}
	id, err := m.core.NewMultipartUpload(ctx, m.cfg.Bucket, o.Key, opts)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			// Also when the server is stopping: unfinished parts take up paid space.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			m.core.AbortMultipartUpload(ctx, m.cfg.Bucket, o.Key, id)
		}
	}()
	var parts []minio.CompletePart
	for off, n := int64(0), 1; off < o.Size; off, n = off+m.partSize, n+1 {
		size := min(m.partSize, o.Size-off)
		var part minio.ObjectPart
		for try := 1; ; try++ {
			if err := m.write(ctx); err != nil {
				return err
			}
			part, err = m.core.PutObjectPart(ctx, m.cfg.Bucket, o.Key, id, n, &watched{ReadSeeker: io.NewSectionReader(f, off, size), from: off, sent: &m.sent}, size,
				minio.PutObjectPartOptions{DisableContentSha256: true})
			if err == nil {
				break
			}
			if try == 4 || ctx.Err() != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(try*try) * time.Second):
			}
		}
		parts = append(parts, minio.CompletePart{PartNumber: n, ETag: part.ETag})
	}
	if err := m.write(ctx); err != nil {
		return err
	}
	if _, err := m.core.CompleteMultipartUpload(ctx, m.cfg.Bucket, o.Key, id, parts, minio.PutObjectOptions{}); err != nil {
		return err
	}
	done = true
	return nil
}

// watched notes how far a part has been sent.
type watched struct {
	io.ReadSeeker
	from, at int64
	sent     *atomic.Int64
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.ReadSeeker.Read(p)
	w.at += int64(n)
	w.sent.Store(w.from + w.at)
	return n, err
}

func (w *watched) Seek(offset int64, whence int) (int64, error) {
	at, err := w.ReadSeeker.Seek(offset, whence)
	w.at = at
	return at, err
}

// sweep deletes objects and unfinished uploads below our prefix that the database does not know.
func (m *Mirror) sweep(ctx context.Context) error {
	have, err := m.store.R2Objects(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, o := range have {
		known[o.Key] = true
	}
	for token := ""; ; {
		if err := m.write(ctx); err != nil {
			return err
		}
		page, err := m.core.ListObjectsV2(m.cfg.Bucket, prefix, "", token, "", 1000)
		if err != nil {
			return err
		}
		for _, o := range page.Contents {
			if !known[o.Key] {
				if err := m.remove(ctx, o.Key); err != nil {
					return err
				}
			}
		}
		if token = page.NextContinuationToken; !page.IsTruncated || token == "" {
			break
		}
	}
	if err := m.write(ctx); err != nil {
		return err
	}
	open, err := m.core.ListMultipartUploads(ctx, m.cfg.Bucket, prefix, "", "", "", 1000)
	if err != nil {
		return err
	}
	for _, u := range open.Uploads {
		if known[u.Key] {
			continue // the copy that is running right now
		}
		if err := m.core.AbortMultipartUpload(ctx, m.cfg.Bucket, u.Key, u.UploadID); err != nil {
			return err
		}
	}
	return nil
}

// Link returns a signed address for the file, or "" if it has to come from here.
func (m *Mirror) Link(ctx context.Context, fileID, name string, life time.Duration) string {
	if m == nil {
		return ""
	}
	key, err := m.store.R2Ready(ctx, fileID)
	if err != nil {
		return ""
	}
	if err := m.store.R2Spend(ctx, 0, 1, m.cfg.MaxWrites, m.cfg.MaxReads); err != nil {
		return ""
	}
	u, err := m.core.PresignedGetObject(ctx, m.cfg.Bucket, key, max(time.Second, min(life, LinkLife)), url.Values{
		"response-content-disposition": {Attachment(name)},
		"response-content-type":        {"application/octet-stream"},
	})
	if err != nil {
		m.log.Warn("R2", "error", err)
		return ""
	}
	return u.String()
}

// Prices in US dollars, https://developers.cloudflare.com/r2/pricing/ as of 25 December 2026. Storage costs a little less
// for older subscriptions until 15 March 2027. The free amount is left out: it is shared by the whole account, so
// Parcelyard cannot know whether anything of it is left.
const (
	priceStorage = 0.0185 // per GB and month
	priceReads   = 0.36   // per million
	priceWrites  = 4.50   // per million
)

func cost(bytes, reads, writes int64) float64 {
	return float64(bytes)/1e9*priceStorage + float64(reads)/1e6*priceReads + float64(writes)/1e6*priceWrites
}

type Status struct {
	Cost      float64 `json:"cost"`    // estimate for this month so far
	MaxCost   float64 `json:"maxCost"` // with every limit used up
	Enabled   bool    `json:"enabled"`
	Bytes     int64   `json:"bytes"`
	MaxBytes  int64   `json:"maxBytes"`
	Reads     int64   `json:"reads"`
	MaxReads  int64   `json:"maxReads"`
	Writes    int64   `json:"writes"`
	MaxWrites int64   `json:"maxWrites"`
	MinBytes  int64   `json:"minBytes"`
	Price     float64 `json:"price"` // of one GB for a month
	Error     string  `json:"error"`
}

func (m *Mirror) Status(ctx context.Context) (st Status, err error) {
	if m == nil {
		return
	}
	m.mu.Lock()
	st = Status{Enabled: true, Price: priceStorage, MaxBytes: m.cfg.MaxBytes, MaxReads: m.cfg.MaxReads, MaxWrites: m.cfg.MaxWrites, MinBytes: m.cfg.MinBytes, Error: strings.TrimSpace(m.errors["clean"] + "\n" + m.errors["copy"])}
	m.mu.Unlock()
	st.Bytes, st.Writes, st.Reads, err = m.store.R2Usage(ctx)
	st.Cost = cost(st.Bytes, st.Reads, st.Writes)
	st.MaxCost = cost(st.MaxBytes, st.MaxReads, st.MaxWrites)
	return
}

// Attachment builds a Content-Disposition header that makes every browser save the file.
func Attachment(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}
