//go:build windows

package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/fonts"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subsync"
)

func TestSubSyncPlayerIntegration(t *testing.T) {
	portable := os.Getenv("MPG_SUBSYNC_PORTABLE")
	fixture := os.Getenv("MPG_SUBSYNC_FIXTURE")
	if portable == "" || fixture == "" {
		t.Skip("run scripts/test-subtitle-sync.ps1 -WithLapse -WithPlayer with the portable build and mpv")
	}
	data := filepath.Join(t.TempDir(), "data")
	dir := subsync.Dir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(portable, "data", "extensions", "subtitle-sync")
	for _, name := range []string{"lapse.exe", "onnxruntime.dll", "silero_vad.onnx"} {
		contents, err := os.ReadFile(filepath.Join(engine, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := store.NewManagerAt(portable, data)
	controller := mpv.NewController(portable, st, fonts.NewIndexer(filepath.Join(data, "fonts")))
	app := &AppAPI{store: st, mpv: controller}
	app.syncExtensions()
	input := filepath.Join(fixture, "中文字幕.srt")
	for _, tc := range []struct {
		name, media string
		embedded    bool
	}{
		{"external SRT", "Speech fixture.wav", false},
		{"embedded SRT and selected second audio track", "Bilingual track fixture.mkv", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			media := filepath.Join(fixture, tc.media)
			controller.MuteNextLaunch(true)
			if _, err := controller.Launch(mpv.PlayRequest{Path: media}, 0); err != nil {
				t.Fatal(err)
			}
			defer controller.Stop()
			wait := func(description string, ok func() bool) {
				t.Helper()
				deadline := time.Now().Add(8 * time.Second)
				for !ok() {
					if time.Now().After(deadline) {
						t.Fatalf("timed out waiting for %s; state: %+v", description, app.SubSyncGet())
					}
					time.Sleep(30 * time.Millisecond)
				}
			}
			wait("audio track", func() bool {
				s := controller.Snapshot()
				return s.Running && !s.Loading && s.Duration > 0 && s.AudioID > 0
			})
			if tc.embedded {
				var audioID, subID int
				for _, track := range controller.Snapshot().Tracks {
					if track.Type == "audio" && track.Lang == os.Getenv("MPG_SUBSYNC_AUDIO_LANGUAGE") {
						audioID = track.ID
					}
					if track.Type == "sub" {
						subID = track.ID
					}
				}
				if audioID == 0 || subID == 0 {
					t.Fatal("missing reference audio track or embedded subtitle")
				}
				if err := controller.SetTrack("audio", audioID); err != nil {
					t.Fatal(err)
				}
				if err := controller.SetTrack("sub", subID); err != nil {
					t.Fatal(err)
				}
				wait("reference audio track selected", func() bool { return controller.Snapshot().AudioID == audioID })
			} else if _, err := controller.ShowSubtitleFile(input, "Original", false); err != nil {
				t.Fatal(err)
			}
			original := func() bool {
				src, ok := controller.SubtitleSource()
				if tc.embedded {
					return ok && src.File == "" && src.Nth == 1
				}
				return ok && src.File == input
			}
			wait("original subtitle", original)
			if err := app.SubSyncStart(true); err != nil {
				t.Fatal(err)
			}
			wait("finished subtitle sync", func() bool { return app.SubSyncGet().Phase != "running" })
			if state := app.SubSyncGet(); state.Phase != "done" {
				t.Fatalf("unexpected completion: %+v", state)
			}
			wait("synced subtitle selected", func() bool {
				src, ok := controller.SubtitleSource()
				return ok && strings.HasSuffix(src.File, ".synced.srt")
			})
			if err := app.SubSyncRestore(); err != nil {
				t.Fatal(err)
			}
			wait("original subtitle restored", original)
		})
	}
}
