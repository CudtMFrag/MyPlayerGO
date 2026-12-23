package subsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtendSRT(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Chinese subtitles.srt")
	input := "\ufeff1\r\n00:00:01,000 --> 00:00:01,300\r\n<i>你好</i>\r\n\r\n2\r\n00:00:01,700 --> 00:00:04,500\r\n第二句\r\n\r\n3\r\n00:00:04,000 --> 00:00:04,200\r\n最后一句\r\n"
	want := strings.NewReplacer("01,300", "01,700", "04,500", "04,000", "04,200", "05,200").Replace(input)
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ExtendSRT(path, 1200); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExtendSRTRejectsUnknownFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.srt")
	const input = "hello"
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ExtendSRT(path, 1200); err == nil {
		t.Fatal("expected an error")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != input {
		t.Fatalf("unexpected output %q: %v", raw, err)
	}
}
