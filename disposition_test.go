package dispo_test

import (
	"mime"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/skarm/dispo"
)

const (
	testFilenamePrefix     = `; filename="`
	testFilenameStarPrefix = `; filename*=UTF-8''`
)

func TestContentDisposition_FilenameCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "ascii simple", in: "file.txt", want: `attachment; filename="file.txt"`},
		{name: "trim edges keep inner space", in: "  report 2026.txt  ", want: `attachment; filename="report 2026.txt"`},
		{name: "unicode letters", in: "Тест.pdf", want: `attachment; filename="____.pdf"; filename*=UTF-8''%D0%A2%D0%B5%D1%81%D1%82.pdf`},
		{name: "emoji", in: "🔥.txt", want: `attachment; filename="_.txt"; filename*=UTF-8''%F0%9F%94%A5.txt`},
		{name: "path separators and quote", in: `a/b\c"d.txt`, want: `attachment; filename="a_b_c_d.txt"; filename*=UTF-8''a_b_c%22d.txt`},
		{name: "chrome unicode with backslash", in: `ТЕСТ ФАЙЛ\ДОК_2023-04-04_17-46-52.pdf`, want: `attachment; filename="____ _________2023-04-04_17-46-52.pdf"; filename*=UTF-8''%D0%A2%D0%95%D0%A1%D0%A2%20%D0%A4%D0%90%D0%99%D0%9B_%D0%94%D0%9E%D0%9A_2023-04-04_17-46-52.pdf`},
		{name: "controls removed", in: "ab\x00\x01\r\n\tcd.txt", want: `attachment; filename="abcd.txt"`},
		{name: "only spaces fallback", in: " \u00A0\u2002 ", want: `attachment`},
		{name: "empty fallback", in: "", want: `attachment`},
		{name: "all spaces", in: "    ", want: `attachment`},
		{name: "percent kept", in: "100%.txt", want: `attachment; filename="100%.txt"`},
		{name: "percent and others", in: "100%;, ok.txt", want: `attachment; filename="100%;, ok.txt"`},
		{name: "percent hex escaped in fallback", in: "file%20name.txt", want: `attachment; filename="file_20name.txt"; filename*=UTF-8''file%2520name.txt`},
		{name: "percent lowercase hex escaped in fallback", in: "file%af.txt", want: `attachment; filename="file_af.txt"; filename*=UTF-8''file%25af.txt`},
		{name: "percent hazard formed after control removal", in: "file%\r\n41.txt", want: `attachment; filename="file_41.txt"; filename*=UTF-8''file%2541.txt`},
		{name: "percent hazard formed after nul removal", in: "file%\x0041.txt", want: `attachment; filename="file_41.txt"; filename*=UTF-8''file%2541.txt`},
		{name: "crlf injection payload", in: "evil\r\nSet-Cookie: hack=1.txt", want: `attachment; filename="evilSet-Cookie: hack=1.txt"`},
		{name: "invalid utf8 bytes", in: string([]byte{0xff, 0xfe, 'a'}), want: `attachment; filename="__a"; filename*=UTF-8''%EF%BF%BD%EF%BF%BDa`},
		{name: "ascii prefix + non-ascii + ascii after", in: "abc🔥def.txt", want: `attachment; filename="abc_def.txt"; filename*=UTF-8''abc%F0%9F%94%A5def.txt`},
		{name: "ascii + spaces + non-ascii", in: "a  🔥b.txt", want: `attachment; filename="a  _b.txt"; filename*=UTF-8''a%20%20%F0%9F%94%A5b.txt`},
		{name: "ascii word with space before first non-ascii", in: "a b🔥.txt", want: `attachment; filename="a b_.txt"; filename*=UTF-8''a%20b%F0%9F%94%A5.txt`},
		{name: "only non-ascii", in: "🔥🔥🔥.txt", want: `attachment; filename="___.txt"; filename*=UTF-8''%F0%9F%94%A5%F0%9F%94%A5%F0%9F%94%A5.txt`},
		{name: "ascii + non-ascii + ascii after", in: "a🔥b.txt", want: `attachment; filename="a_b.txt"; filename*=UTF-8''a%F0%9F%94%A5b.txt`},
		{name: "chinese characters", in: "你好世界.txt", want: `attachment; filename="____.txt"; filename*=UTF-8''%E4%BD%A0%E5%A5%BD%E4%B8%96%E7%95%8C.txt`},
		{name: "japanese kanji + kana", in: "漢字かな混在.pdf", want: `attachment; filename="______.pdf"; filename*=UTF-8''%E6%BC%A2%E5%AD%97%E3%81%8B%E3%81%AA%E6%B7%B7%E5%9C%A8.pdf`},
		{name: "arabic letters", in: "مرحبا.txt", want: `attachment; filename="_____.txt"; filename*=UTF-8''%D9%85%D8%B1%D8%AD%D8%A8%D8%A7.txt`},
		{name: "hebrew letters", in: "שלום.doc", want: `attachment; filename="____.doc"; filename*=UTF-8''%D7%A9%D7%9C%D7%95%D7%9D.doc`},
		{name: "symbols and math", in: "∑∆√≈.txt", want: `attachment; filename="____.txt"; filename*=UTF-8''%E2%88%91%E2%88%86%E2%88%9A%E2%89%88.txt`},
		{name: "mixing emojis and CJK", in: "🔥你好.txt", want: `attachment; filename="___.txt"; filename*=UTF-8''%F0%9F%94%A5%E4%BD%A0%E5%A5%BD.txt`},
		{name: "slash only", in: "a/b", want: `attachment; filename="a_b"; filename*=UTF-8''a_b`},
		{name: "backslash only", in: `a\b`, want: `attachment; filename="a_b"; filename*=UTF-8''a_b`},
		{name: "quote only", in: `a"b`, want: `attachment; filename="a_b"; filename*=UTF-8''a%22b`},
		{name: "single quote character", in: `"`, want: `attachment; filename="_"; filename*=UTF-8''%22`},
		{name: "paired quotes", in: `"report".txt`, want: `attachment; filename="_report_.txt"; filename*=UTF-8''%22report%22.txt`},
		{name: "consecutive quotes", in: `a""b.txt`, want: `attachment; filename="a__b.txt"; filename*=UTF-8''a%22%22b.txt`},
		{name: "space before first quote", in: `a "b.txt`, want: `attachment; filename="a _b.txt"; filename*=UTF-8''a%20%22b.txt`},
		{name: "quote after unicode", in: `🔥"final.txt`, want: `attachment; filename="__final.txt"; filename*=UTF-8''%F0%9F%94%A5%22final.txt`},
		{name: "quote after synthesized percent hazard", in: "%\x0041\"", want: `attachment; filename="_41_"; filename*=UTF-8''%2541%22`},
		{name: "quote before synthesized percent hazard", in: "\"%\x0041", want: `attachment; filename="__41"; filename*=UTF-8''%22%2541`},
		{name: "percent only", in: "a%b", want: `attachment; filename="a%b"`},
		{name: "apostrophe", in: "it's.txt", want: `attachment; filename="it's.txt"`},
		{name: "asterisk", in: "file*.txt", want: `attachment; filename="file*.txt"`},
		{name: "percent + unicode", in: "100%🔥.txt", want: `attachment; filename="100%_.txt"; filename*=UTF-8''100%25%F0%9F%94%A5.txt`},
		{name: "double extension", in: "archive.tar.gz", want: `attachment; filename="archive.tar.gz"`},
		{name: "brackets", in: "file[1].txt", want: `attachment; filename="file[1].txt"`},
		{name: "angle brackets", in: "file<1>.txt", want: `attachment; filename="file<1>.txt"`},
		{name: "equals", in: "a=b.txt", want: `attachment; filename="a=b.txt"`},
		{name: "controls only become empty", in: "\x00\x01\r\n\x7f", want: `attachment`},
		{name: "spaces before first slash", in: "a  /b.txt", want: `attachment; filename="a  _b.txt"; filename*=UTF-8''a%20%20_b.txt`},
		{name: "space before first backslash", in: `a \b.txt`, want: `attachment; filename="a _b.txt"; filename*=UTF-8''a%20_b.txt`},
		{name: "space before first percent hazard", in: "a %41.txt", want: `attachment; filename="a _41.txt"; filename*=UTF-8''a%20%2541.txt`},
		{name: "unicode whitespace before first unicode letter", in: "a\u00a0🔥.txt", want: `attachment; filename="a _.txt"; filename*=UTF-8''a%20%F0%9F%94%A5.txt`},
		{name: "normalized whitespace in prefix", in: "a\u2002b🔥.txt", want: `attachment; filename="a b_.txt"; filename*=UTF-8''a%20b%F0%9F%94%A5.txt`},
		{name: "unicode leading whitespace before slash", in: "\u00a0a/b.txt", want: `attachment; filename="a_b.txt"; filename*=UTF-8''a_b.txt`},
		{name: "unicode control before first unicode letter", in: "a\u0085🔥.txt", want: `attachment; filename="a_.txt"; filename*=UTF-8''a%F0%9F%94%A5.txt`},
		{name: "unicode control before slash", in: "a\u009fb/c.txt", want: `attachment; filename="ab_c.txt"; filename*=UTF-8''ab_c.txt`},
		{name: "quote in normalized prefix", in: "a\"\u00a0🔥.txt", want: `attachment; filename="a_ _.txt"; filename*=UTF-8''a%22%20%F0%9F%94%A5.txt`},
		{name: "unicode control in synthesized percent hazard", in: "a%\u008541.txt", want: `attachment; filename="a_41.txt"; filename*=UTF-8''a%2541.txt`},
		{name: "unicode whitespace in synthesized percent hazard prefix", in: "a\u00a0%\x0041.txt", want: `attachment; filename="a _41.txt"; filename*=UTF-8''a%20%2541.txt`},
		{name: "percent hazard before unicode", in: "a%\x0041🔥.txt", want: `attachment; filename="a_41_.txt"; filename*=UTF-8''a%2541%F0%9F%94%A5.txt`},
		{name: "percent hazard after unicode", in: "🔥%4\r\n1.txt", want: `attachment; filename="__41.txt"; filename*=UTF-8''%F0%9F%94%A5%2541.txt`},
		{name: "percent hazard after slash", in: "a/b%\u008541.txt", want: `attachment; filename="a_b_41.txt"; filename*=UTF-8''a_b%2541.txt`},
		{name: "multiple synthesized percent hazards", in: "%\x0041%\x0042🔥", want: `attachment; filename="_41_42_"; filename*=UTF-8''%2541%2542%F0%9F%94%A5`},
		{name: "RFC 6266 euro example", in: "€ rates", want: `attachment; filename="_ rates"; filename*=UTF-8''%E2%82%AC%20rates`},
		{name: "RFC 8187 pound and euro example", in: "£ and € rates", want: `attachment; filename="_ and _ rates"; filename*=UTF-8''%C2%A3%20and%20%E2%82%AC%20rates`},
		{name: "RFC 8187 excluded attr characters", in: "€'*%+{}.txt", want: `attachment; filename="_'*%+{}.txt"; filename*=UTF-8''%E2%82%AC%27%2A%25+%7B%7D.txt`},
		{name: "RFC 8187 literal attr characters", in: "€!#$&+-.^_`|~.txt", want: "attachment; filename=\"_!#$&+-.^_`|~.txt\"; filename*=UTF-8''%E2%82%AC!#$&+-.^_`|~.txt"},
		{name: "RFC 8187 encoded separators", in: "€;,=:?[]().txt", want: `attachment; filename="_;,=:?[]().txt"; filename*=UTF-8''%E2%82%AC%3B%2C%3D%3A%3F%5B%5D%28%29.txt`},
		{name: "lowest supplementary Unicode scalar", in: "\U00010000.txt", want: `attachment; filename="_.txt"; filename*=UTF-8''%F0%90%80%80.txt`},
		{name: "highest Unicode scalar", in: "\U0010ffff.txt", want: `attachment; filename="_.txt"; filename*=UTF-8''%F4%8F%BF%BF.txt`},
		{name: "invalid UTF-8 surrogate replaced", in: "\xed\xa0\x80.txt", want: `attachment; filename="___.txt"; filename*=UTF-8''%EF%BF%BD%EF%BF%BD%EF%BF%BD.txt`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := dispo.Attachment(tt.in)

			if got != tt.want {
				t.Fatalf("mismatch:\nwant=%q\ngot =%q", tt.want, got)
			}

			disposition, filename, filenameStar, hasFilenameStar := parseContentDisposition(t, got)
			if disposition != "attachment" {
				t.Fatalf("disposition mismatch: %q", disposition)
			}

			assertCommonOutputInvariants(t, got, disposition, filename, filenameStar, hasFilenameStar)
		})
	}
}

func TestContentDisposition_TypeNormalization(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"inline lowercase", "inline", `inline; filename="file.txt"`},
		{"inline uppercase", "INLINE", `inline; filename="file.txt"`},
		{"inline with extra spaces", "  \tInLiNe\n", `inline; filename="file.txt"`},
		{"attachment explicit", "attachment", `attachment; filename="file.txt"`},
		{"attachment with extra spaces", " \tattachment\r\n", `attachment; filename="file.txt"`},
		{"extension token", "form-data", `form-data; filename="file.txt"`},
		{"extension token normalized to lowercase", "X-Download", `x-download; filename="file.txt"`},
		{"invalid token fallback", "bad token", `attachment; filename="file.txt"`},
		{"empty", "", `attachment; filename="file.txt"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dispo.ContentDisposition(tt.in, "file.txt")
			if got != tt.want {
				t.Fatalf("mismatch:\nwant=%q\ngot =%q", tt.want, got)
			}
		})
	}
}

func TestNormalizeDispositionType(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "inline lowercase", in: "inline", want: "inline"},
		{name: "inline mixed case", in: "InLiNe", want: "inline"},
		{name: "inline with surrounding HTTP whitespace", in: " \tinline\r\n", want: "inline"},
		{name: "attachment lowercase", in: "attachment", want: "attachment"},
		{name: "attachment mixed case", in: "AtTaChMeNt", want: "attachment"},
		{name: "extension token lowercased", in: "X-Download", want: "x-download"},
		{name: "token with allowed punctuation", in: "foo_bar.baz+qux", want: "foo_bar.baz+qux"},
		{name: "empty fallback", in: "", want: "attachment"},
		{name: "whitespace only fallback", in: " \t\r\n", want: "attachment"},
		{name: "space inside invalid", in: "bad token", want: "attachment"},
		{name: "separator invalid", in: "bad/token", want: "attachment"},
		{name: "unicode invalid", in: "вложение", want: "attachment"},
		{name: "control invalid", in: "bad\x00token", want: "attachment"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dispo.NormalizeDispositionType(tt.in)
			if got != tt.want {
				t.Fatalf("NormalizeDispositionType(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestContentDisposition_Wrappers(t *testing.T) {
	name := "my report.txt"
	wantAttachment := `attachment; filename="my report.txt"`
	wantInline := `inline; filename="my report.txt"`

	if got := dispo.Attachment(name); got != wantAttachment {
		t.Fatalf("attachment mismatch:\nwant=%q\ngot =%q", wantAttachment, got)
	}

	if got := dispo.Inline(name); got != wantInline {
		t.Fatalf("inline mismatch:\nwant=%q\ngot =%q", wantInline, got)
	}
}

func TestContentDisposition_ControlsAndSeparators(t *testing.T) {
	for r, want := range map[rune]string{
		'\t': "abcd.txt", '\u0085': "abcd.txt",
		'\u2028': "ab cd.txt", '\u2029': "ab cd.txt",
	} {
		got := dispo.Attachment("ab" + string(r) + "cd.txt")
		if got != `attachment; filename="`+want+`"` {
			t.Errorf("separator %U: got %q, want filename %q", r, got, want)
		}
	}
}

func TestContentDisposition_InvariantsOnManyInputs(t *testing.T) {
	types := []string{"attachment", "inline", "INLINE", "", "unknown"}
	inputs := []string{
		"", "a", "file.txt", "   file.txt   ", "你好世界", "🔥🔥🔥",
		"\r\nbad", `quo"te\slash`, "semi;colon,comma", "100%.txt",
		"foo\u00A0bar", string([]byte{0x00, 0x01, 0xff, 0xfe}),
		strings.Repeat("a", 1024), strings.Repeat("🔥", 128),
	}

	for _, dt := range types {
		for _, in := range inputs {
			out1 := dispo.ContentDisposition(dt, in)
			out2 := dispo.ContentDisposition(dt, in)

			if out1 == "" {
				t.Fatalf("empty output for type=%q input=%q", dt, in)
			}
			if out1 != out2 {
				t.Fatalf("non-deterministic:\n%q\n!=\n%q", out1, out2)
			}

			disposition, filename, filenameStar, hasFilenameStar := parseContentDisposition(t, out1)

			if !isHTTPDispositionToken(disposition) {
				t.Fatalf("bad disposition %q", disposition)
			}

			assertCommonOutputInvariants(t, out1, disposition, filename, filenameStar, hasFilenameStar)
		}
	}
}

func TestContentDisposition_UTF8RoundTrip(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "unicode letters", in: "Тест.pdf", want: "Тест.pdf"},
		{name: "emoji", in: "🔥.txt", want: "🔥.txt"},
		{name: "mixed unicode", in: "abc🔥def.txt", want: "abc🔥def.txt"},
		{name: "cjk", in: "你好世界.txt", want: "你好世界.txt"},
		{name: "kanji kana", in: "漢字かな混在.pdf", want: "漢字かな混在.pdf"},
		{name: "ascii with separators", in: `a/b\c"d.txt`, want: `a_b_c"d.txt`},
		{name: "ascii percent hazard", in: "file%20name.txt", want: "file%20name.txt"},
		{name: "ascii lowercase hex hazard", in: "file%af.txt", want: "file%af.txt"},
		{name: "sanitized percent hazard", in: "file%\r\n41.txt", want: "file%41.txt"},
		{name: "ascii quotes", in: `report "final".txt`, want: `report "final".txt`},
		{name: "unicode and quotes", in: `"отчёт🔥".txt`, want: `"отчёт🔥".txt`},
		{name: "literal filename star marker and quote", in: `literal; filename*=UTF-8''"name`, want: `literal; filename*=UTF-8''"name`},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			header := dispo.Attachment(tt.in)

			_, _, encoded, hasStar := parseContentDisposition(t, header)
			if !hasStar {
				t.Fatalf("filename* not found in header: %q", header)
			}

			decoded, err := url.PathUnescape(encoded)
			if err != nil {
				t.Fatalf("failed to percent-decode filename*: %v", err)
			}

			if decoded != tt.want {
				t.Fatalf("UTF-8 roundtrip failed: want=%q got=%q", tt.want, decoded)
			}
		})
	}
}

func TestContentDisposition_LongFilename(t *testing.T) {
	in := strings.Repeat("a", 4096) + ".tar.gz"
	want := `attachment; filename="` + in + `"`

	if got := dispo.Attachment(in); got != want {
		t.Fatalf("mismatch:\nwant=%q\ngot =%q", want, got)
	}
}

func FuzzContentDisposition(f *testing.F) {
	seeds := []struct {
		dt   string
		name string
	}{
		{dt: "inline", name: "file.txt"},
		{dt: "attachment", name: "Тест.pdf"},
		{dt: "INLINE", name: "🔥 report.txt"},
		{dt: "inline", name: string([]byte{0xff, 0xfe, 0xfd})},
		{dt: " \tinline\n", name: `a/b\c"d`},
		{dt: "", name: ""},
		{dt: "X *", name: "test"},
		{dt: "\rX*\t", name: "test"},
		{dt: "\vinline\f", name: "test"},
		{dt: "attachment", name: "a /b.txt"},
		{dt: "inline", name: "a\u00a0🔥.txt"},
		{dt: "X-Download", name: "a\u0085/b.txt"},
		{dt: "attachment", name: "🔥%\x0041.txt"},
		{dt: "inline", name: "literal; filename*=UTF-8''name"},
		{dt: "attachment", name: "\xc2\x00\xa0.txt"},
		{dt: "attachment", name: `report "final".txt`},
		{dt: "inline", name: `literal; filename*=UTF-8''"name`},
	}

	for _, s := range seeds {
		f.Add(s.dt, s.name)
	}

	f.Fuzz(func(t *testing.T, dispositionType, name string) {
		out1 := dispo.ContentDisposition(dispositionType, name)
		out2 := dispo.ContentDisposition(dispositionType, name)

		if out1 == "" {
			t.Fatal("empty output")
		}
		if out1 != out2 {
			t.Fatalf("non-deterministic:\n%q\n!=\n%q", out1, out2)
		}

		disp, filename, filenameStar, hasFilenameStar := parseContentDisposition(t, out1)

		want := strings.Trim(dispositionType, " \t\r\n")
		if !isHTTPDispositionToken(want) {
			want = "attachment"
		}
		if disp != strings.ToLower(want) || dispo.NormalizeDispositionType(dispositionType) != disp {
			t.Fatalf("type %q: got %q, want %q", dispositionType, disp, strings.ToLower(want))
		}

		assertCommonOutputInvariants(t, out1, disp, filename, filenameStar, hasFilenameStar)
		assertFilenameContract(t, name, out1)
		assertFilenameContract(t, name, contentDispositionStdlib(dispositionType, name))
		assertFilenameContract(t, name, contentDispositionReplace(dispositionType, name))
	})
}

func parseContentDisposition(t *testing.T, out string) (disposition, filename, filenameStar string, hasFilenameStar bool) {
	t.Helper()

	i := strings.Index(out, testFilenamePrefix)
	if i < 0 {
		return out, "", "", false
	}

	disposition = out[:i]
	start := i + len(testFilenamePrefix)

	closeIdx, ok := scanQuotedString(out, start)
	if !ok {
		t.Fatalf("invalid Content-Disposition format: %q", out)
	}

	filename = out[start:closeIdx]

	afterFilename := closeIdx + 1
	if strings.HasPrefix(out[afterFilename:], testFilenameStarPrefix) {
		starStart := afterFilename + len(testFilenameStarPrefix)
		filenameStar = out[starStart:]
		return disposition, filename, filenameStar, true
	}
	if afterFilename != len(out) {
		t.Fatalf("unexpected data after quoted filename: %q", out)
	}

	return disposition, filename, "", false
}

func scanQuotedString(s string, start int) (closeIdx int, ok bool) {
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 >= len(s) {
				return 0, false
			}
			i++
		case '"':
			return i, true
		}
	}
	return 0, false
}

func assertCommonOutputInvariants(t *testing.T, out, disposition, filename, filenameStar string, hasFilenameStar bool) {
	t.Helper()

	if out == "" {
		t.Fatal("empty output")
	}
	if strings.ContainsAny(out, "\r\n") {
		t.Fatalf("CRLF injection detected: %q", out)
	}

	if filename == "" {
		if out != disposition {
			t.Fatalf("expected disposition-only output, got %q", out)
		}
		if hasFilenameStar {
			t.Fatalf("unexpected filename* for disposition-only output: %q", out)
		}
		if filenameStar != "" {
			t.Fatalf("unexpected filename* value for disposition-only output: %q", filenameStar)
		}
		return
	}

	if !hasQuotedStringSafety(filename) {
		t.Fatalf("unsafe quoted filename content: %q", filename)
	}
	if strings.Contains(filename, "/") {
		t.Fatalf("legacy-unsafe slash in filename fallback: %q", filename)
	}
	if hasRFC6266PercentHazard(filename) {
		t.Fatalf("legacy-unsafe percent escape pattern in filename fallback: %q", filename)
	}

	if hasFilenameStar {
		if filenameStar == "" {
			t.Fatal("empty filename* parameter")
		}
		assertValidRFC5987Value(t, filenameStar)
		return
	}

	if filenameStar != "" {
		t.Fatalf("unexpected filename* value for ascii-only form: %q", filenameStar)
	}
}

func hasQuotedStringSafety(v string) bool {
	for i := 0; i < len(v); i++ {
		b := v[i]
		if b < 0x20 || b >= 0x7f || b == '\\' || b == '"' {
			return false
		}
	}
	return true
}

func assertValidRFC5987Value(t *testing.T, v string) {
	t.Helper()

	for i := 0; i < len(v); i++ {
		b := v[i]
		if b == '%' {
			if i+2 >= len(v) || !isHex(v[i+1]) || !isHex(v[i+2]) {
				t.Fatalf("broken percent encoding in filename*: %q", v)
			}
			i += 2
			continue
		}
		if b >= 0x80 || !isRFC5987AttrChar(b) {
			t.Fatalf("invalid unescaped byte %q in filename*: %q", b, v)
		}
	}

	// RFC 8187 section 3.2.1 requires producers to encode valid UTF-8 octets.
	decoded, err := url.PathUnescape(v)
	if err != nil || !utf8.ValidString(decoded) {
		t.Fatalf("invalid UTF-8 encoding in filename*: %q (%v)", v, err)
	}
}

func isRFC5987AttrChar(b byte) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	if b >= 'A' && b <= 'Z' {
		return true
	}
	if b >= '0' && b <= '9' {
		return true
	}

	switch b {
	case '!', '#', '$', '&', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	default:
		return false
	}
}

func isHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'F') || (b >= 'a' && b <= 'f')
}

func hasRFC6266PercentHazard(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '%' && isHex(s[i+1]) && isHex(s[i+2]) {
			return true
		}
	}
	return false
}

func isHTTPDispositionToken(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b >= 0x7f {
			return false
		}

		switch b {
		case '(', ')', '<', '>', '@', ',', ';', ':', '\\', '"', '/', '[', ']', '?', '=', '{', '}':
			return false
		}
	}

	return true
}

var percentEscapePattern = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

// Describe the public filename contract independently of the optimized encoder.
func expectedFilenames(name string) (fallback, preferred string, hasStar bool) {
	preferred = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		case r == '/' || r == '\\':
			return '_'
		default:
			return r
		}
	}, name))
	fallback = strings.Map(func(r rune) rune {
		if r >= utf8.RuneSelf || r == '"' {
			return '_'
		}
		return r
	}, preferred)
	fallback = percentEscapePattern.ReplaceAllStringFunc(fallback, func(s string) string {
		return "_" + s[1:]
	})
	hasStar = preferred != "" && (preferred != fallback || strings.ContainsAny(name, `/\`))
	return
}

func assertFilenameContract(t testing.TB, name, out string) {
	t.Helper()
	fallback, preferred, wantStar := expectedFilenames(name)
	_, params, err := mime.ParseMediaType(out)
	if err != nil {
		t.Fatalf("standard MIME parser rejected %q: %v", out, err)
	}
	if preferred == "" {
		if len(params) != 0 || strings.Contains(out, ";") {
			t.Fatalf("expected no parameters for %q, got %q", name, out)
		}
		return
	}
	if len(params) != 1 || params["filename"] != preferred {
		t.Fatalf("preferred filename for %q: got %q, want %q (header %q)", name, params["filename"], preferred, out)
	}
	starIndex := -1
	for i := 0; i < len(out); i++ {
		if out[i] == '"' {
			end, ok := scanQuotedString(out, i+1)
			if !ok {
				t.Fatalf("unterminated quoted parameter: %q", out)
			}
			i = end
		} else if strings.HasPrefix(out[i:], testFilenameStarPrefix) {
			starIndex = i
			break
		}
	}
	if (starIndex >= 0) != wantStar {
		t.Fatalf("filename* presence for %q: got %q, want %v", name, out, wantStar)
	}
	fallbackHeader := out
	if starIndex >= 0 {
		fallbackHeader = out[:starIndex]
	}
	_, params, err = mime.ParseMediaType(fallbackHeader)
	if err != nil || len(params) != 1 || params["filename"] != fallback {
		t.Fatalf("fallback for %q: got %q (error %v), want %q", name, params["filename"], err, fallback)
	}
}

func TestContentDisposition_ContractCombinations(t *testing.T) {
	prefixes := []string{"", " ", "\u00a0", "a ", "a\u2002b", "a\u0085", `a"`, "%\x0041", "literal; filename*=UTF-8''name"}
	triggers := []string{"plain", "🔥", "/", `\`, "%41", "%4\x001", "\xff", "\u2028", "\u009f"}
	suffixes := []string{"", ".txt", " 🔥", "\u2002", "%\u008541", `"/x`, "\r\n"}
	for _, prefix := range prefixes {
		for _, trigger := range triggers {
			for _, suffix := range suffixes {
				name := prefix + trigger + suffix
				for _, kind := range []string{"attachment", "inline", "X-Download"} {
					assertFilenameContract(t, name, dispo.ContentDisposition(kind, name))
				}
			}
		}
	}
}

func TestContentDisposition_BenchmarkBaselines(t *testing.T) {
	for _, baseline := range []struct {
		name string
		fn   func(string, string) string
	}{
		{"stdlib", contentDispositionStdlib},
		{"replace", contentDispositionReplace},
	} {
		t.Run(baseline.name, func(t *testing.T) {
			for _, name := range []string{"file.txt", `a"b.txt`, `a/b\c"d.txt`, "a  b.txt", "a\tb.txt", "a\u00a0🔥", "file%20name.txt", "🔥%\x0041", "\xff.txt", "literal; filename*=UTF-8''name", "\xc2\x00\xa0.txt", "\xe2\x00\x82\xac.txt"} {
				t.Run(name, func(t *testing.T) {
					for _, kind := range []string{"attachment", " \tINLINE\r\n", "X-Download", "invalid type"} {
						out := baseline.fn(kind, name)
						assertFilenameContract(t, name, out)
						gotType, _, err := mime.ParseMediaType(out)
						if want := dispo.NormalizeDispositionType(kind); err != nil || gotType != want {
							t.Fatalf("disposition for %q: got %q (%v), want %q", kind, gotType, err, want)
						}
					}
				})
			}
		})
	}
}

func TestContentDisposition_ByteAndBufferBoundaries(t *testing.T) {
	for b := range 256 {
		name := "a" + string([]byte{byte(b)}) + "%\x0041🔥.txt"
		assertFilenameContract(t, name, dispo.Attachment(name))
	}
	for _, size := range []int{84, 85, 86, 127, 128, 129, 253, 254, 255, 256, 257, 511, 512, 513, 4096} {
		for _, chunk := range []string{"a", `"`, "\u00a0", "🔥"} {
			name := strings.Repeat(chunk, size) + " /%\u008541🔥.txt"
			assertFilenameContract(t, name, dispo.Attachment(name))
		}
		prefix := strings.Repeat("a", size)
		for _, name := range []string{prefix + "🔥\u2002\xff\ufffd/\u0085%\x0041", prefix + `"tail.txt`, `"` + prefix + ".txt"} {
			assertFilenameContract(t, name, dispo.Attachment(name))
		}
	}
}

func TestContentDisposition_InternalPadding(t *testing.T) {
	for _, middle := range []string{
		strings.Repeat("\u2002", 1365), strings.Repeat("a\u00a0", 1365),
		strings.Repeat("a\u0085", 1365), strings.Repeat("\u00a0\u2002\u202f", 256),
		"\xc2\x00\xa0\ufffd\xff", "%\u008541", "%4\x001",
	} {
		for _, prefix := range []string{"a", "⚡%20/", strings.Repeat("a", 247), strings.Repeat("x", 257)} {
			for _, suffix := range []string{"z", "🔥.txt"} {
				name := prefix + middle + suffix
				assertFilenameContract(t, name, dispo.Attachment(name))
			}
		}
	}
}

func TestNormalizeDispositionType_AllBytes(t *testing.T) {
	const allowed = "!#$%&'*+-.0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ^_`abcdefghijklmnopqrstuvwxyz|~"
	for b := range 256 {
		in := "X" + string([]byte{byte(b)}) + "Y"
		want := "attachment"
		if strings.IndexByte(allowed, byte(b)) >= 0 {
			want = strings.ToLower(in)
		}
		if got := dispo.NormalizeDispositionType(in); got != want {
			t.Fatalf("NormalizeDispositionType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContentDisposition_PercentHexBoundaries(t *testing.T) {
	for b := range 256 {
		for _, pair := range []string{string([]byte{byte(b), 'A'}), string([]byte{'a', byte(b)})} {
			name := "report%" + pair + "🔥.txt"
			assertFilenameContract(t, name, dispo.Attachment(name))
		}
	}
}

func TestNormalizeDispositionType_TrimmedExtensions(t *testing.T) {
	for _, input := range []string{"x-download", "X-Download", "form-data", "*"} {
		padded := strings.Repeat(" \t\r\n", 1024) + input + " \t"
		want := strings.ToLower(input)
		if got := dispo.NormalizeDispositionType(padded); got != want {
			t.Fatalf("trimmed disposition = %q, want %q", got, want)
		}
		if got := dispo.ContentDisposition(padded, ""); got != want {
			t.Fatalf("disposition-only header = %q, want %q", got, want)
		}
	}
}

func TestContentDisposition_LargeInvalidUTF8(t *testing.T) {
	for _, prefix := range []string{"", strings.Repeat("a", 4096), strings.Repeat("🔥", 1024)} {
		for _, damaged := range []string{strings.Repeat("\xff", 1024), "\xff", strings.Repeat("\ufffd", 1024), "\xed\xa0\x80"} {
			for _, name := range []string{prefix + damaged + ".txt", damaged + prefix + ".txt"} {
				assertFilenameContract(t, name, dispo.Attachment(name))
			}
		}
	}
}
