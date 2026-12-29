package dispo_test

import (
	"mime"
	"net/textproto"
	"runtime"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/skarm/dispo"
)

var filenameControlReplacer = strings.NewReplacer(
	"\x00", "",
	"\x01", "",
	"\x02", "",
	"\x03", "",
	"\x04", "",
	"\x05", "",
	"\x06", "",
	"\x07", "",
	"\x08", "",
	"\x09", "",
	"\x0a", "",
	"\x0b", "",
	"\x0c", "",
	"\x0d", "",
	"\x0e", "",
	"\x0f", "",
	"\x10", "",
	"\x11", "",
	"\x12", "",
	"\x13", "",
	"\x14", "",
	"\x15", "",
	"\x16", "",
	"\x17", "",
	"\x18", "",
	"\x19", "",
	"\x1a", "",
	"\x1b", "",
	"\x1c", "",
	"\x1d", "",
	"\x1e", "",
	"\x1f", "",
	"\x7f", "",
)

func BenchmarkContentDispositionCurrentASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "report-2026-final.txt", dispo.ContentDisposition)
}

func BenchmarkContentDispositionStdlibASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "report-2026-final.txt", contentDispositionStdlib)
}

func BenchmarkContentDispositionReplaceASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "report-2026-final.txt", contentDispositionReplace)
}

func BenchmarkContentDispositionCurrentEscapedASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", `a/b\c"d.txt`, dispo.ContentDisposition)
}

func BenchmarkContentDispositionStdlibEscapedASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", `a/b\c"d.txt`, contentDispositionStdlib)
}

func BenchmarkContentDispositionReplaceEscapedASCII(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", `a/b\c"d.txt`, contentDispositionReplace)
}

func BenchmarkContentDispositionCurrentUnicode(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "Тест🔥final.pdf", dispo.ContentDisposition)
}

func BenchmarkContentDispositionStdlibUnicode(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "Тест🔥final.pdf", contentDispositionStdlib)
}

func BenchmarkContentDispositionReplaceUnicode(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", "Тест🔥final.pdf", contentDispositionReplace)
}

func BenchmarkContentDispositionCurrentLongMixed(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", ` quarterly 你好 report "final" \ ревизия 🔥.xlsx `, dispo.ContentDisposition)
}

func BenchmarkContentDispositionStdlibLongMixed(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", ` quarterly 你好 report "final" \ ревизия 🔥.xlsx `, contentDispositionStdlib)
}

func BenchmarkContentDispositionReplaceLongMixed(b *testing.B) {
	benchmarkContentDisposition(b, "attachment", ` quarterly 你好 report "final" \ ревизия 🔥.xlsx `, contentDispositionReplace)
}

func benchmarkContentDisposition(b *testing.B, dispositionType, name string, fn func(string, string) string) {
	b.ReportAllocs()
	for b.Loop() {
		_ = fn(dispositionType, name)
	}
}

// contentDispositionStdlib is a stdlib-only baseline that aims to stay close
// to dispo.ContentDisposition semantics without using the optimized fast path.
func contentDispositionStdlib(dispositionType, name string) string {
	dispoType := normalizeDispositionTypeStdlib(dispositionType)
	sanitized := sanitizeFilenameStdlib(name)
	if sanitized == "" {
		return dispoType
	}

	asciiName, needsStar := asciiFilenameFallbackStdlib(sanitized)
	needsStar = needsStar || strings.ContainsAny(name, `/\`)
	main := mime.FormatMediaType(dispoType, map[string]string{"filename": asciiName})
	if main == "" {
		return dispoType
	}
	if !needsStar {
		return main
	}

	var out strings.Builder
	out.Grow(len(main) + len(testFilenameStarPrefix) + len(sanitized)*3)
	out.WriteString(main)
	out.WriteString(testFilenameStarPrefix)
	appendRFC5987EncodedStringStdlib(&out, sanitized)
	return out.String()
}

// contentDispositionReplace is a string-heavy stdlib baseline built mostly from
// Trim/Replace operations and mime.FormatMediaType.
func contentDispositionReplace(dispositionType, name string) string {
	dispoType := normalizeDispositionTypeStdlib(dispositionType)
	sanitized := sanitizeFilenameReplace(name)
	if sanitized == "" {
		return dispoType
	}

	asciiName, needsStar := asciiFilenameFallbackReplace(sanitized)
	needsStar = needsStar || strings.ContainsAny(name, `/\`)
	main := mime.FormatMediaType(dispoType, map[string]string{"filename": asciiName})
	if main == "" {
		return dispoType
	}
	if !needsStar {
		return main
	}

	var out strings.Builder
	out.Grow(len(main) + len(testFilenameStarPrefix) + len(sanitized)*3)
	out.WriteString(main)
	out.WriteString(testFilenameStarPrefix)
	appendRFC5987EncodedStringStdlib(&out, sanitized)
	return out.String()
}

func normalizeDispositionTypeStdlib(v string) string {
	v = textproto.TrimString(v)
	if !isHTTPDispositionToken(v) {
		return "attachment"
	}
	return strings.ToLower(v)
}

func sanitizeFilenameReplace(name string) string {
	if name == "" {
		return ""
	}

	// Decode invalid UTF-8 before deleting ASCII controls, which could otherwise
	// join invalid byte fragments into a different, valid Unicode character.
	s := strings.Map(func(r rune) rune {
		switch {
		case r < utf8.RuneSelf:
			if r == '/' || r == '\\' {
				return '_'
			}
			return r
		case unicode.IsControl(r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		default:
			return r
		}
	}, name)
	s = filenameControlReplacer.Replace(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return s
}

func sanitizeFilenameStdlib(name string) string {
	if name == "" {
		return ""
	}

	var out strings.Builder
	out.Grow(len(name))

	hasContent := false
	pendingSpaces := 0

	for i := 0; i < len(name); {
		r, size := utf8.DecodeRuneInString(name[i:])
		i += size

		if unicode.IsControl(r) {
			continue
		}
		if unicode.IsSpace(r) {
			if hasContent {
				pendingSpaces++
			}
			continue
		}

		for range pendingSpaces {
			out.WriteByte(' ')
		}
		pendingSpaces = 0
		hasContent = true
		if r == '/' || r == '\\' {
			r = '_'
		}
		out.WriteRune(r)
	}

	if !hasContent {
		return ""
	}

	return out.String()
}

func asciiFilenameFallbackStdlib(name string) (string, bool) {
	var out strings.Builder
	out.Grow(len(name))

	needsStar := false
	for i := 0; i < len(name); {
		idx := i
		r, size := utf8.DecodeRuneInString(name[i:])
		i += size

		if r < utf8.RuneSelf {
			if r == '"' || (r == '%' && idx+2 < len(name) && isHex(name[idx+1]) && isHex(name[idx+2])) {
				r = '_'
				needsStar = true
			}
			out.WriteByte(byte(r))
			continue
		}

		needsStar = true
		out.WriteByte('_')
	}

	return out.String(), needsStar
}

func asciiFilenameFallbackReplace(name string) (string, bool) {
	needsStar := false
	var out strings.Builder
	out.Grow(len(name) * 2)

	for i, r := range name {
		if r < utf8.RuneSelf {
			if r == '"' || (r == '%' && i+2 < len(name) && isHex(name[i+1]) && isHex(name[i+2])) {
				r = '_'
				needsStar = true
			}
			out.WriteByte(byte(r))
			continue
		}

		needsStar = true
		out.WriteByte('_')
	}

	return out.String(), needsStar
}

func appendRFC5987EncodedStringStdlib(out *strings.Builder, s string) {
	for i := 0; i < len(s); i++ {
		appendRFC5987EncodedByteStdlib(out, s[i])
	}
}

func appendRFC5987EncodedByteStdlib(out *strings.Builder, b byte) {
	switch {
	case 'a' <= b && b <= 'z':
		out.WriteByte(b)
	case 'A' <= b && b <= 'Z':
		out.WriteByte(b)
	case '0' <= b && b <= '9':
		out.WriteByte(b)
	case strings.ContainsRune("!#$&+-.^_`|~", rune(b)):
		out.WriteByte(b)
	default:
		const hexUpper = "0123456789ABCDEF"
		out.WriteByte('%')
		out.WriteByte(hexUpper[b>>4])
		out.WriteByte(hexUpper[b&0x0f])
	}
}

var benchmarkHeader string

func performanceFilenames() []struct{ name, filename string } {
	return []struct{ name, filename string }{
		{"ASCII", "report-2026-final.txt"},
		{"TrimmedASCII", "  report-2026-final.txt  "},
		{"QuotedASCII", `report "final".txt`},
		{"PathASCII", `reports\final/report.txt`},
		{"PercentASCII", "report%20final.txt"},
		{"Unicode", "Тест🔥final.pdf"},
		{"Mixed", ` quarterly 你好 report "final" \ ревизия 🔥.xlsx `},
		{"ASCII4K", strings.Repeat("report-", 585) + ".txt"},
		{"Path4K", strings.Repeat("report-", 585) + "/final.txt"},
		{"Unicode4K", strings.Repeat("報告🔥", 410) + ".txt"},
		{"InvalidUTF8", strings.Repeat("\xff", 1024) + ".txt"},
		{"SparseInvalidUTF8", strings.Repeat("report-", 585) + "\xff.txt"},
		{"ReplacementRune4K", strings.Repeat("\ufffd", 1365) + ".txt"},
		{"Controls4K", strings.Repeat("\x00\r\n\t", 1024)},
		{"Quotes4K", strings.Repeat(`"`, 4096)},
		{"Spaces4K", "a" + strings.Repeat(" ", 4096) + "🔥.txt"},
		{"InvalidAfterQuote", `"` + strings.Repeat("\xff", 1024) + ".txt"},
		{"Percent4K", strings.Repeat("%41", 1365)},
		{"MixedWhitespace", "Отчёт\u2002за\u00a0май.pdf"},
		{"InternalSpaces4K", "a" + strings.Repeat("a\u2002", 1024) + "🔥"},
		{"InternalNBSP4K", "a" + strings.Repeat("a\u00a0", 1365) + "🔥"},
		{"InternalControls4K", "a" + strings.Repeat("a\u0085", 1365) + "🔥"},
		{"DenseSpaces4K", "a" + strings.Repeat("\u2002", 1365) + "🔥"},
		{"MixedUnicode4K", "a" + strings.Repeat("Тест🔥final.pdf", 215) + "🔥"},
		{"UnicodeWhitespace4K", strings.Repeat("\u2002", 1365)},
	}
}

func BenchmarkContentDispositionWorkload(b *testing.B) {
	for _, input := range performanceFilenames() {
		b.Run(input.name, func(b *testing.B) {
			validatePerformanceFilename(b, input.filename)
			b.ReportAllocs()
			var header string
			for b.Loop() {
				header = dispo.ContentDisposition("attachment", input.filename)
			}
			benchmarkHeader = header
		})
	}
}

func BenchmarkContentDispositionParallel(b *testing.B) {
	for _, input := range performanceFilenames()[:7] {
		b.Run(input.name, func(b *testing.B) {
			validatePerformanceFilename(b, input.filename)
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				var header string
				for pb.Next() {
					header = dispo.ContentDisposition("attachment", input.filename)
				}
				runtime.KeepAlive(header)
			})
		})
	}
}

func validatePerformanceFilename(b *testing.B, name string) {
	b.Helper()
	header := dispo.ContentDisposition("attachment", name)
	if header != "attachment" && !strings.HasPrefix(header, "attachment; ") {
		b.Fatalf("unexpected disposition: %q", header)
	}
	assertFilenameContract(b, name, header)
}

func BenchmarkNormalizeDispositionType(b *testing.B) {
	for _, input := range []struct{ name, value string }{
		{"attachment", "attachment"},
		{"inline", "inline"},
		{"INLINE", "INLINE"},
		{"X-Download", "X-Download"},
		{"invalid type", "invalid type"},
		{"PaddedExtension", strings.Repeat(" ", 4096) + "x-download"},
		{"PaddedUpperExtension", strings.Repeat(" ", 4096) + "X-Download"},
		{"ShortPaddedExtension", "\tform-data "},
		{"LongLowerExtension", "\t" + strings.Repeat("x", 4096)},
	} {
		b.Run(input.name, func(b *testing.B) {
			b.ReportAllocs()
			var kind string
			for b.Loop() {
				kind = dispo.NormalizeDispositionType(input.value)
			}
			benchmarkHeader = kind
		})
	}
}
