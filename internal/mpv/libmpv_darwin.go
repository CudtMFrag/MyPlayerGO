//go:build darwin

package mpv

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	darwinLCNumeric  = 4 // LC_NUMERIC on macOS (<locale.h>)
	mpvEventNone     = 0
	mpvEventShutdown = 1
)

type mpvEvent struct {
	EventID       int32
	Error         int32
	ReplyUserdata uint64
	Data          unsafe.Pointer
}

type libmpvAPI struct {
	create            func() uintptr
	setOptionString   func(ctx uintptr, name, data string) int32
	initialize        func(ctx uintptr) int32
	commandAsync      func(ctx uintptr, userdata uint64, args **byte) int32
	getPropertyString func(ctx uintptr, name string) *byte
	free              func(data unsafe.Pointer)
	waitEvent         func(ctx uintptr, timeout float64) *mpvEvent
	wakeup            func(ctx uintptr)
	terminateDestroy  func(ctx uintptr)
	errorString       func(err int32) *byte
	setlocale         func(category int32, locale string) uintptr
	mainNPFn          uintptr
}

var (
	libmpvMu   sync.Mutex
	libmpvInst *libmpvAPI
	libmpvSrc  string
)

func gpuAPIArgs() []string {
	return []string{"--gpu-api=vulkan", "--gpu-context=macvk"}
}

func hwdecArg(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "d3d11va", "videotoolbox":
		return "videotoolbox"
	case "d3d11va-copy", "auto-copy", "videotoolbox-copy":
		return "videotoolbox-copy"
	case "auto":
		return "auto"
	case "software", "no", "off":
		return "no"
	default:
		return mode
	}
}

func shaderRoot(portableRoot, dataDir string) string {
	if dataDir != "" {
		return dataDir
	}
	return portableRoot
}

func locateLibmpv(portableRoot string) string {
	if env := strings.TrimSpace(os.Getenv("MPG_LIBMPV_PATH")); env != "" {
		if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
			return env
		}
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Frameworks", "libmpv.2.dylib"),
			filepath.Join(exeDir, "libmpv.2.dylib"),
		)
	}
	if portableRoot != "" {
		candidates = append(candidates,
			filepath.Join(portableRoot, "Frameworks", "libmpv.2.dylib"),
			filepath.Join(portableRoot, "runtime", "mpv", "libmpv.2.dylib"),
			filepath.Join(portableRoot, "libmpv.2.dylib"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "dist", "libmpv-macos", "lib", "libmpv.2.dylib"),
		)
	}
	candidates = append(candidates,
		"/opt/homebrew/lib/libmpv.2.dylib",
		"/usr/local/lib/libmpv.2.dylib",
	)
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
			return clean
		}
	}
	return ""
}

// configureVulkanICD points the Vulkan loader at a bundled MoltenVK ICD when
// running from an app bundle (or a Homebrew ICD if none is configured).
func configureVulkanICD() {
	if os.Getenv("VK_DRIVER_FILES") != "" || os.Getenv("VK_ICD_FILENAMES") != "" {
		return
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Resources", "vulkan", "icd.d", "MoltenVK_icd.json"),
		)
	}
	candidates = append(candidates,
		"/opt/homebrew/etc/vulkan/icd.d/MoltenVK_icd.json",
		"/opt/homebrew/share/vulkan/icd.d/MoltenVK_icd.json",
		"/usr/local/etc/vulkan/icd.d/MoltenVK_icd.json",
		"/usr/local/share/vulkan/icd.d/MoltenVK_icd.json",
	)
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
			_ = os.Setenv("VK_DRIVER_FILES", clean)
			_ = os.Setenv("VK_ICD_FILENAMES", clean)
			return
		}
	}
}

func loadLibmpv(path string) (*libmpvAPI, error) {
	libmpvMu.Lock()
	defer libmpvMu.Unlock()
	if libmpvInst != nil && libmpvSrc == path {
		return libmpvInst, nil
	}
	if path == "" {
		return nil, errors.New("libmpv: library path is empty")
	}
	configureVulkanICD()
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("libmpv: dlopen %s: %w", path, err)
	}
	libc, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("libmpv: dlopen libSystem: %w", err)
	}
	mainNP, err := purego.Dlsym(libc, "pthread_main_np")
	if err != nil {
		return nil, fmt.Errorf("libmpv: dlsym pthread_main_np: %w", err)
	}
	api := &libmpvAPI{mainNPFn: mainNP}
	purego.RegisterLibFunc(&api.create, h, "mpv_create")
	purego.RegisterLibFunc(&api.setOptionString, h, "mpv_set_option_string")
	purego.RegisterLibFunc(&api.initialize, h, "mpv_initialize")
	purego.RegisterLibFunc(&api.commandAsync, h, "mpv_command_async")
	purego.RegisterLibFunc(&api.getPropertyString, h, "mpv_get_property_string")
	purego.RegisterLibFunc(&api.free, h, "mpv_free")
	purego.RegisterLibFunc(&api.waitEvent, h, "mpv_wait_event")
	purego.RegisterLibFunc(&api.wakeup, h, "mpv_wakeup")
	purego.RegisterLibFunc(&api.terminateDestroy, h, "mpv_terminate_destroy")
	purego.RegisterLibFunc(&api.errorString, h, "mpv_error_string")
	purego.RegisterLibFunc(&api.setlocale, libc, "setlocale")
	libmpvInst = api
	libmpvSrc = path
	return api, nil
}

func (a *libmpvAPI) isMainThread() bool {
	r, _, _ := purego.SyscallN(a.mainNPFn)
	return r != 0
}

func cGoString(p *byte) string {
	if p == nil {
		return ""
	}
	var n int
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func (a *libmpvAPI) errText(code int32) string {
	if s := cGoString(a.errorString(code)); s != "" {
		return s
	}
	return fmt.Sprintf("mpv error %d", code)
}

func probeLibmpvVersion(libPath string) string {
	api, err := loadLibmpv(libPath)
	if err != nil {
		return ""
	}
	api.setlocale(darwinLCNumeric, "C")
	ctx := api.create()
	if ctx == 0 {
		return ""
	}
	defer api.terminateDestroy(ctx)
	_ = api.setOptionString(ctx, "vo", "null")
	_ = api.setOptionString(ctx, "ao", "null")
	if api.initialize(ctx) < 0 {
		return "libmpv"
	}
	p := api.getPropertyString(ctx, "mpv-version")
	if p == nil {
		return "libmpv"
	}
	defer api.free(unsafe.Pointer(p))
	return strings.TrimSpace(cGoString(p))
}

type libmpvInstance struct {
	api    *libmpvAPI
	handle uintptr

	mu         sync.Mutex
	destroying bool
	done       chan struct{}
}

func (i *libmpvInstance) pid() uint32 { return uint32(os.Getpid()) }

func (i *libmpvInstance) wait() { <-i.done }

func (i *libmpvInstance) stop() {
	i.mu.Lock()
	if !i.destroying {
		quit := []byte("quit\x00")
		argv := [2]*byte{&quit[0], nil}
		_ = i.api.commandAsync(i.handle, 0, &argv[0])
		runtime.KeepAlive(quit)
		runtime.KeepAlive(argv)
		i.api.wakeup(i.handle)
	}
	i.mu.Unlock()

	// Never block the AppKit main thread: mpv_terminate_destroy runs on the
	// event goroutine and dispatches VO teardown synchronously to the main queue.
	if i.api.isMainThread() {
		return
	}
	select {
	case <-i.done:
	case <-time.After(4 * time.Second):
	}
}

func parseOptionArg(arg string) (name, val string, ok bool) {
	if !strings.HasPrefix(arg, "--") {
		return "", "", false
	}
	rest := arg[2:]
	if rest == "" || rest == "{" || rest == "}" {
		return "", "", false
	}
	if k, v, hasEq := strings.Cut(rest, "="); hasEq {
		return k, v, true
	}
	return rest, "yes", true
}

func mpvShaderCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	appName := strings.TrimSpace(os.Getenv("MPG_APP_NAME"))
	if appName == "" {
		appName = "MyPlayerGO"
	}
	dir := filepath.Join(base, appName, "mpv-shader-cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return dir
}

func startLibmpv(libPath string, optArgs []string) (mpvProc, error) {
	api, err := loadLibmpv(libPath)
	if err != nil {
		return nil, err
	}
	if api.isMainThread() {
		return nil, errors.New("libmpv: startLibmpv must not be called on the main thread")
	}

	// libmpv requires LC_NUMERIC to be "C" before mpv_create.
	api.setlocale(darwinLCNumeric, "C")

	ctx := api.create()
	if ctx == 0 {
		return nil, errors.New("libmpv: mpv_create failed")
	}

	// Always disable user config files, terminal I/O, and unused built-in
	// scripts in-process (keep stats for ToggleOsdStats).
	_ = api.setOptionString(ctx, "config", "no")
	_ = api.setOptionString(ctx, "terminal", "no")
	_ = api.setOptionString(ctx, "ytdl", "no")
	_ = api.setOptionString(ctx, "load-auto-profiles", "no")
	_ = api.setOptionString(ctx, "load-commands", "no")
	_ = api.setOptionString(ctx, "load-console", "no")
	_ = api.setOptionString(ctx, "load-positioning", "no")
	_ = api.setOptionString(ctx, "load-select", "no")
	// config=no clears mpv's default cache path, forcing libplacebo to
	// re-compile SPIR-V shaders on every cold start unless we point it at a
	// persistent cache directory.
	if cacheDir := mpvShaderCacheDir(); cacheDir != "" {
		_ = api.setOptionString(ctx, "gpu-shader-cache", "yes")
		_ = api.setOptionString(ctx, "gpu-shader-cache-dir", cacheDir)
	}
	if logPath := strings.TrimSpace(os.Getenv("MPG_MPV_LOG")); logPath != "" {
		_ = api.setOptionString(ctx, "log-file", logPath)
		_ = api.setOptionString(ctx, "msg-level", "all=v")
	}

	var glslShaders []string
	for _, arg := range optArgs {
		name, val, ok := parseOptionArg(arg)
		if !ok {
			continue
		}
		if name == "glsl-shaders-append" {
			if val != "" {
				glslShaders = append(glslShaders, val)
			}
			continue
		}
		if rc := api.setOptionString(ctx, name, val); rc < 0 {
			// Critical options must succeed; log non-fatal option errors.
			switch name {
			case "vo", "gpu-api", "gpu-context", "input-ipc-server", "wid":
				api.terminateDestroy(ctx)
				return nil, fmt.Errorf("libmpv: set option %s=%s: %s", name, val, api.errText(rc))
			default:
				log.Printf("libmpv: option %s=%s ignored: %s", name, val, api.errText(rc))
			}
		}
	}
	if len(glslShaders) > 0 {
		joined := strings.Join(glslShaders, string(os.PathListSeparator))
		if rc := api.setOptionString(ctx, "glsl-shaders", joined); rc < 0 {
			log.Printf("libmpv: option glsl-shaders=%s ignored: %s", joined, api.errText(rc))
		}
	}

	if rc := api.initialize(ctx); rc < 0 {
		api.terminateDestroy(ctx)
		return nil, fmt.Errorf("libmpv: mpv_initialize failed: %s", api.errText(rc))
	}

	inst := &libmpvInstance{
		api:    api,
		handle: ctx,
		done:   make(chan struct{}),
	}

	// Dedicated event loop owns mpv_wait_event and mpv_terminate_destroy so
	// both run sequentially and strictly off the AppKit main thread.
	go func() {
		defer close(inst.done)
		for {
			ev := api.waitEvent(ctx, -1)
			if ev == nil {
				continue
			}
			if ev.EventID == mpvEventShutdown {
				break
			}
		}
		inst.mu.Lock()
		inst.destroying = true
		inst.mu.Unlock()
		api.terminateDestroy(ctx)
	}()

	return inst, nil
}
