// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSimilarByShop(t *testing.T) {
	f, api := household(t)
	// Seed seven earlier payments at the same shop, a later one, a transfer, and a balance correction.
	xfer := spent("shop-xfer", "Roastery", "", day(10), 10_00)
	xfer.TransferAccountID = "savings"
	xferIn := xfer
	xferIn.ID, xferIn.AccountID, xferIn.TransferAccountID, xferIn.Amount = "shop-xfer-in", "savings", "checking", usd(10_00)
	check := domain.Transaction{ID: "shop-check", AccountID: "checking", Payee: "Roastery", Date: day(11), Amount: usd(-10_00), BalanceCheckpointAt: day(11)}
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("r1", "Roastery", "food", on(1, 5), 10_00),
		spent("r2", "Roastery", "food", on(1, 10), 10_00),
		spent("r3", "Roastery", "food", on(1, 15), 10_00),
		spent("r4", "Roastery", "food", on(1, 20), 10_00),
		spent("r5", "Roastery", "food", on(1, 25), 10_00),
		spent("r6", "Roastery", "food", on(2, 2), 10_00),
		spent("r7", "Roastery", "food", on(2, 5), 10_00),
		spent("r-in", "Roastery", "pay", on(2, 6), -10_00),
		spent("r-later", "Roastery", "food", day(18), 10_00),
		spent("target", "Roastery", "food", day(15), 12_00),
		xfer, xferIn, check,
	)

	got, err := api.Transaction(t.Context(), "target")
	if err != nil {
		t.Fatal(err)
	}
	if got.Similar == nil || !got.Similar.ByShop {
		t.Fatalf("got similar=%+v, want ByShop=true", got.Similar)
	}
	var ids []string
	for _, row := range got.Similar.Rows {
		ids = append(ids, row.ID)
	}
	same(t, "last five at same shop", ids, []string{"r7", "r6", "r5", "r4", "r3"})
}

func TestSimilarByCategoryAndAmount(t *testing.T) {
	f, api := household(t)
	split := spent("s-split", "Other split", "", day(5), 40_00)
	split.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-20_00)}, {CategoryID: "fun", Amount: usd(-20_00)}}
	euro := spent("s-euro", "Euro shop", "fun", day(5), 0)
	euro.AccountID, euro.Amount = "euro", money.New(-40_00, "EUR")
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("s-target", "New Shop", "fun", day(15), 40_00),
		spent("s-low-ok", "Low edge", "fun", day(2), 30_00),   // exact -25%
		spent("s-low-no", "Too low", "fun", day(3), 29_99),    // -25% - 1c
		spent("s-high-ok", "High edge", "fun", day(4), 50_00), // exact +25%
		spent("s-high-no", "Too high", "fun", day(5), 50_01),  // +25% + 1c
		spent("s-later", "Later", "fun", day(16), 40_00),      // after target day
		spent("s-other-cat", "Other", "food", day(6), 40_00),  // different category
		spent("s-m1", "Match 1", "fun", day(7), 40_00),
		spent("s-m2", "Match 2", "fun", day(8), 40_00),
		spent("s-m3", "Match 3", "fun", day(9), 40_00),
		spent("s-m4", "Match 4", "fun", day(10), 40_00),
		split, euro,
	)

	got, err := api.Transaction(t.Context(), "s-target")
	if err != nil {
		t.Fatal(err)
	}
	if got.Similar == nil || got.Similar.ByShop {
		t.Fatalf("got similar=%+v, want ByShop=false", got.Similar)
	}
	var ids []string
	for _, row := range got.Similar.Rows {
		ids = append(ids, row.ID)
	}
	// s-m4, s-m3, s-m2, s-m1, s-high-ok (s-low-ok is older and cut by the limit of 5).
	same(t, "similar five", ids, []string{"s-m4", "s-m3", "s-m2", "s-m1", "s-high-ok"})

	// Check lower edge is included when fewer newer matches exist.
	kerneltest.Seed(t, f, kernel.Transactions, spent("s-small", "Tiny Shop", "fun", day(1), 40_00))
	tiny := spent("s-exact", "Exact Low", "fun", day(3), 40_00)
	low := spent("s-low", "Quarter Less", "fun", day(2), 30_00)
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("s-lone", "Unique", "groceries", day(1), 100_00),
		spent("s-lone-low", "Unique Low", "groceries", on(1, 1), 75_00),
		spent("s-lone-miss", "Unique Miss", "groceries", on(1, 2), 74_99),
		tiny, low,
	)
	got, err = api.Transaction(t.Context(), "s-lone")
	if err != nil {
		t.Fatal(err)
	}
	if got.Similar == nil || got.Similar.ByShop || len(got.Similar.Rows) != 1 || got.Similar.Rows[0].ID != "s-lone-low" {
		t.Errorf("lower boundary: got %+v", got.Similar)
	}
}

func TestSimilarNone(t *testing.T) {
	f, api := household(t)
	check := domain.Transaction{ID: "chk", AccountID: "checking", Payee: "Bank", Date: day(5), Amount: usd(-10_00), BalanceCheckpointAt: day(5)}
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("alone", "Only Once", "food", day(1), 999_00),
		check,
	)
	for _, id := range []string{"alone", "out", "chk"} {
		got, err := api.Transaction(t.Context(), id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if got.Similar != nil {
			t.Errorf("%s: got %+v, want nil", id, got.Similar)
		}
	}
}

func TestDetailsImportFormAndReadBy(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		readBy string
		want   transactions.FileForm
	}{
		{"csv", "statement.csv", "", transactions.FormTable},
		{"tsv", "statement.tsv", "", transactions.FormTable},
		{"txt", "statement.txt", "", transactions.FormTable},
		{"ofx", "bank.ofx", "", transactions.FormBank},
		{"qfx", "bank.qfx", "", transactions.FormBank},
		{"qbo", "bank.qbo", "", transactions.FormBank},
		{"xlsx", "sheet.xlsx", "", transactions.FormSpreadsheet},
		{"xls", "sheet.xls", "", transactions.FormSpreadsheet},
		{"pdf", "statement.PDF", "OpenAI", transactions.FormPDF},
		{"jpg", "receipt.jpg", "OpenAI", transactions.FormPicture},
		{"png", "receipt.png", "", transactions.FormPicture},
		{"heic", "receipt.heic", "Smart+", transactions.FormPicture},
		{"unknown", "archive.bin", "", transactions.FormOther},
		{"empty", "", "", transactions.FormOther},
	}
	f, api := household(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docID, txnID := "doc-"+tc.name, "txn-"+tc.name
			kerneltest.Seed(t, f, kernel.Documents, domain.Document{ID: docID, Filename: tc.file, ReadBy: tc.readBy})
			x := spent(txnID, "Shop", "food", day(10), 12_00)
			x.Source, x.SourceDocID = domain.TxnSourceImported, docID
			kerneltest.Seed(t, f, kernel.Transactions, x)
			got, err := api.Transaction(t.Context(), txnID)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "ImportForm", got.ImportForm, tc.want)
			same(t, "ReadBy", got.ReadBy, tc.readBy)
			same(t, "ImportID", got.ImportID, docID)
			same(t, "ImportName", got.ImportName, tc.file)
		})
	}
}
