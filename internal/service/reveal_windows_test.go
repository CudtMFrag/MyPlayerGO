//go:build windows

package service

import "testing"

func TestRevealCmdLine(t *testing.T) {
	if got, want := revealCmdLine(`D:/Films/A, b (2010)/A b.mkv`), `explorer.exe /select,"D:\Films\A, b (2010)\A b.mkv"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
