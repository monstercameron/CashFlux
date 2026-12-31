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
	if txt := s.Text(); strings.Contains(txt, "Kind: Transfers") {
		t.Errorf("inline flow bar duplicated Kind: Transfers filter chip: %s", txt)
	}
	if txt := s.Text(); strings.Contains(txt, "What you spent on each day") {
		t.Errorf("Transfers view should hide the daily spending strip")
	}

	s.Press("button", "All")
	s.WaitFor("all rows back", has(s, "Fresh Mart", "Employer", "Checking → Savings"))

	// Row menu exposes quick Make it a transfer and Leave out of reports actions directly from the table.
	expMenus := s.QueryAll(`[data-row="exp"] button[aria-haspopup="menu"]`)
	if len(expMenus) == 0 {
		t.Fatal("missing row menu button on expense row")
	}
	s.User.Click(expMenus[0])
	s.WaitFor("row menu quick actions", has(s, "Make it a transfer", "Leave out of reports"))
	s.Press("menuitemcheckbox", "Leave out of reports")
	s.WaitFor("excluded directly from row menu", has(s, "Left out of reports"))

	// Paired transfer row menu clearly labels Delete both sides.
	xMenus := s.QueryAll(`[data-row="xout"] button[aria-haspopup="menu"]`)
	if len(xMenus) == 0 {
		t.Fatal("missing row menu button on paired transfer row")
	}
	s.User.Click(xMenus[0])
	s.WaitFor("paired transfer delete wording", has(s, "Delete both sides"))

	// Grouped view (By category) shows signed color-coded group totals (green income, red spending).
	g := wide(t, api, "/transactions?by=category")
	g.WaitFor("grouped category totals", has(g, "Salary", "+$2,000.00", "Groceries"))
	salTones := g.QueryAll(`[data-group="pay"] [data-tone="good"]`)
	if len(salTones) == 0 {
		t.Errorf("Salary group total missing good (green) tone")
	}

	// Empty month offers Previous month right beside Show all dates.
	empty := wide(t, api, "/transactions?month=2026-02")
	empty.WaitFor("empty month actions", has(empty, "Nothing in February", "Show all dates", "Previous month"))
	empty.Press("button", "Previous month")
	empty.WaitFor("stepped back to January", has(empty, "Nothing in January"))

	// Calendar week totals show explicit + sign and green/red tone.
	cal := wide(t, api, "/transactions?view=calendar")
	cal.WaitFor("signed colored calendar week", has(cal, "+$2,000"))
	if len(cal.QueryAll(`[data-tone="good"]`)) == 0 {
		t.Errorf("positive calendar week missing good (green) tone")
	}

	// Uncategorized single-row item in Review has Make it a transfer and Edit in its More menu.
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "uncat", AccountID: "chk", Date: march(9), Payee: "Mystery Shop", Amount: usd(-42_00)},
	)
	rev := wide(t, api, "/transactions?review=waiting")
	rev.WaitFor("uncategorized review row", has(rev, "Mystery Shop", "Choose category"))
	revMenus := rev.QueryAll(`table button[aria-haspopup="menu"]`)
	if len(revMenus) == 0 {
		t.Fatal("missing More menu on suggestion-less Review row")
	}
	rev.User.Click(revMenus[len(revMenus)-1])
	rev.WaitFor("review row quick menu", has(rev, "Make it a transfer", "Edit"))
}
