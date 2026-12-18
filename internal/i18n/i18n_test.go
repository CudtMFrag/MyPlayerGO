package i18n

import (
	"errors"
	"testing"
)

func TestCatalogParity(t *testing.T) {
	for lang, cat := range catalogs {
		for k := range zhCN {
			if _, ok := cat[k]; !ok {
				t.Errorf("catalog %q missing key %q", lang, k)
			}
		}
		for k := range cat {
			if _, ok := zhCN[k]; !ok {
				t.Errorf("catalog %q has extra unknown key %q", lang, k)
			}
		}
	}
}

func TestTranslateAndSwitch(t *testing.T) {
	defer SetLang(ZhCN)

	SetLang(ZhCN)
	if got := T("tray.quit"); got != "退出" {
		t.Fatalf("zh-CN tray.quit = %q", got)
	}
	SetLang(EnUS)
	if got := T("tray.quit"); got != "Quit" {
		t.Fatalf("en-US tray.quit = %q", got)
	}
	if got := T("mi.unit.hrMin", 2, 35); got != "2 hr 35 min" {
		t.Fatalf("en-US hrMin = %q", got)
	}
	if got := TLang(ZhCN, "mi.unit.hrMin", 2, 35); got != "2 小时 35 分钟" {
		t.Fatalf("zh-CN hrMin = %q", got)
	}

	// Sentinel error reflects active language while preserving errors.Is.
	const sentinel = Error("scrape.err.noKey")
	if !errors.Is(sentinel, Error("scrape.err.noKey")) {
		t.Fatal("errors.Is failed for i18n.Error")
	}
	if sentinel.Error() != "Add your TMDB API Key in Settings first" {
		t.Fatalf("en-US sentinel = %q", sentinel.Error())
	}
	SetLang(ZhCN)
	if sentinel.Error() != "请先在设置里填写 TMDB API Key" {
		t.Fatalf("zh-CN sentinel = %q", sentinel.Error())
	}
}
