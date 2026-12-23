package subsync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestLapseIntegration(t *testing.T) {
	fixture := os.Getenv("MPG_SUBSYNC_FIXTURE")
	engine := os.Getenv("MPG_SUBSYNC_ENGINE")
	if fixture == "" || engine == "" {
		t.Skip("run scripts/test-subtitle-sync.ps1 -WithLapse for the real engine test")
	}
	media := filepath.Join(fixture, "Speech fixture.wav")
	input := filepath.Join(fixture, "中文字幕.srt")
	original, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "字幕.synced.srt")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	result, err := Align(ctx, engine, media, input, output, 0)
	if err != nil || !result.Written || result.OffsetMS < -2900 || result.OffsetMS > -1900 {
		t.Fatalf("want a written copy with an offset near -2400 ms, got %+v: %v", result, err)
	}
	t.Logf("LAPSE recovered audio offset %s ms", strconv.Itoa(result.OffsetMS))
	synced, err := os.ReadFile(output)
	cueText := bytes.SplitN(original, []byte("\n"), 4)[2]
	if err != nil || !bytes.Contains(synced, cueText) {
		t.Fatalf("synced copy lost its original subtitle text: %v", err)
	}
	after, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatalf("the original subtitle changed: %v", err)
	}

	short := filepath.Join(t.TempDir(), "short.srt")
	if err := os.WriteFile(short, original[:bytes.Index(original, []byte("\n\n"))+2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Align(ctx, engine, media, short, output, 0); !errors.Is(err, ErrTooShort) {
		t.Fatalf("want ErrTooShort, got %v", err)
	}

	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := Align(cancelled, engine, media, input, output, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}
