// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type spyExportAPI struct {
	settings.API
	left   map[settings.ExportKind][]string
	handed atomic.Int32
}

func (s *spyExportAPI) Export(ctx context.Context, kind settings.ExportKind) (settings.File, error) {
	file, err := s.API.Export(ctx, kind)
	if err != nil {
		return file, err
	}
	if file.Type == "text/plain" || file.Type == "" {
		file.Type = "application/octet-stream"
	}
	file.Left = s.left[kind]
	return file, nil
}

func (s *spyExportAPI) Handed(ctx context.Context, id string) error {
	s.handed.Add(1)
	return s.API.Handed(ctx, id)
}

func openWithDeviceMock(t *testing.T, address string, api settings.API, browser *device.Mock) *testkit.TestDOM {
	t.Helper()
	fixture := webuitest.New(t)
	started := rx.New(false)
	mux := router.New()
	mux.Layout(func(ctx context.Context, rc *router.Context, outlet h.Node) h.Node {
		design.FollowAddress(ctx, rc)
		return h.Div(h.If(started.Get, func(ctx context.Context) h.Node {
			return h.Div(outlet, design.Messages(ctx))
		}), h.Div(h.ID("modal-root")))
	}, func(mux *router.Mux) {
		mux.Handle("/settings", Page(api))
	})
	ui := app.New(mux,
		app.WithI18n(i18n.Config{DefaultLocale: "en", Supported: []string{"en"}, Bundle: design.Bundle(Copy)}),
		app.WithSetup(func(ctx context.Context) context.Context {
			if browser != nil {
				ctx = device.WithMock(ctx, browser)
			}
			return design.Provide(ctx, &design.Runtime{
				Kernel:  fixture.Kernel,
				Commits: design.NewCommits().Version(),
				Problem: func(err error) string { return kernelcopy.Problem(err, kerneltext.Say) },
				Notices: func(n []kernel.Notice) string { return kernelcopy.Notices(n, kerneltext.Say) },
			})
		}),
	)
	env := testkit.New(t, testkit.WithApp(ui))
	env.SetReducedMotion(true)
	dom := env.HydrateSSR(address)
	started.Set(true)
	env.Flush()
	return dom
}

func waitForDOM(t *testing.T, dom *testkit.TestDOM, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		dom.Env().Flush()
		if done() {
			dom.Env().Flush()
			return
		}
	}
	t.Fatalf("waited in vain for %s; the page says:\n%s", what, webuitest.PlainText(dom.Text()))
}

func TestDeliverExportsUseDownloadAndBackupFallsBack(t *testing.T) {
	t.Run("non-backup uses DownloadFile even when picker would cancel", func(t *testing.T) {
		api := &spyExportAPI{API: WholeExample()}
		p := &page{area: api}
		browser := device.NewMock()
		ctx := device.WithFilePickerProvider(device.WithMock(t.Context(), browser), cancelPicker{})
		file := settings.File{ID: "exp", Name: "household.json", Type: "application/json", Data: []byte("{}")}

		taken, err := p.deliver(ctx, file, false)
		if err != nil || !taken {
			t.Fatalf("deliver(backup=false) = (%v, %v), want (true, nil)", taken, err)
		}
		if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "household.json" {
			t.Fatalf("Downloads = %+v, want household.json", browser.Downloads)
		}
		if got := api.handed.Load(); got != 0 {
			t.Fatalf("Handed called %d times for non-backup export, want 0", got)
		}
	})

	t.Run("backup cancellation skips Handed and does not download", func(t *testing.T) {
		api := &spyExportAPI{API: WholeExample()}
		p := &page{area: api}
		browser := device.NewMock()
		ctx := device.WithFilePickerProvider(device.WithMock(t.Context(), browser), cancelPicker{})
		file := settings.File{ID: "bak", Name: "backup.cfbak", Type: "application/octet-stream", Data: []byte("data")}

		taken, err := p.deliver(ctx, file, true)
		if err != nil || taken {
			t.Fatalf("deliver(backup=true, cancelled) = (%v, %v), want (false, nil)", taken, err)
		}
		if len(browser.Downloads) != 0 {
			t.Fatalf("cancelled backup triggered download: %+v", browser.Downloads)
		}
		if got := api.handed.Load(); got != 0 {
			t.Fatalf("Handed called %d times for cancelled backup, want 0", got)
		}
	})

	t.Run("backup falls back to DownloadFile when SaveFile is unavailable", func(t *testing.T) {
		api := &spyExportAPI{API: WholeExample()}
		p := &page{area: api}
		browser := device.NewMock()
		ctx := device.WithMock(t.Context(), browser)
		file := settings.File{ID: "bak", Name: "backup.cfbak", Type: "application/octet-stream", Data: []byte("data")}

		taken, err := p.deliver(ctx, file, true)
		if err != nil || !taken {
			t.Fatalf("deliver(backup=true, unavailable picker) = (%v, %v), want (true, nil)", taken, err)
		}
		if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "backup.cfbak" {
			t.Fatalf("Downloads = %+v, want backup.cfbak", browser.Downloads)
		}
		if got := api.handed.Load(); got != 1 {
			t.Fatalf("Handed called %d times for fallback backup, want 1", got)
		}
	})

	t.Run("backup falls back to DownloadFile when picker activation expired (ErrPermissionDenied)", func(t *testing.T) {
		api := &spyExportAPI{API: WholeExample()}
		p := &page{area: api}
		browser := device.NewMock()
		ctx := device.WithFilePickerProvider(device.WithMock(t.Context(), browser), deniedPicker{})
		file := settings.File{ID: "bak", Name: "backup.cfbak", Type: "application/octet-stream", Data: []byte("data")}

		taken, err := p.deliver(ctx, file, true)
		if err != nil || !taken {
			t.Fatalf("deliver(backup=true, denied picker) = (%v, %v), want (true, nil)", taken, err)
		}
		if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "backup.cfbak" {
			t.Fatalf("Downloads = %+v, want backup.cfbak", browser.Downloads)
		}
		if got := api.handed.Load(); got != 1 {
			t.Fatalf("Handed called %d times for ErrPermissionDenied fallback backup, want 1", got)
		}
	})
}

type deniedPicker struct{}

func (deniedPicker) OpenFile(context.Context, device.OpenFileOptions) ([]device.PickedFile, error) {
	return nil, device.ErrPermissionDenied
}

func (deniedPicker) SaveFile(context.Context, []byte, device.SaveFileOptions) error {
	return device.ErrPermissionDenied
}

func TestExportSectionOrderCopyAndMissingAttachmentWarning(t *testing.T) {
	api := &spyExportAPI{
		API: WholeExample(),
		left: map[settings.ExportKind][]string{
			settings.ExportJSON:   {"receipt.pdf"},
			settings.ExportAllCSV: {"a.pdf", "b.png"},
		},
	}
	browser := device.NewMock()
	dom := openWithDeviceMock(t, "/settings?view=data", api, browser)
	waitForDOM(t, dom, "export section", func() bool {
		return strings.Contains(dom.Text(), "Export all data") && strings.Contains(dom.Text(), "Copies on this device")
	})

	text := webuitest.PlainText(dom.Text())
	exportIdx := strings.Index(text, "Export all data")
	copiesIdx := strings.Index(text, "Copies on this device")
	if exportIdx < 0 || copiesIdx < 0 || exportIdx > copiesIdx {
		t.Fatalf("Export all data (idx %d) should appear above Copies on this device (idx %d)", exportIdx, copiesIdx)
	}
	for _, want := range []string{
		"Spreadsheet tables (CSV ZIP)",
		"Emergency pack (HTML)",
		"Complete household in one unencrypted JSON file (accounts, transactions, budgets, Studio & custom pages). Use to restore this household.",
		"Complete household as an unencrypted SQLite file for external tools.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing expected export copy %q", want)
		}
	}
	if strings.Contains(text, "19 CSV tables") {
		t.Errorf("stale hardcoded 19 CSV tables still shown")
	}

	user := testkit.NewUser(dom.Env())
	user.Click(user.FindByRole("button", "Download: All data (JSON)", 5*time.Second))
	waitForDOM(t, dom, "single missing attachment warning", func() bool {
		return strings.Contains(webuitest.PlainText(dom.Text()), "File downloaded. 1 attachment is not on this device and was left out: receipt.pdf")
	})
	if len(browser.Downloads) != 1 || browser.Downloads[0].Filename != "cashflux-example-json.txt" {
		t.Fatalf("JSON export downloads = %+v, want cashflux-example-json.txt", browser.Downloads)
	}
	toasts := dom.QueryAll(`[data-toast-level]`)
	if len(toasts) == 0 {
		t.Fatal("expected warning toast element")
	}
	if lvl, _ := toasts[0].Attr("data-toast-level"); lvl != "warning" {
		t.Errorf("JSON missing attachment toast level = %q, want warning", lvl)
	}

	user.Click(user.FindByRole("button", "Download: Spreadsheet tables (CSV ZIP)", 5*time.Second))
	waitForDOM(t, dom, "plural missing attachment warning", func() bool {
		return strings.Contains(webuitest.PlainText(dom.Text()), "File downloaded. 2 attachments are not on this device and were left out: a.pdf, b.png")
	})
	if len(browser.Downloads) != 2 || browser.Downloads[1].Filename != "cashflux-example-csv-all.txt" {
		t.Fatalf("CSV ZIP export downloads = %+v, want second file cashflux-example-csv-all.txt", browser.Downloads)
	}
	toasts = dom.QueryAll(`[data-toast-level]`)
	if len(toasts) == 0 {
		t.Fatal("expected plural warning toast element")
	}
	if lvl, _ := toasts[0].Attr("data-toast-level"); lvl != "warning" {
		t.Errorf("CSV ZIP missing attachment toast level = %q, want warning", lvl)
	}
}
