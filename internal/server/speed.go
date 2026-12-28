package server

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Speed is only measured when the owner asks for it, and only one measurement runs at a time: two would halve each other.

// gauge is the permission to measure.
type gauge struct {
	mu    sync.Mutex
	run   string
	until time.Time
}

func (g *gauge) begin(life time.Duration) (run string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.run != "" && time.Now().Before(g.until) {
		return "", &apiError{status: 409, Code: "measuring", Message: "A measurement is already running.", Retry: 5}
	}
	g.run, g.until = store.NewID(), time.Now().Add(life)
	return g.run, nil
}

func (g *gauge) holds(run string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return run != "" && g.run == run && time.Now().Before(g.until)
}

func (g *gauge) end(run string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.run == run {
		g.run = ""
	}
}

// ─── Disks ──────────────────────────────────────────────────────────

const (
	diskTime = 2200 * time.Millisecond // for writing, and again for reading
	diskMax  = 1 << 30
	diskMin  = 64 << 20
	block    = 4 << 20
)

// measureDisk writes random data to a file, reads it back and tells both speeds in bytes per second. The file loses its
// name as soon as it is open. So nothing stays behind, whatever happens: the system frees the space when we let go.
func measureDisk(ctx context.Context, dir string, most int64) (write, read int64, err error) {
	f, err := os.CreateTemp(filepath.Join(dir, "uploads"), "tempo-")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return 0, 0, err
	}
	seed := store.NewID() + "tempo.."
	data := make([]byte, block)
	rand.NewChaCha8([32]byte([]byte(seed[:32]))).Read(data)
	size, count := int64(0), uint64(0)
	began := time.Now()
	// The data counts once it is on the disk. Syncing in between keeps a slow disk from collecting work for a minute.
	for batch := int64(2 * block); size < most && time.Since(began) < diskTime; {
		at := time.Now()
		for end := min(most, size+batch); size < end; size += block {
			if ctx.Err() != nil {
				return 0, 0, ctx.Err()
			}
			// No two pages are alike, so a clever disk cannot save itself the work.
			for i := 0; i < block; i += 4096 {
				count++
				binary.LittleEndian.PutUint64(data[i:], count)
			}
			if _, err := f.Write(data); err != nil {
				return 0, 0, err
			}
		}
		if err := f.Sync(); err != nil {
			return 0, 0, err
		}
		if time.Since(at) < 200*time.Millisecond {
			batch = min(64<<20, batch*2)
		}
	}
	write = perSecond(size, time.Since(began))
	dropCache(f)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	got := int64(0)
	for began = time.Now(); time.Since(began) < diskTime; {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		n, err := f.Read(data)
		got += int64(n)
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, err
		}
	}
	read = perSecond(got, time.Since(began))
	dropCache(f)
	return write, read, nil
}

func perSecond(n int64, took time.Duration) int64 {
	return int64(float64(n) / max(took, time.Millisecond).Seconds())
}

func (s *Server) measureVolume(w http.ResponseWriter, r *http.Request) error {
	if _, err := read[struct{}](w, r, smallBody); err != nil {
		return err
	}
	v, known := s.volume(r.PathValue("name"))
	if !known {
		return errNotFound
	}
	ctx := r.Context()
	run, err := s.gauge.begin(time.Minute)
	if err != nil {
		return err
	}
	defer s.gauge.end(run)
	up, down, err := s.measureDiskWithin(ctx, v)
	if err != nil {
		return err
	}
	return s.keepSpeed(ctx, w, "volume:"+v.Name, up, down)
}

// measureDiskWithin leaves the reserve alone and what open uploads have been promised.
func (s *Server) measureDiskWithin(ctx context.Context, v config.Volume) (up, down int64, err error) {
	room, err := s.room(ctx, v)
	if err != nil {
		return 0, 0, err
	}
	if room < diskMin {
		return 0, 0, errNoSpace
	}
	return measureDisk(ctx, v.Dir, min(room, diskMax)/block*block)
}

func (s *Server) keepSpeed(ctx context.Context, w http.ResponseWriter, place string, up, down int64) error {
	v, err := s.store.AddSpeed(ctx, place, up, down)
	if err != nil {
		return err
	}
	return ok(w, v)
}

// ─── R2 ─────────────────────────────────────────────────────────────

func (s *Server) measureR2(w http.ResponseWriter, r *http.Request) error {
	if _, err := read[struct{}](w, r, smallBody); err != nil {
		return err
	}
	// Cloudflare waits 100 seconds for an answer.
	const limit = 80 * time.Second
	run, err := s.gauge.begin(limit + 10*time.Second)
	if err != nil {
		return err
	}
	defer s.gauge.end(run)
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + 30*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	up, down, err := s.mirror.Measure(ctx)
	for _, known := range []error{r2.ErrOff, r2.ErrFull, r2.ErrBudget, r2.ErrReads} {
		if errors.Is(err, known) {
			return &apiError{status: 409, Code: "r2_measure", Message: known.Error() + "."}
		}
	}
	if err != nil {
		if r.Context().Err() == nil {
			s.log.Warn("measuring R2", "error", err)
		}
		return &apiError{status: 502, Code: "r2_measure", Message: "R2 did not answer in time or not correctly."}
	}
	return s.keepSpeed(r.Context(), w, "r2", up, down)
}

// ─── The line between the browser and here ──────────────────────────

const (
	lineMax  = 16 << 20         // per request
	lineLife = 45 * time.Second // of the whole measurement
)

func (s *Server) startLine(w http.ResponseWriter, r *http.Request) error {
	if _, err := read[struct{}](w, r, smallBody); err != nil {
		return err
	}
	run, err := s.gauge.begin(lineLife)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"run": run, "max": lineMax})
}

var errRun = &apiError{status: 409, Code: "measuring", Message: "This measurement is already over."}

var randomBlock = sync.OnceValue(func() []byte {
	b := make([]byte, 1<<20)
	rand.NewChaCha8([32]byte{4, 2}).Read(b)
	return b
})

func (s *Server) lineDown(w http.ResponseWriter, r *http.Request) error {
	if !s.gauge.holds(r.PathValue("run")) {
		return errRun
	}
	n, err := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64)
	if err != nil || n < 1 || n > lineMax {
		return bad("16 MB per request at most.")
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(n, 10))
	for data := randomBlock(); n > 0; {
		k, err := w.Write(data[:min(n, int64(len(data)))])
		if n -= int64(k); err != nil {
			return nil // the browser has seen enough
		}
	}
	return nil
}

func (s *Server) lineUp(w http.ResponseWriter, r *http.Request) error {
	if !s.gauge.holds(r.PathValue("run")) {
		return errRun
	}
	if r.ContentLength > lineMax {
		return &apiError{status: 413, Code: "bad_request", Message: "16 MB per request at most."}
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(lineLife))
	n, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, lineMax))
	if err != nil {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		return bad("The data did not arrive completely.")
	}
	bodyDone(w, r)
	return ok(w, map[string]int64{"bytes": n})
}

// endLine keeps what the browser has measured. Zeros mean that it gave up.
func (s *Server) endLine(w http.ResponseWriter, r *http.Request) error {
	in, err := read[struct{ Up, Down int64 }](w, r, smallBody)
	if err != nil {
		return err
	}
	run := r.PathValue("run")
	if !s.gauge.holds(run) {
		return errRun
	}
	s.gauge.end(run)
	if in.Up == 0 && in.Down == 0 {
		return done(w)
	}
	const most = 1 << 40
	if in.Up <= 0 || in.Down <= 0 || in.Up > most || in.Down > most {
		return bad("This is not a speed.")
	}
	return s.keepSpeed(r.Context(), w, "line", in.Up, in.Down)
}
