package service

// BootTheme is the theme the library window opens in, before the page has
// loaded the settings: the saved one, or Windows' app theme for "system".
func BootTheme(pref string) string {
	switch pref {
	case "light", "dark":
		return pref
	}
	if appsUseLightTheme() {
		return "light"
	}
	return "dark"
}

// WindowBackground is the window's colour in a theme (--bg-window in
// styles/tokens.css), shown until the page paints.
func WindowBackground(theme string) string {
	if theme == "dark" {
		return "#111214"
	}
	return "#ececee"
}
