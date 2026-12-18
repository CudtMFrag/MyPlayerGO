package extcat

import (
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.1", "1.0", true},
		{"1.0", "1.1", false},
		{"1.0", "1.0", false},
		{"1.10", "1.9", true},
		{"2.0", "1.9", true},
		{"v1.1", "1.0", true},
		// A copy installed before two-part versions is 1.0.
		{"1.1", "1.5.1", true},
		{"1.0", "1.5.1", false},
		{"1.0", "3.2.0", false},
		{"1.0", "", true},
		{"x", "1.0", false},
		{"", "", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestPackageVersionsHaveTwoParts(t *testing.T) {
	for _, p := range Packages {
		if _, ok := parseVersion(p.Version); !ok || strings.Count(p.Version, ".") != 1 {
			t.Errorf("%s: version %q", p.ID, p.Version)
		}
	}
	if got := ZipName("ext-hdr-falsecolor", "1.0"); got != "hdr-analysis-1.0.zip" {
		t.Errorf("zip name %q", got)
	}
}
