// Package buildinfo holds what the build stamps into the executable.
package buildinfo

import "strings"

// Version is the app's version. The build scripts set it from the VERSION
// file at the repository root (the only place it is written down):
//
//	-ldflags "-X github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo.Version=0.1.0"
//
// A plain `go build` leaves "dev", which never updates itself.
var Version = "dev"

// Repo is the project's GitHub repository (owner/name).
const Repo = "WhiteBr1ck/MyPlayerGO"

// RepoURL is the project page.
const RepoURL = "https://github.com/" + Repo

// IsRelease reports whether Version is a real version (x.y.z[-pre]) rather
// than a development build.
func IsRelease() bool {
	v := strings.TrimPrefix(Version, "v")
	return v != "" && v != "dev" && v[0] >= '0' && v[0] <= '9'
}
