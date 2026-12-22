//go:build !windows

package sysproc

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// tiedScript runs the program and ends it once the process that started it
// is gone (macOS has no job objects), or when told to.
const tiedScript = `parent=$1; shift
"$@" & child=$!
trap 'kill $child 2>/dev/null; wait $child; exit' TERM INT HUP
while kill -0 $parent 2>/dev/null && kill -0 $child 2>/dev/null; do sleep 1; done
kill $child 2>/dev/null
wait $child`

// Tied prepares cmd to end with this process, even after a crash: start it
// with StartTied and end it with KillTied.
func Tied(cmd *exec.Cmd) *exec.Cmd {
	args := append([]string{"-c", tiedScript, "sh", strconv.Itoa(os.Getpid()), cmd.Path}, cmd.Args[1:]...)
	t := exec.Command("/bin/sh", args...)
	t.Dir, t.Env = cmd.Dir, cmd.Env
	t.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return t
}

// StartTied starts a command Tied prepared.
func StartTied(cmd *exec.Cmd) error { return cmd.Start() }

// KillTied ends it, the script and the program.
func KillTied(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
