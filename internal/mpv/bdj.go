package mpv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// BDJStatus describes whether the Blu-ray Java (BD-J) menu runtime is ready.
// HDMV menus work inside libbluray without Java; BD-J discs (most modern 4K
// UHD Blu-rays) need both a 64-bit Java runtime (jvm.dll) and
// libbluray-j2se-<version>.jar.
type BDJStatus struct {
	Ready         bool   `json:"ready"`
	JarReady      bool   `json:"jarReady"`
	JavaReady     bool   `json:"javaReady"`
	JavaHome      string `json:"javaHome,omitempty"`
	JavaSource    string `json:"javaSource"` // "builtin" | "custom" | "system" | "none"
	JavaVersion   string `json:"javaVersion,omitempty"`
	JarPath       string `json:"jarPath,omitempty"`
	RuntimeSizeMB int    `json:"runtimeSizeMb,omitempty"`
}

func hasJVMDLL(home string) bool {
	return hasJVMForPlatform(home, runtime.GOOS+"-"+runtime.GOARCH)
}

func hasJVMForPlatform(home, platform string) bool {
	if home == "" {
		return false
	}
	var rels []string
	switch {
	case platform == "" || strings.HasPrefix(platform, "windows"):
		rels = []string{
			filepath.Join("bin", "server", "jvm.dll"),
			filepath.Join("bin", "client", "jvm.dll"),
			filepath.Join("jre", "bin", "server", "jvm.dll"),
		}
	case strings.HasPrefix(platform, "darwin"):
		rels = []string{
			filepath.Join("lib", "server", "libjvm.dylib"),
			filepath.Join("Contents", "Home", "lib", "server", "libjvm.dylib"),
			filepath.Join("jre", "lib", "server", "libjvm.dylib"),
		}
	default:
		rels = []string{
			filepath.Join("lib", "server", "libjvm.so"),
			filepath.Join("jre", "lib", "server", "libjvm.so"),
		}
	}
	for _, rel := range rels {
		if _, err := os.Stat(filepath.Join(home, rel)); err == nil {
			return true
		}
	}
	return false
}

func normalizeJavaHome(home string) string {
	if runtime.GOOS != "darwin" || home == "" {
		return home
	}
	if _, err := os.Stat(filepath.Join(home, "lib", "server", "libjvm.dylib")); err == nil {
		return home
	}
	inner := filepath.Join(home, "Contents", "Home")
	if _, err := os.Stat(filepath.Join(inner, "lib", "server", "libjvm.dylib")); err == nil {
		return inner
	}
	return home
}

func readJavaReleaseVersion(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, "release"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "JAVA_VERSION=") {
			v := strings.Trim(strings.TrimPrefix(line, "JAVA_VERSION="), `"`)
			return v
		}
	}
	return ""
}

func dirSizeMB(dir string) int {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	if total <= 0 {
		return 0
	}
	return int((total + (1<<20 - 1)) >> 20)
}

// BDJDir is where the 蓝光菜单 extension keeps the runtime once downloaded:
// <data>\extensions\bdj (libbluray's jars and a jre folder).
func BDJDir(dataDir string) string { return filepath.Join(dataDir, "extensions", "bdj") }

// LegacyBDJDir is runtime\bdj of builds that bundled the runtime (the
// portable folder, an installation of 0.1.0); "" when it isn't there.
func LegacyBDJDir(portableRoot string) string {
	d := filepath.Join(portableRoot, "runtime", "bdj")
	if BDJValid(d) {
		return d
	}
	return ""
}

// BDJValid reports a complete runtime folder for the current platform:
// a libbluray-j2se jar and a 64-bit JRE in jre/.
func BDJValid(dir string) bool {
	return BDJValidForPlatform(dir, runtime.GOOS+"-"+runtime.GOARCH)
}

// BDJValidForPlatform reports a complete BD-J runtime folder for platform.
func BDJValidForPlatform(dir, platform string) bool {
	jars, _ := filepath.Glob(filepath.Join(dir, "libbluray-j2se-*.jar"))
	return len(jars) > 0 && hasJVMForPlatform(filepath.Join(dir, "jre"), platform)
}

// BDJInstalled reports the extension's runtime in the data folder or the
// legacy runtime\bdj.
func BDJInstalled(dataDir, portableRoot string) bool {
	return BDJValid(BDJDir(dataDir)) || LegacyBDJDir(portableRoot) != ""
}

// bdjRoots are the runtime folders, in order of preference.
func bdjRoots(dataDir, portableRoot string) []string {
	return []string{BDJDir(dataDir), filepath.Join(portableRoot, "runtime", "bdj")}
}

func locateBDJJar(roots []string, portableRoot string) string {
	dirs := append(append([]string(nil), roots...), filepath.Join(portableRoot, "runtime", "mpv"))
	for _, d := range dirs {
		matches, _ := filepath.Glob(filepath.Join(d, "libbluray-j2se-*.jar"))
		if len(matches) > 0 {
			return matches[0]
		}
		p := filepath.Join(d, "libbluray.jar")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// DetectBDJ locates the BD-J JAR and Java runtime (custom > the 蓝光菜单
// extension's JRE (data folder, then the legacy runtime\bdj) > JAVA_HOME >
// common Windows JDK/JRE folders).
func DetectBDJ(dataDir, portableRoot, customJavaHome string) BDJStatus {
	st := BDJStatus{JavaSource: "none"}
	roots := bdjRoots(dataDir, portableRoot)
	if jar := locateBDJJar(roots, portableRoot); jar != "" {
		st.JarReady = true
		st.JarPath = jar
	}
	custom := strings.TrimSpace(customJavaHome)
	builtin := ""
	for _, r := range roots {
		if hasJVMDLL(filepath.Join(r, "jre")) {
			builtin = r
			break
		}
	}

	switch {
	case custom != "" && hasJVMDLL(custom):
		st.JavaReady = true
		st.JavaHome = custom
		st.JavaSource = "custom"
	case builtin != "":
		st.JavaReady = true
		st.JavaHome = filepath.Join(builtin, "jre")
		st.JavaSource = "builtin"
		st.RuntimeSizeMB = dirSizeMB(builtin)
	case hasJVMDLL(os.Getenv("JAVA_HOME")):
		st.JavaReady = true
		st.JavaHome = os.Getenv("JAVA_HOME")
		st.JavaSource = "system"
	default:
		// Probe standard 64-bit OS Java install roots.
		var roots []string
		if runtime.GOOS == "darwin" {
			roots = []string{"/Library/Java/JavaVirtualMachines"}
			if h, err := os.UserHomeDir(); err == nil && h != "" {
				roots = append(roots, filepath.Join(h, "Library", "Java", "JavaVirtualMachines"))
			}
			for _, direct := range []string{
				"/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home",
				"/opt/homebrew/opt/openjdk/libexec/openjdk.jdk/Contents/Home",
			} {
				if hasJVMDLL(direct) {
					st.JavaReady = true
					st.JavaHome = direct
					st.JavaSource = "system"
					break
				}
			}
		} else {
			roots = []string{
				`C:\Program Files\Eclipse Adoptium`,
				`C:\Program Files\Java`,
				`C:\Program Files\Microsoft`,
				`C:\Program Files\Zulu`,
			}
		}
		for _, base := range roots {
			if st.JavaReady {
				break
			}
			ents, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if !e.IsDir() {
					continue
				}
				cand := filepath.Join(base, e.Name())
				if hasJVMDLL(cand) {
					st.JavaReady = true
					st.JavaHome = cand
					st.JavaSource = "system"
					break
				}
			}
			if st.JavaReady {
				break
			}
		}
	}
	if st.JavaReady {
		st.JavaHome = normalizeJavaHome(st.JavaHome)
		st.JavaVersion = readJavaReleaseVersion(st.JavaHome)
	}
	st.Ready = st.JarReady && st.JavaReady
	return st
}

// bdjEnv returns environment variables that configure libbluray's BD-J JVM
// and keep its persistent/cache storage inside the portable data directory.
func (c *Controller) bdjEnv(customJavaHome string) []string {
	st := DetectBDJ(c.dataDir(), c.portableRoot, customJavaHome)
	out := make([]string, 0, 4)
	if st.JavaHome != "" {
		out = append(out, "JAVA_HOME="+st.JavaHome)
	}
	if st.JarPath != "" {
		out = append(out, "LIBBLURAY_CP="+st.JarPath)
	}
	if c.store != nil && c.store.DataDir != "" {
		cacheDir := filepath.Join(c.store.DataDir, "bdj", "cache")
		persistDir := filepath.Join(c.store.DataDir, "bdj", "persist")
		_ = os.MkdirAll(cacheDir, 0o755)
		_ = os.MkdirAll(persistDir, 0o755)
		out = append(out, "LIBBLURAY_CACHE_ROOT="+cacheDir, "LIBBLURAY_PERSISTENT_ROOT="+persistDir)
	}
	return out
}

// BDJStatus reports the live status of the Blu-ray Java runtime.
func (c *Controller) BDJStatus() BDJStatus {
	custom := ""
	if c.store != nil {
		custom = c.store.Snapshot().Settings.JavaHomePath
	}
	return DetectBDJ(c.dataDir(), c.portableRoot, custom)
}
