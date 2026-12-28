package r2

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/TexhFexLabs/parcelyard/internal/config"
)

// ErrLeft means that R2 still has something of ours after everything should be gone.
var ErrLeft = errors.New("R2 still lists files that should be deleted")

// Wipe deletes everything Parcelyard has in the bucket: all below its prefix, unfinished uploads as well, and the given
// keys, which may have another prefix from earlier. At the end it looks again whether really nothing is left. The
// bucket itself and what others have put into it stay. The monthly limits do not count here.
func Wipe(ctx context.Context, cfg config.R2, keys []string, transport http.RoundTripper, step func(gone int)) (gone int, err error) {
	core, err := connect(cfg, transport)
	if err != nil {
		return 0, err
	}
	again := func(try func(context.Context) error) error {
		for n := 0; ; n++ {
			one, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := try(one)
			cancel()
			if err == nil || ctx.Err() != nil || n == 4 {
				return err
			}
			select {
			case <-ctx.Done():
			case <-time.After(wipePause << n):
			}
		}
	}
	remove := func(key string) error {
		if err := again(func(ctx context.Context) error {
			return core.RemoveObject(ctx, cfg.Bucket, key, minio.RemoveObjectOptions{})
		}); err != nil {
			return fmt.Errorf("deleting from R2: %w", err)
		}
		gone++
		step(gone)
		return nil
	}
	for _, key := range keys {
		if !strings.HasPrefix(key, prefix) {
			if err := remove(key); err != nil {
				return gone, err
			}
		}
	}
	list := func() (page minio.ListBucketV2Result, open minio.ListMultipartUploadsResult, err error) {
		err = again(func(ctx context.Context) (err error) {
			if page, err = core.ListObjectsV2(cfg.Bucket, prefix, "", "", "", 1000); err == nil {
				open, err = core.ListMultipartUploads(ctx, cfg.Bucket, prefix, "", "", "", 1000)
			}
			return err
		})
		if err != nil {
			err = fmt.Errorf("listing R2: %w", err)
		}
		return
	}
	// Always the first page again: what is deleted no longer appears in it.
	for last := -1; ; {
		page, open, err := list()
		if err != nil {
			return gone, err
		}
		// Never anything else, whatever the answer says.
		page.Contents = slices.DeleteFunc(page.Contents, func(o minio.ObjectInfo) bool { return !strings.HasPrefix(o.Key, prefix) })
		open.Uploads = slices.DeleteFunc(open.Uploads, func(u minio.ObjectMultipartInfo) bool { return !strings.HasPrefix(u.Key, prefix) })
		if len(page.Contents)+len(open.Uploads) == 0 {
			return gone, nil
		}
		if gone == last {
			return gone, ErrLeft
		}
		last = gone
		for _, o := range page.Contents {
			if err := remove(o.Key); err != nil {
				return gone, err
			}
		}
		for _, u := range open.Uploads {
			if err := again(func(ctx context.Context) error { return core.AbortMultipartUpload(ctx, cfg.Bucket, u.Key, u.UploadID) }); err != nil {
				return gone, fmt.Errorf("deleting from R2: %w", err)
			}
			gone++
			step(gone)
		}
	}
}

var wipePause = 500 * time.Millisecond

// Try finds out whether the access works, by writing, reading and deleting a tiny object.
func Try(ctx context.Context, cfg config.R2, transport http.RoundTripper) error {
	core, err := connect(cfg, transport)
	if err != nil {
		return err
	}
	key := prefix + "try-" + rand.Text()
	if _, err := core.PutObject(ctx, cfg.Bucket, key, strings.NewReader("ok"), 2, "", "", minio.PutObjectOptions{}); err != nil {
		return err
	}
	_, err = core.StatObject(ctx, cfg.Bucket, key, minio.StatObjectOptions{})
	return errors.Join(err, core.RemoveObject(ctx, cfg.Bucket, key, minio.RemoveObjectOptions{}))
}
