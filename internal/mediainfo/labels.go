package mediainfo

import (
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// Every user-visible word of the report is resolved through internal/i18n
// using the current UI language.

// Label is a row key's localized name (the key itself when unknown).
func Label(key string) string {
	k := "mi.label." + key
	if i18n.Has(i18n.ZhCN, k) {
		return i18n.T(k)
	}
	return key
}

// SectionTitleName returns the localized section title for a MediaInfo track type.
func SectionTitleName(kind string) string {
	k := "mi.section." + kind
	if i18n.Has(i18n.ZhCN, k) {
		return i18n.T(k)
	}
	return kind
}

// Enum translates a field's English value; unknown values stay as they are.
func Enum(kind, v string) string {
	k := "mi.enum." + kind + "." + v
	if i18n.Has(i18n.ZhCN, k) {
		return i18n.T(k)
	}
	return v
}

// langAliases maps ISO 639 codes to their canonical mi.lang.* key suffix.
var langAliases = map[string]string{
	"zh": "zh", "chi": "zh", "zho": "zh", "zh-cn": "zh-hans", "zh-hans": "zh-hans", "chs": "zh-hans",
	"zh-tw": "zh-hant", "zh-hk": "zh-hk", "zh-hant": "zh-hant", "cht": "zh-hant", "yue": "yue", "cmn": "cmn",
	"en": "en", "eng": "en", "ja": "ja", "jpn": "ja", "ko": "ko", "kor": "ko",
	"fr": "fr", "fre": "fr", "fra": "fr", "de": "de", "ger": "de", "deu": "de",
	"es": "es", "spa": "es", "it": "it", "ita": "it", "ru": "ru", "rus": "ru",
	"pt": "pt", "por": "pt", "th": "th", "tha": "th", "vi": "vi", "vie": "vi",
	"nl": "nl", "dut": "nl", "nld": "nl", "sv": "sv", "swe": "sv", "da": "da", "dan": "da",
	"no": "no", "nor": "no", "nb": "no", "fi": "fi", "fin": "fi", "pl": "pl", "pol": "pl",
	"cs": "cs", "cze": "cs", "ces": "cs", "hu": "hu", "hun": "hu", "el": "el", "gre": "el", "ell": "el",
	"tr": "tr", "tur": "tr", "ar": "ar", "ara": "ar", "he": "he", "heb": "he",
	"hi": "hi", "hin": "hi", "id": "id", "ind": "id", "ms": "ms", "may": "ms", "msa": "ms",
	"uk": "uk", "ukr": "uk", "ro": "ro", "rum": "ro", "ron": "ro",
	"bg": "bg", "bul": "bg", "hr": "hr", "hrv": "hr", "sk": "sk", "slo": "sk", "slk": "sk",
	"sl": "sl", "slv": "sl", "et": "et", "est": "et", "lv": "lv", "lav": "lv",
	"lt": "lt", "lit": "lt", "is": "is", "ice": "is", "isl": "is", "ta": "ta", "tam": "ta",
	"te": "te", "tel": "te", "fa": "fa", "per": "fa", "fas": "fa", "ca": "ca", "cat": "ca",
	"und": "und", "zxx": "zxx", "mul": "mul",
}

// LangName is a language code's localized name ("" for none); unknown codes
// are shown as written.
func LangName(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "" {
		return ""
	}
	if canonical, ok := langAliases[c]; ok {
		return i18n.T("mi.lang." + canonical)
	}
	if base, _, ok := strings.Cut(c, "-"); ok {
		if canonical, ok := langAliases[base]; ok {
			return i18n.T("mi.lang."+canonical) + " (" + code + ")"
		}
	}
	return code
}
