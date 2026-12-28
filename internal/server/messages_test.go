package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The web interface shows messages of the server in German through its own list. None may be missing there.
func TestMessagesAreTranslated(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/app/core/server-messages.ts")
	if err != nil {
		t.Fatal(err)
	}
	list := string(raw)
	said := regexp.MustCompile(`(?:bad\(|Message: )"((?:[^"\\]|\\.)*)"`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		code, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range said.FindAllStringSubmatch(string(code), -1) {
			found++
			if start, _, more := strings.Cut(m[1], ": "); more && strings.Contains(list, "'"+start+": ':") {
				continue // goes on with a detail
			}
			if !strings.Contains(list, "'"+strings.ReplaceAll(m[1], "'", `\'`)+"':") {
				t.Errorf("%s: %q has no German translation", name, m[1])
			}
		}
	}
	if found < 50 {
		t.Fatalf("Only %d messages found, the pattern does not fit any more", found)
	}
}
