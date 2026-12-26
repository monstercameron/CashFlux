// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type stubImportAPI struct {
	documents.API
	readOutcome documents.Outcome
	review      documents.Review
	offer       documents.Offer
	added       atomic.Int32
}

func (s *stubImportAPI) Read(context.Context, string, documents.File) (documents.Outcome, error) {
	return s.readOutcome, nil
}

func (s *stubImportAPI) Review(context.Context, string) (documents.Review, error) {
	return s.review, nil
}

func (s *stubImportAPI) Add(context.Context, string, kernel.Stamp) (kernel.Receipt, error) {
	s.added.Add(1)
	return kernel.Receipt{Command: "documents.add"}, nil
}

func (s *stubImportAPI) Offer(context.Context, string, documents.Ask) (documents.Offer, error) {
	return s.offer, nil
}

func (s *stubImportAPI) ReadWithService(context.Context, string, documents.Agreed) (documents.Outcome, error) {
	return s.readOutcome, nil
}

func hasTexts(s *webuitest.Screen, parts ...string) func() bool {
	return func() bool {
		text := s.Text()
		for _, p := range parts {
			if !strings.Contains(text, p) {
				return false
			}
		}
		return true
	}
}

func openDrawer(t *testing.T, area documents.API, opts page.ImportDrawerOpts) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/transactions", "/transactions", func(ctx context.Context, _ *router.Context) h.Node {
		return page.ImportDrawer(ctx, area, opts)
	}, page.Copy)
}

func TestImportDrawerInPlaceCSVFlow(t *testing.T) {
	var imported, closed atomic.Int32
	api := &stubImportAPI{
		API:         page.Example(),
		readOutcome: documents.Outcome{ImportID: "imp-1"},
		review: documents.Review{
			ID: "imp-1", Stamp: "1", File: "bank.csv", Account: "Everyday Checking",
			Kind: documents.Statement, CanEdit: true,
			Counts: documents.Counts{Lines: 2, New: 2},
		},
	}
	s := openDrawer(t, api, page.ImportDrawerOpts{
		AccountID:  "checking",
		OnImported: func() { imported.Add(1) },
		Close:      func() { closed.Add(1) },
	})
	s.WaitFor("file picker", func() bool { return len(s.QueryAll(`input[type="file"]`)) > 0 })
	if got := s.Field("Account").Value(); got != "checking" {
		t.Errorf("account pre-selection = %q, want checking", got)
	}
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(device.NewMemoryFile("bank.csv", "text/csv", []byte("date,desc,amount\n2026-12-01,Coffee,-5.00\n")))
	s.WaitFor("review summary", hasTexts(s, "Add 2 transactions", "Review individual lines"))
	if got := len(s.QueryAll("#add")); got != 0 {
		t.Errorf("import drawer must not reuse id=\"add\", found %d", got)
	}
	if got := len(s.QueryAll("#import-add")); got != 1 {
		t.Errorf("expected drawer-scoped #import-add button, found %d", got)
	}
	if got := len(s.QueryAll("#import-review")); got != 1 {
		t.Errorf("expected drawer-scoped #import-review button, found %d", got)
	}
	s.Press("button", "Add 2 transactions")
	s.WaitFor("imported and closed", func() bool {
		return api.added.Load() == 1 && imported.Load() == 1 && closed.Load() == 1
	})
}

func TestImportDrawerSmartToggleStaysInPlace(t *testing.T) {
	api := &stubImportAPI{API: page.Example()}
	s := openDrawer(t, api, page.ImportDrawerOpts{Smart: true})
	s.WaitFor("smart lead", hasTexts(s, "Import without Smart+"))
	s.Press("button", "Import without Smart+")
	s.WaitFor("plain mode", func() bool {
		return !strings.Contains(s.Text(), "Import without Smart+") && len(s.QueryAll(`input[type="file"]`)) > 0
	})
}

func TestImportDrawerSmartSendStaysInPlace(t *testing.T) {
	var closed atomic.Int32
	cost := money.New(12, "USD")
	api := &stubImportAPI{
		API:         page.Example(),
		readOutcome: documents.Outcome{ImportID: "pdf-1", NeedsService: true},
		offer: documents.Offer{
			File: "statement.pdf", Service: "OpenAI", Through: documents.OwnKey, Size: 2048, Cost: &cost,
		},
		review: documents.Review{
			ID: "pdf-1", Stamp: "1", File: "statement.pdf", Account: "Everyday Checking",
			Kind: documents.Statement, CanEdit: true, Counts: documents.Counts{Lines: 1, New: 1},
		},
	}
	s := openDrawer(t, api, page.ImportDrawerOpts{
		Smart: true,
		Close: func() { closed.Add(1) },
	})
	s.WaitFor("file picker", func() bool { return len(s.QueryAll(`input[type="file"]`)) > 0 })
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(device.NewMemoryFile("statement.pdf", "application/pdf", []byte("%PDF")))
	s.WaitFor("send step in place", hasTexts(s, "Read with Smart+", "Not now"))
	s.Press("button", "Not now")
	s.WaitFor("closed without navigating", func() bool { return closed.Load() == 1 })
}
