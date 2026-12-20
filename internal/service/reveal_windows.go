//go:build windows

package service

import (
	"os/exec"
	"path/filepath"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

func revealInFileManager(path string) error {
	cmd := exec.Command("explorer.exe", "/select,"+filepath.Clean(path))
	sysproc.Background(cmd, false, 0)
	return cmd.Start()
}
