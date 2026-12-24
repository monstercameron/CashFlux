// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestDownloadAndShowDocumentSafeContentTypes(t *testing.T) {
	global := js.Global()
	oldBlob, oldURL, oldDoc, oldOpen := global.Get("Blob"), global.Get("URL"), global.Get("document"), global.Get("open")
	t.Cleanup(func() {
		global.Set("Blob", oldBlob)
		global.Set("URL", oldURL)
		global.Set("document", oldDoc)
		global.Set("open", oldOpen)
	})

	global.Call("eval", `(function(){
		globalThis.__dlTypes = [];
		globalThis.__opened = 0;
		globalThis.Blob = function(parts, opts) {
			globalThis.__dlTypes.push(opts && opts.type ? String(opts.type) : "");
			return { parts: parts, type: opts && opts.type };
		};
		globalThis.URL = {
			createObjectURL: function() { return "blob:test"; },
			revokeObjectURL: function() {}
		};
		globalThis.open = function() {
			globalThis.__opened++;
			return {};
		};
		globalThis.document = {
			body: { appendChild: function(){}, removeChild: function(){} },
			createElement: function() { return { setAttribute: function(){}, click: function(){} }; }
		};
	})()`)

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	cases := []struct {
		name         string
		mime         string
		data         []byte
		wantDownload string
		wantShow     string
		wantOpen     bool
	}{
		{"chart.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "application/octet-stream", "application/octet-stream", false},
		{"page.html", "text/html; charset=utf-8", []byte(`<!doctype html><html><script>alert(1)</script></html>`), "application/octet-stream", "application/octet-stream", false},
		{"doc.xhtml", "application/xhtml+xml", []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><script>alert(1)</script></html>`), "application/octet-stream", "application/octet-stream", false},
		{"feed.xml", "application/xml", []byte(`<?xml version="1.0"?><root/>`), "application/octet-stream", "application/octet-stream", false},
		{"disguised.png", "image/png", []byte(`<!doctype html><html><body>not a png</body></html>`), "application/octet-stream", "application/octet-stream", false},
		{"unknown.bin", "application/x-unknown", []byte(`opaque`), "application/octet-stream", "application/octet-stream", false},
		{"empty.bin", "", []byte(`opaque`), "application/octet-stream", "application/octet-stream", false},
		{"bill.pdf", "application/pdf", []byte("%PDF-1.7\n"), "application/pdf", "application/pdf", true},
		{"photo.png", "image/png", png, "image/png", "image/png", true},
		{"rows.csv", "text/csv", []byte("date,amount\n2026-01-01,10\n"), "text/csv", "application/octet-stream", false},
	}

	wantOpens := 0
	for i, tc := range cases {
		downloadBytes(tc.name, tc.mime, tc.data)
		showDocumentBytes(domain.Artifact{Name: tc.name, MIME: tc.mime}, tc.data)
		if tc.wantOpen {
			wantOpens++
		}
		types := global.Get("__dlTypes")
		if got := types.Index(i * 2).String(); got != tc.wantDownload {
			t.Errorf("%s downloadBytes blob type = %q, want %q", tc.name, got, tc.wantDownload)
		}
		if got := types.Index(i*2 + 1).String(); got != tc.wantShow {
			t.Errorf("%s showDocumentBytes blob type = %q, want %q", tc.name, got, tc.wantShow)
		}
	}
	if opened := global.Get("__opened").Int(); opened != wantOpens {
		t.Fatalf("window.open called %d times, want %d", opened, wantOpens)
	}
}
