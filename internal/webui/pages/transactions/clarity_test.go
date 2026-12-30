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
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestTransactionsClaritySummaryFlowBarAndNeutralExcluded(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5_000_00)},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "inc", AccountID: "chk", CategoryID: "pay", Date: march(5), Payee: "Employer", Amount: usd(2_000_00), Reviewed: true},
		domain.Transaction{ID: "exp", AccountID: "chk", CategoryID: "food", Date: march(6), Payee: "Fresh Mart", Amount: usd(-600_00), Reviewed: true},
		domain.Transaction{ID: "excl", AccountID: "chk", Date: march(7), Payee: "Reimbursed Item", Amount: usd(150_00), ExcludeFromReports: true, Reviewed: true},
		domain.Transaction{ID: "xout", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg1", Date: march(8), Amount: usd(-500_00), Reviewed: true},
		domain.Transaction{ID: "xin", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg1", Date: march(8), Amount: usd(500_00), Reviewed: true},
	)

	api := transactions.New(app.Kernel)
	s := wide(t, api, "/transactions")
	s.WaitFor("summary with net and transfers", has(s,
		"you spent $600 and $2,000 came in",
		"Net: $1,400 more came in than went out.",
		"$500 moved between your accounts (not counted as spending or income).",
		"Checking → Savings",
	))

	// Excluded row must not light up green like counted income.
	for _, cell := range s.QueryAll(`[data-row="excl"] [data-tone]`) {
		if tone, _ := cell.Attr("data-tone"); tone == "good" || tone == "bad" {
			t.Errorf("excluded row amount has tone %q, want neutral", tone)
		}
	}

	// Quick flow bar switches between Money out, Money in, Transfers, and All in one click.
	s.Press("button", "Money out")
	s.WaitFor("only spending", func() bool {
		txt := s.Text()
		return strings.Contains(txt, "Fresh Mart") && !strings.Contains(txt, "Employer") && !strings.Contains(txt, "Checking → Savings")
	})

	s.Press("button", "Transfers")
	s.WaitFor("only transfers", func() bool {
		txt := s.Text()
		return strings.Contains(txt, "Checking → Savings") && !strings.Contains(txt, "Fresh Mart")
	})

	s.Press("button", "All")
	s.WaitFor("all rows back", has(s, "Fresh Mart", "Employer", "Checking → Savings"))
}
