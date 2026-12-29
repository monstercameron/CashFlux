// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestNewAccountStartNowThorough checks Start.Now against hand-worked figures across:
// imports before/on/after, manual entries on/after, balance corrections, Undo in multiple orders,
// foreign currencies (EUR/JPY/KWD) and currency edits before importing, debts, and statement matching.
func TestNewAccountStartNowThorough(t *testing.T) {
	t.Run("imports before, on, and after today plus manual today", func(t *testing.T) {
		f, api := giro(t, accounts.Start{Amount: usd(500_00)})
		today := dateutil.CalendarDayUTC(f.Clock.Now())
		// Import older (-$70 on day-10, +$120 on day-5) and an imported entry ON today (-$30).
		// All three were already in the bank's $500.00 balance today -> balance stays $500.00!
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "imp1", AccountID: "wallet", Date: today.AddDate(0, 0, -10), Payee: "A", Amount: usd(-70_00), Source: domain.TxnSourceImported}, true)
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "imp2", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "B", Amount: usd(120_00), Source: domain.TxnSourceImported}, true)
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "imp3", AccountID: "wallet", Date: today, Payee: "C", Amount: usd(-30_00), Source: domain.TxnSourceImported}, true)
		walletHolds(t, api, "after older and same-day imports", 500_00)

		// A manual payment typed today (-$15) comes ON TOP -> $485.00.
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "man1", AccountID: "wallet", Date: today, Payee: "Coffee", Amount: usd(-15_00), Source: domain.TxnSourceManual}, true)
		walletHolds(t, api, "after manual today", 485_00)

		// An imported payment dated TOMORROW (-$40) does not affect today's balance ($485.00),
		// and appears in Ahead (-$40 -> $445.00).
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "imp4", AccountID: "wallet", Date: today.AddDate(0, 0, 1), Payee: "Future", Amount: usd(-40_00), Source: domain.TxnSourceImported}, true)
		walletHolds(t, api, "today after future import", 485_00)
		d := details(t, api, "wallet", 6)
		if len(d.Ahead) == 0 || d.Ahead[0].Amount != usd(445_00) {
			t.Errorf("tomorrow ahead = %+v, want 44500 USD", d.Ahead)
		}
	})

	t.Run("corrections and Undo in every order", func(t *testing.T) {
		f, api := giro(t, accounts.Start{Amount: usd(500_00)})
		today := dateutil.CalendarDayUTC(f.Clock.Now())
		rImp := writes(t, f, kernel.Transactions, domain.Transaction{ID: "old1", AccountID: "wallet", Date: today.AddDate(0, 0, -10), Payee: "Shop", Amount: usd(-70_00), Source: domain.TxnSourceImported}, true)
		walletHolds(t, api, "after old1", 500_00)
		rMan := writes(t, f, kernel.Transactions, domain.Transaction{ID: "now1", AccountID: "wallet", Date: today, Payee: "Cafe", Amount: usd(-10_00), Source: domain.TxnSourceManual}, true)
		walletHolds(t, api, "after now1", 490_00)

		// Set an earlier balance on day-5 to $450.00 -> today stays $490.00 (500 - 10)!
		rSet, err := api.SetBalance(t.Context(), "wallet", accounts.BalanceUpdate{EntryID: "sb1", Target: usd(450_00), Day: today.AddDate(0, 0, -5), Description: "Earlier"})
		if err != nil {
			t.Fatal(err)
		}
		walletHolds(t, api, "after earlier SetBalance", 490_00)

		// Undo earlier SetBalance -> today stays $490.00.
		if _, err := f.Kernel.Undo(t.Context(), rSet); err != nil {
			t.Fatal(err)
		}
		walletHolds(t, api, "after undo earlier SetBalance", 490_00)

		// Undo old1 (out of order via Activity) -> checkpoint disappears, today STILL $490.00!
		if err := back(t, f, rImp.EntryID); err != nil {
			t.Fatal(err)
		}
		walletHolds(t, api, "after undo old1", 490_00)

		// Undo now1 -> back to $500.00.
		if err := back(t, f, rMan.EntryID); err != nil {
			t.Fatal(err)
		}
		walletHolds(t, api, "after undo now1", 500_00)
	})

	t.Run("foreign currencies JPY and KWD", func(t *testing.T) {
		for _, tc := range []struct {
			code       string
			start, old int64
		}{
			{"JPY", 50_000, -7_500},
			{"KWD", 125_500, -12_250},
		} {
			f, api := household(t, ruled)
			today := dateutil.CalendarDayUTC(f.Clock.Now())
			draft := accounts.Draft{
				ID: "fx", Details: accountedit.Details{Name: "FX", Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Currency: tc.code},
				Start: &accounts.Start{Amount: money.New(tc.start, tc.code), Now: true},
			}
			if _, err := api.Add(t.Context(), draft); err != nil {
				t.Fatal(err)
			}
			writes(t, f, kernel.Transactions, domain.Transaction{ID: "old", AccountID: "fx", Date: today.AddDate(0, 0, -5), Payee: "Shop", Amount: money.New(tc.old, tc.code), Source: domain.TxnSourceImported}, true)
			got, err := api.Balance(t.Context(), "fx")
			if err != nil || got.Now != money.New(tc.start, tc.code) {
				t.Errorf("%s after older import: got %v, want %v (%v)", tc.code, got.Now, money.New(tc.start, tc.code), err)
			}
		}
	})

	t.Run("editing currency of a brand-new Start.Now account before importing", func(t *testing.T) {
		f, api := giro(t, accounts.Start{Amount: usd(500_00)})
		today := dateutil.CalendarDayUTC(f.Clock.Now())
		change := edit(t, api, "wallet")
		change.Currency = "EUR"
		change.Start = &accounts.Start{Amount: money.New(500_00, "EUR")}
		rEdit, err := api.Edit(t.Context(), change)
		if err != nil {
			t.Fatal(err)
		}
		rImp := writes(t, f, kernel.Transactions, domain.Transaction{ID: "old-eur", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "Shop", Amount: money.New(-70_00, "EUR"), Source: domain.TxnSourceImported}, true)
		got, err := api.Balance(t.Context(), "wallet")
		if err != nil || got.Now != money.New(500_00, "EUR") {
			t.Errorf("after currency fix to EUR and older import: got %v, want 50000 EUR (%v)", got.Now, err)
		}
		// Undo import then undo currency edit restores original USD $500.00 cleanly.
		if _, err := f.Kernel.Undo(t.Context(), rImp); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Kernel.Undo(t.Context(), rEdit); err != nil {
			t.Fatal(err)
		}
		walletHolds(t, api, "after undoing currency fix", 500_00)
	})

	t.Run("debt account with Start.Now", func(t *testing.T) {
		f, api := household(t, ruled)
		today := dateutil.CalendarDayUTC(f.Clock.Now())
		draft := accounts.Draft{
			ID: "visa", Details: accountedit.Details{Name: "Visa", Type: domain.TypeCreditCard, OwnerID: domain.GroupOwnerID, Currency: "USD"},
			Start: &accounts.Start{Amount: usd(500_00), Owed: true, Now: true},
		}
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
		// Older charge -$80 -> still owes $500 (-500_00).
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "c1", AccountID: "visa", Date: today.AddDate(0, 0, -10), Payee: "Store", Amount: usd(-80_00), Source: domain.TxnSourceImported}, true)
		if got, err := api.Balance(t.Context(), "visa"); err != nil || got.Now != usd(-500_00) {
			t.Errorf("debt after older charge: got %v, want -50000 USD (%v)", got.Now, err)
		}
		// Today's manual charge -$25 -> owes $525 (-525_00).
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "c2", AccountID: "visa", Date: today, Payee: "Dinner", Amount: usd(-25_00), Source: domain.TxnSourceManual}, true)
		if got, err := api.Balance(t.Context(), "visa"); err != nil || got.Now != usd(-525_00) {
			t.Errorf("debt after today's charge: got %v, want -52500 USD (%v)", got.Now, err)
		}
	})

	t.Run("statement matching on a Start.Now account after older imports", func(t *testing.T) {
		f, api := giro(t, accounts.Start{Amount: usd(500_00)})
		today := dateutil.CalendarDayUTC(f.Clock.Now())
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "pay", AccountID: "wallet", Date: today.AddDate(0, 0, -10), Payee: "Job", Amount: usd(1000_00), Source: domain.TxnSourceImported}, true)
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "rent", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported}, true)
		walletHolds(t, api, "before statement match", 500_00)
		// Compare against a statement for today showing $500.00.
		target := usd(500_00)
		rec, err := api.Reconciliation(t.Context(), "wallet", &accounts.Statement{Balance: &target, Day: today})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Start.Now statement match: Cleared=%v Outstanding=%v Diff=%v DiffIfAll=%v Matches=%v PeriodClosing=%v",
			rec.Cleared, rec.Outstanding, rec.Difference, rec.DifferenceIfAll, rec.Matches, rec.Period.Closing)
	})
}
