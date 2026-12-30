// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A transfer says both accounts in its title, which has the columns of the facts for itself then.
func TestTransferLeavesItsColumnsToTheTitle(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Everyday Checking to Rainy Day Savings"))
	text := s.QueryAll(`[data-row="rainy"]`)[0].Text()
	if strings.Contains(text, "Transfer") || strings.Count(text, "Everyday Checking") > 1 {
		t.Errorf("the row says %q", text)
	}
}

// TestTransferDirectionOnRealKernel verifies receiving-side wording in the drawer, kind-filtered
// list, and single-account view of a debt account where arriving payments are stored negative.
func TestTransferDirectionOnRealKernel(t *testing.T) {
	app := webuitest.New(t)
	loan := domain.Account{
		ID: "loan", Name: "Car Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD", OpeningBalance: usd(5_000_00),
	}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)},
		domain.Account{ID: "savings", Name: "Rainy Day", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(500_00)},
		loan)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "g1", Date: march(10), Amount: usd(-100_00), Source: domain.TxnSourceManual, Reviewed: true},
		domain.Transaction{ID: "in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "g1", Date: march(10), Amount: usd(100_00), Source: domain.TxnSourceManual, Reviewed: true},
		domain.Transaction{ID: "loan-out", AccountID: "checking", TransferAccountID: "loan", TransferGroupID: "g2", Date: march(11), Amount: usd(-50_00), Source: domain.TxnSourceManual, Reviewed: true},
		domain.Transaction{ID: "loan-in", AccountID: "loan", TransferAccountID: "checking", TransferGroupID: "g2", Date: march(11), Amount: usd(-50_00), Source: domain.TxnSourceManual, Reviewed: true})

	api := transactions.New(app.Kernel)
	// Receiving leg opened in drawer says "From Everyday Checking" and "from Everyday Checking to Rainy Day".
	s := app.Open(t, "/transactions", "/transactions?open=in", page.Page(api), page.Copy)
	s.WaitFor("receiving drawer", has(s, "From Everyday Checking", "You moved $100 from Everyday Checking to Rainy Day", "−$100.00"))
	if strings.Contains(s.Text(), "from Rainy Day to Everyday Checking") {
		t.Errorf("receiving leg inverted: %s", s.Text())
	}

	// Sending leg opened in drawer says "To Rainy Day" and shows "+$100.00" on the other side.
	s = app.Open(t, "/transactions", "/transactions?open=out", page.Page(api), page.Copy)
	s.WaitFor("sending drawer", has(s, "To Rainy Day", "You moved $100 from Everyday Checking to Rainy Day", "+$100.00"))

	// List filtered by kind=savings keeps "Everyday Checking to Rainy Day" direction.
	s = app.Open(t, "/transactions", "/transactions?kind=savings", page.Page(api), page.Copy)
	s.WaitFor("kind filtered row", has(s, "Everyday Checking to Rainy Day"))
	if strings.Contains(s.Text(), "Rainy Day to Everyday Checking") {
		t.Errorf("kind-filtered transfer title inverted: %s", s.Text())
	}

	// Single-account view of LiabilityPositiveOwed loan receiving a negative-stored payment says "From Everyday Checking".
	s = app.Open(t, "/transactions", "/transactions?account=loan", page.Page(api), page.Copy)
	s.WaitFor("loan arriving row", has(s, "From Everyday Checking"))
	if strings.Contains(s.Text(), "To Everyday Checking") {
		t.Errorf("liability receiving row inverted: %s", s.Text())
	}
}

func TestTransferTitleAndNotesIsolateRTLNames(t *testing.T) {
	app := webuitest.New(t)
	fromName, toName := "חשבון עו״ש", "חיסכון"
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "a1", Name: fromName, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)},
		domain.Account{ID: "a2", Name: toName, Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(500_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "a1", TransferAccountID: "a2", TransferGroupID: "tg", Date: march(10), Amount: usd(-50_00), Reviewed: true},
		domain.Transaction{ID: "t2", AccountID: "a2", TransferAccountID: "a1", TransferGroupID: "tg", Date: march(10), Amount: usd(50_00), Reviewed: true})

	api := transactions.New(app.Kernel)
	s := app.Open(t, "/transactions", "/transactions", page.Page(api), page.Copy)
	s.WaitFor("rtl transfer row", has(s, fromName, toName))
	rowText := s.QueryAll(`[data-row="t1"]`)[0].Text()
	wantFrom := "\u2068" + fromName + "\u2069"
	wantTo := "\u2068" + toName + "\u2069"
	if !strings.Contains(rowText, wantFrom) || !strings.Contains(rowText, wantTo) {
		t.Errorf("transfer title missing bidi isolation: %q", rowText)
	}
}
