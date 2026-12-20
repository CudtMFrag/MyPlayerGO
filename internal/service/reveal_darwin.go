//go:build darwin

package service

import (
	"os/exec"
	"path/filepath"
)

func revealInFileManager(path string) error {
	return exec.Command("open", "-R", filepath.Clean(path)).Start()
}
