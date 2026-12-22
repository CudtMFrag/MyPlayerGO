//go:build windows

package service

import (
	"os/exec"
	"path/filepath"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

func revealInFileManager(path string) error {
	cmd := exec.Command("explorer.exe")
	sysproc.Background(cmd, false, 0)
	cmd.SysProcAttr.CmdLine = revealCmdLine(path)
	return cmd.Start()
}

// revealCmdLine quotes the path alone. Explorer reads its command line
// itself: with the whole argument quoted ("/select,C:\a b.mkv", what
// os/exec makes of a path with blanks) it opens Documents instead.
func revealCmdLine(path string) string {
	return `explorer.exe /select,"` + filepath.Clean(path) + `"`
}
