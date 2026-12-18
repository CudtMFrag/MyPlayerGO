package search

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordReplacesAndDropsRemovedFolders(t *testing.T) {
	x := Open(filepath.Join(t.TempDir(), "files.json"))
	x.Record("srv:a", "/Movies", []Entry{{Path: "/Movies/Dune", Dir: true}, {Path: "/Movies/x.mkv", Size: 5}})
	x.Record("srv:a", "/Movies/Dune", []Entry{{Path: "/Movies/Dune/Dune.2021.mkv", Size: 9}})
	x.Record("srv:a", "/Movies/Dune/Extras", []Entry{{Path: "/Movies/Dune/Extras/a.mkv"}})
	if n := x.Count(); n != 4 {
		t.Fatalf("count %d, want 4", n)
	}
	// Dune disappears: everything under it goes too.
	x.Record("srv:a", "/Movies/", []Entry{{Path: "/Movies/x.mkv", Size: 5}})
	if n := x.Count(); n != 1 {
		t.Fatalf("count after removal %d, want 1", n)
	}
}

func TestRecordUnchangedKeepsVersion(t *testing.T) {
	x := Open(filepath.Join(t.TempDir(), "files.json"))
	es := []Entry{{Path: "/a.mkv"}}
	x.Record("sc:1", "/", es)
	v := x.Version()
	x.Record("sc:1", "/", es)
	if x.Version() != v {
		t.Fatal("version changed for an identical listing")
	}
}

func TestPersistAndSnapshot(t *testing.T) {
	p := filepath.Join(t.TempDir(), "search", "files.json")
	x := Open(p)
	x.Record("srv:a", "/", []Entry{{Path: "/星际穿越.mkv", Size: 42, Mod: 7}, {Path: "/Show", Dir: true}})
	x.Record("srv:gone", "/", []Entry{{Path: "/old.mkv"}})
	if err := x.Save(); err != nil {
		t.Fatal(err)
	}
	y := Open(p)
	s := y.Snapshot(func(id string) bool { return id != "srv:gone" })
	if len(s.Sources) != 1 || s.Sources[0] != "srv:a" || len(s.Rows) != 2 {
		t.Fatalf("snapshot %+v", s)
	}
	found := false
	for _, r := range s.Rows {
		if r[1] == "/星际穿越.mkv" && r[3] == int64(42) && r[2] == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("rows %v", s.Rows)
	}
	y.Forget(func(id string) bool { return id == "srv:a" })
	if y.Count() != 2 {
		t.Fatalf("forget kept %d", y.Count())
	}
}

func TestCrawlWalksPolitelyAndSkipsJunk(t *testing.T) {
	tree := map[string][]Entry{
		"/lib":                   {{Path: "/lib/Films", Dir: true}, {Path: "/lib/@eaDir", Dir: true}, {Path: "/lib/#recycle", Dir: true}, {Path: "/lib/top.mkv"}},
		"/lib/Films":             {{Path: "/lib/Films/Dune (2021)", Dir: true}},
		"/lib/Films/Dune (2021)": {{Path: "/lib/Films/Dune (2021)/Dune.mkv"}, {Path: "/lib/Films/Dune (2021)/BDMV", Dir: true}},
	}
	var listed []string
	list := func(p string) ([]Entry, error) {
		listed = append(listed, p)
		es, ok := tree[p]
		if !ok {
			return nil, errors.New("no such folder")
		}
		return es, nil
	}
	x := Open(filepath.Join(t.TempDir(), "files.json"))
	x.Crawl(context.Background(), []Root{{Src: "srv:a", Path: "/lib", List: list, Delay: time.Millisecond}}, time.Hour)
	if strings.Join(listed, ",") != "/lib,/lib/Films,/lib/Films/Dune (2021)" {
		t.Fatalf("listed %v", listed)
	}
	if x.Count() != 7 {
		t.Fatalf("count %d", x.Count())
	}
	// Crawled within maxAge: not walked again.
	listed = nil
	x.Crawl(context.Background(), []Root{{Src: "srv:a", Path: "/lib/", List: list}}, time.Hour)
	if len(listed) != 0 {
		t.Fatalf("re-crawled %v", listed)
	}
}

func TestCrawlCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	list := func(p string) ([]Entry, error) {
		n++
		cancel()
		return []Entry{{Path: p + "/a", Dir: true}}, nil
	}
	x := Open(filepath.Join(t.TempDir(), "files.json"))
	x.Crawl(ctx, []Root{{Src: "s", Path: "/", List: list, Delay: time.Second}}, time.Hour)
	if n != 1 {
		t.Fatalf("listed %d folders after cancel", n)
	}
	if x.Crawling() {
		t.Fatal("still crawling")
	}
}
