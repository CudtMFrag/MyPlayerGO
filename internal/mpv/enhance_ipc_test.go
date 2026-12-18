package mpv

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
)

// TestEnhanceIPC drives ApplyEnhance against a real mpv of its own (a
// small window playing a generated picture). Opt-in: MPG_MPV_IT=1, with
// MPG_MPV_EXE pointing at mpv.exe/mpv.com (default: the portable build).
func TestEnhanceIPC(t *testing.T) {
	if os.Getenv("MPG_MPV_IT") != "1" {
		t.Skip("set MPG_MPV_IT=1 to run against a real mpv")
	}
	exe := os.Getenv("MPG_MPV_EXE")
	if exe == "" {
		exe = filepath.Join("..", "..", "dist", "MyPlayerGO-Portable", "runtime", "mpv", "mpv.com")
	}
	root := t.TempDir()
	sp, err := shaders.EnsureRuntimeAssets(root)
	if err != nil {
		t.Fatal(err)
	}
	// Anime4K is a download now: stand-in shaders (pass-through hooks) in
	// its folder, or the real ones from MPG_ANIME4K_DIR.
	a4kDir := Anime4KDir(root)
	if err := os.MkdirAll(a4kDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range Anime4KFiles() {
		data := []byte("//!DESC test\n//!HOOK MAIN\n//!BIND HOOKED\nvec4 hook() { return HOOKED_tex(HOOKED_pos); }\n")
		if src := os.Getenv("MPG_ANIME4K_DIR"); src != "" {
			if data, err = os.ReadFile(filepath.Join(src, f)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(a4kDir, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pipe := fmt.Sprintf(`\\.\pipe\myplayergo-enhance-test-%d`, os.Getpid())
	cmd := exec.Command(exe, "--no-config", "--vo=gpu-next", "--gpu-api=d3d11", "--hwdec=d3d11va",
		"--idle=yes", "--force-window=yes", "--geometry=1280x720+40+40", "--focus-on=never", "--loop-file=inf",
		"--input-ipc-server="+pipe, "--glsl-shaders-append="+sp.ToneAdjust, "--glsl-shaders-append="+sp.IslandBlur,
		"av://lavfi:testsrc2=size=640x360:rate=24")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f, err := dialPipe(pipe, 5*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	cc := newCmdConn(f)
	defer func() {
		_, _ = cc.call(time.Second, "quit")
		cc.close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill() // our own process only
		}
	}()
	time.Sleep(1500 * time.Millisecond)

	c := &Controller{portableRoot: root, shaderPaths: sp, cmdc: cc}
	c.snap.Transfer = "bt.1886"
	c.snap.VideoHeight = 360
	c.osd = osdDims{W: 1280, H: 720}
	c.targetGamma = "pq" // pretend an HDR output

	get := func(name string) string {
		raw, err := cc.call(time.Second, "get_property", name)
		if err != nil {
			return "ERR " + err.Error()
		}
		return string(raw)
	}
	shaderList := func() []string {
		var l []string
		_ = json.Unmarshal([]byte(get("glsl-shaders")), &l)
		return l
	}
	countA4K := func(l []string) (n int) {
		for _, p := range l {
			if isAnime4KPath(p) {
				n++
			}
		}
		return
	}

	// 1. Anime4K + SDR→HDR + Intel VSR (the filter runs as plain D3D11
	// scaling on other GPUs, so it can be added anywhere).
	if err := c.ApplyEnhance(Enhance{Anime4K: "a", SdrToHdr: true, SdrToHdrPeak: 600, IntelVSR: true}); err != nil {
		t.Fatal(err)
	}
	l := shaderList()
	if countA4K(l) != 6 || len(l) != 8 {
		t.Fatalf("shaders after enable: %v", l)
	}
	if get("inverse-tone-mapping") != "true" || get("tone-mapping") != `"spline"` || get("target-peak") != `"600"` && get("target-peak") != "600" {
		t.Fatalf("sdr→hdr props: itm=%s tm=%s peak=%s", get("inverse-tone-mapping"), get("tone-mapping"), get("target-peak"))
	}
	if vf := get("vf"); !strings.Contains(vf, `"mpgvpp"`) || !strings.Contains(vf, `"intel"`) || !strings.Contains(vf, `"2.00"`) && !strings.Contains(vf, `"2"`) {
		t.Fatalf("vf: %s", vf)
	}

	// 2. The controller sends its own shader list: Anime4K comes back.
	c.syncShaders()
	if n := countA4K(shaderList()); n != 0 {
		t.Logf("controller list kept %d Anime4K entries", n)
	}
	c.syncEnhance(c.enhRun(), false)
	if l := shaderList(); countA4K(l) != 6 || len(l) != 8 {
		t.Fatalf("shaders after controller list: %v", l)
	}

	// 3. An HDR film on an SDR output: SDR→HDR lets go, HDR→SDR takes over.
	c.snap.Transfer = "pq"
	c.targetGamma = "bt.1886"
	if err := c.ApplyEnhance(Enhance{HdrCurve: "bt.2446a", HdrContrast: 0.6, HdrHighlights: "film", HdrSaturation: 10}); err != nil {
		t.Fatal(err)
	}
	if get("inverse-tone-mapping") != "false" || get("target-peak") != `"auto"` || get("tone-mapping") != `"bt.2446a"` ||
		!strings.HasPrefix(get("hdr-contrast-recovery"), "0.6") || !strings.HasPrefix(get("hdr-film-strength"), "0.8") || !strings.HasPrefix(get("saturation"), "10") {
		t.Fatalf("hdr→sdr props: itm=%s peak=%s tm=%s cr=%s fs=%s sat=%s", get("inverse-tone-mapping"), get("target-peak"),
			get("tone-mapping"), get("hdr-contrast-recovery"), get("hdr-film-strength"), get("saturation"))
	}
	if l := shaderList(); countA4K(l) != 0 || len(l) != 2 {
		t.Fatalf("shaders after Anime4K off: %v", l)
	}
	if vf := get("vf"); strings.Contains(vf, "mpgvpp") {
		t.Fatalf("vf after VSR off: %s", vf)
	}

	// 4. All off: everything back to the controller's.
	if err := c.ApplyEnhance(Enhance{}); err != nil {
		t.Fatal(err)
	}
	if get("tone-mapping") != `"bt.2390"` || !strings.HasPrefix(get("saturation"), "0") || !strings.HasPrefix(get("hdr-film-strength"), "0.3") || !strings.HasPrefix(get("hdr-contrast-recovery"), "0") {
		t.Fatalf("restore: tm=%s sat=%s fs=%s cr=%s", get("tone-mapping"), get("saturation"), get("hdr-film-strength"), get("hdr-contrast-recovery"))
	}
}
