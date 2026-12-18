package fonts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseASSRequiredFonts(t *testing.T) {
	dir := t.TempDir()
	ass := filepath.Join(dir, "sample.ass")
	content := `[V4+ Styles]
Format: Name, Fontname, Fontsize
Style: Default,方正准圆_GBK,44
Style: Sign,@思源黑体 CN Medium,32

[Events]
Dialogue: 0,0:00:01.00,0:00:04.00,Default,,0,0,0,,{\fnHelvetica Neue}Hello
`
	if err := os.WriteFile(ass, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ParseASSRequiredFonts(ass)
	want := map[string]bool{
		"方正准圆_GBK":       false,
		"思源黑体 CN Medium": false,
		"Helvetica Neue": false,
	}
	for _, g := range got {
		if _, ok := want[g]; ok {
			want[g] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("expected font %q in parsed ASS fonts, got %v", k, got)
		}
	}
}

func TestStageEmptyLibrary(t *testing.T) {
	idx := NewIndexer(t.TempDir())
	stageDir, matches := idx.StageForVideo(filepath.Join(t.TempDir(), "nonexistent.mkv"))
	if stageDir != "" {
		t.Fatalf("expected empty stageDir when no fonts indexed, got %q", stageDir)
	}
	if len(matches) != 0 {
		t.Fatalf("expected 0 matches, got %d", len(matches))
	}
}
