# MyPlayerGO Frontend i18n

Lightweight, zero-dependency localization layer shared by the library window, player window, and overlay layer.

## Files

- `zh-CN.ts` — source catalogue (Simplified Chinese). Defines the canonical nested key shape.
- `en-US.ts` — English catalogue, type-checked against `zh-CN.ts` via `satisfies Messages`.
- `index.ts` — locale registry, `useT()`, `useLocale()`, module-level `t()`, `setLocale()`, and formatting helpers.

## Adding a Key

1. Add the key under the appropriate section in `zh-CN.ts` (use camelCase segments grouped by feature area, e.g. `browser.sort.name`, `player.subStyle.fontSize`, `settings.playback.seekForwardLabel`).
2. Add the matching key in every other catalogue (`en-US.ts`, etc.). TypeScript (`npx tsc --noEmit`) will fail if any key is missing or misspelled.
3. Use `const t = useT()` inside React components, or import `t` from `src/i18n` in non-React module code.

### Interpolation & Plurals

- Parameters use `{name}` placeholders:
  ```ts
  t('toast.libraryIndexed', { count: 5 })
  ```
- Simple plural forms use ICU-style `{name, plural, =0 {...} one {...} other {...}}`, where `#` is replaced with the numeric count:
  ```ts
  itemsCount: '{count, plural, one {# item} other {# items}}'
  ```

## Adding a Language

1. Copy `en-US.ts` to `<bcp47>.ts` (e.g. `ja-JP.ts`), translate every string, and keep `satisfies Messages`.
2. Register it in `index.ts` in `LOCALES` and `LOCALE_OPTIONS` (write the language's label in its own language, e.g. `'日本語'`).
3. On the Go backend (`internal/i18n/`), add a matching `<lang>.go` catalogue and register it in `catalogs` in `internal/i18n/i18n.go`. Run `go test ./internal/i18n` to verify key parity.
4. Update `SoftwareSettings.language` in `frontend/src/types/app.ts` (or use `Locale` from `src/i18n`).

## Live Switching Across Windows

- `AppStore` calls `setLocale(settings.language)` whenever settings hydrate or change, and persists to Go via `SaveSettings`.
- Go calls `i18n.SetLang(s.Language)` and broadcasts `myplayergo:player-prefs` (with `language`) to open player and overlay windows.
- `useMpvPlayer` calls `setLocale(prefs.language)` so open player and overlay windows re-render immediately.
