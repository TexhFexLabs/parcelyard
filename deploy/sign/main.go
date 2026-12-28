// sign writes update.json, by which running servers learn about a release. It needs the key for releases, which never
// leaves the computer of the maintainer, and the statement that the main key has signed for it.
//
//	go run ./deploy/sign -version 0.2.0 -dir release/0.2.0 -keys ~/keys -notes notes.json [-image 0.1.0]
//
// The folder with the keys holds release.key (PKCS #8), freigabe.txt and freigabe.sig. The notes are a few short lines for
// each language: {"en": ["..."], "de": ["..."]}.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/update"
)

func main() {
	version, dir := flag.String("version", "", ""), flag.String("dir", "", "")
	keys, notes := flag.String("keys", "", ""), flag.String("notes", "", "")
	image := flag.String("image", "", "oldest image that can run it")
	flag.Parse()
	if err := sign(*version, *dir, *keys, *notes, *image); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func sign(version, dir, keys, notes, image string) error {
	if !update.Known(version) {
		return fmt.Errorf("strange version %q", version)
	}
	r := &update.Release{Version: version, Date: time.Now().UTC().Format(time.DateOnly), Image: image}
	raw, err := os.ReadFile(notes)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &r.Notes); err != nil {
		return err
	}
	for _, arch := range []string{"x86_64", "arm64"} {
		name := "parcelyard-" + version + "-linux-" + arch + ".tar.gz"
		f, err := describe(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		f.Arch, f.Name = arch, name
		r.Files = append(r.Files, *f)
	}
	raw, err = os.ReadFile(filepath.Join(keys, "release.key"))
	if err != nil {
		return err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return errors.New("release.key is not a key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return errors.New("release.key is of the wrong kind")
	}
	statement, err1 := os.ReadFile(filepath.Join(keys, "freigabe.txt"))
	signature, err2 := os.ReadFile(filepath.Join(keys, "freigabe.sig"))
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	out, err := update.Seal(r, key, statement, signature)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, "update.json")
	fmt.Println(target)
	return os.WriteFile(target, append(out, '\n'), 0o644)
}

func describe(archive string) (*update.File, error) {
	in, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	whole := sha256.New()
	size, err := io.Copy(whole, in)
	if err != nil {
		return nil, err
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(in)
	if err != nil {
		return nil, err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err != nil {
			return nil, fmt.Errorf("no program inside: %w", err)
		}
		if h.Typeflag != tar.TypeReg || path.Base(h.Name) != "parcelyard" {
			continue
		}
		program := sha256.New()
		if _, err := io.Copy(program, t); err != nil {
			return nil, err
		}
		return &update.File{Size: size, SHA256: hex.EncodeToString(whole.Sum(nil)), Program: hex.EncodeToString(program.Sum(nil))}, nil
	}
}
