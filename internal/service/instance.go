package service

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

// Multiple players (Settings.MultiInstance): a file played from the library
// while another plays opens in a new process of its own, a player only
// (standalone), so each has its own mpv and window. That process reads the
// saved state and never writes it (store.ReadOnly): two processes writing
// one state file would undo each other. It hands its history to the main
// process instead, and reports what it plays to the library window's mini
// player (instance_link.go).

// InstanceFlag starts a process as an extra player; InstanceReqFlag carries
// its play request (base64 JSON).
const (
	InstanceFlag    = "--player-instance"
	InstanceReqFlag = "--play-request="
)

// ParseInstanceArgs reports whether args start an extra player, with its
// request.
func ParseInstanceArgs(args []string) (mpv.PlayRequest, bool) {
	inst := false
	var req mpv.PlayRequest
	for _, a := range args {
		switch {
		case a == InstanceFlag:
			inst = true
		case strings.HasPrefix(a, InstanceReqFlag):
			if b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(a, InstanceReqFlag)); err == nil {
				_ = json.Unmarshal(b, &req)
			}
		}
	}
	return req, inst && req.Path != ""
}

// SetInstance marks this process as an extra player.
func (a *AppAPI) SetInstance() {
	a.mu.Lock()
	a.instance = true
	a.standaloneApp = true
	a.mu.Unlock()
	a.startInstanceLink()
}

func (a *AppAPI) isInstance() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.instance
}

// spawnPlayer opens req in a new player process, when multiple players are
// allowed and one already plays. It reports whether it did.
func (a *AppAPI) spawnPlayer(req mpv.PlayRequest) bool {
	if !req.NewWindow || a.isInstance() || !a.store.Snapshot().Settings.MultiInstance {
		return false
	}
	if len(a.playerWindows()) == 0 || !a.mpv.Snapshot().Running {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	req.NewWindow = false
	req.Standalone = true
	b, err := json.Marshal(req)
	if err != nil {
		return false
	}
	cmd := exec.Command(exe, InstanceFlag, InstanceReqFlag+base64.StdEncoding.EncodeToString(b))
	sysproc.Background(cmd, false, 0)
	cmd.Env = os.Environ()
	if h := a.instanceHub(); h != nil {
		_, env := h.spawnEnv()
		cmd.Env = append(cmd.Env, env)
	}
	if dir := os.Getenv("MPG_DEBUG_DIR"); dir != "" {
		// The debug bridge (testing only): each extra player gets its own
		// folder, else every process would run the same scripts.
		sub := filepath.Join(dir, "player-"+strconv.Itoa(int(spawnSeq.Add(1))))
		_ = os.MkdirAll(sub, 0o755)
		cmd.Env = append(cmd.Env, "MPG_DEBUG_DIR="+sub)
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}

// spawnSeq numbers the extra players' debug bridge folders.
var spawnSeq atomic.Int32
