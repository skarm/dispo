`dispo` is a lightweight, high-performance Go package for building safe HTTP `Content-Disposition` headers.

The package correctly handles:
- ASCII and non-ASCII filenames
- Spaces and control characters
- ASCII `filename` fallback with RFC-oriented hardening for `"`, `/`, `\`, and `%HH`
- A `filename` value without backslashes, with quotes preserved through `filename*`
- UTF-8 `filename*` encoding according to RFC 8187 / RFC 6266

Behavior notes:
- controls (including tabs and U+0085) are removed before trimming filename whitespace
- an empty sanitized name produces only the disposition type
- internal ASCII and Unicode whitespace is normalized to ASCII spaces
- ASCII `filename` preserves most printable ASCII characters as-is, except for
  RFC-sensitive fallback rewrites of `"`, `/`, `\`, and `%HH` sequences
- double quotes become `_` in `filename` and `%22` in `filename*`
- non-ASCII runes become `_` in `filename`, while `filename*` carries the exact
  sanitized filename in UTF-8, with `/` and `\` rewritten to `_`
- each invalid UTF-8 byte becomes `_` in `filename` and U+FFFD in `filename*`
- `filename*` is also emitted when the ASCII fallback had to be rewritten
- disposition types are stripped of surrounding spaces, tabs, CR and LF
  and lowercased. Empty or invalid HTTP tokens default to `attachment`

The result is an HTTP response header value. Applications saving files
must apply their own filesystem naming rules.

## API

* `NormalizeDispositionType(dispositionType string) string`
  Returns the normalized type used by `ContentDisposition`.

* `ContentDisposition(dispositionType, name string) string`
  Generates a Content-Disposition header with a normalized disposition type and filename.

* `Attachment(name string) string`
  Shortcut for `attachment`.

* `Inline(name string) string`
  Shortcut for `inline`.

## Browser demo

Run a local demo page with several `Content-Disposition` variants. It chooses
a free local port and opens the browser automatically:

```bash
go run ./cmd/dispo-lab
```

Use `-addr` to choose a fixed port, or `-open=false` to skip opening the
browser:

```bash
go run ./cmd/dispo-lab -addr 127.0.0.1:8090
go run ./cmd/dispo-lab -open=false
```

## Checks

```bash
go test -race ./...
go vet ./...
go build ./...
```
