package fonts

import (
	"bufio"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"golang.org/x/image/font/sfnt"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

type FontMatch struct {
	Name    string `json:"name"`
	Matched bool   `json:"matched"`
	Path    string `json:"path,omitempty"`
}

type Indexer struct {
	mu       sync.RWMutex
	stageDir string
	// normalized font name -> file paths
	byName map[string][]string
	// folderID -> file paths
	byFolder map[string][]string
}

func NewIndexer(stageDir string) *Indexer {
	_ = os.MkdirAll(stageDir, 0o755)
	return &Indexer{
		stageDir: stageDir,
		byName:   make(map[string][]string),
		byFolder: make(map[string][]string),
	}
}

func normalizeFontName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "@")
	return strings.ToLower(s)
}

func extractNamesFromSFNT(f *sfnt.Font) []string {
	var buf sfnt.Buffer
	ids := []sfnt.NameID{
		sfnt.NameIDFamily,
		sfnt.NameIDFull,
		sfnt.NameIDPostScript,
		sfnt.NameIDTypographicFamily,
	}
	seen := map[string]struct{}{}
	var out []string
	for _, id := range ids {
		if v, err := f.Name(&buf, id); err == nil && strings.TrimSpace(v) != "" {
			v = strings.TrimSpace(v)
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}
	return out
}

func parseFontFile(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(path))
	var names []string
	if ext == ".ttc" || ext == ".otc" {
		if col, err := sfnt.ParseCollection(data); err == nil {
			for i := 0; i < col.NumFonts(); i++ {
				if f, err := col.Font(i); err == nil {
					names = append(names, extractNamesFromSFNT(f)...)
				}
			}
		}
	} else {
		if f, err := sfnt.Parse(data); err == nil {
			names = append(names, extractNamesFromSFNT(f)...)
		}
	}
	// Fallback to base file stem if binary parsing yielded nothing
	if len(names) == 0 {
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if stem != "" {
			names = append(names, stem)
		}
	}
	return names
}

// ScanFolder recursively walks a user directory, extracts real TTF/OTF/TTC font family names,
// and updates the live font index without requiring OS font installation.
func (idx *Indexer) ScanFolder(folderID, rootPath string) (count int, families []string, err error) {
	info, err := os.Stat(rootPath)
	if err != nil || !info.IsDir() {
		return 0, nil, err
	}

	famSet := map[string]struct{}{}
	var files []string
	localMap := map[string][]string{}

	_ = filepath.WalkDir(rootPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".ttf" && ext != ".otf" && ext != ".ttc" && ext != ".otc" {
			return nil
		}
		files = append(files, p)
		names := parseFontFile(p)
		for _, n := range names {
			famSet[n] = struct{}{}
			key := normalizeFontName(n)
			localMap[key] = append(localMap[key], p)
		}
		return nil
	})

	for fam := range famSet {
		families = append(families, fam)
	}
	sort.Strings(families)

	idx.mu.Lock()
	idx.byFolder[folderID] = files
	for k, v := range localMap {
		idx.byName[k] = append(idx.byName[k], v...)
	}
	idx.mu.Unlock()

	return len(files), families, nil
}

// RebuildAll indexes all currently enabled font folders from state.
func (idx *Indexer) RebuildAll(folders []store.FontFolder) {
	idx.mu.Lock()
	idx.byName = make(map[string][]string)
	idx.byFolder = make(map[string][]string)
	idx.mu.Unlock()

	for _, f := range folders {
		if f.Enabled {
			_, _, _ = idx.ScanFolder(f.ID, f.Path)
		}
	}
}

var fnOverrideRe = regexp.MustCompile(`\\fn([^\\}]+)`)

// ParseASSRequiredFonts scans an .ass/.ssa file and extracts all font family names referenced
// in [V4+ Styles] and inline {\fn...} dialogue overrides.
func ParseASSRequiredFonts(assPath string) []string {
	f, err := os.Open(assPath)
	if err != nil {
		return nil
	}
	defer f.Close()

	seen := map[string]struct{}{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "@"))
		if name == "" {
			return
		}
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "Style:") {
			rest := strings.TrimPrefix(line, "Style:")
			parts := strings.Split(rest, ",")
			if len(parts) >= 2 {
				add(parts[1])
			}
		} else if strings.HasPrefix(line, "Dialogue:") && strings.Contains(line, `\fn`) {
			matches := fnOverrideRe.FindAllStringSubmatch(line, -1)
			for _, m := range matches {
				if len(m) >= 2 {
					add(m[1])
				}
			}
		}
	}
	return out
}

// FindSiblingASS finds external .ass/.ssa subtitle files matching the video's stem in the same folder.
func FindSiblingASS(videoPath string) []string {
	dir := filepath.Dir(videoPath)
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".ass" && ext != ".ssa" {
			continue
		}
		nameLower := strings.ToLower(e.Name())
		if strings.HasPrefix(nameLower, base) || len(entries) < 20 {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func linkOrCopy(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// StageForVideo prepares a clean flat --sub-fonts-dir folder for MPV.
//   - If external .ass files exist, it matches exact required fonts and links/copies them.
//   - If total indexed external fonts <= 250, it also flattens them into the session folder so
//     even internal MKV-muxed ASS tracks automatically resolve fonts without OS installation.
func (idx *Indexer) StageForVideo(videoPath string) (stageDir string, matches []FontMatch) {
	sessionDir := filepath.Join(idx.stageDir, "active")
	_ = os.RemoveAll(sessionDir)
	_ = os.MkdirAll(sessionDir, 0o755)

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	stagedFiles := map[string]struct{}{}
	stageOne := func(src string) {
		if _, ok := stagedFiles[src]; ok {
			return
		}
		stagedFiles[src] = struct{}{}
		dst := filepath.Join(sessionDir, filepath.Base(src))
		_ = linkOrCopy(src, dst)
	}

	// 1. Parse sibling .ass subtitles for explicit diagnostics & targeted staging
	if !strings.HasPrefix(videoPath, "http://") && !strings.HasPrefix(videoPath, "https://") {
		assFiles := FindSiblingASS(videoPath)
		reqSeen := map[string]struct{}{}
		for _, ass := range assFiles {
			for _, fontName := range ParseASSRequiredFonts(ass) {
				if _, dup := reqSeen[fontName]; dup {
					continue
				}
				reqSeen[fontName] = struct{}{}
				key := normalizeFontName(fontName)
				paths := idx.byName[key]
				if len(paths) > 0 {
					for _, p := range paths {
						stageOne(p)
					}
					matches = append(matches, FontMatch{
						Name:    fontName,
						Matched: true,
						Path:    paths[0],
					})
				} else {
					matches = append(matches, FontMatch{
						Name:    fontName,
						Matched: false,
					})
				}
			}
		}
	}

	// 2. Also stage flattened font library (up to 300 files) so muxed internal MKV ASS subtitles resolve seamlessly
	total := 0
	for _, list := range idx.byFolder {
		total += len(list)
	}
	if total > 0 && total <= 300 {
		for _, list := range idx.byFolder {
			for _, p := range list {
				stageOne(p)
			}
		}
	}

	if len(stagedFiles) == 0 {
		return "", matches
	}
	return sessionDir, matches
}
