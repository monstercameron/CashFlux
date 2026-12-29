// SPDX-License-Identifier: MIT

package docfile_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/docfile"
)

// The first bytes of a PNG and a JPEG, which is all the check reads.
var (
	pngTestBytes  = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpegTestBytes = []byte("\xff\xd8\xff\xe0\x00\x10JFIF")
)

// utf16 encodes ASCII text as UTF-16 with a byte-order mark.
func utf16Bytes(text string, littleEndian bool) []byte {
	out := []byte{0xFF, 0xFE}
	if !littleEndian {
		out = []byte{0xFE, 0xFF}
	}
	for _, r := range []byte(text) {
		if littleEndian {
			out = append(out, r, 0)
		} else {
			out = append(out, 0, r)
		}
	}
	return out
}

func TestCheckRefusesWhatABrowserWouldRun(t *testing.T) {
	pad := strings.Repeat(" ", 600)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`
	refused := []struct {
		name, file, mime string
		data             []byte
	}{
		{"html with a charset", "a.pdf", "text/html; charset=utf-8", []byte("x")},
		{"svg with parameters", "a.png", "image/svg+xml;charset=utf-8", []byte("x")},
		{"upper-case svg", "a.svg", "IMAGE/SVG+XML", []byte("x")},
		{"text javascript", "a.txt", "text/javascript", []byte("x")},
		{"application javascript", "a.txt", "application/javascript", []byte("x")},
		{"xslt", "a.txt", "application/xslt+xml", []byte("x")},
		{"text xsl", "a.txt", "text/xsl", []byte("x")},
		{"xhtml", "a.txt", "application/xhtml+xml", []byte("x")},
		{"blank type but a .svg name", "logo.SVG", "", []byte("x")},
		{"spoofed pdf type but a .html name", "page.html", "application/pdf", []byte("x")},
		{"trailing dot hides the extension", "page.htm.", "application/pdf", []byte("x")},
		{"png type with svg bytes", "a.png", "image/png", []byte(svg)},
		{"pdf type with html bytes", "a.pdf", "application/pdf", []byte("\n  <!DOCTYPE html><html></html>")},
		{"unknown image subtype", "a.png", "image/x-evil", []byte("x")},
		{"malformed type", "a.pdf", "not a/type;;=", []byte("x")},
		{"markup after 512 bytes of whitespace", "a.pdf", "application/pdf", []byte(pad + svg)},
		{"markup after a long comment", "a.txt", "", []byte("<!-- " + strings.Repeat("x", 2000) + " --><svg/>")},
		{"markup after a byte-order mark and blanks", "a.pdf", "application/pdf", []byte("\xef\xbb\xbf \r\n" + svg)},
		{"utf-16 little endian markup", "a.pdf", "application/pdf", utf16Bytes(svg, true)},
		{"utf-16 big endian markup", "a.pdf", "application/pdf", utf16Bytes(svg, false)},
		{"script deep inside a text file", "a.txt", "text/plain", []byte(strings.Repeat("hello\n", 500) + "<script>alert(1)</script>")},
		{"doctype with blanks first", "a.txt", "", []byte("\t\n<!DOCTYPE html><title>x</title>")},
		{"xml prolog", "a.txt", "", []byte("<?xml version='1.0'?><svg/>")},
		{"a name ending in a slash", "evil.svg/", "application/pdf", []byte("%PDF")},
		{"a name ending in a backslash", `evil.html\`, "application/pdf", []byte("%PDF")},
		{".shtml", "page.shtml", "application/pdf", []byte("%PDF")},
		{".xhtm", "page.xhtm", "application/pdf", []byte("%PDF")},
		{".mht", "page.mht", "application/pdf", []byte("%PDF")},
		{".mhtml", "page.MHTML", "application/pdf", []byte("%PDF")},
		{"a png with text bytes", "a.png", "image/png", []byte("not a png")},
		{"a jpeg with pdf bytes", "a.jpg", "image/jpeg", []byte("%PDF-1.4")},
		{"a gif with html bytes", "a.gif", "image/gif", []byte("<html></html>")},
		{"a webp without its signature", "a.webp", "image/webp", []byte("RIFF\x00\x00\x00\x00WAVE")},
		{"a program named .pdf", "prog.pdf", "application/pdf", []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"a program named .pdf without mime", "prog.pdf", "", []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"a program named .pdf. with trailing dot", "prog.pdf.", "application/octet-stream", []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"a jpeg named .png", "a.png", "image/png", jpegTestBytes},
		{"a png named .jpg", "a.jpg", "image/jpeg", pngTestBytes},
		{"a png named .webp", "a.webp", "image/webp", pngTestBytes},
		{"a program named .png without mime", "prog.png", "", []byte("MZ\x90\x00")},
		{"a program named .jpeg without mime", "prog.jpeg", "", []byte("MZ\x90\x00")},
		{"a program named .webp without mime", "prog.webp", "", []byte("MZ\x90\x00")},
		{"a pdf header past the first 1024 bytes", "late.pdf", "application/pdf", append(bytes.Repeat([]byte{' '}, 1024), []byte("%PDF-1.7\n")...)},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := docfile.Check(tt.file, tt.mime, tt.data); !errors.Is(err, docfile.ErrUnsupported) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestCheckAcceptsRasterImagesAndPlainDocuments(t *testing.T) {
	pjlScannerPDF := append([]byte("\x1b%-12345X@PJL JOB NAME=\"SCAN\"\r\n@PJL ENTER LANGUAGE=PDF\r\n"), []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3")...)
	exifJPEG := []byte("\xff\xd8\xff\xe1\x00\x16Exif\x00\x00MM\x00*")
	accepted := []struct {
		name, file, mime, want, wantKind string
		data                             []byte
	}{
		{"a type with capitals", "scan.png", "IMAGE/PNG", "image/png", "image", pngTestBytes},
		{"a type with parameters", "scan.jpg", "image/jpeg; q=1", "image/jpeg", "image", jpegTestBytes},
		{"phone exif jpeg", "IMG_1024.JPG", "image/jpeg", "image/jpeg", "image", exifJPEG},
		{"tiff", "a.tif", "image/tiff", "image/tiff", "image", []byte("II*\x00\x08")},
		{"png", "a.png", "image/png", "image/png", "image", pngTestBytes},
		{"jpeg", "a.jpg", "image/jpeg", "image/jpeg", "image", jpegTestBytes},
		{"gif", "a.gif", "image/gif", "image/gif", "image", []byte("GIF89a\x01\x00")},
		{"webp", "a.webp", "image/webp", "image/webp", "image", []byte("RIFF\x10\x00\x00\x00WEBPVP8 ")},
		{"webp extended", "photo.webp", "image/webp", "image/webp", "image", []byte("RIFF\x20\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00")},
		{"bmp", "a.bmp", "image/bmp", "image/bmp", "image", []byte("BM\x36\x00\x00\x00")},
		{"heic", "a.heic", "image/heic", "image/heic", "image", []byte("\x00\x00\x00\x18ftypheic")},
		{"phone heif mif1", "IMG_2048.HEIC", "image/heif", "image/heif", "image", []byte("\x00\x00\x00\x1cftypmif1\x00\x00\x00\x00mif1heic")},
		{"pdf", "a.pdf", "application/pdf", "application/pdf", "document", []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3")},
		{"pdf with utf-8 bom", "bank.pdf", "application/pdf", "application/pdf", "document", []byte("\xef\xbb\xbf%PDF-1.7\n")},
		{"pdf with leading blanks", "scan.pdf", "application/pdf", "application/pdf", "document", []byte("\r\n  %PDF-1.5\n")},
		{"scanner pdf with pjl preamble", "scanner.pdf", "application/pdf", "application/pdf", "document", pjlScannerPDF},
		{"scanner pdf without declared mime", "scanner.pdf", "", "", "document", pjlScannerPDF},
		{"plain text", "notes.txt", "text/plain", "text/plain", "document", []byte("Account number ends 4412. Call 555-0100.")},
		{"a zip based office file", "a.docx", "", "", "document", []byte("PK\x03\x04\x14\x00\x00\x00")},
	}
	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			got, err := docfile.Check(tt.file, tt.mime, tt.data)
			if err != nil || got != (docfile.File{MIME: tt.want, Kind: tt.wantKind}) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestCheckRefusesFilesThatCannotBeStored(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"a.pdf", nil, docfile.ErrEmpty},
		{"a.pdf", bytes.Repeat([]byte{'a'}, docfile.MaxBytes+1), docfile.ErrTooLarge},
		{" ", []byte("%PDF"), docfile.ErrUnnamed},
	} {
		if _, err := docfile.CheckAgain(tt.name, "application/pdf", tt.data); !errors.Is(err, tt.want) && tt.want != docfile.ErrTooLarge {
			t.Errorf("again: got %v, want %v", err, tt.want)
		}
		if _, err := docfile.Check(tt.name, "application/pdf", tt.data); !errors.Is(err, tt.want) {
			t.Errorf("got %v, want %v", err, tt.want)
		}
	}
}

func TestSafeMIME(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	for _, tc := range []struct {
		name       string
		mime       string
		data       []byte
		wantMIME   string
		wantInline bool
	}{
		{"html", "text/html", []byte("<!doctype html><html><script>alert(1)</script></html>"), "application/octet-stream", false},
		{"html-params", "TEXT/HTML; charset=utf-8", []byte("<html></html>"), "application/octet-stream", false},
		{"xhtml", "application/xhtml+xml", []byte("<html xmlns=\"http://www.w3.org/1999/xhtml\"/>"), "application/octet-stream", false},
		{"svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "application/octet-stream", false},
		{"xml", "text/xml", []byte(`<?xml version="1.0"?><root/>`), "application/octet-stream", false},
		{"app-xml", "application/xml", []byte(`<root/>`), "application/octet-stream", false},
		{"js", "text/javascript", []byte("alert(1)"), "application/octet-stream", false},
		{"renamed-html-as-png", "image/png", []byte("<!doctype html><html><script>alert(1)</script></html>"), "application/octet-stream", false},
		{"non-raster-as-png", "image/png", []byte("not a png"), "application/octet-stream", false},
		{"disguised-pdf", "application/pdf", []byte("<html><script>alert(1)</script></html>"), "application/octet-stream", false},
		{"program-as-pdf", "application/pdf", []byte("MZ\x90\x00\x03\x00"), "application/octet-stream", false},
		{"jpeg-as-png", "image/png", jpeg, "application/octet-stream", false},
		{"png-as-jpeg", "image/jpeg", png, "application/octet-stream", false},
		{"png-as-webp", "image/webp", png, "application/octet-stream", false},
		{"disguised-txt", "text/plain", []byte("<script>alert(1)</script>"), "application/octet-stream", false},
		{"unknown-type", "application/x-unknown", []byte("opaque"), "application/octet-stream", false},
		{"unknown-exe", "application/x-msdownload", []byte("MZ"), "application/octet-stream", false},
		{"empty-type", "", []byte("plain"), "application/octet-stream", false},
		{"normal-pdf", "application/pdf", []byte("%PDF-1.7\n"), "application/pdf", true},
		{"scanner-pdf-with-preamble", "application/pdf", []byte("\xef\xbb\xbf%PDF-1.7\n"), "application/pdf", true},
		{"pdf-header-past-1024", "application/pdf", append(bytes.Repeat([]byte{' '}, 1024), []byte("%PDF-1.7\n")...), "application/octet-stream", false},
		{"normal-png", "image/png", png, "image/png", true},
		{"normal-jpeg", "image/jpeg", jpeg, "image/jpeg", true},
		{"normal-csv", "text/csv", []byte("date,amount\n2026-01-01,10\n"), "text/csv", false},
		{"normal-json", "application/json", []byte(`{"ok":true}`), "application/json", false},
		{"normal-md", "text/markdown;charset=utf-8", []byte("# Summary\nAll good."), "text/markdown", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotMIME, gotInline := docfile.SafeMIME(tc.mime, tc.data)
			if gotMIME != tc.wantMIME || gotInline != tc.wantInline {
				t.Errorf("SafeMIME(%q) = (%q, %t), want (%q, %t)", tc.mime, gotMIME, gotInline, tc.wantMIME, tc.wantInline)
			}
		})
	}
}

// TestSizeLimits fails when a file of 20 MB is refused, or one that an earlier version took cannot be
// chosen again (#741).
func TestSizeLimits(t *testing.T) {
	for _, tt := range []struct {
		size         int
		first, again error
	}{
		{20_000_000, nil, nil}, {20_000_001, docfile.ErrTooLarge, nil}, {23 << 20, docfile.ErrTooLarge, nil}, {23<<20 + 1, docfile.ErrTooLarge, docfile.ErrTooLarge},
	} {
		data := bytes.Repeat([]byte{'a'}, tt.size)
		copy(data, "%PDF-")
		if _, err := docfile.Check("a.pdf", "application/pdf", data); !errors.Is(err, tt.first) {
			t.Errorf("%d bytes: %v, want %v", tt.size, err, tt.first)
		}
		if _, err := docfile.CheckAgain("a.pdf", "application/pdf", data); !errors.Is(err, tt.again) {
			t.Errorf("%d bytes again: %v, want %v", tt.size, err, tt.again)
		}
	}
}

func FuzzCheck(f *testing.F) {
	f.Add("a.pdf", "application/pdf", []byte("%PDF-1.7\n"))
	f.Add("prog.pdf", "application/pdf", []byte("MZ\x90\x00"))
	f.Add("a.png", "image/png", pngTestBytes)
	f.Add("a.jpg", "image/jpeg", jpegTestBytes)
	f.Add("a.webp", "image/webp", []byte("RIFF\x10\x00\x00\x00WEBPVP8 "))
	f.Add("evil.svg", "image/svg+xml", []byte("<svg/>"))
	f.Add("notes.txt", "text/plain", []byte("hello"))
	f.Fuzz(func(t *testing.T, name, declared string, data []byte) {
		if len(data) > 128<<10 {
			return
		}
		got, err := docfile.Check(name, declared, data)
		if err != nil {
			return
		}
		// Any accepted file whose MIME is PDF, PNG, JPEG or WebP must carry its header (within 1024 bytes for PDF).
		if got.MIME == "application/pdf" && !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
			t.Fatalf("accepted non-PDF as application/pdf: %q %x", name, data[:min(len(data), 16)])
		}
		if (got.MIME == "image/png" || got.MIME == "image/x-png") && !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			t.Fatalf("accepted non-PNG as %s: %q %x", got.MIME, name, data[:min(len(data), 16)])
		}
		if (got.MIME == "image/jpeg" || got.MIME == "image/jpg") && !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
			t.Fatalf("accepted non-JPEG as %s: %q %x", got.MIME, name, data[:min(len(data), 16)])
		}
		if got.MIME == "image/webp" && (len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP") {
			t.Fatalf("accepted non-WebP as image/webp: %q %x", name, data[:min(len(data), 16)])
		}
		_, _ = docfile.SafeMIME(declared, data)
	})
}
