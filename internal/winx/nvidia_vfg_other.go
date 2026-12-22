//go:build !windows

package winx

import "errors"

// NvidiaVfg is for Windows only.
func NvidiaVfg() NvidiaVfgHW { return NvidiaVfgHW{} }

// VerifyNvidiaSignature is for Windows only.
func VerifyNvidiaSignature(string) error { return errors.ErrUnsupported }

// HasChild is for Windows only.
func HasChild(int, string) bool { return false }

// StopProgram is for Windows only.
func StopProgram(string) error { return nil }
