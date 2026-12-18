package i18n

import (
	"fmt"
	"sync"
)

const (
	ZhCN = "zh-CN"
	EnUS = "en-US"
)

// catalogs maps each supported language tag to its message table.
// To add a new language, add a <lang>.go catalogue file and register it here.
var catalogs = map[string]map[string]string{
	ZhCN: zhCN,
	EnUS: enUS,
}

var (
	langMu  sync.RWMutex
	curLang = ZhCN
)

// Normalize turns an arbitrary language string into a supported tag (default zh-CN).
func Normalize(lang string) string {
	if _, ok := catalogs[lang]; ok {
		return lang
	}
	return ZhCN
}

// SetLang sets the active language used by T.
func SetLang(lang string) {
	n := Normalize(lang)
	langMu.Lock()
	curLang = n
	langMu.Unlock()
}

// Lang returns the active language tag.
func Lang() string {
	langMu.RLock()
	l := curLang
	langMu.RUnlock()
	return l
}

// T looks up key in the active language (falling back to zh-CN, then key) and
// formats it with fmt.Sprintf when args are provided.
func T(key string, args ...any) string {
	return TLang(Lang(), key, args...)
}

// TLang looks up key in the specified language.
func TLang(lang, key string, args ...any) string {
	cat := catalogs[Normalize(lang)]
	tmpl, ok := cat[key]
	if !ok {
		tmpl, ok = zhCN[key]
	}
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(tmpl, args...)
	}
	return tmpl
}

// Has reports whether key exists in the catalogue for lang.
func Has(lang, key string) bool {
	cat := catalogs[Normalize(lang)]
	_, ok := cat[key]
	return ok
}

// Error creates a sentinel-friendly error whose Error() string resolves key
// lazily against the active language, so package-level errors follow live
// language switches while still working with errors.Is.
type Error string

func (e Error) Error() string { return T(string(e)) }
