//go:build !windows && !darwin

package service

import (
	"path/filepath"

	"github.com/egoist/mygo"
)

func revealInFileManager(path string) error {
	return mygo.Shell.OpenPath(filepath.Dir(filepath.Clean(path)))
}
