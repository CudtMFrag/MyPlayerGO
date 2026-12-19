package service

import (
	"os"
	"path/filepath"
	"testing"
)

// Cancelling a download deletes what it wrote, never a file that was
// already where one of its files would have gone.
func TestDeleteEntryFilesKeepsFilesNotFetched(t *testing.T) {
	base := t.TempDir()
	write := func(name string) string {
		p := filepath.Join(base, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	video := filepath.Join(base, "Movie.mkv")
	part := write("Movie.mkv" + dlPartSuffix)
	mine := write("Movie.en.srt")
	theirs := write("Movie.zh.srt")
	e := dlEntry{Base: base, Root: base, Listed: true, Sources: []dlFile{
		{Rel: "Movie.mkv"},
		{Rel: "Movie.en.srt", Done: true},
		{Rel: "Movie.zh.srt"},
	}}
	e.LocalPath = video
	e.State = "downloading"
	if err := deleteEntryFiles(e); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{part, mine} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be deleted", filepath.Base(p))
		}
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Errorf("the subtitle that was already there was deleted: %v", err)
	}
}
