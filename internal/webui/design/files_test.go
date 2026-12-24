// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestFileView(t *testing.T) {
	var mu sync.Mutex
	fail := errors.New("gone")
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.FileView(ctx, design.FileViewOpts{ID: "7", Name: kit.Lit("Receipt"), Load: func(_ context.Context, id string) (design.PickedFile, error) {
			mu.Lock()
			defer mu.Unlock()
			return design.PickedFile{Name: id + ".pdf", MIME: "application/pdf", Data: []byte("%PDF")}, fail
		}})
	})
	s.WaitFor("why it is not there", func() bool { return strings.Contains(s.Text(), "This could not be loaded") })
	mu.Lock()
	fail = nil
	mu.Unlock()
	s.Press("button", "Try again")
	s.WaitFor("what to do with a file nobody can draw", func() bool { return strings.Contains(s.Text(), "Download it to see it") })
}

func TestDownloadAndPrint(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	for _, tc := range []struct {
		name, mime string
		data       []byte
		wantMIME   string
	}{
		{"a.csv", "text/csv", []byte("date,amount\n2026-01-01,10\n"), "text/csv"},
		{"doc.pdf", "application/pdf", []byte("%PDF-1.7\n"), "application/pdf"},
		{"photo.png", "image/png", png, "image/png"},
		{"logo.svg", "image/svg+xml", []byte("<svg/>"), "application/octet-stream"},
		{"page.html", "text/html", []byte("<!doctype html><script>alert(1)</script>"), "application/octet-stream"},
		{"feed.xml", "application/xml", []byte(`<?xml version="1.0"?><a/>`), "application/octet-stream"},
		{"fake.png", "image/png", []byte("<!doctype html><script>alert(1)</script>"), "application/octet-stream"},
		{"blob.bin", "application/x-unknown", []byte("hello"), "application/octet-stream"},
		{"empty.bin", "", []byte("hello"), "application/octet-stream"},
	} {
		browser := &device.Mock{}
		if err := design.DownloadFile(device.WithMock(t.Context(), browser), design.PickedFile{Name: tc.name, MIME: tc.mime, Data: tc.data}); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != tc.name || browser.Downloads[0].MimeType != tc.wantMIME {
			t.Errorf("%s: downloaded %+v, want mime %q", tc.name, browser.Downloads, tc.wantMIME)
		}
	}
	if err := design.Print(t.Context()); !errors.Is(err, device.ErrUnavailable) {
		t.Errorf("printing off the browser said %v", err)
	}
}
