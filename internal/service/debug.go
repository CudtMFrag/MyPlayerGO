package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// StartDebugBridge, enabled only by the MPG_DEBUG_DIR environment variable,
// runs JavaScript files dropped into that folder in a window of the app and
// writes their results next to them: <main|player|overlay>-<name>.js ->
// .out. It lets UI behaviour be scripted and checked during development.
func StartDebugBridge(a *AppAPI) {
	dir := os.Getenv("MPG_DEBUG_DIR")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	go func() {
		for {
			time.Sleep(150 * time.Millisecond)
			files, _ := filepath.Glob(filepath.Join(dir, "*.js"))
			for _, f := range files {
				code, err := os.ReadFile(f)
				if err != nil {
					continue // still held by its writer: next round
				}
				_ = os.Remove(f)
				base := filepath.Base(f)
				target, _, _ := strings.Cut(base, "-")
				if target == "pprof" {
					// The file holds a number of seconds: a CPU profile of
					// this process is written to <name>.pprof (go tool pprof).
					secs, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(string(code), string(rune(0xFEFF)))))
					go func(out string, secs int) {
						pf, err := os.Create(out + ".pprof")
						if err != nil {
							return
						}
						defer pf.Close()
						if pprof.StartCPUProfile(pf) == nil {
							time.Sleep(time.Duration(max(1, secs)) * time.Second)
							pprof.StopCPUProfile()
						}
						_ = os.WriteFile(out+".out", []byte(`{"value":"done"}`), 0o644)
					}(strings.TrimSuffix(f, ".js"), secs)
					continue
				}
				if target == "mpv" {
					// The file holds a JSON array: one mpv IPC command.
					out := map[string]any{}
					var args []any
					if err := json.Unmarshal(code, &args); err != nil {
						out["error"] = err.Error()
					} else if v, err := a.mpv.RawCommand(args...); err != nil {
						out["error"] = err.Error()
					} else {
						out["value"] = json.RawMessage(v)
					}
					raw, _ := json.MarshalIndent(out, "", "  ")
					_ = os.WriteFile(strings.TrimSuffix(f, ".js")+".out", raw, 0o644)
					continue
				}
				var w *mygo.Window
				switch target {
				case "player", "overlay":
					ps := a.playerShell()
					ps.mu.Lock()
					if target == "player" {
						w = ps.win
					} else {
						w = ps.overlay
					}
					ps.mu.Unlock()
				default:
					a.mu.Lock()
					w = a.mainWin
					a.mu.Unlock()
				}
				out := map[string]any{}
				if w == nil || w.IsDestroyed() || w.Page() == nil {
					out["error"] = "no window " + target
				} else if v, err := w.Page().Eval(string(code)); err != nil {
					out["error"] = err.Error()
				} else {
					out["value"] = v
				}
				raw, _ := json.MarshalIndent(out, "", "  ")
				_ = os.WriteFile(strings.TrimSuffix(f, ".js")+".out", raw, 0o644)
			}
		}
	}()
}
