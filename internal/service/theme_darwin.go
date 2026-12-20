//go:build darwin

package service

import "github.com/WhiteBr1ck/MyPlayerGO/internal/winx"

func systemLight() bool { return winx.SystemLightTheme() }
