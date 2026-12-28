package r2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Copying tells about the file on its way to R2 right now. The id is empty if there is none.
func (m *Mirror) Copying() (file string, sent, size int64, since time.Time) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.copying, m.sent.Load(), m.size, m.since
}

var (
	ErrOff    = errors.New("R2 is not set up")
	ErrFull   = errors.New("there is no room for the measurement below the ceiling for R2")
	ErrBudget = errBudget
	ErrReads  = errors.New("monthly limit for reads reached")
)

// A small object first. Only if that was quick a larger one follows, because then the first says more about the delay
// than about the speed. So a measurement costs at most two writes and two reads, and all of them are booked.
var measured = []int64{8 << 20, 64 << 20}

const quick = 2 * time.Second

// Measure sends random bytes to R2, reads them back and removes them. The speeds are in bytes per second.
func (m *Mirror) Measure(ctx context.Context) (up, down int64, err error) {
	if m == nil {
		return 0, 0, ErrOff
	}
	for i, size := range measured {
		took := time.Now()
		u, d, err := m.measure(ctx, size)
		if i > 0 && (errors.Is(err, ErrFull) || errors.Is(err, errBudget) || errors.Is(err, ErrReads)) {
			return up, down, nil // the first result stands
		}
		if err != nil {
			return 0, 0, err
		}
		up, down = u, d
		if time.Since(took) > quick {
			break
		}
	}
	return up, down, nil
}

func (m *Mirror) measure(ctx context.Context, size int64) (up, down int64, err error) {
	stored, _, _, err := m.store.R2Usage(ctx)
	if err != nil {
		return 0, 0, err
	}
	if stored+size > m.cfg.MaxBytes {
		return 0, 0, ErrFull
	}
	data := make([]byte, 8<<20)
	rand.NewChaCha8([32]byte([]byte(store.NewID() + "tempo.")[:32])).Read(data)
	if err := m.write(ctx); err != nil {
		return 0, 0, err
	}
	key := prefix + "speed-" + store.NewID()
	// Also when the page was closed meanwhile. If the server dies, the daily sweep takes it away.
	defer func() {
		if e := m.remove(context.WithoutCancel(ctx), key); e != nil {
			err = errors.Join(err, fmt.Errorf("test object not deleted: %w", e))
		}
	}()
	began := time.Now()
	if _, err := m.core.PutObject(ctx, m.cfg.Bucket, key, &repeat{data: data, size: size}, size, "", "", minio.PutObjectOptions{ContentType: "application/octet-stream", DisableContentSha256: true}); err != nil {
		return 0, 0, err
	}
	up = perSecond(size, time.Since(began))
	if err := m.store.R2Spend(ctx, 0, 1, m.cfg.MaxWrites, m.cfg.MaxReads); err != nil {
		if errors.Is(err, store.ErrExhausted) {
			err = ErrReads
		}
		return 0, 0, err
	}
	began = time.Now()
	body, _, _, err := m.core.GetObject(ctx, m.cfg.Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return 0, 0, err
	}
	defer body.Close()
	n, err := io.Copy(io.Discard, body)
	if err != nil {
		return 0, 0, err
	}
	if n != size {
		return 0, 0, errors.New("R2 did not return the whole test object")
	}
	return up, perSecond(size, time.Since(began)), nil
}

func perSecond(n int64, took time.Duration) int64 {
	return int64(float64(n) / max(took, time.Millisecond).Seconds())
}

// repeat reads the same random block again and again, up to size.
type repeat struct {
	data     []byte
	at, size int64
}

func (r *repeat) Read(p []byte) (int, error) {
	if r.at >= r.size {
		return 0, io.EOF
	}
	off := r.at % int64(len(r.data))
	n := copy(p[:min(int64(len(p)), r.size-r.at)], r.data[off:])
	r.at += int64(n)
	return n, nil
}

func (r *repeat) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.at
	case io.SeekEnd:
		offset += r.size
	}
	r.at = offset
	return offset, nil
}
