// Package update brings newer versions into a running installation: it looks whether there is one, checks who has signed it,
// and puts the program next to the data. The image itself stays as it is, see run.go.
package update

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Who may publish: the main key is on a hardware token and only signs a statement that names the key for releases and how
// long it is good. That second key signs every release. Neither GitHub nor whoever gets into an account there has one.

//go:embed root.pub
var rootPub []byte

// Bundle is what a server fetches, all in one piece.
type Bundle struct {
	Payload      []byte `json:"payload"` // the JSON of a Release
	Signature    []byte `json:"signature"`
	Key          []byte `json:"key"` // the statement of the main key
	KeySignature []byte `json:"keySignature"`
}

// Release describes a version.
type Release struct {
	Version string              `json:"version"`
	Date    string              `json:"date"`
	Notes   map[string][]string `json:"notes"` // by language, a few short lines
	Image   string              `json:"image"` // the oldest image that can run it. An older one has to be fetched anew
	Files   []File              `json:"files"`
}

type File struct {
	Arch   string `json:"arch"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Program is the checksum of the program inside. It is looked at before every start.
	Program string `json:"program"`
}

const (
	keyHeader = "parcelyard-release-key-v1"
	purpose   = "parcelyard-update-v1\n" // so a signature for something else is worth nothing here
)

var (
	ErrSignature = errors.New("the signature of the update is not right")
	keyLine      = regexp.MustCompile(`^` + keyHeader + `\ned25519 ([A-Za-z0-9+/=]{44})\nnot-after (\d{4}-\d{2}-\d{2})\n$`)
	fileName     = regexp.MustCompile(`^parcelyard-[a-z0-9.-]+-linux-(x86_64|arm64)\.tar\.gz$`)
)

// Open checks both signatures and only then looks at the content.
func Open(raw []byte, now time.Time) (*Release, error) { return open(raw, rootPub, now) }

func open(raw, root []byte, now time.Time) (*Release, error) {
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	block, _ := pem.Decode(root)
	if block == nil {
		return nil, errors.New("no main key in this program")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	main, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("the main key is of the wrong kind")
	}
	if sum := sha256.Sum256(b.Key); !ecdsa.VerifyASN1(main, sum[:], b.KeySignature) {
		return nil, ErrSignature
	}
	m := keyLine.FindSubmatch(b.Key)
	if m == nil {
		return nil, ErrSignature
	}
	key, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, ErrSignature
	}
	until, err := time.Parse(time.DateOnly, string(m[2]))
	if err != nil || now.After(until.AddDate(0, 0, 1)) {
		return nil, fmt.Errorf("%w: the key for releases has expired", ErrSignature)
	}
	if !ed25519.Verify(key, append([]byte(purpose), b.Payload...), b.Signature) {
		return nil, ErrSignature
	}
	r := &Release{}
	if err := json.Unmarshal(b.Payload, r); err != nil {
		return nil, err
	}
	if _, ok := parse(r.Version); !ok {
		return nil, fmt.Errorf("strange version %q", r.Version)
	}
	for _, f := range r.Files {
		if !fileName.MatchString(f.Name) || f.Size <= 0 || f.Size > maxArchive || len(f.SHA256) != 64 || len(f.Program) != 64 {
			return nil, fmt.Errorf("strange file %q", f.Name)
		}
	}
	return r, nil
}

// Seal is the other side, for deploy/sign.
func Seal(r *Release, key ed25519.PrivateKey, statement, statementSignature []byte) ([]byte, error) {
	return seal(r, key, statement, statementSignature, rootPub)
}

func seal(r *Release, key ed25519.PrivateKey, statement, statementSignature, root []byte) ([]byte, error) {
	payload, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(Bundle{payload, ed25519.Sign(key, append([]byte(purpose), payload...)), statement, statementSignature}, "", " ")
	if err != nil {
		return nil, err
	}
	_, err = open(raw, root, time.Now()) // never publish what nobody would accept
	return raw, err
}

// ─── Versions ───────────────────────────────────────────────────────

var versionForm = regexp.MustCompile(`^(\d{1,5})\.(\d{1,5})\.(\d{1,5})(?:-([a-z]+)\.(\d{1,5}))?$`)

// parse knows 1.2.3 and 1.2.3-beta.4. The second kind comes before the first.
func parse(v string) (out [5]string, ok bool) {
	m := versionForm.FindStringSubmatch(v)
	if m == nil {
		return out, false
	}
	copy(out[:], m[1:])
	return out, true
}

// Newer says whether a comes after b. What cannot be read is never newer, and nothing is newer than it.
func Newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	for i := range 3 {
		if num(x[i]) != num(y[i]) {
			return num(x[i]) > num(y[i])
		}
	}
	switch {
	case x[3] == y[3]:
		return num(x[4]) > num(y[4])
	case x[3] == "" || y[3] == "":
		return x[3] == ""
	}
	return strings.Compare(x[3], y[3]) > 0
}

// Known says whether this is a released version. One that somebody has built themselves is called dev.
func Known(v string) bool { _, ok := parse(v); return ok }
