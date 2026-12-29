// Package dispo provides helpers to build RFC-compliant Content-Disposition
// header values (RFC 6266) with support for internationalized filenames
// using RFC 8187 encoding.
//
// The implementation focuses on:
//   - security (removal of control characters, CRLF injection prevention)
//   - interoperability (ASCII fallback + filename*)
//   - performance (minimal allocations)
//   - strict adherence to RFC 6266 and RFC 8187 where applicable
package dispo

import (
	"net/textproto"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	inline     = "inline"
	attachment = "attachment"

	filenamePrefix     = `; filename="`
	filenameStarPrefix = `; filename*=UTF-8''`
	filenameSuffix     = `"`

	httpTokenSeparators = `()<>@,;:\"/[]?={} `
	hexUpper            = "0123456789ABCDEF"
	filenameScratchSize = 256
)

var encodedWidth = buildEncodedWidth()
var httpTokenCharTable = buildHTTPTokenCharTable()
var simpleFilenameByte = func() [256]bool {
	var table [256]bool
	for b := byte(' '); b < 0x7f; b++ {
		table[b] = b != '"' && b != '/' && b != '\\' && b != '%'
	}
	return table
}()

// ContentDisposition builds a Content-Disposition header value using the
// provided disposition type and filename.
//
// The dispositionType is normalized as follows:
//   - surrounding SP, HTAB, CR and LF are trimmed
//   - "inline" and "attachment" (case-insensitive) are normalized to lowercase
//   - any other valid HTTP token is returned in lowercase
//   - invalid or empty values fall back to "attachment"
//
// The filename is sanitized and encoded according to RFC 6266 and RFC 8187.
//
// Behavior details:
//   - Control characters (including tabs and U+0085) are removed first.
//   - Leading and trailing whitespace is trimmed.
//   - Internal ASCII and Unicode whitespace is normalized to ASCII spaces.
//   - Each invalid UTF-8 byte becomes '_' in filename and U+FFFD in filename*.
//   - If the resulting filename is empty, only the disposition-type is returned.
//
// ASCII handling (filename parameter):
//   - Always emitted when filename is non-empty.
//   - Encoded as quoted-string.
//   - The fallback avoids `\`, `/`, `"`, and `%HH` sequences for interoperability.
//   - Double quotes become '_' in filename and are preserved as %22 in filename*.
//   - Other printable ASCII characters are preserved as-is.
//
// Non-ASCII handling:
//   - Non-ASCII runes are replaced with '_' in the ASCII filename.
//   - The sanitized filename is emitted via filename* using RFC 8187 ext-value
//     syntax with UTF-8, an empty language tag, and percent-encoded UTF-8 bytes.
//   - Path separators are rewritten to '_' in both filename and filename*.
//
// Notes:
//   - filename* is included when the ASCII fallback cannot represent the
//     sanitized filename faithfully, or when path separators were replaced.
//   - Spaces in filename* are encoded as %20.
//   - The function does not enforce filename length limits.
func ContentDisposition(dispositionType, name string) string {
	return contentDisposition(NormalizeDispositionType(dispositionType), name)
}

// Attachment is a shorthand for ContentDisposition("attachment", name).
//
// See ContentDisposition for full behavior description.
func Attachment(name string) string {
	return contentDisposition(attachment, name)
}

// Inline is a shorthand for ContentDisposition("inline", name).
//
// See ContentDisposition for full behavior description.
func Inline(name string) string {
	return contentDisposition(inline, name)
}

func contentDisposition(dispoType, name string) string {
	if name == "" {
		return dispoType
	}

	if out, ok := trySimpleASCIIContentDisposition(dispoType, name); ok {
		return out
	}

	trimmed := strings.TrimFunc(name, isFilenamePadding)
	if len(trimmed) != len(name) {
		name = trimmed
		if name == "" {
			return dispoType
		}

		if out, ok := trySimpleASCIIContentDisposition(dispoType, name); ok {
			return out
		}
	}

	return buildFilename(dispoType, name)
}

// No valid UTF-8 sequence contains this byte. Mark each malformed byte
// before removing controls, which could otherwise join separate fragments.
const invalidByte = 0xff
const escapedReplacement = "%EF%BF%BD"

// Build the fallback while sizing filename*. Most names can be encoded
// directly from the input, without a separate normalization pass.
func buildFilename(dispoType, name string) string {
	var scratch [filenameScratchSize]byte
	fallback := scratch[:0]
	if len(name) > cap(fallback) {
		fallback = make([]byte, 0, len(name))
	}

	star := false
	encodedLen := 0

	for i, r := range name {
		if r < utf8.RuneSelf {
			b := byte(r)
			if isASCIIControl(b) {
				return normalizeFilename(dispoType, name, i, fallback, encodedLen, star)
			}

			encodedLen += int(encodedWidth[b])
			if !simpleFilenameByte[b] && (b != '%' || percentEscape(name, i)) {
				b = '_'
				star = true
			}

			fallback = append(fallback, b)
			continue
		}

		if unicode.IsControl(r) || unicode.IsSpace(r) ||
			(r == utf8.RuneError && !strings.HasPrefix(name[i:], "\uFFFD")) {
			return normalizeFilename(dispoType, name, i, fallback, encodedLen, star)
		}

		star = true
		fallback = append(fallback, '_')
		encodedLen += 3 * utf8.RuneLen(r)
	}

	return formatFilename(dispoType, []byte(name), fallback, len(fallback), encodedLen, star)
}

// The prefix has already been sized. Reuse its fallback buffer for the
// normalized input. All replacements fit within the original byte length.
func normalizeFilename(dispoType, name string, first int, fallback []byte, encodedLen int, star bool) string {
	asciiLen := len(fallback)
	clean := fallback[:0]
	start := 0
	// Repeated Unicode spaces only need one classification.
	var lastSpace rune = -1

	for offset, r := range name[first:] {
		if r < utf8.RuneSelf && !isASCIIControl(byte(r)) {
			b := byte(r)
			if b == '/' || b == '\\' || b == '"' {
				star = true
			}
			encodedLen += int(encodedWidth[b])
			asciiLen++
			continue
		}

		i := first + offset
		size := utf8.RuneLen(r)
		var replacement byte

		switch {
		case unicode.IsControl(r): // Omit controls from both parameters.
		case r == lastSpace || unicode.IsSpace(r):
			lastSpace = r
			replacement = ' '
			encodedLen += 3
			asciiLen++
		case r == utf8.RuneError && !strings.HasPrefix(name[i:], "\uFFFD"):
			replacement = invalidByte
			encodedLen += len(escapedReplacement)
			asciiLen++
			star = true
			size = 1
		default:
			star = true
			encodedLen += 3 * size
			asciiLen++
			continue
		}

		if start < i {
			clean = append(clean, name[start:i]...)
		}

		if replacement != 0 {
			clean = append(clean, replacement)
		}

		start = i + size
	}

	clean = append(clean, name[start:]...)

	return formatFilename(dispoType, clean, nil, asciiLen, encodedLen, star)
}

func percentEscape[S string | []byte](s S, i int) bool {
	return s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2])
}

// A nil fallback means clean contains the normalized bytes and we still
// need to write one fallback byte per rune.
func formatFilename(dispoType string, clean, fallback []byte, asciiLen, encodedLen int, star bool) string {
	// Control removal can make previously separated hex digits adjacent.
	if fallback == nil && !star {
		for i := range clean {
			if percentEscape(clean, i) {
				star = true
				break
			}
		}
	}

	length := len(dispoType) + len(filenamePrefix) + asciiLen + len(filenameSuffix)
	if star {
		length += len(filenameStarPrefix) + encodedLen
	}

	var out strings.Builder
	out.Grow(length)
	out.WriteString(dispoType)
	out.WriteString(filenamePrefix)

	if fallback != nil {
		out.Write(fallback)
	} else if !star {
		out.Write(clean)
	} else {
		writeFallback(&out, clean)
	}

	out.WriteString(filenameSuffix)

	if star {
		out.WriteString(filenameStarPrefix)
		writeEncodedBytes(&out, clean)
	}

	return out.String()
}

func writeFallback(out *strings.Builder, clean []byte) {
	var buf [256]byte
	n := 0

	for i, b := range clean {
		if !simpleFilenameByte[b] {
			// Skip continuation bytes. A marked invalid byte starts its own rune.
			if !utf8.RuneStart(b) {
				continue
			}

			if b != '%' || percentEscape(clean, i) {
				b = '_'
			}
		}

		buf[n] = b
		n++

		if n == len(buf) {
			out.Write(buf[:])
			n = 0
		}
	}

	out.Write(buf[:n])
}

func writeEncodedBytes(out *strings.Builder, name []byte) {
	var buf [256]byte
	n := 0

	for _, b := range name {
		if n > len(buf)-len(escapedReplacement) {
			out.Write(buf[:n])
			n = 0
		}

		if encodedWidth[b] == 1 {
			if b == '/' || b == '\\' {
				b = '_'
			}

			buf[n] = b
			n++

			continue
		}

		if b == invalidByte {
			n += copy(buf[n:], escapedReplacement)
			continue
		}

		buf[n] = '%'
		buf[n+1] = hexUpper[b>>4]
		buf[n+2] = hexUpper[b&15]
		n += 3
	}

	out.Write(buf[:n])
}

func trySimpleASCIIContentDisposition(dispoType, name string) (string, bool) {
	if name[0] == ' ' || name[len(name)-1] == ' ' {
		return "", false
	}

	for i := 0; i < len(name); i++ {
		b := name[i]

		if simpleFilenameByte[b] {
			continue
		}

		if b != '%' || percentEscape(name, i) {
			return "", false
		}
	}

	return dispoType + filenamePrefix + name + filenameSuffix, true
}

// NormalizeDispositionType normalizes a Content-Disposition disposition type.
//
// Surrounding SP, HTAB, CR and LF are trimmed, "inline" and "attachment" are
// canonicalized to lowercase, valid extension tokens are lowercased, and empty
// or invalid values fall back to "attachment".
func NormalizeDispositionType(v string) string {
	switch v {
	case attachment:
		return attachment
	case inline:
		return inline
	}

	originalLen := len(v)
	v = textproto.TrimString(v)
	if !isHTTPToken(v) {
		return attachment
	}

	switch {
	case strings.EqualFold(v, inline):
		return inline
	case strings.EqualFold(v, attachment):
		return attachment
	default:
		normalized := strings.ToLower(v)
		if originalLen-len(v) > len(v) && normalized == v {
			// Detach a small token when discarded padding dominates its storage.
			return strings.Clone(normalized)
		}
		return normalized
	}
}

func isASCIIControl(b byte) bool {
	return b < 0x20 || b == 0x7f
}

func isFilenamePadding(r rune) bool {
	if r < utf8.RuneSelf {
		return r <= ' ' || r == 0x7f
	}

	return unicode.IsControl(r) || unicode.IsSpace(r)
}

func isHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'F') || (b >= 'a' && b <= 'f')
}

func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		if !httpTokenCharTable[s[i]] {
			return false
		}
	}

	return true
}

// Each input byte is removed (0), copied or replaced by '_' (1),
// or percent-encoded (3). Non-ASCII rewrites are handled separately.
func buildEncodedWidth() [256]uint8 {
	var width [256]uint8

	for i := range width {
		b := byte(i)
		switch {
		case isASCIIControl(b):
		case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9', strings.IndexByte("!#$&+-.^_`|~/\\", b) >= 0:
			width[i] = 1
		default:
			width[i] = 3
		}
	}

	return width
}

func buildHTTPTokenCharTable() [256]bool {
	var table [256]bool

	for b := byte(0x21); b < 0x7f; b++ {
		table[b] = true
	}

	for i := range len(httpTokenSeparators) {
		table[httpTokenSeparators[i]] = false
	}

	return table
}
