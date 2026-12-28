// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldCard is a household with a card from an earlier version, which stores the $1,000.00 owed as positive, a
// category for spending ("shop") and one for income ("pay"), and these entries on the card.
func oldCard(t *testing.T, rows ...domain.Transaction) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	must(t, err)
	host, err := New(app, Options{})
	must(t, err)
	must(t, app.PutCategory(domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense}))
	must(t, app.PutCategory(domain.Category{ID: "pay", Name: "Other income", Kind: domain.KindIncome}))
	must(t, app.PutAccount(domain.Account{ID: "card", Name: "Old card", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		LiabilitySign: domain.LiabilityPositiveOwed, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(1000_00)}))
	for _, row := range rows {
		row.AccountID, row.Date, row.Desc = "card", today(), row.ID
		must(t, app.PutTransaction(row))
	}
	return app, host
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func entryOf(t *testing.T, app *appstate.App, id string) domain.Transaction {
	t.Helper()
	rows := app.Transactions()
	i := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == id })
	if i < 0 {
		t.Fatalf("%s is gone", id)
	}
	return rows[i]
}

// A charge on such a card is above zero, so it could be filed under a category for income, whole or in part.
// Whatever a person answers, the card gets its sign, the charge leaves that category, and the command says so.
func TestAnOldCardWithSpendingUnderIncome(t *testing.T) {
	whole := domain.Transaction{ID: "cinema", CategoryID: "pay", Amount: usd(12_00), Source: domain.TxnSourceScanned}
	split := domain.Transaction{ID: "market", Amount: usd(30_00), Source: domain.TxnSourceImported, Splits: []domain.CategorySplit{
		{CategoryID: "pay", Amount: usd(10_00)}, {CategoryID: "shop", Amount: usd(20_00)}}}
	marked := domain.Transaction{ID: "marked", CategoryID: "shop", MoneyBack: true, Amount: usd(5_00), Source: domain.TxnSourceScanned}
	for name, tt := range map[string]struct {
		rows    []domain.Transaction
		reading accounts.DebtReading
		notice  kernel.Notice
	}{
		"nobody is asked": {[]domain.Transaction{whole}, accounts.DebtUndecided, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"cinema", "Other income"}}},
		"as shown":        {[]domain.Transaction{split}, accounts.DebtAsShown, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"market", "Other income"}}},
		"as typed":        {[]domain.Transaction{whole, split}, accounts.DebtAsTyped, kernel.Notice{Code: accounts.NoticeDebtUnfiled, Args: []any{"cinema", "Other income"}}},
		"several":         {[]domain.Transaction{whole, split, marked}, accounts.DebtAsShown, kernel.Notice{Code: accounts.NoticeDebtsUnfiled, Args: []any{2, "cinema"}}},
	} {
		t.Run(name, func(t *testing.T) {
			app, host := oldCard(t, tt.rows...)
			receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy", Reading: tt.reading})
			must(t, err)
			if len(receipt.Notices) != 1 || receipt.Notices[0].Code != tt.notice.Code || !slices.Equal(receipt.Notices[0].Args, tt.notice.Args) {
				t.Errorf("it says %+v, want %+v", receipt.Notices, tt.notice)
			}
			for _, was := range tt.rows {
				now := entryOf(t, app, was.ID)
				turned := tt.reading != accounts.DebtAsTyped || was.ID == "cinema"
				if (now.Amount.Amount < 0) != turned || turned && (now.CategoryID == "pay" || now.MoneyBack) {
					t.Errorf("%s: %+v", was.ID, now)
				}
				if len(now.Splits) == 2 && (now.Splits[0].CategoryID == "pay") == turned || len(now.Splits) == 2 && now.Splits[1].CategoryID != "shop" {
					t.Errorf("%s: %+v", was.ID, now.Splits)
				}
			}
			tiesOut(t, host)
		})
	}
}

// What took money out before the correction as well keeps the category it has: that is not what is corrected.
func TestAnOldCardKeepsWhatWasSpendingBefore(t *testing.T) {
	app, host := oldCard(t, domain.Transaction{ID: "typed", CategoryID: "pay", Amount: usd(-9_00), Source: domain.TxnSourceManual})
	receipt, err := host.Accounts.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "copy"})
	must(t, err)
	if got := entryOf(t, app, "typed"); got.CategoryID != "pay" || got.Amount != usd(-9_00) || len(receipt.Notices) != 0 {
		t.Errorf("%+v, it says %v", got, receipt.Notices)
	}
}
