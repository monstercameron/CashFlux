// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// withReceipts opens the payment "shop" with a store for files that fails while broken is set. shown
// gets the id of the file that the page reads to show it.
func withReceipts(t *testing.T, app *webuitest.App, broken *atomic.Bool, shown *atomic.Value) *webuitest.Screen {
	t.Helper()
	area := transactions.New(app.Kernel)
	return app.Open(t, "/transactions", "/transactions?open=shop", page.New(area, page.Receipts{
		Keep: func(ctx context.Context, fileID, transactionID string, file design.PickedFile) (kernel.Receipt, error) {
			if broken.Load() {
				return kernel.Receipt{}, errors.New("no room")
			}
			if _, err := app.Do(ctx, kernel.Command{Name: "test.file", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Create(tx, kernel.Artifacts, domain.Artifact{ID: fileID, Name: file.Name, MIME: file.MIME, CreatedAt: tx.Now()})
			}}); err != nil {
				return kernel.Receipt{}, err
			}
			return area.AttachReceipt(ctx, transactionID, transactions.Receipt{FileID: fileID})
		},
		Load: func(_ context.Context, fileID string) (design.PickedFile, error) {
			shown.Store(fileID)
			return design.PickedFile{Name: "receipt.png", MIME: "image/png", Data: []byte("a")}, nil
		},
	}, nil), page.Copy)
}

func TestAddReceipt(t *testing.T) {
	app := household(t)
	var broken atomic.Bool
	broken.Store(true)
	var shown atomic.Value
	s := withReceipts(t, app, &broken, &shown)
	s.WaitFor("the place for a receipt", func() bool { return has(s, "Add receipt")() && len(s.QueryAll(`input[type="file"]`)) > 0 })
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(device.NewMemoryFile("Corner receipt.png", "image/png", []byte("a")))
	s.WaitFor("a second try", has(s, "Corner receipt.png", "Try again"))
	broken.Store(false)
	s.Press("button", "Try again")
	s.WaitFor("the receipt", has(s, "Receipt added", "Take off"))
	got := stored(t, app, "shop").Attachments
	if len(got) != 1 {
		t.Fatalf("the payment has %+v", got)
	}
	// Off the browser a file has no address to draw it from, so tools/webpreview/pages/transactions.mjs looks at the picture.
	s.WaitFor("the page to read the picture", func() bool { return shown.Load() == got[0].ArtifactID && has(s, "This file cannot be shown here")() })
	s.Press("button", "Undo")
	s.WaitFor("the payment without it", func() bool { return len(stored(t, app, "shop").Attachments) == 0 && without(s, "Take off")() })
	if files := kerneltest.All(t, app.Fixture, kernel.Artifacts); len(files) != 1 {
		t.Errorf("%d files are kept", len(files))
	}
}

func TestAViewerAddsNoReceipt(t *testing.T) {
	app := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := withReceipts(t, app, new(atomic.Bool), new(atomic.Value))
	s.WaitFor("the payment", has(s, "You spent $40 at Corner Market"))
	if len(s.QueryAll(`input[type="file"]`)) > 0 {
		t.Error("a viewer can add a receipt")
	}
}
