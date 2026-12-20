//go:build live

package vfs

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// A disc folder on a configured server, opened by real libbluray through
// its file callbacks over the gateway's /bdfs/ route (the mpv-bdtest image
// from _scratch/bdmenu).
//
//	MPG_DATA=<data dir> MPG_LIVE_BD=smb://host/share/…/Disc (or a WebDAV URL) [MPG_LIVE_BD_SECS=60] [MPG_LIVE_BD_KEYS=…]
//	go test -tags live -run TestLiveBDMenu -v ./internal/vfs
//
// The servers are read from the active account; nothing is written there
// and no credential is printed.
func TestLiveBDMenu(t *testing.T) {
	data, disc := os.Getenv("MPG_DATA"), os.Getenv("MPG_LIVE_BD")
	if data == "" || disc == "" {
		t.Skip("MPG_DATA / MPG_LIVE_BD not set")
	}
	var acc struct {
		Active string `json:"active"`
	}
	raw, err := os.ReadFile(filepath.Join(data, "accounts", "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &acc)
	raw, err = os.ReadFile(filepath.Join(data, "accounts", acc.Active, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Servers []store.MountServer `json:"servers"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	var srv store.MountServer
	lower := strings.ToLower(disc)
	for _, s := range st.Servers {
		migrateServer(&s)
		host := strings.ToLower(EndpointOf(s).Host)
		switch {
		case s.Protocol == "SMB" && strings.HasPrefix(lower, "smb://") && strings.Contains(lower, "//"+host+"/"):
			srv = s
		case s.Protocol == "WebDAV" && strings.HasPrefix(lower, "http") && strings.Contains(lower, "//"+host+":"):
			srv = s
		}
	}
	if srv.ID == "" {
		t.Fatal("no configured SMB or WebDAV server for that address")
	}
	t.Logf("server %q (%s)", srv.Name, EndpointOf(srv).Host)
	m := store.NewManager(t.TempDir())
	_ = m.Update(func(s *store.State) { s.Servers = []store.MountServer{srv} })
	gw, err := StartGateway(m)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	base := gw.RegisterDisc(srv, disc)
	// MPG_LIVE_BD_HOLD=<seconds> [MPG_LIVE_BD_URLFILE=<file>]: only serve
	// the disc that long (its address written to the file), for a player
	// run by hand on this machine.
	if hold := os.Getenv("MPG_LIVE_BD_HOLD"); hold != "" {
		if f := os.Getenv("MPG_LIVE_BD_URLFILE"); f != "" {
			_ = os.WriteFile(f, []byte(base), 0o600)
		}
		d, _ := time.ParseDuration(hold + "s")
		t.Logf("serving %s for %v", base, d)
		time.Sleep(d)
		return
	}
	// The container reaches this machine's loopback as host.docker.internal.
	cbase := strings.Replace(base, "127.0.0.1", "host.docker.internal", 1)
	secs := os.Getenv("MPG_LIVE_BD_SECS")
	if secs == "" {
		secs = "60"
	}
	args := []string{"run", "--rm", "mpg-bdtest", cbase, secs}
	if k := os.Getenv("MPG_LIVE_BD_KEYS"); k != "" {
		args = append(args, k)
	}
	// MPG_LIVE_BD_DOCKER: another docker command line, {URL} the disc's
	// address (e.g. a patched mpv in a build container).
	if c := os.Getenv("MPG_LIVE_BD_DOCKER"); c != "" {
		args = strings.Fields(strings.ReplaceAll(c, "{URL}", cbase))
	}
	out, err := exec.Command("docker", args...).CombinedOutput()
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		t.Log(line)
	}
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
}
