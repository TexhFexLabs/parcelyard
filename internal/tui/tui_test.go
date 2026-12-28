package tui

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// typed plays a keyboard: every string arrives in one piece, the way terminals send them.
type typed struct{ parts []string }

func (t *typed) Read(p []byte) (int, error) {
	if len(t.parts) == 0 {
		return 0, io.EOF
	}
	n := copy(p, t.parts[0])
	if t.parts[0] = t.parts[0][n:]; t.parts[0] == "" {
		t.parts = t.parts[1:]
	}
	return n, nil
}

func fake(parts ...string) (*UI, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &UI{in: &typed{parts}, out: out, utf8: true, width: func() int { return 60 }, raw: func() (func(), error) { return func() {}, nil }}, out
}

func TestSelect(t *testing.T) {
	options := []Option{{Title: "one"}, {Title: "two", Off: "not today"}, {Title: "three"}, {Title: "four"}}
	for name, c := range map[string]struct {
		keys []string
		want int
		err  error
	}{
		"first":                     {[]string{"\r"}, 0, nil},
		"down skips what is off":    {[]string{"\x1b[B", "\r"}, 2, nil},
		"up goes round":             {[]string{"\x1b[A", "\r"}, 3, nil},
		"other arrows of terminals": {[]string{"\x1bOB\x1bOB\r"}, 3, nil},
		"number":                    {[]string{"3", "\n"}, 2, nil},
		"number of what is off":     {[]string{"2", "\r"}, 0, nil},
		"letters":                   {[]string{"jjk", "\r"}, 2, nil},
		"escape":                    {[]string{"\x1b"}, 0, ErrCancelled},
		"ctrl c":                    {[]string{"\x1b[B", "\x03"}, 0, ErrCancelled},
		"end of input":              {nil, 0, io.EOF},
	} {
		u, _ := fake(c.keys...)
		if got, err := u.Select("Which?", options, 0); got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %d %v", name, got, err)
		}
	}
}

func TestText(t *testing.T) {
	check := func(s string) error {
		if len(s) < 3 {
			return errors.New("too short")
		}
		return nil
	}
	for name, c := range map[string]struct {
		keys []string
		want string
	}{
		"proposal":          {[]string{"\r"}, "proposal"},
		"typed":             {[]string{"a", "b", "c", "\r"}, "abc"},
		"pasted with break": {[]string{" files.example.org\r"}, "files.example.org"},
		"backspace":         {[]string{"abcü", "\x7f", "\x7f", "d", "\r"}, "abd"},
		"again after error": {[]string{"a\r", "bc\r"}, "abc"},
		"cleared":           {[]string{"abc\x15xyz\r"}, "xyz"},
		"arrows do nothing": {[]string{"ab\x1b[Dc\r"}, "abc"},
	} {
		u, _ := fake(c.keys...)
		if got, err := u.Text("Name", "proposal", check); got != c.want || err != nil {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	u, out := fake("hunter2 secret\r")
	if got, err := u.Secret("Password", nil); got != "hunter2 secret" || err != nil {
		t.Error(got, err)
	}
	if strings.Contains(out.String(), "hunter") {
		t.Error("the password is on the screen")
	}
}

func TestTask(t *testing.T) {
	u, out := fake()
	if err := u.Task("Work", func(step func(string)) error { step("a"); return nil }); err != nil || !strings.Contains(out.String(), "✓ Work") {
		t.Error(err, out)
	}
	if err := u.Task("Work", func(func(string)) error { return io.EOF }); err != io.EOF || !strings.Contains(out.String(), "✗ Work") {
		t.Error(err, out)
	}
}
