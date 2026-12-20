//go:build windows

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

	"golang.org/x/sys/windows"
)

// HelperFlag starts MyPlayerGO.exe as the update helper (main handles it
// before anything else): a copy of the exe, run from the download folder,
// that waits for the app to quit, runs the installer silently over the
// app's folder and starts the app again.
const HelperFlag = "--apply-update"

// ResultFile, beside the installer, is what the helper reports.
const ResultFile = "result.json"

// Result is the helper's report, read by the next launch.
type Result struct {
	Version string    `json:"version"`
	Code    int       `json:"code"`
	Error   string    `json:"error,omitempty"`
	Time    time.Time `json:"time"`
}

// CanSelfUpdate reports whether this platform supports in-place updates
// (gated further by appLayout.Installed on Windows).
func CanSelfUpdate() bool { return true }

// StartApply starts the helper for installer (already verified against sum)
// and returns; the app must quit right after, the helper waits for it.
// With relaunch (重启并更新) the helper shows title and a progress bar until
// the app is back; without (a ready update installed as the app quits)
// everything runs unseen.
func StartApply(installer, sum, version string, relaunch bool, title string) error {
	if !relaunch && shuttingDown() {
		// Windows is ending the session: Setup could be killed half way.
		return errors.New("session ending")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(installer)
	helper := filepath.Join(dir, "MyPlayerGO-update.exe")
	if err := copyExe(exe, helper); err != nil {
		// An old helper may still be running (or held by a scanner).
		helper = filepath.Join(dir, "MyPlayerGO-update-"+strconv.Itoa(os.Getpid())+".exe")
		if err := copyExe(exe, helper); err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Join(dir, ResultFile))
	cmd := exec.Command(helper, HelperFlag,
		"--installer", installer,
		"--app", exe,
		"--pid", strconv.Itoa(os.Getpid()),
		"--sha256", sum,
		"--version", version,
		"--relaunch", strconv.FormatBool(relaunch),
		"--title", title)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func copyExe(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// RunHelper is the helper process (args after HelperFlag). It returns the
// process exit code.
func RunHelper(args []string) int {
	opt := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		opt[strings.TrimPrefix(args[i], "--")] = args[i+1]
	}
	installer, app, sum, version := opt["installer"], opt["app"], opt["sha256"], opt["version"]
	again := opt["relaunch"] != "false"
	var win *progressWindow
	if again && opt["title"] != "" {
		win = showProgress(opt["title"])
		defer win.close()
	}
	pid, _ := strconv.Atoi(opt["pid"])
	if !filepath.IsAbs(installer) || !filepath.IsAbs(app) || !strings.EqualFold(filepath.Ext(app), ".exe") || pid <= 0 {
		return 2
	}
	dir := filepath.Dir(installer)
	logf, _ := os.OpenFile(filepath.Join(dir, "update.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	logLine := func(format string, a ...any) {
		if logf != nil {
			fmt.Fprintf(logf, "%s "+format+"\r\n", append([]any{time.Now().Format(time.RFC3339)}, a...)...)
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

	// Wait for the app to quit (it does right after starting us). Inno
	// Setup closes whatever still holds its files (another player window).
	if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)); err == nil {
		ev, _ := windows.WaitForSingleObject(h, 60_000)
		windows.CloseHandle(h)
		if ev != windows.WAIT_OBJECT_0 {
			logLine("app still running after 60 s, installing anyway")
		}
	}

	// Check the installer again: it must still be the file that was verified.
	if got, err := FileSHA256(installer); err != nil || !strings.EqualFold(got, sum) {
		logLine("installer checksum mismatch (%v)", err)
		report(-1, "checksum")
		if again {
			relaunch(app)
		}
		return 4
	}

	appDir := filepath.Dir(app)
	log := filepath.Join(dir, "install.log")
	// Our window shows the progress; without one, Setup's own does.
	mode := "/VERYSILENT"
	if again && (win == nil || win.hwnd == 0) {
		mode = "/SILENT"
	}
	cmdline := fmt.Sprintf(`"%s" %s /SP- /SUPPRESSMSGBOXES /NORESTART /NOCANCEL /CLOSEAPPLICATIONS /FORCECLOSEAPPLICATIONS /UPDATE /DIR="%s" /LOG="%s"`, installer, mode, appDir, log)
	cmd := exec.Command(installer)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdline}
	start := time.Now()
	stop := make(chan struct{})
	if win != nil {
		// The bar follows the files Setup has written.
		total := countFiles(appDir)
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(150 * time.Millisecond):
				}
				if n := installedSoFar(log); n > 0 && total > 0 {
					win.set(float64(n) / float64(total))
				}
			}
		}()
	}
	_ = os.Remove(log)
	err := cmd.Run()
	close(stop)
	code := 0
	if err != nil {
		code = -1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	logLine("installer exited %d after %s (%v)", code, time.Since(start).Round(time.Millisecond), err)
	if code == 0 {
		for range 20 {
			if err := os.Remove(installer); err == nil || os.IsNotExist(err) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		report(0, "")
	} else {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		report(code, msg)
	}
	if again {
		if win != nil {
			win.set(1)
		}
		relaunch(app)
		// Until the new version's window is up.
		time.Sleep(1500 * time.Millisecond)
	}
	return code
}

var procGetSystemMetrics = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")

// shuttingDown reports whether the session is logging off or shutting down.
func shuttingDown() bool {
	const smShuttingDown = 0x2000
	r, _, _ := procGetSystemMetrics.Call(smShuttingDown)
	return r != 0
}

// relaunch starts the app again, as the user would.
func relaunch(app string) {
	cmd := exec.Command(app)
	cmd.Dir = filepath.Dir(app)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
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
