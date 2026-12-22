// SPDX-License-Identifier: MIT

package appstate

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestExpectedTransferRequiresUnchangedFXSettingsAndMatchesPreview(t *testing.T) {
	a := newApp(t, false)
	from, to := seedFXPair(t, a)
	p, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "expected-fx", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if p.Balances.ToAfter.Amount != 15000 {
		t.Fatalf("FX preview destination = %d, want 15000", p.Balances.ToAfter.Amount)
	}
	outID, inID, err := a.CreateTransferPairExpected(p)
	if err != nil {
		t.Fatal(err)
	}
	if outID == "" || inID == "" || len(a.Transactions()) != 2 {
		t.Fatalf("transfer = %q/%q, rows=%d", outID, inID, len(a.Transactions()))
	}
	if got := balanceOf(t, a, to); got != p.Balances.ToAfter.Amount {
		t.Fatalf("destination booked = %d, preview = %d", got, p.Balances.ToAfter.Amount)
	}

	stale, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "expected-fx-stale", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	settings := a.Settings()
	settings.FXRates = map[string]float64{"EUR": 3}
	if err := a.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	before := len(a.Transactions())
	if _, _, err := a.CreateTransferPairExpected(stale); err == nil {
		t.Fatal("transfer with stale FX settings was accepted")
	}
	if len(a.Transactions()) != before {
		t.Fatalf("stale FX commit wrote rows: %d -> %d", before, len(a.Transactions()))
	}
}

func TestExpectedTransferPreviewIsImmutableAtApprovalBoundary(t *testing.T) {
	a := newApp(t, false)
	from, to := seedAssetPair(t, a, 100000, 0)
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "immutable", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	preview.Params.AmountMinor = 2000
	if _, _, err := a.CreateTransferPairExpected(preview); err == nil {
		t.Fatal("mutated preview was accepted")
	}
	if len(a.Transactions()) != 0 {
		t.Fatalf("mutated preview wrote %d rows", len(a.Transactions()))
	}
}

func TestExpectedTransferRetryWithOperationIDIsIdempotent(t *testing.T) {
	a := newApp(t, false)
	from, to := seedAssetPair(t, a, 100000, 0)
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "assistant_retry_1", Source: domain.TxnSourceAssistant,
		FromAccountID: from.ID, ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	outID, inID, err := a.CreateTransferPairExpected(preview)
	if err != nil {
		t.Fatal(err)
	}
	revision := a.Rev()
	retryOut, retryIn, err := a.CreateTransferPairExpected(preview)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retryOut != outID || retryIn != inID || len(a.Transactions()) != 2 || a.Rev() != revision {
		t.Fatalf("retry = %q/%q rows=%d rev=%d (before %d)", retryOut, retryIn, len(a.Transactions()), a.Rev(), revision)
	}
}

func TestExpectedTransferLiabilitySourcePreviewMatchesPostedFeeLeg(t *testing.T) {
	a := newApp(t, false)
	from := domain.Account{ID: "loan", Name: "Loan card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(50000, "USD")}
	to := domain.Account{ID: "cash", Name: "Cash", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", OpeningBalance: money.New(10000, "USD")}
	if err := a.PutAccount(from); err != nil {
		t.Fatal(err)
	}
	if err := a.PutAccount(to); err != nil {
		t.Fatal(err)
	}
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "liability-source-fee", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 10000, FeeMinor: 125})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.CreateTransferPairExpected(preview); err != nil {
		t.Fatal(err)
	}
	if got := balanceOf(t, a, from); got != preview.Balances.FromAfter.Amount {
		t.Fatalf("source booked = %d, preview = %d", got, preview.Balances.FromAfter.Amount)
	}
	if got := balanceOf(t, a, to); got != preview.Balances.ToAfter.Amount {
		t.Fatalf("destination booked = %d, preview = %d", got, preview.Balances.ToAfter.Amount)
	}
}

func TestExpectedTransferIgnoresUnrelatedSettingsWrites(t *testing.T) {
	a := newApp(t, false)
	from, to := seedAssetPair(t, a, 100000, 0)
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "unrelated-settings", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	settings := a.Settings()
	settings.FXUpdatedAt = map[string]time.Time{"EUR": time.Now()}
	settings.FlexBudget = 12345
	if err := a.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.CreateTransferPairExpected(preview); err != nil {
		t.Fatalf("an unrelated settings write failed the transfer: %v", err)
	}
	if n := len(a.Transactions()); n != 2 {
		t.Fatalf("transfer wrote %d rows, want 2", n)
	}
}

func TestExpectedTransferReservesTheOperationReceiptWithTheRows(t *testing.T) {
	a := newApp(t, false)
	from, to := seedAssetPair(t, a, 100000, 0)
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "receipt-op", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.CreateTransferPairExpected(preview); err != nil {
		t.Fatal(err)
	}
	receipts, err := a.Store().ListAllTransferReceipts()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range receipts {
		found = found || r.ID == "receipt-op"
	}
	if !found {
		t.Fatalf("receipts = %+v, want one for receipt-op", receipts)
	}
	// The ordinary path treats the same operation and payload as a retry, not a second transfer.
	if _, _, err := a.CreateTransferPair(preview.Params); err != nil {
		t.Fatalf("ordinary retry of the same operation: %v", err)
	}
	if n := len(a.Transactions()); n != 2 {
		t.Fatalf("%d rows after the retry, want 2", n)
	}
	other := preview.Params
	other.AmountMinor = 2000
	if _, _, err := a.CreateTransferPair(other); err == nil {
		t.Fatal("the operation ID was reused for a different transfer")
	}
}

func TestExpectedTransferTreatsABlankOperationIDAsMissing(t *testing.T) {
	a := newApp(t, false)
	from, to := seedAssetPair(t, a, 100000, 0)
	preview, err := a.PreviewExpectedTransfer(TransferParams{OperationID: "   ", FromAccountID: from.ID,
		ToAccountID: to.ID, AmountMinor: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(preview.Params.OperationID) == "" {
		t.Fatal("a blank operation ID was kept")
	}
}
