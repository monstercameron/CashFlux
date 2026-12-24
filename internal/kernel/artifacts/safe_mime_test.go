// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestSafeMIMEAndContents(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	html := []byte("<!doctype html><html><script>alert(1)</script></html>")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	xml := []byte(`<?xml version="1.0"?><root/>`)
	pdf := []byte("%PDF-1.7\n")
	csv := []byte("date,amount\n2026-01-01,10\n")

	for _, tc := range []struct {
		name       string
		mime       string
		data       []byte
		wantMIME   string
		wantInline bool
	}{
		{"html", "text/html", html, "application/octet-stream", false},
		{"svg", "image/svg+xml", svg, "application/octet-stream", false},
		{"xml", "application/xml", xml, "application/octet-stream", false},
		{"renamed-html.png", "image/png", html, "application/octet-stream", false},
		{"unknown", "application/x-unknown", []byte("opaque"), "application/octet-stream", false},
		{"empty", "", []byte("opaque"), "application/octet-stream", false},
		{"pdf", "application/pdf", pdf, "application/pdf", true},
		{"png", "image/png", png, "image/png", true},
		{"csv", "text/csv", csv, "text/csv", false},
	} {
		t.Run("SafeMIME/"+tc.name, func(t *testing.T) {
			gotMIME, gotInline := artifacts.SafeMIME(tc.mime, tc.data)
			if gotMIME != tc.wantMIME || gotInline != tc.wantInline {
				t.Errorf("SafeMIME(%q) = (%q, %t), want (%q, %t)", tc.mime, gotMIME, gotInline, tc.wantMIME, tc.wantInline)
			}
		})
	}

	f, _, api := start(t)
	for id, tc := range map[string]struct {
		name, kind, mime string
		data             []byte
		wantMIME         string
		wantShow         bool
	}{
		"html":    {"page.html", "document", "text/html", html, "application/octet-stream", false},
		"svg-doc": {"plan.txt", "document", "text/plain", svg, "application/octet-stream", false},
		"svg-pic": {"logo.svg", "image", "image/svg+xml", svg, "image/svg+xml", true},
		"xml":     {"feed.xml", "document", "application/xml", xml, "application/octet-stream", false},
		"fake":    {"fake.png", "image", "image/png", html, "application/octet-stream", false},
		"unknown": {"blob.bin", "document", "application/x-unknown", []byte("opaque"), "application/octet-stream", false},
		"empty":   {"empty.bin", "document", "", []byte("opaque"), "application/octet-stream", false},
		"pdf":     {"bill.pdf", "document", "application/pdf", pdf, "application/pdf", false},
		"png":     {"photo.png", "image", "image/png", png, "image/png", true},
		"csv":     {"rows.csv", "csv", "text/csv", csv, "text/csv", false},
	} {
		kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{
			ID: id, Name: tc.name, Kind: tc.kind, MIME: tc.mime, Bytes: tc.data, Size: len(tc.data),
		})
		got, err := api.Contents(t.Context(), id)
		if err != nil {
			t.Fatalf("%s: Contents failed: %v", id, err)
		}
		if got.MIME != tc.wantMIME || got.CanShow != tc.wantShow {
			t.Errorf("%s: Contents = (MIME=%q, CanShow=%t), want (%q, %t)", id, got.MIME, got.CanShow, tc.wantMIME, tc.wantShow)
		}
	}
}
