package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Whole trees leave Parcelyard and come in here, on the server itself: parcelyard export and parcelyard import. Both work while the
// server is running. SQLite lets several programs in, every file is entered in one transaction, and the bytes are
// complete on the disk before anybody hears of them.

// TreeReport is what happened. Problems do not stop the rest.
type TreeReport struct {
	Files    int   // copied
	Bytes    int64 // copied
	There    int   // was there already
	Problems []string
	Notes    []string
}

func (r *TreeReport) problem(where string, err error) {
	r.Problems = append(r.Problems, where+": "+reason(err))
}

func (r *TreeReport) note(format string, args ...any) {
	r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
}

func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "no permission"
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, errNoSpace):
		return "not enough space"
	case errors.Is(err, errName):
		return "this name is not possible in Parcelyard"
	}
	return err.Error()
}

// Step tells how far it is.
type Step func(name string, done, all int64)

func worker(cfg *config.Config, st *store.Store) *Server {
	if cfg.MainName == "" {
		cfg.MainName = "server"
	}
	return &Server{cfg: cfg, store: st, log: slog.New(slog.NewTextHandler(os.Stderr, nil))}
}

// sameUser keeps root from leaving files behind that the server cannot read afterwards.
func sameUser(cfg *config.Config) error {
	info, err := os.Stat(cfg.DataDir)
	if err != nil {
		return err
	}
	if owner := ownerOf(info); owner >= 0 && owner != os.Geteuid() {
		return fmt.Errorf("the data of Parcelyard belongs to user %d, but this command runs as %d. Please run it as the same user", owner, os.Geteuid())
	}
	return nil
}

// ─── Export ─────────────────────────────────────────────────────────

// journalName is the file in the target that says what came from us. Only that is ever replaced.
const journalName = ".parcelyard-export.jsonl"

type exported struct {
	Path string `json:"path"`
	SHA  string `json:"sha256"`
	Size int64  `json:"size"`
	Time int64  `json:"time"` // of the exported file, in nanoseconds
}

type exporter struct {
	*Server
	root    *os.Root
	known   map[string]exported
	journal *os.File
	check   bool
	report  *TreeReport
	step    Step
	all     int64
	done    int64
}

// Export writes the folders and files of Parcelyard as a real tree below target. With check every file is read back from the
// target, also those that were there before.
func Export(ctx context.Context, cfg *config.Config, st *store.Store, target string, check bool, step Step) (*TreeReport, error) {
	if err := sameUser(cfg); err != nil {
		return nil, err
	}
	s := worker(cfg, st)
	abs, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, err
	}
	for _, v := range s.volumes() {
		dir, err := filepath.EvalSymlinks(v.Dir)
		if err != nil {
			dir = v.Dir
		}
		if within(dir, abs) || within(abs, dir) {
			return nil, fmt.Errorf("the target must not be inside the Parcelyard folder or around it: %s", dir)
		}
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	e := &exporter{Server: s, root: root, known: map[string]exported{}, check: check, report: &TreeReport{}, step: step}
	if err := e.openJournal(); err != nil {
		return nil, err
	}
	defer e.journal.Close()

	folders, files, err := st.WholeTree(ctx)
	if err != nil {
		return nil, err
	}
	need := int64(0)
	for _, f := range files {
		e.all += f.Size
		need += f.Size
	}
	for _, k := range e.known {
		need -= k.Size
	}
	if free, _, err := freeOn(abs); err != nil {
		return nil, err
	} else if need > free {
		return nil, fmt.Errorf("not enough space at the target: about %d MB are needed, %d MB are free", need/1e6, free/1e6)
	}
	below, in := map[string][]store.Folder{}, map[string][]store.DatedFile{}
	key := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	for _, f := range folders {
		below[key(f.ParentID)] = append(below[key(f.ParentID)], f)
	}
	for _, f := range files {
		in[key(f.FolderID)] = append(in[key(f.FolderID)], f)
	}
	var visit func(id, dir string) error
	visit = func(id, dir string) error {
		e.sweep(dir)
		taken := map[string]bool{}
		if dir == "." {
			taken[journalName] = true
		}
		for _, d := range below[id] {
			taken[d.Name] = true
		}
		for _, f := range in[id] {
			taken[f.Name] = true
		}
		used := map[string]bool{}
		for _, d := range below[id] {
			used[d.Name] = true
			at := path.Join(dir, d.Name)
			if !possible(d.Name) {
				e.report.problem(at, errors.New("this name is not possible on the disk, the folder is missing at the target"))
				continue
			}
			if err := e.folder(at); err != nil {
				e.report.problem(at, err)
				continue
			}
			if err := visit(d.ID, at); err != nil {
				return err
			}
		}
		for _, f := range in[id] {
			if err := ctx.Err(); err != nil {
				return err
			}
			// In Parcelyard a file and a folder may have the same name, on a disk they cannot.
			name := f.Name
			for n := 2; used[name] || dir == "." && name == journalName; n++ {
				ext := path.Ext(f.Name)
				if name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(f.Name, ext), n, ext); taken[name] {
					used[name] = true
				}
			}
			used[name] = true
			at := path.Join(dir, name)
			if name != f.Name {
				e.report.note("%s is called %s at the target, because the name is already taken there", path.Join(dir, f.Name), name)
			}
			if !possible(name) {
				e.report.problem(at, errors.New("this name is not possible on the disk"))
				continue
			}
			err := e.file(ctx, f, at)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, syscall.ENOSPC) {
				return errors.New("the target is full. After making room, the same command carries on")
			}
			if err != nil {
				e.report.problem(at, err)
			}
			e.done += f.Size
			e.tell(at, 0)
		}
		return nil
	}
	return e.report, visit("", ".")
}

func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// possible is a second look at the name. The root would not let anything out either.
func possible(name string) bool {
	return name != "." && len(name) <= 255 && filepath.IsLocal(name) && !strings.ContainsAny(name, "/\x00")
}

func (e *exporter) tell(name string, n int64) {
	if e.step != nil {
		e.step(name, e.done+n, e.all)
	}
}

func (e *exporter) openJournal() error {
	if info, err := e.root.Lstat(journalName); err == nil && !info.Mode().IsRegular() {
		return errors.New(journalName + " at the target is not a file")
	}
	f, err := e.root.OpenFile(journalName, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return errors.New("an export into this target is already running")
	}
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var x exported
		if json.Unmarshal(lines.Bytes(), &x) == nil && x.Path != "" { // the last line may be cut off
			e.known[x.Path] = x
		}
	}
	if err := lines.Err(); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteString("\n"); err != nil { // so a cut off line does not swallow the next
		f.Close()
		return err
	}
	e.journal = f
	return nil
}

var halfName = regexp.MustCompile(`^\.parcelyard-[a-z2-7]{26}\.part$`)

// sweep removes half copies that an earlier run left when it was killed.
func (e *exporter) sweep(dir string) {
	d, err := e.root.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	names, _ := d.Readdirnames(-1)
	for _, name := range names {
		if halfName.MatchString(name) {
			e.root.Remove(path.Join(dir, name))
		}
	}
}

func (e *exporter) folder(at string) error {
	info, err := e.root.Lstat(at)
	if errors.Is(err, fs.ErrNotExist) {
		return e.root.Mkdir(at, 0o755)
	}
	if err == nil && !info.IsDir() {
		return errors.New("something else has this name at the target, the folder is missing")
	}
	return err
}

var errForeign = errors.New("something else has this name at the target. It stays as it is")

func (e *exporter) file(ctx context.Context, f store.DatedFile, at string) error {
	was, ours := e.known[at]
	info, err := e.root.Lstat(at)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return errForeign
	default:
		untouched := ours && was.Size == info.Size() && was.Time == info.ModTime().UnixNano()
		if untouched && was.SHA == f.SHA256 && !e.check {
			e.report.There++
			return nil
		}
		sum := was.SHA
		if !untouched || e.check {
			if sum, err = e.sumOf(ctx, at); err != nil {
				return err
			}
		}
		if sum == f.SHA256 {
			e.report.There++
			return e.remember(f, at)
		}
		if !ours || sum != was.SHA {
			if ours && untouched {
				break // damaged on the disk, nobody has edited it: write it again
			}
			return errForeign
		}
	}
	return e.copy(ctx, f, at)
}

func (e *exporter) copy(ctx context.Context, f store.DatedFile, at string) error {
	in, err := e.openBlob(f.ID)
	if errors.Is(err, fs.ErrNotExist) {
		if _, gone := e.store.File(ctx, f.ID); errors.Is(gone, store.ErrNotFound) {
			e.report.note("%s was deleted or replaced during the export", at)
			return nil
		}
		return errors.New("the file is missing on the disk of Parcelyard")
	}
	if err != nil {
		return err
	}
	defer in.Close()
	part := path.Join(path.Dir(at), ".parcelyard-"+f.ID+".part")
	if err := e.root.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := e.root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer e.root.Remove(part)
	defer out.Close()
	sum, err := copySum(ctx, out, in, func(n int64) { e.tell(at, n) })
	if err != nil {
		return err
	}
	if sum != f.SHA256 {
		return errors.New("the file in Parcelyard is damaged, its checksum does not match. It is missing at the target")
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if e.check {
		dropCache(out)
		if _, err := out.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if sum, err := copySum(ctx, io.Discard, out, nil); err != nil {
			return err
		} else if sum != f.SHA256 {
			return errors.New("the copy at the target does not match")
		}
	}
	when := time.Unix(f.CreatedAt, 0)
	if f.Modified > 0 {
		when = time.UnixMilli(f.Modified)
	}
	if err := e.root.Chtimes(part, when, when); err != nil {
		return err
	}
	// Someone may have put something there meanwhile. A file we may replace was checked before.
	if _, ours := e.known[at]; !ours {
		if _, err := e.root.Lstat(at); !errors.Is(err, fs.ErrNotExist) {
			return errForeign
		}
	}
	if err := e.root.Rename(part, at); err != nil {
		return err
	}
	e.report.Files++
	e.report.Bytes += f.Size
	return e.remember(f, at)
}

func (e *exporter) remember(f store.DatedFile, at string) error {
	info, err := e.root.Lstat(at)
	if err != nil {
		return err
	}
	x := exported{Path: at, SHA: f.SHA256, Size: f.Size, Time: info.ModTime().UnixNano()}
	if e.known[at] == x {
		return nil
	}
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	e.known[at] = x
	_, err = e.journal.Write(append(raw, '\n'))
	return err
}

func (e *exporter) sumOf(ctx context.Context, at string) (string, error) {
	f, err := e.root.Open(at)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if e.check {
		dropCache(f)
	}
	return copySum(ctx, io.Discard, f, func(n int64) { e.tell(at, n) })
}

// copySum copies until the end and returns the checksum of what went through.
func copySum(ctx context.Context, out io.Writer, in io.Reader, step func(int64)) (string, error) {
	sum, buf, n := sha256.New(), make([]byte, 1<<20), int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		k, err := in.Read(buf)
		if k > 0 {
			sum.Write(buf[:k])
			if _, err := out.Write(buf[:k]); err != nil {
				return "", err
			}
			if n += int64(k); step != nil {
				step(n)
			}
		}
		if err == io.EOF {
			return hex.EncodeToString(sum.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// ─── Import ─────────────────────────────────────────────────────────

type importer struct {
	*Server
	root   *os.Root
	volume string
	report *TreeReport
	step   Step
	all    int64
	done   int64
}

// Import copies everything below source into the given folder of Parcelyard. The source is only read. Files that are there
// already with the same content are skipped, so a second run goes on where the first one stopped. account names whose area it
// is, empty for that of the admin. The limit of the account does not hold here, but what comes in counts.
func Import(ctx context.Context, cfg *config.Config, st *store.Store, source, account string, folder []string, volume string, step Step) (*TreeReport, error) {
	if err := sameUser(cfg); err != nil {
		return nil, err
	}
	s := worker(cfg, st)
	home := ""
	if account != "" {
		var err error
		if home, err = st.HomeOf(ctx, account); err != nil {
			return nil, err
		}
	}
	if _, known := s.volume(volume); volume != "" && !known {
		return nil, fmt.Errorf("there is no disk %q", volume)
	}
	for i := range folder {
		name, err := cleanName(folder[i])
		if err != nil {
			return nil, fmt.Errorf("the folder name %q is not possible", folder[i])
		}
		folder[i] = name
	}
	abs, err := filepath.EvalSymlinks(source) // the one that was named may be a link, below it none is followed
	if err == nil {
		abs, err = filepath.Abs(abs)
	}
	if err != nil {
		return nil, err
	}
	for _, v := range s.volumes() {
		if dir, err := filepath.EvalSymlinks(v.Dir); err == nil && (within(dir, abs) || within(abs, dir)) {
			return nil, fmt.Errorf("the source must not be inside the Parcelyard folder or around it: %s", dir)
		}
	}
	// Two at once would enter everything twice.
	lock, err := os.OpenFile(filepath.Join(cfg.DataDir, "import.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return nil, errors.New("an import is already running")
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	m := &importer{Server: s, root: root, volume: volume, report: &TreeReport{}, step: step}

	type entry struct {
		at   string
		info fs.FileInfo
	}
	files := map[string][]entry{}
	dirs := []string{}
	err = fs.WalkDir(root.FS(), ".", func(at string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if at == "." {
				return err
			}
			m.report.problem(at, err)
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, at)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			m.report.note("%s skipped: symbolic link", at)
			return nil
		}
		if !d.Type().IsRegular() {
			m.report.note("%s skipped: not a regular file", at)
			return nil
		}
		if at == journalName {
			return nil // left by an export
		}
		info, err := d.Info()
		if err != nil {
			m.report.problem(at, err)
			return nil
		}
		files[path.Dir(at)] = append(files[path.Dir(at)], entry{at, info})
		m.all += info.Size()
		return nil
	})
	if err != nil {
		return m.report, err
	}
	for _, dir := range dirs {
		names := slices.Clone(folder)
		var bad error
		if dir != "." {
			for _, raw := range strings.Split(dir, "/") {
				name, err := cleanName(raw)
				bad = errors.Join(bad, err)
				names = append(names, name)
			}
		}
		if bad != nil {
			m.report.problem(dir, errName)
			for _, f := range files[dir] {
				m.report.problem(f.at, errName)
			}
			continue
		}
		if want := path.Join(append(slices.Clone(folder), dir)...); dir != "." && path.Join(names...) != want {
			m.report.note("folder %s is called %s in Parcelyard", dir, path.Join(names...))
		}
		id, err := st.EnsureFolder(ctx, home, names)
		if err != nil {
			return m.report, err
		}
		have, err := st.Files(ctx, id)
		if err != nil {
			return m.report, err
		}
		for _, f := range files[dir] {
			err := m.file(ctx, f.at, f.info, id, have)
			if ctx.Err() != nil {
				return m.report, ctx.Err()
			}
			if errors.Is(err, errNoSpace) || errors.Is(err, syscall.ENOSPC) {
				return m.report, fmt.Errorf("%s: there is not enough space on the disks of Parcelyard, the reserve stays free. After making room, the same command carries on", f.at)
			}
			if err != nil {
				m.report.problem(f.at, err)
			}
			m.done += f.info.Size()
			m.tell(f.at, 0)
		}
	}
	return m.report, nil
}

func (m *importer) tell(name string, n int64) {
	if m.step != nil {
		m.step(name, m.done+n, m.all)
	}
}

var errChanged = errors.New("changed while it was copied. A second run will fetch it")

// file brings one file into the folder. have is what lay there before.
func (m *importer) file(ctx context.Context, at string, listed fs.FileInfo, folder string, have []store.File) error {
	raw := path.Base(at)
	name, err := cleanName(raw)
	if err != nil {
		return err
	}
	in, err := m.root.Open(at)
	if err != nil {
		return err
	}
	defer in.Close()
	// Between listing and opening someone may have put a link in its place. The root keeps it inside, this keeps it out.
	before, err := in.Stat()
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() || !os.SameFile(before, listed) {
		return errChanged
	}
	size := before.Size()

	stem, ext := strings.TrimSuffix(name, path.Ext(name)), path.Ext(name)
	taken, maybe := false, false
	for _, h := range have {
		taken = taken || h.Name == name
	}
	alike := func(h store.File) bool {
		// The name itself, or the one it got when another content had the name.
		return h.Size == size && (h.Name == name || taken && strings.HasPrefix(h.Name, stem+" (") && strings.HasSuffix(h.Name, ")"+ext))
	}
	for _, h := range have {
		maybe = maybe || alike(h)
	}
	if maybe {
		sum, err := copySum(ctx, io.Discard, in, func(n int64) { m.tell(at, n) })
		if err != nil {
			return err
		}
		for _, h := range have {
			if alike(h) && h.SHA256 == sum {
				m.report.There++
				return nil
			}
		}
		if _, err := in.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	disk, err := m.chooseVolume(ctx, m.volume, folder, size)
	if err != nil {
		return err
	}
	v, _ := m.Server.volume(disk)
	id := store.NewID()
	for _, dir := range []string{filepath.Join(v.Dir, "uploads"), filepath.Dir(blobIn(v.Dir, id))} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	// What a crash leaves here, the server clears away like any other leftover.
	part := filepath.Join(v.Dir, "uploads", "einlesen-"+id)
	out, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	defer out.Close()
	sum, err := copySum(ctx, out, in, func(n int64) { m.tell(at, n) })
	if err != nil {
		return err
	}
	after, err := in.Stat()
	if err != nil {
		return err
	}
	copied, err := out.Stat()
	if err != nil {
		return err
	}
	if after.Size() != size || copied.Size() != size || !after.ModTime().Equal(before.ModTime()) {
		return errChanged
	}
	if err := out.Sync(); err != nil {
		return err
	}
	// It only counts once the copy has been read back from the disk.
	dropCache(out)
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if again, err := copySum(ctx, io.Discard, out, nil); err != nil {
		return err
	} else if again != sum {
		return errDamaged
	}
	blob := blobIn(v.Dir, id)
	if err := os.Rename(part, blob); err != nil {
		return err
	}
	got, err := m.store.AddFile(context.WithoutCancel(ctx), id, folder, name, size, sum, before.ModTime().UnixMilli(), disk)
	if err != nil {
		return errors.Join(err, os.Remove(blob))
	}
	m.report.Files++
	m.report.Bytes += size
	if got != raw {
		m.report.note("%s is called %s in Parcelyard", at, got)
	}
	return nil
}
