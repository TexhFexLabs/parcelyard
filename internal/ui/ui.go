// Package ui embeds the built web interface. "make ui" fills the dist folder.
package ui

import (
	"embed"
	"io/fs"
	"regexp"
)

//go:embed all:dist
var dist embed.FS

func Files() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

var hashed = regexp.MustCompile(`-[A-Z0-9]{8}\.(js|css|woff2)$`)

// Hashed reports whether the name changes with the content, so browsers may keep the file for good.
func Hashed(name string) bool { return hashed.MatchString(name) }
