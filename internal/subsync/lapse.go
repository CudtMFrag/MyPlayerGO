package subsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

const ID = "ext-subtitle-sync"

func Dir(root string) string {
	return filepath.Join(root, "extensions", "subtitle-sync")
}

func executable(dir, platform string) string {
	name := "lapse"
	if strings.HasPrefix(platform, "windows-") {
		name += ".exe"
	}
	return filepath.Join(dir, name)
}

func Valid(dir, platform string) bool {
	library := "libonnxruntime.so"
	switch {
	case strings.HasPrefix(platform, "windows-"):
		library = "onnxruntime.dll"
	case strings.HasPrefix(platform, "darwin-"):
		library = "libonnxruntime.dylib"
	}
	for _, path := range []string{executable(dir, platform), filepath.Join(dir, library), filepath.Join(dir, "silero_vad.onnx")} {
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return false
		}
	}
	return true
}

var (
	ErrUnsure   = errors.New("LAPSE could not establish a reliable match")
	ErrTooShort = errors.New("LAPSE needs at least ten subtitle cues")
)

type Result struct {
	OffsetMS  int    `json:"offset_ms"`
	Verdict   string `json:"verdict"`
	Written   bool   `json:"written"`
	Unchanged bool   `json:"unchanged"`
}

func Align(ctx context.Context, dir, media, subtitle, output string, audio int) (Result, error) {
	var result Result
	cmd := exec.CommandContext(ctx, executable(dir, runtime.GOOS+"-"+runtime.GOARCH),
		"--json", "--no-sidecar", "--no-backup", "--no-embedded", "--encoding", "utf8",
		"--audio-track", strconv.Itoa(audio), "--min-shift", "80", "--output", output, media, subtitle)
	sysproc.Background(cmd, true, sysproc.CreateNoWindow)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 2:
			return result, ErrTooShort
		case 3:
			return result, ErrUnsure
		}
	}
	if err != nil {
		return result, fmt.Errorf("LAPSE: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return result, fmt.Errorf("LAPSE JSON: %w", err)
	}
	if result.Verdict != "solid" {
		return result, ErrUnsure
	}
	if !result.Written && !result.Unchanged {
		return result, errors.New("LAPSE returned no subtitle")
	}
	if result.Written {
		info, err := os.Stat(output)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return result, errors.New("LAPSE output is missing or empty")
		}
	}
	return result, nil
}
