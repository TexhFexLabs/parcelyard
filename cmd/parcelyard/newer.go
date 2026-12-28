package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/update"
)

// The program in the image is only the first one. If a newer version has been fetched into the data folder, it takes over
// right at the start, for every command, so all of them know the same database. See internal/update/run.go.

const imagePath = "PARCELYARD_IMAGE_PATH"

func handOver() {
	dir := os.Getenv("PARCELYARD_DATA")
	// The health check runs every half minute and only asks over http.
	if dir == "" || os.Getenv(update.ImageEnv) != "" || len(os.Args) > 1 && os.Args[1] == "health" {
		return
	}
	path, newer, failed := update.Pick(dir, version)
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
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		update.Try(dir, newer)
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
	dir := os.Getenv("PARCELYARD_DATA")
	if dir == "" {
		return
	}
	if path, _, _ := update.Pick(dir, version); path == "" {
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
