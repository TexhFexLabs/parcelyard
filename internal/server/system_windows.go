package server

import (
	"errors"
	"io/fs"
	"os"
)

// Only the command line client runs on Windows, not the server. This keeps it one program.
var errWindows = errors.New("the server does not run on Windows. Use Docker")

func ownerOf(fs.FileInfo) int { return -1 }

func lockFile(*os.File) error { return errWindows }

func freeOn(string) (free, total int64, err error) { return 0, 0, errWindows }
