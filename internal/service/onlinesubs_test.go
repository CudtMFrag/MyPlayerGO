package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subfind"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func TestOnlineSubKeep(t *testing.T) {
	a := &AppAPI{store: &store.Manager{DataDir: t.TempDir()}}
	r := subfind.Result{ID: "x", Name: `Film: "A"/B.srt`, Ext: "srt", Lang: "zh-Hans"}
	item := OnlineSubFilm{ServerID: "emby", ItemID: "7", Path: "http://h/Videos/7/stream?api_key=one"}
	if err := a.keepOnlineSub(item, r, []byte("first"), false); err != nil {
		t.Fatal(err)
	}
	local := OnlineSubFilm{ServerID: "local", Path: `D:\film.mkv`}
	if err := a.keepOnlineSub(local, r, []byte("once"), true); err != nil {
		t.Fatal(err)
	}
	got := a.onlineSubFiles(mpv.PlayRequest{ServerID: "emby", ReportItemID: "7", DisplayPath: "http://h/Videos/7/stream?api_key=two"})
	if len(got) != 1 {
		t.Fatalf("the item's subtitle isn't found: %v", got)
	}
	if b, _ := os.ReadFile(got[0]); string(b) != "first" {
		t.Errorf("wrong file %s", got[0])
	}
	play := mpv.PlayRequest{ServerID: "local", DisplayPath: `D:\film.mkv`}
	if len(a.onlineSubFiles(play)) != 1 {
		t.Error("the local film's subtitle isn't found")
	}
	if len(a.onlineSubFiles(mpv.PlayRequest{DisplayPath: `D:\other.mkv`})) != 0 {
		t.Error("another film got a subtitle")
	}
	a.dropTempSubs()
	if len(a.onlineSubFiles(play)) != 0 {
		t.Error("a subtitle for once outlived the run")
	}
	if len(a.onlineSubIndex()) != 1 {
		t.Error("the saved one went too")
	}
	if err := a.OnlineSubForget(item); err != nil || len(a.onlineSubIndex()) != 0 {
		t.Error("not forgotten", err)
	}
}

func TestBesideName(t *testing.T) {
	r := subfind.Result{Ext: "ass", Lang: "zh-Hans"}
	dir := t.TempDir()
	video := "Film.2020.1080p.mkv"
	_ = os.WriteFile(filepath.Join(dir, video), nil, 0o644)
	side, name, err := vfs.SideFolderOf(store.MountServer{}, filepath.Join(dir, video))
	if err != nil || name != video {
		t.Fatal(name, err)
	}
	for _, want := range []string{"Film.2020.1080p.zh-Hans.ass", "Film.2020.1080p.zh-Hans.2.ass"} {
		l, _ := side.List()
		n := besideName(l, video, r)
		if n != want {
			t.Fatalf("name %q, want %q", n, want)
		}
		if err := side.WriteNew(n, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if subs, _ := besideSubs(side, video); len(subs) != 2 {
		t.Errorf("found beside the film: %v", subs)
	}
	if side.WriteNew(`..\out.srt`, nil) == nil {
		t.Error("wrote outside the folder")
	}
}
