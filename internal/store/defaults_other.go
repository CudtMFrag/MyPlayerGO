//go:build !darwin

package store

func defaultFallbackFont() string { return "Microsoft YaHei" }

func defaultHwdecMode() string { return "d3d11va" }

func normalizeFallbackFont(f string) string {
	if f == "" {
		return defaultFallbackFont()
	}
	return f
}

func normalizeHwdecMode(m string) string { return m }
