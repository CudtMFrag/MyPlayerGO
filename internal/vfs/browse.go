package vfs

import (
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Entry is one row of a folder: a sub-folder, a share, a library, or a
// playable item (Media set).
type Entry struct {
	Name       string     `json:"name"`
	Path       string     `json:"path"`
	Kind       string     `json:"kind"` // folder share library series season video disc
	Size       int64      `json:"size"`
	ModTime    int64      `json:"modTime"`
	PosterURL  string     `json:"posterUrl,omitempty"`
	Year       int        `json:"year,omitempty"`
	ChildCount int        `json:"childCount,omitempty"`
	Media      *MediaItem `json:"media,omitempty"`
}

type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Listing is a folder of a server as the browser shows it.
type Listing struct {
	ServerID string  `json:"serverId"`
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Crumbs   []Crumb `json:"crumbs"`
	Entries  []Entry `json:"entries"`
}

func joinPath(dir, name string) string {
	return "/" + strings.Trim(strings.TrimRight(dir, "/")+"/"+name, "/")
}

func kindForExt(ext string) string {
	if ext == ".iso" {
		return "disc"
	}
	if audioExts[ext] {
		return "audio"
	}
	return "video"
}

// pathCrumbs builds the trail for slash paths; the root is the server.
func pathCrumbs(rootName, p string) []Crumb {
	out := []Crumb{{Name: rootName, Path: "/"}}
	p = strings.Trim(p, "/")
	if p == "" {
		return out
	}
	acc := ""
	for _, part := range strings.Split(p, "/") {
		acc += "/" + part
		out = append(out, Crumb{Name: part, Path: acc})
	}
	return out
}

// ListDir lists one folder of a server.
func ListDir(srv store.MountServer, gatewayBase, p string) (Listing, error) {
	if p == "" {
		p = "/"
	}
	var entries []Entry
	var err error
	var crumbs []Crumb
	switch srv.Protocol {
	case "SMB":
		entries, err = listSMB(srv, gatewayBase, p)
	case "WebDAV":
		entries, err = listWebDAV(srv, gatewayBase, p)
	case "Jellyfin", "Emby":
		entries, crumbs, err = listMediaServer(srv, gatewayBase, p)
	case "Plex":
		entries, crumbs, err = listPlex(srv, gatewayBase, p)
	case "NFS", "SFTP", "FTP":
		entries, err = listRFS(srv, gatewayBase, p)
	case "本地":
		entries, err = listLocalLike(srv, p)
	default:
		err = &UserError{Message: i18n.T("vfs.err.unsupportedProtoX", srv.Protocol)}
	}
	if err != nil {
		return Listing{}, err
	}
	if crumbs == nil {
		crumbs = pathCrumbs(srv.Name, p)
	}
	if !IsMediaServer(srv.Protocol) {
		sortEntries(entries)
	}
	if entries == nil {
		entries = []Entry{}
	}
	title := crumbs[len(crumbs)-1].Name
	return Listing{ServerID: srv.ID, Path: p, Title: title, Crumbs: crumbs, Entries: entries}, nil
}

// LibraryRoots are the folders of a server the user added to the home page.
// Nothing is added on their behalf: a server with none contributes nothing
// to the home (it can still be browsed).
func LibraryRoots(srv store.MountServer) []string {
	return srv.LibraryPaths
}

// Scan walks the server's home-page folders breadth-first, up to limit
// items in all and a few levels deep, tagging each item with its library.
func Scan(srv store.MountServer, gatewayBase string, limit int) ([]MediaItem, error) {
	roots := LibraryRoots(srv)
	if len(roots) == 0 {
		return []MediaItem{}, nil
	}
	if srv.Protocol == "Plex" {
		return scanPlex(srv, gatewayBase, roots)
	}
	if srv.Protocol == "Jellyfin" || srv.Protocol == "Emby" {
		return scanMediaServer(srv, gatewayBase, roots)
	}
	per := limit / len(roots)
	if per < 60 {
		per = 60
	}
	var out []MediaItem
	var firstErr error
	for _, root := range roots {
		items, err := scanRoot(srv, gatewayBase, root, per)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		name := path.Base(strings.TrimRight(root, "/"))
		if name == "" || name == "/" || name == "." {
			name = srv.Name
		}
		for i := range items {
			items[i].Library = name
			items[i].LibraryPath = root
		}
		out = append(out, items...)
	}
	if out == nil && firstErr != nil {
		return nil, firstErr
	}
	if out == nil {
		out = []MediaItem{}
	}
	return out, nil
}

func scanRoot(srv store.MountServer, gatewayBase, root string, limit int) ([]MediaItem, error) {
	type node struct {
		path  string
		depth int
	}
	queue := []node{{root, 0}}
	var out []MediaItem
	var firstErr error
	visited := 0
	for len(queue) > 0 && len(out) < limit && visited < 400 {
		n := queue[0]
		queue = queue[1:]
		visited++
		entries := []Entry(nil)
		var err error
		switch srv.Protocol {
		case "SMB":
			entries, err = listSMB(srv, gatewayBase, n.path)
		case "WebDAV":
			entries, err = listWebDAV(srv, gatewayBase, n.path)
		case "NFS", "SFTP", "FTP":
			entries, err = listRFS(srv, gatewayBase, n.path)
		default:
			entries, err = listLocalLike(srv, n.path)
		}
		if err != nil {
			if n.depth == 0 {
				firstErr = err
			}
			continue
		}
		for _, e := range entries {
			if e.Media != nil {
				m := *e.Media
				if m.ModTime == 0 {
					m.ModTime = e.ModTime
				}
				m.Dir = n.path
				out = append(out, m)
				if len(out) >= limit {
					break
				}
			} else if n.depth < 4 && (e.Kind == "folder" || e.Kind == "share") {
				queue = append(queue, node{e.Path, n.depth + 1})
			}
		}
	}
	if out == nil && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func sortEntries(es []Entry) {
	rank := func(k string) int {
		switch k {
		case "share", "library", "folder", "series", "season":
			return 0
		default:
			return 1
		}
	}
	sort.SliceStable(es, func(i, j int) bool {
		ri, rj := rank(es[i].Kind), rank(es[j].Kind)
		if ri != rj {
			return ri < rj
		}
		return naturalLess(es[i].Name, es[j].Name)
	})
}

func naturalSortStrings(s []string) {
	sort.SliceStable(s, func(i, j int) bool { return naturalLess(s[i], s[j]) })
}

// naturalLess orders "E2" before "E10" and ignores case.
func naturalLess(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if unicode.IsDigit(ra[i]) && unicode.IsDigit(rb[j]) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ra[i] != rb[j] {
			return ra[i] < rb[j]
		}
		i++
		j++
	}
	return len(ra)-i < len(rb)-j
}

func cleanSlash(p string) string {
	p = path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
	return p
}
