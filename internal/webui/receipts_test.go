// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"bytes"
	"context"
	"maps"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	docspage "github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestReceiptsAreFilesOfTheHousehold(t *testing.T) {
	f := kerneltest.New(t, kerneltest.WithFiles(&kerneltest.Files{}))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "shop", AccountID: "checking", Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Payee: "Corner Market", Amount: money.New(-40_00, "USD")})
	attached := func() int { return len(kerneltest.All(t, f, kernel.Transactions)[0].Attachments) }

	keeper := receipts(artifacts.New(f.Kernel))
	file := design.PickedFile{Name: "receipt.png", MIME: "image/png", Data: []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")}
	done, err := keeper.Keep(t.Context(), "photo", "shop", file)
	if err != nil || attached() != 1 {
		t.Fatalf("%d attached, %v", attached(), err)
	}
	if _, err := keeper.Keep(t.Context(), "photo", "shop", file); err != nil || attached() != 1 {
		t.Errorf("the second time: %d attached, %v", attached(), err)
	}
	if got, err := keeper.Load(t.Context(), "photo"); err != nil || !bytes.Equal(got.Data, file.Data) {
		t.Errorf("read %+v, %v", got, err)
	}
	if _, err := f.Undo(t.Context(), done); err != nil || attached() != 0 || len(kerneltest.All(t, f, kernel.Artifacts)) != 0 {
		t.Errorf("after Undo: %d attached, %d files, %v", attached(), len(kerneltest.All(t, f, kernel.Artifacts)), err)
	}
	if _, err := keeper.Keep(t.Context(), "other", "gone", file); err == nil || len(kerneltest.All(t, f, kernel.Artifacts)) != 0 {
		t.Errorf("for a payment that is gone: %d files, %v", len(kerneltest.All(t, f, kernel.Artifacts)), err)
	}
	if got := receipts(nil); got.Keep != nil || got.Load != nil {
		t.Errorf("without files: %+v", transactions.Receipts(got))
	}
}

type countingDocsAPI struct {
	documents.API
	pageCalls atomic.Int32
}

func (c *countingDocsAPI) Page(ctx context.Context, view documents.View) (documents.Page, error) {
	c.pageCalls.Add(1)
	return c.API.Page(ctx, view)
}

func TestTransactionsPageLazyImporter(t *testing.T) {
	docs := &countingDocsAPI{API: documentsExample()}
	host := &apphost.Host{Documents: docs}
	build := transactionsPage(host)(transactions.Example())
	catalog := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	maps.Copy(catalog.Messages, transactions.Copy.Messages)
	maps.Copy(catalog.Plurals, transactions.Copy.Plurals)
	maps.Copy(catalog.Messages, docspage.Copy.Messages)
	maps.Copy(catalog.Plurals, docspage.Copy.Plurals)

	s := webuitest.New(t).Open(t, "/transactions", "/transactions", build, catalog)
	s.WaitFor("list loaded", func() bool { return strings.Contains(s.Text(), "Greenleaf Foods") })
	if n := docs.pageCalls.Load(); n != 0 {
		t.Fatalf("documents.Page called %d times on initial /transactions load, want 0", n)
	}
	s.Press("button", "Import statement")
	s.WaitFor("in-place import drawer loaded", func() bool {
		return docs.pageCalls.Load() == 1 && strings.Contains(s.Text(), "Import without Smart+")
	})
}
