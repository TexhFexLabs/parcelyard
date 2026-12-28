package server

import (
	"path"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// cleanName turns input into a plain display name. Names never become paths on our disk, but they do become
// file names on the visitor's, so separators, control characters and tricks with the writing direction are out.
func cleanName(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x061C, r == 0x200E, r == 0x200F, r == 0xFEFF:
			return -1
		case unicode.IsControl(r):
			return ' '
		case r == '/', r == '\\':
			return '-'
		}
		return r
	}, norm.NFC.String(strings.ToValidUTF8(s, "")))
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." || len(s) > 240 {
		return "", errName
	}
	return s, nil
}

var platforms = map[string]bool{"": true, "mac": true, "windows": true, "linux": true, "android": true, "ios": true}

// guessPlatform reads the operating system off the file name.
func guessPlatform(name string) string {
	n := strings.ToLower(name)
	switch path.Ext(n) {
	case ".dmg", ".pkg":
		return "mac"
	case ".exe", ".msi", ".msix", ".appx":
		return "windows"
	case ".appimage", ".deb", ".rpm", ".flatpak", ".snap":
		return "linux"
	case ".apk", ".aab":
		return "android"
	case ".ipa":
		return "ios"
	}
	for _, word := range strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch word {
		case "mac", "macos", "osx", "darwin":
			return "mac"
		case "win", "windows", "win32", "win64":
			return "windows"
		case "linux":
			return "linux"
		case "android":
			return "android"
		}
	}
	return ""
}

// previews lists the only types that are ever shown inside the browser. HTML and SVG are shown as plain text.
var previews = map[string][2]string{
	".jpg": {"image", "image/jpeg"}, ".jpeg": {"image", "image/jpeg"}, ".png": {"image", "image/png"}, ".gif": {"image", "image/gif"},
	".webp": {"image", "image/webp"}, ".avif": {"image", "image/avif"},
	".mp4": {"video", "video/mp4"}, ".m4v": {"video", "video/mp4"}, ".mov": {"video", "video/mp4"}, ".webm": {"video", "video/webm"},
	".mp3": {"audio", "audio/mpeg"}, ".m4a": {"audio", "audio/mp4"}, ".aac": {"audio", "audio/aac"}, ".ogg": {"audio", "audio/ogg"},
	".opus": {"audio", "audio/ogg"}, ".wav": {"audio", "audio/wav"}, ".flac": {"audio", "audio/flac"},
	".pdf": {"pdf", "application/pdf"},
}

func init() {
	for _, ext := range strings.Fields(`txt md markdown log csv tsv json yaml yml toml ini cfg conf xml html htm svg css scss js mjs ts tsx jsx
		go rs py rb php java kt swift c h cpp hpp cc cs sh bash zsh ps1 bat sql diff patch srt vtt tex gradle properties env`) {
		previews["."+ext] = [2]string{"text", "text/plain; charset=utf-8"}
	}
}

func previewKind(name string) string { return previews[strings.ToLower(path.Ext(name))][0] }
