package update

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Next to the data there is a folder app/ with one folder for each version that was fetched: the program and the signed
// bundle it came with. Whenever the program of the image starts, it hands over to the newest one there. So nothing outside
// of the container is needed for an update, no access to Docker and no second program.
//
// A new version is on trial until it has run for a while. If it does not get that far twice, it is put aside and the one
// before runs again.

const (
	folder  = "app"
	program = "parcelyard"
	bundle  = "update.json"
	trial   = "trial"  // how often it has been started without having proven itself
	bad     = "failed" // it never did
	proven  = "proven"

	// ImageEnv tells the newer program which version the image has, and that it does not have to look itself.
	ImageEnv = "PARCELYARD_IMAGE_VERSION"
	// BackEnv says that a newer version has been here and did not work, so its marks in the database have to go.
	BackEnv = "PARCELYARD_AFTER_FAILED"
)

func at(dir string, parts ...string) string {
	return filepath.Join(append([]string{dir, folder}, parts...)...)
}

// versions are all that are there, the newest first.
func versions(dir string) []string {
	list, _ := os.ReadDir(at(dir))
	var out []string
	for _, e := range list {
		if e.IsDir() && Known(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if Newer(a, b) {
			return -1
		}
		return 1
	})
	return out
}

func has(dir, version, mark string) bool {
	_, err := os.Stat(at(dir, version, mark))
	return err == nil
}

// check makes sure that the program is the one that was signed, every time before it runs. Whoever can write into the data
// folder should not be able to change the program that way.
func check(dir, version string, root []byte) error {
	raw, err := os.ReadFile(at(dir, version, bundle))
	if err != nil {
		return err
	}
	// The time does not count here: what was good when it was installed stays good.
	r, err := open(raw, root, time.Time{})
	if err != nil {
		return err
	}
	if r.Version != version {
		return ErrSignature
	}
	return sameProgram(at(dir, version, program), r)
}

// Pick names the program to run instead of this one, if there is a better one. failed is a version that was put aside just
// now or before.
func Pick(dir, own string) (path, version string, failed bool) { return pick(dir, own, rootPub) }

func pick(dir, own string, root []byte) (path, version string, failed bool) {
	if !Known(own) {
		return "", "", false
	}
	for _, v := range versions(dir) {
		if !Newer(v, own) {
			break
		}
		if has(dir, v, bad) {
			failed = true
			continue
		}
		if !has(dir, v, proven) {
			raw, _ := os.ReadFile(at(dir, v, trial))
			n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
			if n >= 2 {
				os.WriteFile(at(dir, v, bad), nil, 0o600)
				failed = true
				continue
			}
		}
		if check(dir, v, root) != nil {
			continue
		}
		return at(dir, v, program), v, failed
	}
	return "", "", failed
}

// Try counts a start of a version that has not proven itself.
func Try(dir, version string) {
	if has(dir, version, proven) {
		return
	}
	raw, _ := os.ReadFile(at(dir, version, trial))
	n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	os.WriteFile(at(dir, version, trial), []byte(strconv.Itoa(n+1)), 0o600)
}

// Untry takes a start back that was ended on purpose before the version could prove itself.
func Untry(dir, version string) {
	if has(dir, version, program) && !has(dir, version, proven) {
		os.Remove(at(dir, version, trial))
	}
}

// Prove is called when a version has run for a while. Everything older can go now, except for the one before.
func Prove(dir, own string) error {
	if !has(dir, own, program) {
		return nil
	}
	if err := os.WriteFile(at(dir, own, proven), nil, 0o600); err != nil {
		return err
	}
	kept := 0
	for _, v := range versions(dir) {
		if v == own || Newer(v, own) {
			continue
		}
		if kept++; kept > 1 {
			if err := os.RemoveAll(at(dir, v)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Tidy removes what the image itself has overtaken, and what broke off while it was fetched.
func Tidy(dir, own string) {
	list, _ := os.ReadDir(at(dir))
	for _, e := range list {
		if !Known(e.Name()) || Known(own) && !Newer(e.Name(), own) && os.Getenv(ImageEnv) == "" {
			os.RemoveAll(at(dir, e.Name()))
		}
	}
}

// Failed is a version that was fetched and did not start.
func Failed(dir, version string) bool { return has(dir, version, bad) }

// Installed says whether the version is there and only waits for a new start.
func Installed(dir, version string) bool {
	return has(dir, version, program) && !has(dir, version, bad)
}

func arch() string {
	if runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return runtime.GOARCH
}
