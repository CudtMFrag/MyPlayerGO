//go:build !windows && !darwin

package update

import (
	"errors"
	"time"
)

const HelperFlag = "--apply-update"

const ResultFile = "result.json"

type Result struct {
	Version string    `json:"version"`
	Code    int       `json:"code"`
	Error   string    `json:"error,omitempty"`
	Time    time.Time `json:"time"`
}

func CanSelfUpdate() bool { return false }

func StartApply(installer, sum, version string, relaunch bool, title string) error {
	return errors.New("updates are not supported on this platform")
}

func RunHelper(args []string) int { return 2 }

func ReadResult(dir string) (Result, bool) { return Result{}, false }
