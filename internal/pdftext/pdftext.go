// SPDX-License-Identifier: MIT

// Package pdftext provides a minimal pure-Go text extractor for simple PDFs.
// It handles:
//   - Uncompressed content streams
//   - FlateDecode (zlib/deflate) compressed content streams
//   - The operators that show text, and those that say where it stands
//   - Both literal strings (...) and hex strings <…>
//
// Limitations (documented):
//   - Does not handle encrypted PDFs — returns [ErrEncrypted].
//   - Does not handle image-only (scanned) PDFs — returns [ErrNoText].
//   - Does not decode font encodings; multi-byte / CID-keyed fonts (e.g. CJK,
//     embedded Unicode maps) may produce garbled output. For those files an
//     AI/vision fallback (C74 Tier 3) is recommended.
//   - ASCIIHexDecode and ASCII85Decode streams are not decoded; they appear only
//     in very old PDFs and are skipped silently.
//   - Does not follow cross-reference streams (PDF 1.5+ compressed xref) for
//     locating streams; it scans the raw bytes instead.
//
// Pure Go, stdlib only (compress/flate, bytes, strings). No syscall/js.
package pdftext

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ErrEncrypted is returned when the PDF is encrypted.
var ErrEncrypted = errors.New("pdftext: PDF is encrypted; cannot extract text")

// ErrNoText is returned when no text operators were found (image-only or empty PDF).
var ErrNoText = errors.New("pdftext: no text found; PDF may be image-only")

// ExtractText extracts all text from a simple PDF. It returns the concatenated
// text of all content streams found in the file, with a line for each line of a
// page. A line where two pieces may be one number or two has U+FFFD between them.
func ExtractText(data []byte) (string, error) {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return "", fmt.Errorf("pdftext: not a PDF (missing %%PDF header)")
	}

	// Encrypted PDFs cannot be decoded.
	if bytes.Contains(data, []byte("/Encrypt")) {
		return "", ErrEncrypted
	}

	streams := extractStreams(data)

	var sb strings.Builder
	found := false

	for _, raw := range streams {
		text := readPage(string(raw))
		if text != "" {
			found = true
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(text)
		}
	}

	if !found {
		return "", ErrNoText
	}
	return strings.TrimSpace(sb.String()), nil
}

// extractStreams scans the PDF bytes for all stream…endstream pairs and returns
// their decoded contents. FlateDecode streams are decompressed; others are
// returned as-is (they may not contain text operators but won't cause errors).
func extractStreams(data []byte) [][]byte {
	var out [][]byte
	pos, room := 0, int64(maxDecompressedBytes)
	for {
		// Find next "stream" keyword.
		idx := bytes.Index(data[pos:], []byte("stream"))
		if idx < 0 {
			break
		}
		streamStart := pos + idx + len("stream")
		// Skip the mandatory CR, LF, or CRLF after "stream".
		if streamStart < len(data) && data[streamStart] == '\r' {
			streamStart++
		}
		if streamStart < len(data) && data[streamStart] == '\n' {
			streamStart++
		}

		// Find the matching "endstream".
		endIdx := bytes.Index(data[streamStart:], []byte("endstream"))
		if endIdx < 0 {
			break
		}
		raw := data[streamStart : streamStart+endIdx]

		// Look backwards from "stream" to find the stream dictionary and detect
		// /Filter /FlateDecode (or /Fl short form).
		dictRegion := data[pos : pos+idx]
		isFlate := bytes.Contains(dictRegion, []byte("/FlateDecode")) ||
			bytes.Contains(dictRegion, []byte("/Fl\n")) ||
			bytes.Contains(dictRegion, []byte("/Fl ")) ||
			bytes.Contains(dictRegion, []byte("/Fl/")) ||
			bytes.Contains(dictRegion, []byte("/Fl>"))

		if isFlate {
			if decoded, err := zlibDecode(raw, room); err == nil {
				out = append(out, decoded)
				room -= int64(len(decoded))
			}
			// If decoding fails (e.g. corrupted stream), skip it.
		} else {
			out = append(out, raw)
		}

		pos = streamStart + endIdx + len("endstream")
	}
	return out
}

// maxDecompressedBytes caps all streams of a file together (50 MB), as in the xlsx and docx readers.
const maxDecompressedBytes = 50 << 20

var errTooLarge = errors.New("pdftext: the streams are too large")

// zlibDecode decompresses a FlateDecode stream (zlib format) of at most room bytes. A line break behind
// it does no harm. It must not be cut off, because the last byte of a checksum can look like one.
func zlibDecode(data []byte, room int64) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, room+1))
	if err == nil && int64(len(out)) > room {
		return nil, errTooLarge
	}
	return out, err
}

// isDelimiter reports whether a character ends a keyword, a number or a name.
func isDelimiter(c byte) bool { return strings.IndexByte(" \t\r\n()<>[]{}/%", c) >= 0 }

// scanLiteralString scans from position start (which must be '(') and returns
// the end position (exclusive, i.e. past the closing ')') and whether it succeeded.
// It handles nested parentheses and backslash escapes.
func scanLiteralString(s string, start int) (int, bool) {
	depth := 0
	for i := start; i < len(s); i++ {
		ch := s[i]
		if ch == '\\' {
			i++ // skip escaped character
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return len(s), false
}

// decodeLiteralString handles PDF escape sequences inside a literal string.
func decodeLiteralString(s string) string {
	var sb strings.Builder
	i := 0
	for i < len(s) {
		ch := s[i]
		if ch != '\\' {
			sb.WriteByte(ch)
			i++
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch s[i] {
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case 'b':
			sb.WriteByte('\b')
		case 'f':
			sb.WriteByte('\f')
		case '(', ')', '\\':
			sb.WriteByte(s[i])
		case '\r':
			// Line continuation: skip optional following '\n'.
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
		case '\n':
			// Line continuation.
		default:
			// Octal sequence: up to 3 digits.
			if s[i] >= '0' && s[i] <= '7' {
				oct := string(s[i])
				if i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7' {
					i++
					oct += string(s[i])
					if i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '7' {
						i++
						oct += string(s[i])
					}
				}
				v, _ := strconv.ParseUint(oct, 8, 8)
				sb.WriteByte(byte(v))
			} else {
				sb.WriteByte(s[i])
			}
		}
		i++
	}
	return sb.String()
}

// decodeHexString decodes a PDF hex string (pairs of hex digits, whitespace ignored).
func decodeHexString(s string) string {
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\t", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	if len(s)%2 != 0 {
		s += "0" // PDF spec: odd nibble padded with 0.
	}
	var sb strings.Builder
	for i := 0; i+1 < len(s); i += 2 {
		v, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			continue
		}
		sb.WriteByte(byte(v))
	}
	return sb.String()
}
