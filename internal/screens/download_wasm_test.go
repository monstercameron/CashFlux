// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestDownloadAndShowDocumentForceOctetStreamForActiveTypes(t *testing.T) {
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

	cases := []struct {
		name string
		mime string
		data []byte
	}{
		{"chart.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"page.html", "text/html; charset=utf-8", []byte(`<!doctype html><html><script>alert(1)</script></html>`)},
		{"doc.xhtml", "application/xhtml+xml", []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><script>alert(1)</script></html>`)},
		{"feed.xml", "application/xml", []byte(`<?xml version="1.0"?><root/>`)},
		{"disguised.png", "image/png", []byte(`<html><body>not a png</body></html>`)},
	}

	for _, tc := range cases {
		downloadBytes(tc.name, tc.mime, tc.data)
		showDocumentBytes(domain.Artifact{Name: tc.name, MIME: tc.mime}, tc.data)
	}

	types := global.Get("__dlTypes")
	wantCount := len(cases) * 2
	if types.Length() != wantCount {
		t.Fatalf("recorded %d blob creations, want %d", types.Length(), wantCount)
	}
	for i := range wantCount {
		if got := types.Index(i).String(); got != "application/octet-stream" {
			t.Errorf("blob %d type = %q, want application/octet-stream", i, got)
		}
	}
	if opened := global.Get("__opened").Int(); opened != 0 {
		t.Fatalf("window.open called %d times for active types, want 0", opened)
	}
}
