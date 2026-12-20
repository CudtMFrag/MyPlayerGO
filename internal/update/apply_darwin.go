//go:build darwin

package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// HelperFlag starts the update helper binary (handled by cmd/myplayergo before
// starting the GUI).
const HelperFlag = "--apply-update"

// ResultFile, beside the downloaded archive, records the helper's result.
const ResultFile = "result.json"

// Result is the helper's report, read by the next launch.
type Result struct {
	Version string    `json:"version"`
	Code    int       `json:"code"`
	Error   string    `json:"error,omitempty"`
	Time    time.Time `json:"time"`
}

// AppBundlePath returns the enclosing ".app" bundle path when exe runs from
// "<bundle>.app/Contents/MacOS/<binary>".
func AppBundlePath(exe string) (string, bool) {
	clean := filepath.Clean(exe)
	macosDir := filepath.Dir(clean)
	contentsDir := filepath.Dir(macosDir)
	appDir := filepath.Dir(contentsDir)
	if filepath.Base(macosDir) != "MacOS" || filepath.Base(contentsDir) != "Contents" || !strings.HasSuffix(appDir, ".app") {
		return "", false
	}
	return appDir, true
}

// CanSelfUpdate reports whether the running process is inside a writable .app
// bundle that can be replaced in place.
func CanSelfUpdate() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	appDir, ok := AppBundlePath(exe)
	if !ok {
		return false
	}
	return dirWritable(filepath.Dir(appDir))
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".myplayergo-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// StartApply copies the running binary into the update directory and spawns it
// detached to wait for this process to exit, verify the archive's SHA-256,
// replace the .app bundle atomically, and optionally relaunch it.
func StartApply(archive, sum, version string, relaunch bool, title string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	appDir, ok := AppBundlePath(exe)
	if !ok {
		return errors.New("not running from an .app bundle")
	}
	if !dirWritable(filepath.Dir(appDir)) {
		return errors.New("application directory is not writable")
	}
	dir := filepath.Dir(archive)
	helper := filepath.Join(dir, "MyPlayerGO-update")
	if err := copyHelperExe(exe, helper); err != nil {
		helper = filepath.Join(dir, "MyPlayerGO-update-"+strconv.Itoa(os.Getpid()))
		if err := copyHelperExe(exe, helper); err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Join(dir, ResultFile))
	cmd := exec.Command(helper, HelperFlag,
		"--installer", archive,
		"--app", appDir,
		"--pid", strconv.Itoa(os.Getpid()),
		"--sha256", sum,
		"--version", version,
		"--relaunch", strconv.FormatBool(relaunch),
		"--title", title,
	)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func copyHelperExe(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// RunHelper executes the detached macOS update helper (args after HelperFlag).
func RunHelper(args []string) int {
	opt := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		opt[strings.TrimPrefix(args[i], "--")] = args[i+1]
	}
	archive, appDir, sum, version := opt["installer"], opt["app"], opt["sha256"], opt["version"]
	again := opt["relaunch"] != "false"
	pid, _ := strconv.Atoi(opt["pid"])
	if !filepath.IsAbs(archive) || !filepath.IsAbs(appDir) || !strings.HasSuffix(appDir, ".app") || pid <= 0 {
		return 2
	}
	dir := filepath.Dir(archive)
	logf, _ := os.OpenFile(filepath.Join(dir, "update.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	logLine := func(format string, a ...any) {
		if logf != nil {
			fmt.Fprintf(logf, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, a...)...)
		}
	}
	defer func() {
		if logf != nil {
			logf.Close()
		}
	}()
	report := func(code int, msg string) {
		raw, _ := json.Marshal(Result{Version: version, Code: code, Error: msg, Time: time.Now()})
		_ = os.WriteFile(filepath.Join(dir, ResultFile), raw, 0o644)
	}
	logLine("helper for %s: waiting for pid %d", version, pid)

	// Wait up to 60 s for the parent app process to exit.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Re-verify the archive digest before replacing the bundle.
	if got, err := FileSHA256(archive); err != nil || !strings.EqualFold(got, sum) {
		logLine("archive checksum mismatch (got %q, err %v)", got, err)
		report(-1, "checksum")
		if again {
			relaunchBundle(appDir)
		}
		return 4
	}

	parentDir := filepath.Dir(appDir)
	stageDir, err := os.MkdirTemp(parentDir, ".MyPlayerGO-stage-*")
	if err != nil {
		logLine("create stage dir: %v", err)
		report(5, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 5
	}
	defer os.RemoveAll(stageDir)

	mountDir, err := os.MkdirTemp(dir, ".MyPlayerGO-mount-*")
	if err != nil {
		logLine("create mount dir: %v", err)
		report(5, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 5
	}
	defer os.RemoveAll(mountDir)

	// Attach the .dmg read-only and hidden, copy the .app out with ditto
	// (preserving permissions, symlinks, and signatures), then detach.
	attachCmd := exec.Command("/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mountDir, archive)
	if out, err := attachCmd.CombinedOutput(); err != nil {
		logLine("hdiutil attach failed: %v (%s)", err, strings.TrimSpace(string(out)))
		report(6, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 6
	}
	attached := true
	detach := func() {
		if !attached {
			return
		}
		attached = false
		if err := exec.Command("/usr/bin/hdiutil", "detach", mountDir).Run(); err != nil {
			_ = exec.Command("/usr/bin/hdiutil", "detach", "-force", mountDir).Run()
		}
	}
	defer detach()

	mountedApp, err := findExtractedApp(mountDir)
	if err != nil {
		logLine("locate app in disk image: %v", err)
		report(7, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 7
	}
	newApp := filepath.Join(stageDir, filepath.Base(mountedApp))
	copyCmd := exec.Command("/usr/bin/ditto", mountedApp, newApp)
	if out, err := copyCmd.CombinedOutput(); err != nil {
		logLine("ditto copy failed: %v (%s)", err, strings.TrimSpace(string(out)))
		report(6, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 6
	}
	detach()
	if !isValidAppBundle(newApp) {
		logLine("copied app bundle invalid: %s", newApp)
		report(7, "invalid app bundle")
		if again {
			relaunchBundle(appDir)
		}
		return 7
	}
	// Clear quarantine attribute if present so the updated bundle launches cleanly.
	_ = exec.Command("/usr/bin/xattr", "-dr", "com.apple.quarantine", newApp).Run()

	backup := filepath.Join(parentDir, fmt.Sprintf(".MyPlayerGO-backup-%d.app", os.Getpid()))
	if err := os.Rename(appDir, backup); err != nil {
		logLine("backup rename failed: %v", err)
		report(8, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 8
	}
	if err := os.Rename(newApp, appDir); err != nil {
		logLine("replace rename failed: %v; rolling back", err)
		_ = os.Rename(backup, appDir)
		report(9, err.Error())
		if again {
			relaunchBundle(appDir)
		}
		return 9
	}
	_ = os.RemoveAll(backup)
	_ = os.Remove(archive)
	report(0, "")
	logLine("updated %s to %s", appDir, version)

	if again {
		relaunchBundle(appDir)
	}
	return 0
}

func findExtractedApp(stageDir string) (string, error) {
	preferred := filepath.Join(stageDir, "MyPlayerGO.app")
	if isValidAppBundle(preferred) {
		return preferred, nil
	}
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			cand := filepath.Join(stageDir, e.Name())
			if isValidAppBundle(cand) {
				return cand, nil
			}
		}
	}
	return "", errors.New("no valid .app bundle found in archive")
}

func isValidAppBundle(appDir string) bool {
	bin := filepath.Join(appDir, "Contents", "MacOS", "MyPlayerGO")
	fi, err := os.Stat(bin)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

func relaunchBundle(appDir string) {
	// Under test harness env vars, launch the binary directly so env overrides
	// (MPG_DATA_DIR, MPG_DEBUG_DIR, MPG_APP_NAME) propagate to the relaunched app.
	if os.Getenv("MPG_DATA_DIR") != "" || os.Getenv("MPG_DEBUG_DIR") != "" || os.Getenv("MPG_APP_NAME") != "" {
		bin := filepath.Join(appDir, "Contents", "MacOS", "MyPlayerGO")
		cmd := exec.Command(bin)
		cmd.Dir = filepath.Dir(bin)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
		}
		return
	}
	cmd := exec.Command("/usr/bin/open", "-n", appDir)
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

// ReadResult reads what the helper reported in dir, if anything.
func ReadResult(dir string) (Result, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, ResultFile))
	if err != nil {
		return Result{}, false
	}
	var r Result
	if json.Unmarshal(raw, &r) != nil {
		return Result{}, false
	}
	return r, true
}
