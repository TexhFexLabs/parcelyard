package main

import (
	"cmp"
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/update"
)

// The program in the image is only the first one. If a newer version has been fetched into the data folder, it takes over
// right at the start, for every command, so all of them know the same database. See internal/update/run.go.

const imagePath = "PARCELYARD_IMAGE_PATH"

var withData = []string{"serve", "setup", "connect", "devices", "open-home", "export", "import", "backup", "downgrade", "reset", "uninstall", "version"}

// dataDir is the same as in internal/config, which is not read yet.
func dataDir() string { return cmp.Or(strings.TrimSpace(os.Getenv("PARCELYARD_DATA")), "data") }

func handOver() {
	dir, cmd := dataDir(), ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	// Only what works with the data. The health check runs every half minute and only asks over http.
	if dir == "" || os.Getenv(update.ImageEnv) != "" || !slices.Contains(withData, cmd) {
		return
	}
	path, newer, failed := update.Pick(dir, version, cmd == "serve")
	if failed {
		os.Setenv(update.BackEnv, "1")
	}
	if path == "" {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	os.Setenv(update.ImageEnv, version)
	os.Setenv(imagePath, self)
	err = replace(path)
	// Only if that did not work, for example because the folder does not allow programs to run.
	os.Unsetenv(update.ImageEnv)
	os.Unsetenv(imagePath)
	slog.Warn("the newer version cannot be started, going on with the one of the image", "version", newer, "error", err)
}

// startOver is called before every start inside. If a newer version than the running one is there, the program of the image
// begins again and hands over to it.
func startOver() {
	if path, _, _ := update.Pick(dataDir(), version, false); path == "" {
		return
	}
	self := os.Getenv(imagePath)
	if self == "" {
		var err error
		if self, err = os.Executable(); err != nil {
			return
		}
	}
	os.Unsetenv(update.ImageEnv)
	os.Unsetenv(imagePath)
	if err := replace(self); err != nil {
		slog.Error("starting the newer version", "error", err)
	}
}

// prove notes that this version works, after it has run for a while. If it is stopped properly before that, nobody can say.
func prove(ctx context.Context, dir string, log *slog.Logger) {
	update.Tidy(dir, version)
	select {
	case <-ctx.Done():
		update.Untry(dir, version)
	case <-time.After(20 * time.Second):
		if err := update.Prove(dir, version); err != nil {
			log.Error("noting that this version works", "error", err)
		}
	}
}
