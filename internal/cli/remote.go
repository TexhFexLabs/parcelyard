package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
)

type remoteFolder struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items int    `json:"items"`
}

type listing struct {
	Folders []remoteFolder `json:"folders"`
	Files   []remoteFile   `json:"files"`
}

func (c *client) browse(ctx context.Context, folder string) (*listing, error) {
	var l listing
	return &l, c.call(ctx, http.MethodGet, "/browse?folder="+url.QueryEscape(folder), nil, &l)
}

var idForm = regexp.MustCompile(`^[a-z2-7]{26}$`)

// find walks down a path of names. It returns the folder or the file at its end. An id of a file does as well.
func (c *client) find(ctx context.Context, where string) (folder *remoteFolder, file *remoteFile, err error) {
	if idForm.MatchString(where) {
		var f remoteFile
		var no *failure
		if err := c.call(ctx, http.MethodGet, "/files/"+where, nil, &f); err == nil {
			return nil, &f, nil
		} else if !errors.As(err, &no) || no.Status != 404 {
			return nil, nil, err
		}
	}
	folder = &remoteFolder{}
	names := SplitPath(norm.NFC.String(where))
walk:
	for i, name := range names {
		l, err := c.browse(ctx, folder.ID)
		if err != nil {
			return nil, nil, err
		}
		if i == len(names)-1 && !strings.HasSuffix(where, "/") {
			for _, f := range l.Files {
				if f.Name == name {
					return nil, &f, nil
				}
			}
		}
		for _, d := range l.Folders {
			if d.Name == name {
				folder = &d
				continue walk
			}
		}
		return nil, nil, fmt.Errorf("there is no %q in Parcelyard. To see what is there: parcelyard list", where)
	}
	return folder, nil, nil
}

// ─── parcelyard list ────────────────────────────────────────────────────

const ListHelp = `parcelyard list [<folder>] [--json]

Shows what is in a folder of Parcelyard. Without one, the top level.
Needs an API key with full rights.
`

func List(ctx context.Context, args []string, stdout io.Writer) error {
	words, opts, err := Parse(args, "", "json help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, ListHelp)
		return nil
	}
	if len(words) > 1 {
		return errors.New("Only one folder at a time.\n\n" + ListHelp)
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	c := newClient(login)
	folder, file, err := c.find(ctx, strings.Join(words, ""))
	if err != nil {
		return err
	}
	l := &listing{Folders: []remoteFolder{}}
	if file != nil {
		l.Files = []remoteFile{*file}
	} else if l, err = c.browse(ctx, folder.ID); err != nil {
		return err
	}
	if opts["json"] != "" {
		return json.NewEncoder(stdout).Encode(l)
	}
	for _, d := range l.Folders {
		fmt.Fprintf(stdout, "%9s  %-10s  %s/\n", "", "", Plain(d.Name))
	}
	for _, f := range l.Files {
		fmt.Fprintf(stdout, "%9s  %s  %s\n", BytesText(f.Size), time.Unix(f.CreatedAt, 0).Format(time.DateOnly), Plain(f.Name))
	}
	return nil
}

// Plain keeps names from moving the cursor or colouring the terminal.
func Plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 {
			return '?'
		}
		return r
	}, s)
}

// ─── parcelyard download ────────────────────────────────────────────────────

const LoadHelp = `parcelyard download <file|folder> [--to <path>]

Downloads a file or a whole folder from Parcelyard and checks every file with SHA-256.
If it breaks off, run the same command again: it carries on from there.
Needs an API key with full rights.

  --to <path>        Folder on this computer, otherwise the current one
  --replace          Overwrite existing files that have different content
  --json             Print the result as JSON, without progress
`

type wanted struct {
	remoteFile
	to string
}

func Load(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	words, opts, err := Parse(args, "to", "replace json help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, LoadHelp)
		return nil
	}
	if len(words) != 1 {
		return errors.New("Something is missing.\n\n" + LoadHelp)
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	if opts["json"] != "" {
		stderr = io.Discard
	}
	c := newClient(login)
	folder, file, err := c.find(ctx, words[0])
	if err != nil {
		return err
	}
	dir := opts["to"]
	if dir == "" {
		dir = "."
	}
	var files []wanted
	if file != nil {
		to, err := inside(dir, file.Name)
		if err != nil {
			return err
		}
		files = append(files, wanted{*file, to})
	} else {
		if folder.ID == "" {
			folder.Name = "Parcelyard"
		}
		if files, err = c.collect(ctx, *folder, dir, 0); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	total := int64(0)
	for _, f := range files {
		total += f.Size
	}
	note := newOverall(stderr, "Download", len(files), total)
	type loaded struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	out := struct {
		Files  []loaded     `json:"files"`
		Failed []failedFile `json:"failed"`
	}{[]loaded{}, []failedFile{}}
	for _, f := range files {
		if err := c.fetch(ctx, f, opts["replace"] != "", note.file(f.Size)); err != nil {
			if ctx.Err() != nil {
				return errors.New("stopped. The same command carries on from there")
			}
			out.Failed = append(out.Failed, failedFile{f.to, err.Error()})
			note.say(f.to + ": " + err.Error())
			continue
		}
		out.Files = append(out.Files, loaded{f.to, f.Size, f.SHA256})
	}
	note.end()
	if opts["json"] != "" {
		if err := json.NewEncoder(stdout).Encode(out); err != nil {
			return err
		}
	} else if file == nil {
		fmt.Fprintln(stdout, filepath.Join(dir, folder.Name))
	} else if len(out.Files) == 1 {
		fmt.Fprintln(stdout, out.Files[0].Path)
	}
	if n := len(out.Failed); n > 0 {
		return fmt.Errorf("%d of %d files are missing", n, len(files))
	}
	return nil
}

// inside puts a name from the server below a folder of ours. The server cleans names, but this is our disk.
func inside(dir, name string) (string, error) {
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\\x00") {
		return "", fmt.Errorf("the name %q is not possible here", name)
	}
	return filepath.Join(dir, name), nil
}

func (c *client) collect(ctx context.Context, folder remoteFolder, dir string, depth int) ([]wanted, error) {
	if depth > 100 {
		return nil, errors.New("the folders are nested too deeply")
	}
	to, err := inside(dir, folder.Name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(to, 0o777); err != nil {
		return nil, err
	}
	l, err := c.browse(ctx, folder.ID)
	if err != nil {
		return nil, err
	}
	var files []wanted
	for _, f := range l.Files {
		at, err := inside(to, f.Name)
		if err != nil {
			return nil, err
		}
		files = append(files, wanted{f, at})
	}
	for _, d := range l.Folders {
		below, err := c.collect(ctx, d, to, depth+1)
		if err != nil {
			return nil, err
		}
		files = append(files, below...)
	}
	return files, nil
}

func hashOf(ctx context.Context, path string, note reporter) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	sum, _, err := hashFile(ctx, f, info.Size(), max(1, info.Size()), note)
	return sum, err
}

// fetch loads one file. The bytes collect in a hidden file next to the target, which gets its name when the checksum fits.
func (c *client) fetch(ctx context.Context, f wanted, replace bool, note reporter) error {
	note.start("Checksum", f.Name, f.Size, 0)
	if info, err := os.Lstat(f.to); err == nil {
		if info.Mode().IsRegular() && info.Size() == f.Size {
			if sum, err := hashOf(ctx, f.to, note); err != nil {
				return err
			} else if sum == f.SHA256 {
				note.finish(f.Name + " is already there")
				return nil
			}
		}
		if !replace || info.IsDir() {
			return errors.New("something else with this name is already here. --replace overwrites it")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	part := filepath.Join(filepath.Dir(f.to), ".parcelyard-"+f.SHA256[:min(16, len(f.SHA256))]+".part")
	for round := 0; ; round++ {
		modified, err := c.loadPart(ctx, f, part, note)
		if err != nil {
			return err
		}
		note.start("Checksum", f.Name, f.Size, 0)
		sum, err := hashOf(ctx, part, note)
		if err != nil {
			return err
		}
		if sum == f.SHA256 {
			if modified > 0 {
				at := time.UnixMilli(modified)
				os.Chtimes(part, at, at) // a date is not worth failing for
			}
			if err := os.Rename(part, f.to); err != nil {
				return err
			}
			note.finish(f.Name + " is downloaded and checked")
			return nil
		}
		if err := os.Remove(part); err != nil {
			return err
		}
		if round == 1 {
			return errors.New("the checksum does not match the second time either")
		}
	}
}

// quiet is how long a download may stand still before it starts over from where it is.
const quiet = time.Minute

func (c *client) loadPart(ctx context.Context, f wanted, part string, note reporter) (modified int64, err error) {
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	info, err := out.Stat()
	if err != nil {
		return 0, err
	}
	at := info.Size()
	if at > f.Size {
		at = 0
	}
	note.start("Download", f.Name, f.Size, at)
	if err := out.Truncate(at); err != nil {
		return 0, err
	}
	for fails := 0; at < f.Size || f.Size == 0; {
		n, date, err := c.loadRest(ctx, f, out, &at, note)
		if err == nil {
			return date, nil
		}
		if modified = date; ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if fails++; n > 0 {
			fails = 0 // as long as it goes forward it never gives up
		}
		if final(err) || fails > 12 {
			return 0, err
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(min(30*time.Second, 500*time.Millisecond<<fails)):
		}
	}
	return modified, nil
}

// loadRest asks for everything from at on. It moves at forward by what has been written, n bytes.
func (c *client) loadRest(ctx context.Context, f wanted, out *os.File, at *int64, note reporter) (n, modified int64, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	still := time.AfterFunc(quiet, cancel)
	defer still.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.login.Server+"/api/admin/files/"+url.PathEscape(f.ID)+"/download", nil)
	if err != nil {
		return 0, 0, err
	}
	c.sign(req)
	req.Header.Set("Accept-Encoding", "identity")
	if *at > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", *at))
		req.Header.Set("If-Range", `"`+f.SHA256+`"`)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return 0, 0, c.refusal(res, raw)
	}
	modified, _ = strconv.ParseInt(res.Header.Get("X-Modified"), 10, 64)
	if *at > 0 && !strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", *at)) {
		if res.StatusCode == http.StatusPartialContent {
			return 0, 0, errors.New("the server sends a different part than asked for")
		}
		// The whole file came instead of the rest.
		if err := out.Truncate(0); err != nil {
			return 0, 0, err
		}
		note.add(-*at)
		*at = 0
	}
	n, err = io.Copy(io.NewOffsetWriter(out, *at), io.TeeReader(io.LimitReader(res.Body, f.Size-*at), writerFunc(func(p []byte) (int, error) {
		still.Reset(quiet)
		note.add(int64(len(p)))
		return len(p), nil
	})))
	if *at += n; err == nil && *at < f.Size {
		err = io.ErrUnexpectedEOF
	}
	return n, modified, err
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// ─── parcelyard link ─────────────────────────────────────────────────────

const LinkHelp = `parcelyard link <file> [more files] [--days 7]

Shares files that are already in Parcelyard and prints only the link. Whoever has it can download them.
Needs an API key with full rights.

  --days <n>         How long the link is valid, otherwise 7 days. 0: without an end
  --max <n>          How many downloads are possible
  --password         Create a password. It is shown only this once, next to the link
  --name <text>      Title of the page, otherwise the file name
  --json             Print the result as JSON
`

func Link(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	words, opts, err := Parse(args, "days max name", "password json help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, LinkHelp)
		return nil
	}
	if len(words) == 0 {
		return errors.New("Something is missing.\n\n" + LinkHelp)
	}
	number := func(name string, fallback, low, high int64) (int64, error) {
		if opts[name] == "" {
			return fallback, nil
		}
		n, err := strconv.ParseInt(opts[name], 10, 64)
		if err != nil || n < low || n > high {
			return 0, fmt.Errorf("--%s expects a whole number from %d to %d", name, low, high)
		}
		return n, nil
	}
	days, err := number("days", 7, 0, 3650)
	if err != nil {
		return err
	}
	most, err := number("max", 0, 1, 1e6)
	if err != nil {
		return err
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	c := newClient(login)
	files := []map[string]string{}
	name := opts["name"]
	for _, w := range words {
		folder, file, err := c.find(ctx, w)
		if err != nil {
			return err
		}
		if folder != nil {
			return fmt.Errorf("%q is a folder. This command can only share files", w)
		}
		if name == "" {
			name = file.Name
		}
		files = append(files, map[string]string{"fileId": file.ID})
	}
	in := map[string]any{"version": map[string]any{"label": "", "files": files}}
	var expires int64
	if days > 0 {
		expires = time.Now().AddDate(0, 0, int(days)).Unix()
		in["expiresAt"] = expires
	}
	if most > 0 {
		in["maxDownloads"] = most
	}
	password := ""
	if opts["password"] != "" {
		password = auth.MakePassword()
		in["password"] = password
	}
	var sh struct{ ID, Name, URL string }
	for n := 1; ; n++ {
		if in["name"] = name; n > 1 {
			in["name"] = fmt.Sprintf("%s (%d)", name, n)
		}
		err := c.once(ctx, http.MethodPost, "/shares", in, &sh)
		var no *failure
		if errors.As(err, &no) && no.Code == "exists" && n < 100 {
			continue // another share has this name
		}
		if err != nil {
			return err
		}
		break
	}
	if opts["json"] != "" {
		out := map[string]any{"url": sh.URL, "share": sh.Name}
		if expires > 0 {
			out["until"] = time.Unix(expires, 0).Format(time.RFC3339)
		}
		if password != "" {
			out["password"] = password
		}
		return json.NewEncoder(stdout).Encode(out)
	}
	if expires > 0 {
		fmt.Fprintln(stderr, "Valid until "+time.Unix(expires, 0).Format("2006-01-02 15:04"))
	}
	if password != "" {
		fmt.Fprintln(stderr, "Password, shown only now, do not put it into the same message: "+password)
	}
	fmt.Fprintln(stdout, sh.URL)
	return nil
}
