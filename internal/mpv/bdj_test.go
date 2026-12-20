package mpv

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func testJVMLibPath(home string) string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(home, "bin", "server", "jvm.dll")
	case "darwin":
		return filepath.Join(home, "lib", "server", "libjvm.dylib")
	default:
		return filepath.Join(home, "lib", "server", "libjvm.so")
	}
}

// fakeBDJ lays out a runtime folder (a jar and a JRE) in dir.
func fakeBDJ(t *testing.T, bdjDir, ver string) {
	t.Helper()
	jvmPath := testJVMLibPath(filepath.Join(bdjDir, "jre"))
	if err := os.MkdirAll(filepath.Dir(jvmPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdjDir, "libbluray-j2se-1.5.1.jar"), []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jvmPath, []byte("jvm"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdjDir, "jre", "release"), []byte("JAVA_VERSION=\""+ver+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectBDJ(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	// The legacy runtime\bdj of a build that bundled it.
	fakeBDJ(t, filepath.Join(root, "runtime", "bdj"), "17.0.21")
	if !BDJInstalled(data, root) || LegacyBDJDir(root) == "" {
		t.Fatal("legacy runtime counts as installed")
	}

	st := DetectBDJ(data, root, "")
	if !st.Ready || !st.JarReady || !st.JavaReady {
		t.Fatalf("expected Ready=true, got %+v", st)
	}
	if st.JavaSource != "builtin" {
		t.Fatalf("expected JavaSource=builtin, got %q", st.JavaSource)
	}
	if st.JavaVersion != "17.0.21" {
		t.Fatalf("expected JavaVersion=17.0.21, got %q", st.JavaVersion)
	}

	// Custom JAVA_HOME takes priority over builtin.
	custom := t.TempDir()
	customJVM := testJVMLibPath(custom)
	_ = os.MkdirAll(filepath.Dir(customJVM), 0o755)
	_ = os.WriteFile(customJVM, []byte("jvm"), 0o644)
	_ = os.WriteFile(filepath.Join(custom, "release"), []byte("JAVA_VERSION=\"17.0.9\"\n"), 0o644)
	st2 := DetectBDJ(data, root, custom)
	if st2.JavaSource != "custom" || st2.JavaHome != custom || st2.JavaVersion != "17.0.9" {
		t.Fatalf("expected custom override, got %+v", st2)
	}

	// The downloaded extension in the data folder wins over the legacy one.
	fakeBDJ(t, BDJDir(data), "17.0.30")
	st3 := DetectBDJ(data, root, "")
	if st3.JavaHome != filepath.Join(BDJDir(data), "jre") || st3.JavaVersion != "17.0.30" || filepath.Dir(st3.JarPath) != BDJDir(data) {
		t.Fatalf("expected the data folder's runtime, got %+v", st3)
	}

	// Nothing anywhere: not installed, not ready.
	empty := t.TempDir()
	if BDJInstalled(filepath.Join(empty, "data"), empty) || DetectBDJ(filepath.Join(empty, "data"), empty, "").JarReady {
		t.Fatal("no runtime: not installed")
	}
}

func TestMergeEnvCaseInsensitive(t *testing.T) {
	base := []string{"PATH=C:\\Windows", "java_home=C:\\OldJava", "OTHER=1"}
	got := mergeEnv(base, []string{"JAVA_HOME=C:\\NewJava", "LIBBLURAY_CP=foo.jar"})
	seenJava := 0
	foundNew := false
	foundCP := false
	for _, kv := range got {
		if kv == "JAVA_HOME=C:\\NewJava" {
			foundNew = true
			seenJava++
		} else if kv == "java_home=C:\\OldJava" {
			seenJava++
		} else if kv == "LIBBLURAY_CP=foo.jar" {
			foundCP = true
		}
	}
	if !foundNew || !foundCP || seenJava != 1 {
		t.Fatalf("unexpected merged env: %v", got)
	}
}
