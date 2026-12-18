package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Where the user's data lives.
//
// A portable folder (dist\MyPlayerGO-Portable, a dev build) keeps it in
// data\ beside the exe, as it always did. A build set up by the installer
// (InstalledMarker beside the exe) keeps it in %APPDATA%\MyPlayerGO, outside
// the program folder, so updates and uninstalling leave it alone. Either
// can be redirected: PointerFile in Home names another folder (关于 →
// 更改位置…). MPG_DATA_DIR replaces Home and the default (tests, a second
// copy beside an everyday one).

// InstalledMarker is the file the installer puts beside MyPlayerGO.exe.
const InstalledMarker = "MyPlayerGO.installed"

// PointerFile, in Home, holds the path of a data folder chosen by the user
// (UTF-8 with BOM, one line; the uninstaller reads it too).
const PointerFile = "datadir.txt"

// pendingFile, in Home, is a move or import that the next launch finishes
// before anything opens the data folder.
const pendingFile = "datadir-pending.json"

// homeOnly are files of Home that belong to the folder, not to the data:
// they are never copied or deleted with the data (window-state.json is
// mygo's, kept in %APPDATA%\MyPlayerGO).
var homeOnly = map[string]bool{PointerFile: true, pendingFile: true, "window-state.json": true}

// Layout says where the program and its data are.
type Layout struct {
	// Root is the program folder (runtime\ is in it).
	Root string
	// Installed: set up by the installer (auto-update applies).
	Installed bool
	// Home holds PointerFile and pending moves.
	Home string
	// Default is the data folder when nothing redirects it.
	Default string
	// DataDir is the data folder in use.
	DataDir string
	// Missing is a chosen data folder that could not be found (a drive
	// that is not connected); DataDir is then Default.
	Missing string
}

// ResolveLayout finds the data folder of the program in root.
func ResolveLayout(root string) Layout {
	l := Layout{Root: root}
	if _, err := os.Stat(filepath.Join(root, InstalledMarker)); err == nil {
		l.Installed = true
	}
	switch {
	case os.Getenv("MPG_DATA_DIR") != "":
		l.Home = filepath.Clean(os.Getenv("MPG_DATA_DIR"))
		l.Default = l.Home
	case l.Installed:
		base := os.Getenv("APPDATA")
		if base == "" {
			base, _ = os.UserConfigDir()
		}
		l.Home = filepath.Join(base, "MyPlayerGO")
		l.Default = l.Home
	default:
		l.Home = root
		l.Default = filepath.Join(root, "data")
	}
	l.DataDir = l.Default
	if p := readPointer(l.Home); p != "" {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			l.DataDir = p
		} else {
			l.Missing = p
		}
	}
	return l
}

func readPointer(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, PointerFile))
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF"))
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	return filepath.Clean(p)
}

// writePointer makes dir the data folder; the default removes the pointer.
func (l Layout) writePointer(dir string) error {
	path := filepath.Join(l.Home, PointerFile)
	if samePath(dir, l.Default) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(l.Home, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte("\uFEFF"+dir+"\r\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// PendingMove is a data move or import that a restart finishes.
type PendingMove struct {
	// Op is "move" (From becomes To, then From is deleted) or "import"
	// (From, a portable data folder, replaces To through Staged).
	Op     string `json:"op"`
	From   string `json:"from"`
	To     string `json:"to"`
	Staged string `json:"staged,omitempty"`
}

// SavePending records a move or import for the next launch.
func (l Layout) SavePending(p PendingMove) error {
	if err := os.MkdirAll(l.Home, 0o755); err != nil {
		return err
	}
	raw, _ := json.Marshal(p)
	return os.WriteFile(filepath.Join(l.Home, pendingFile), raw, 0o644)
}

// ApplyPending finishes a move or import before the data folder is opened:
// it brings the copy up to date with what changed since it was made (the
// app kept running while it copied), checks it, switches and only then
// deletes the old copy. On failure the old data stays in use. It returns
// the layout to run with.
func ApplyPending(l Layout) (Layout, error) {
	path := filepath.Join(l.Home, pendingFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return l, nil
	}
	_ = os.Remove(path)
	var p PendingMove
	if json.Unmarshal(raw, &p) != nil || p.From == "" || p.To == "" {
		return l, nil
	}
	switch p.Op {
	case "move":
		if !samePath(p.From, l.DataDir) {
			return l, fmt.Errorf("data folder changed since the move started")
		}
		skip := skipFor(l, p.From)
		if err := Mirror(p.From, p.To, skip); err != nil {
			return l, err
		}
		if err := Verify(p.From, p.To, skip); err != nil {
			return l, err
		}
		if err := l.writePointer(p.To); err != nil {
			return l, err
		}
		l.DataDir, l.Missing = p.To, ""
		removeData(p.From, skip, !samePath(p.From, l.Home))
		return l, nil
	case "import":
		if p.Staged == "" || !samePath(p.To, l.DataDir) {
			return l, fmt.Errorf("import does not match the data folder")
		}
		defer os.RemoveAll(p.Staged)
		if err := Mirror(p.From, p.Staged, nil); err != nil {
			return l, err
		}
		if err := Verify(p.From, p.Staged, nil); err != nil {
			return l, err
		}
		skip := skipFor(l, p.To)
		removeData(p.To, skip, false)
		entries, err := os.ReadDir(p.Staged)
		if err != nil {
			return l, err
		}
		for _, e := range entries {
			if homeOnly[e.Name()] {
				continue
			}
			if err := os.Rename(filepath.Join(p.Staged, e.Name()), filepath.Join(p.To, e.Name())); err != nil {
				return l, err
			}
		}
		return l, nil
	}
	return l, nil
}

// skipFor leaves out Home's own files when dir is Home.
func skipFor(l Layout, dir string) func(rel string) bool {
	if !samePath(dir, l.Home) {
		return nil
	}
	return func(rel string) bool { return homeOnly[rel] }
}

// removeData deletes what was copied out of dir; rmdir removes dir itself
// once it is empty.
func removeData(dir string, skip func(string) bool, rmdir bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if skip != nil && skip(e.Name()) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
	if rmdir {
		_ = os.Remove(dir)
	}
}

// IsEmptyDir reports whether dir is missing or holds nothing but Home's own
// files.
func IsEmptyDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	for _, e := range entries {
		if !homeOnly[e.Name()] {
			return false
		}
	}
	return true
}

// Within reports whether path is dir or inside it.
func Within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

type fileInfo struct {
	size int64
	mod  time.Time
}

// walkFiles lists the regular files under dir by slash-free relative path.
func walkFiles(dir string, skip func(string) bool) (map[string]fileInfo, []string, error) {
	files := map[string]fileInfo{}
	var dirs []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		if skip != nil && skip(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, rel)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		files[rel] = fileInfo{fi.Size(), fi.ModTime()}
		return nil
	})
	return files, dirs, err
}

// CopyTree copies the files under src into dst (created as needed), keeping
// modification times; progress gets bytes copied of the total.
func CopyTree(src, dst string, skip func(string) bool, progress func(done, total int64)) error {
	files, dirs, err := walkFiles(src, skip)
	if err != nil {
		return err
	}
	var total, done int64
	for _, f := range files {
		total += f.size
	}
	if progress != nil {
		progress(0, total)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(dst, d), 0o755); err != nil {
			return err
		}
	}
	last := time.Now()
	for rel, f := range files {
		err := copyFile(filepath.Join(src, rel), filepath.Join(dst, rel), f.mod, func(n int64) {
			done += n
			if progress != nil && time.Since(last) > 100*time.Millisecond {
				last = time.Now()
				progress(done, total)
			}
		})
		if err != nil {
			return err
		}
	}
	if progress != nil {
		progress(total, total)
	}
	return nil
}

// Mirror makes dst a copy of src: files that are new or changed (size or
// time) are copied, files no longer in src are deleted.
func Mirror(src, dst string, skip func(string) bool) error {
	want, dirs, err := walkFiles(src, skip)
	if err != nil {
		return err
	}
	have, _, err := walkFiles(dst, nil)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(dst, d), 0o755); err != nil {
			return err
		}
	}
	for rel, f := range want {
		if h, ok := have[rel]; ok && h.size == f.size && h.mod.Equal(f.mod) {
			continue
		}
		if err := copyFile(filepath.Join(src, rel), filepath.Join(dst, rel), f.mod, nil); err != nil {
			return err
		}
	}
	for rel := range have {
		if _, ok := want[rel]; !ok {
			_ = os.Remove(filepath.Join(dst, rel))
		}
	}
	return nil
}

// Verify checks that every file of src is in dst with the same size.
func Verify(src, dst string, skip func(string) bool) error {
	want, _, err := walkFiles(src, skip)
	if err != nil {
		return err
	}
	for rel, f := range want {
		fi, err := os.Stat(filepath.Join(dst, rel))
		if err != nil {
			return fmt.Errorf("verify %s: %w", rel, err)
		}
		if fi.Size() != f.size {
			return fmt.Errorf("verify %s: size %d, want %d", rel, fi.Size(), f.size)
		}
	}
	return nil
}

func copyFile(src, dst string, mod time.Time, onBytes func(int64)) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			if onBytes != nil {
				onBytes(int64(n))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, mod, mod)
}
