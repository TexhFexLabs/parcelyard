// Package tui asks questions in a terminal: with the arrow keys, typed or hidden, and shows what is going on.
package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
	"rsc.io/qr"
)

// ErrCancelled: the person pressed Ctrl-C or Escape.
var ErrCancelled = errors.New("cancelled, nothing more was changed")

// ErrLater from a task: nothing is wrong, it only takes longer.
var ErrLater = errors.New("later")

type UI struct {
	in     io.Reader
	fd     int
	out    io.Writer
	width  func() int
	raw    func() (restore func(), err error)
	colour bool
	utf8   bool
	left   []byte // read already but not used yet
}

// New returns nil if there is nobody to ask: input or output is not a terminal.
func New() *UI {
	fd, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(out) || os.Getenv("TERM") == "dumb" {
		return nil
	}
	lang := strings.ToLower(os.Getenv("LC_ALL") + os.Getenv("LC_CTYPE") + os.Getenv("LANG"))
	return &UI{
		in: os.Stdin, fd: fd, out: os.Stdout, colour: os.Getenv("NO_COLOR") == "", utf8: strings.Contains(lang, "utf"),
		width: func() int {
			if w, _, err := term.GetSize(out); err == nil && w > 0 {
				return w
			}
			return 80
		},
		raw: func() (func(), error) {
			old, err := term.MakeRaw(fd)
			if err != nil {
				return nil, err
			}
			return func() { term.Restore(fd, old) }, nil
		},
	}
}

// ─── Looks ──────────────────────────────────────────────────────────

const (
	bold  = "1"
	dim   = "2"
	red   = "31"
	green = "32"
	ember = "38;5;209"
)

func (u *UI) paint(code, s string) string {
	if !u.colour || s == "" {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func (u *UI) sign(fine, plain string) string {
	if u.utf8 {
		return fine
	}
	return plain
}

func (u *UI) print(s string) { io.WriteString(u.out, strings.ReplaceAll(s, "\n", "\r\n")) }

// Title starts a new part.
func (u *UI) Title(s string) { u.print("\n  " + u.paint(bold, s) + "\n\n") }

// Say prints a paragraph, wrapped to the window.
func (u *UI) Say(s string) { u.print(u.wrap(s, "  ", "") + "\n") }

// Step is one of several things to do. Its second line stands below the first, not below the number.
func (u *UI) Step(n int, s string) {
	u.print(fmt.Sprintf("  %d. ", n) + strings.TrimLeft(u.wrap(s, "     ", ""), " ") + "\n")
}

// Hint is a paragraph that is less important.
func (u *UI) Hint(s string) { u.print(u.wrap(s, "  ", dim) + "\n") }

// Line is something to copy. It is never wrapped by us.
func (u *UI) Line(s string) { u.print("    " + u.paint(bold, s) + "\n") }

func (u *UI) Good(s string) { u.print("  " + u.paint(green, u.sign("✓", "+")) + " " + s + "\n") }

// Item is one line of a list that says nothing about good or bad.
func (u *UI) Item(s string) { u.print("  " + u.paint(ember, u.sign("•", "-")) + " " + s + "\n") }
func (u *UI) Bad(s string) {
	u.print("  " + u.paint(red, u.sign("✗", "x")) + " " + strings.TrimLeft(u.wrap(s, "    ", ""), " ") + "\n")
}
func (u *UI) Gap() { u.print("\n") }

func (u *UI) wrap(s, indent, code string) string {
	limit := max(20, min(u.width(), 92)-len(indent)-1)
	var lines []string
	for _, part := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(part) {
			if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > limit {
				lines = append(lines, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		lines = append(lines, line)
	}
	for i, l := range lines {
		lines[i] = indent + u.paint(code, l)
	}
	return strings.Join(lines, "\n")
}

func (u *UI) answered(question, answer string) {
	u.print("  " + u.paint(green, u.sign("✓", "+")) + " " + u.paint(dim, question) + "  " + answer + "\n")
}

// ─── Keys ───────────────────────────────────────────────────────────

type key int

const (
	other key = iota
	char
	up
	down
	enter
	back
	clearLine
	cancel
)

// key reads one key. It waits as long as it takes.
func (u *UI) key() (key, rune, error) {
	for {
		if k, r, n := parse(u.left); n > 0 {
			u.left = u.left[n:]
			return k, r, nil
		}
		buf := make([]byte, 1024)
		n, err := u.in.Read(buf)
		if n > 0 {
			u.left = append(u.left, buf[:n]...)
			// Escape alone, and not the beginning of an arrow: those arrive in one piece.
			if len(u.left) == 1 && u.left[0] == 27 {
				u.left = nil
				return cancel, 0, nil
			}
			continue
		}
		if err != nil {
			return cancel, 0, err
		}
	}
}

// parse takes the first key from b, and says how many bytes that were. 0: there is more to come.
func parse(b []byte) (key, rune, int) {
	if len(b) == 0 {
		return other, 0, 0
	}
	switch c := b[0]; {
	case c == 3 || c == 4:
		return cancel, 0, 1
	case c == '\r' || c == '\n':
		return enter, 0, 1
	case c == 127 || c == 8:
		return back, 0, 1
	case c == 21:
		return clearLine, 0, 1
	case c == 27:
		if len(b) < 2 {
			return other, 0, 0
		}
		if b[1] != '[' && b[1] != 'O' {
			return cancel, 0, 1
		}
		for i := 2; i < len(b); i++ {
			if b[i] >= '@' && b[i] <= '~' {
				switch b[i] {
				case 'A':
					return up, 0, i + 1
				case 'B':
					return down, 0, i + 1
				}
				return other, 0, i + 1
			}
		}
		return other, 0, 0
	case c < 32:
		return other, 0, 1
	default:
		if !utf8.FullRune(b) {
			return other, 0, 0
		}
		r, n := utf8.DecodeRune(b)
		return char, r, n
	}
}

// ─── Questions ──────────────────────────────────────────────────────

type Option struct {
	Title, Text string
	Off         string // why it cannot be chosen
}

// block redraws the same lines again and again.
type block struct {
	u     *UI
	lines int
}

func (b *block) draw(s string) {
	up := ""
	if b.lines > 0 {
		up = fmt.Sprintf("\033[%dA", b.lines)
	}
	b.lines = strings.Count(s, "\n")
	b.u.print(up + "\r\033[J" + s)
}

// Select lets the person choose with the arrow keys or a number, and returns the index.
func (u *UI) Select(question string, options []Option, at int) (int, error) {
	restore, err := u.raw()
	if err != nil {
		return 0, err
	}
	defer restore()
	u.print("\033[?25l")
	defer u.print("\033[?25h")
	b := block{u: u}
	for at < len(options)-1 && options[at].Off != "" {
		at++
	}
	for {
		s := "  " + u.paint(ember, "?") + " " + u.paint(bold, question) + "\n\n"
		for i, o := range options {
			mark, title := "  ", o.Title
			if i == at {
				mark, title = u.paint(ember, u.sign("❯ ", "> ")), u.paint(bold, o.Title)
			} else if o.Off != "" {
				title = u.paint(dim, o.Title)
			}
			s += "  " + mark + title + "\n"
			if o.Off != "" {
				s += u.wrap(o.Off, "      ", dim) + "\n"
			} else if o.Text != "" && i == at {
				s += u.wrap(o.Text, "      ", dim) + "\n"
			}
		}
		b.draw(s + "\n  " + u.paint(dim, u.sign("↑ ↓ choose   ↵ continue   esc cancel", "up/down: choose   enter: continue   esc: cancel")) + "\n")
		k, r, err := u.key()
		if err != nil {
			return 0, err
		}
		move := 0
		switch {
		case k == cancel:
			b.draw("")
			return 0, ErrCancelled
		case k == enter:
			b.draw("")
			u.answered(question, options[at].Title)
			return at, nil
		case k == up || k == char && r == 'k':
			move = -1
		case k == down || k == char && r == 'j':
			move = 1
		case k == char && r >= '1' && int(r-'1') < len(options) && options[r-'1'].Off == "":
			at = int(r - '1')
		}
		for n := 0; move != 0 && n < len(options); n++ {
			at = (at + move + len(options)) % len(options)
			if options[at].Off == "" {
				break
			}
		}
	}
}

// Confirm is a question with yes or no.
func (u *UI) Confirm(question, text string, yes bool) (bool, error) {
	if text != "" {
		u.Hint(text)
		u.Gap()
	}
	at := 1
	if yes {
		at = 0
	}
	i, err := u.Select(question, []Option{{Title: "Yes"}, {Title: "No"}}, at)
	return i == 0, err
}

// Text asks for one line. An empty answer takes the proposal. check says what is wrong with an answer.
func (u *UI) Text(question, proposal string, check func(string) error) (string, error) {
	return u.line(question, proposal, false, check)
}

// Secret does not show what is typed, only that something is.
func (u *UI) Secret(question string, check func(string) error) (string, error) {
	return u.line(question, "", true, check)
}

func (u *UI) line(question, proposal string, hidden bool, check func(string) error) (string, error) {
	restore, err := u.raw()
	if err != nil {
		return "", err
	}
	defer restore()
	b := block{u: u}
	var typed []rune
	problem := ""
	u.print("\033[?25l")
	defer u.print("\033[?25h")
	for {
		shown := string(typed)
		if hidden {
			shown = strings.Repeat(u.sign("•", "*"), len(typed))
		}
		// Only the end of something long, so it stays one line.
		if room := max(10, u.width()-8); utf8.RuneCountInString(shown) > room {
			r := []rune(shown)
			shown = string(r[len(r)-room:])
		}
		s := "  " + u.paint(ember, "?") + " " + u.paint(bold, question) + "\n  " + u.paint(ember, u.sign("❯", ">")) + " " + shown + u.paint("7", " ")
		if len(typed) == 0 && proposal != "" {
			s += " " + u.paint(dim, proposal)
		}
		s += "\n"
		if problem != "" {
			s += "    " + strings.TrimLeft(u.wrap(problem, "    ", red), " ") + "\n"
		}
		b.draw(s)
		k, r, err := u.key()
		if err != nil {
			return "", err
		}
		switch k {
		case cancel:
			b.draw("")
			return "", ErrCancelled
		case back:
			if len(typed) > 0 {
				typed = typed[:len(typed)-1]
			}
		case clearLine:
			typed = nil
		case char:
			typed = append(typed, r)
			problem = ""
		case enter:
			answer := string(typed)
			if !hidden {
				answer = strings.TrimSpace(answer)
			}
			if answer == "" {
				answer = proposal
			}
			if check != nil {
				if err := check(answer); err != nil {
					problem = err.Error()
					if hidden {
						typed = nil
					}
					continue
				}
			}
			b.draw("")
			if hidden {
				u.answered(question, u.sign("••••••••", "********"))
			} else {
				u.answered(question, answer)
			}
			return answer, nil
		}
	}
}

// ─── Work ───────────────────────────────────────────────────────────

// Task shows that something is going on. step changes the words beside the turning sign.
func (u *UI) Task(name string, work func(step func(string)) error) error {
	var mu sync.Mutex
	text, began := "", time.Now()
	b := block{u: u}
	signs := []rune(u.sign("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", `|/-\`))
	n := 0
	show := func() {
		mu.Lock()
		defer mu.Unlock()
		line := "  " + u.paint(ember, string(signs[n%len(signs)])) + " " + name
		if text != "" {
			line += "  " + u.paint(dim, text)
		}
		b.draw(line + "\n")
		n++
	}
	done := make(chan error, 1)
	u.print("\033[?25l")
	defer u.print("\033[?25h")
	go func() {
		done <- work(func(s string) { mu.Lock(); text = s; mu.Unlock() })
	}()
	turn := time.NewTicker(120 * time.Millisecond)
	defer turn.Stop()
	show()
	for {
		select {
		case <-turn.C:
			show()
		case err := <-done:
			b.draw("")
			if errors.Is(err, ErrLater) {
				u.print("  " + u.paint(dim, u.sign("·", ".")+" "+name) + "\n")
				return err
			}
			if err != nil {
				u.Bad(name)
				return err
			}
			took := ""
			if s := int(time.Since(began).Seconds()); s > 0 {
				took = "  " + u.paint(dim, fmt.Sprintf("%d s", s))
			}
			u.Good(name + took)
			return nil
		}
	}
}

// QR shows a link as a code to scan. Two squares in one letter, dark on white whatever the colours of the window are.
func (u *UI) QR(text string) {
	code, err := qr.Encode(text, qr.L)
	if err != nil || !u.colour || !u.utf8 || code.Size+12 > u.width() {
		return
	}
	const edge = 2
	black := func(x, y int) bool { return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y) }
	var s strings.Builder
	for y := -edge; y < code.Size+edge; y += 2 {
		s.WriteString("    \033[38;5;16;48;5;231m")
		for x := -edge; x < code.Size+edge; x++ {
			switch top, low := black(x, y), black(x, y+1); {
			case top && low:
				s.WriteString("█")
			case top:
				s.WriteString("▀")
			case low:
				s.WriteString("▄")
			default:
				s.WriteString(" ")
			}
		}
		s.WriteString("\033[0m\n")
	}
	u.print("\n" + s.String() + "\n")
}

// End tells about an error in the words of a person and hands it on.
func (u *UI) End(err error) error {
	u.Gap()
	if errors.Is(err, ErrCancelled) {
		u.Hint("Stopped. Nothing more was changed.")
	} else {
		s := err.Error()
		u.Bad(strings.ToUpper(s[:1]) + s[1:])
	}
	u.Gap()
	return ErrCancelled
}
