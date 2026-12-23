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
	browser := &device.Mock{}
	if err := design.DownloadFile(device.WithMock(t.Context(), browser), design.PickedFile{Name: "a.csv", MIME: "text/csv", Data: []byte("1")}); err != nil {
		t.Fatal(err)
	}
	if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "a.csv" || string(browser.Downloads[0].Data) != "1" {
		t.Errorf("downloaded %+v", browser.Downloads)
	}
	browser = &device.Mock{}
	if err := design.DownloadFile(device.WithMock(t.Context(), browser), design.PickedFile{Name: "logo.svg", MIME: "image/svg+xml", Data: []byte("<svg/>")}); err != nil {
		t.Fatal(err)
	}
	if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "logo.svg" || browser.Downloads[0].MimeType != "application/octet-stream" {
		t.Errorf("a drawing: downloaded %+v", browser.Downloads)
	}
	if err := design.Print(t.Context()); !errors.Is(err, device.ErrUnavailable) {
		t.Errorf("printing off the browser said %v", err)
	}
}
