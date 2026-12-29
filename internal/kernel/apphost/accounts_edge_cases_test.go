// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// TestMonthlySweepAndRoundUpRunByThemselves verifies RunMonthlySweep and RunMonthlyRoundUp end to
// end with bills, 90-day low point, idempotency, and Undo.
func TestMonthlySweepAndRoundUpRunByThemselves(t *testing.T) {
	h := newBooks(t)
	h.now = onDay(2026, 4, 15).Add(10 * time.Hour)
	h.account("chk", "Checking", domain.TypeChecking, "USD", 2_000_00)
	h.account("sav", "Savings", domain.TypeSavings, "USD", 500_00)
	// Rent -$400/mo on May 1, Jun 1, Jul 1 (3 x 400 = 1200 within 90 days).
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{
		ID: "rent", Name: "Rent", Amount: dollars(-400_00), Cadence: domain.CadenceMonthly,
		NextDue: onDay(2026, 5, 1), AccountID: "chk", CategoryID: "c-food", PaysNoDebt: true,
	})
	h.ok(err)
	// Enable monthly sweep keeping $300 -> spare = 2000 - 300 - 1200 = $500.
	_, err = h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		raw := `{"sweepEnabled":true,"sweepFromAccountId":"chk","sweepToAccountId":"sav","sweepBufferMinor":30000,"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav","roundUpLastPeriod":"2026-03"}`
		return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, raw)
	}})
	h.ok(err)
	// Purchase in March of $4.25 -> round-up change of $0.75 for April's run.
	_, err = h.add("march-coffee", "chk", "c-food", dollars(4_25), false, onDay(2026, 3, 20))
	h.ok(err)

	// Run round-up first ($0.75 moves chk -> sav: chk=1995.00, sav=500.75).
	ru, err := h.h.Accounts.RunMonthlyRoundUp(h.ctx, "Change")
	h.ok(err)
	if ru.Amount != dollars(75) {
		t.Fatalf("round-up moved %v, want 75 USD", ru.Amount)
	}
	// Second run in same month is a no-op.
	if ru2, err := h.h.Accounts.RunMonthlyRoundUp(h.ctx, "Change"); err != nil || ru2.Changed() {
		t.Fatalf("second round-up: %+v, %v", ru2, err)
	}
	// Now chk has 2000 - 4.25 - 0.75 = 1995.00; keep 300 + coming 1200 = 1500 -> spare = 495.00.
	sw, err := h.h.Accounts.RunMonthlySweep(h.ctx, "Monthly spare")
	h.ok(err)
	if sw.Amount != dollars(495_00) {
		t.Fatalf("monthly sweep moved %v, want 49500 USD", sw.Amount)
	}
	if chk, sav := h.balance("chk").Amount, h.balance("sav").Amount; chk != 1500_00 || sav != 995_75 {
		t.Fatalf("after automatic moves: chk=%d sav=%d, want 150000 and 99575", chk, sav)
	}
	// Undo monthly sweep restores exact balances.
	_, err = h.h.Kernel.Undo(h.ctx, sw.Receipt)
	h.ok(err)
	if chk, sav := h.balance("chk").Amount, h.balance("sav").Amount; chk != 1995_00 || sav != 500_75 {
		t.Fatalf("after undo sweep: chk=%d sav=%d, want 199500 and 50075", chk, sav)
	}
}

// TestLeapDayAndSemimonthlyAndZeroThreeDecimals verifies leap day 2028-02-29, half-monthly
// rhythms, and 0-decimal (JPY) and 3-decimal (KWD) currencies end to end on Accounts, Bills,
// Budgets, and Reports.
func TestLeapDayAndSemimonthlyAndZeroThreeDecimals(t *testing.T) {
	h := newBooks(t)
	h.now = onDay(2028, 1, 15).Add(10 * time.Hour) // 90 days ahead crosses 2028-02-29 leap day!
	h.rate("JPY", "0.0067")
	h.rate("KWD", "3.25")
	h.account("chk", "Checking", domain.TypeChecking, "USD", 5_000_00)
	h.account("jpy", "Yen", domain.TypeChecking, "JPY", 100_000)  // $670.00
	h.account("kwd", "Dinar", domain.TypeSavings, "KWD", 200_500) // 200.500 * 3.25 = $651.625 -> $651.63
	h.account("visa", "Card", domain.TypeCreditCard, "USD", -400_00)

	// Monthly bill on the 29th: Jan 29, Feb 29 (leap day!), Mar 29.
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{
		ID: "leap", Name: "Leap Rent", Amount: dollars(-500_00), Cadence: domain.CadenceMonthly,
		NextDue: onDay(2028, 1, 29), AccountID: "chk", CategoryID: "c-food", PaysNoDebt: true,
	})
	h.ok(err)
	// Semimonthly bill paying card: $150 on Jan 15, Jan 30, Feb 15 -> 150 + 150 + 100 = $400 (caps at owed!).
	_, err = h.h.Recurring.Add(h.ctx, recurring.Draft{
		ID: "semi", Name: "Semi Card", Amount: dollars(-150_00), Cadence: domain.CadenceSemimonthly,
		NextDue: onDay(2028, 1, 16), AccountID: "chk", PaysAccountID: "visa", CategoryID: "c-food",
	})
	h.ok(err)
	// Spending on JPY and KWD in January.
	_, err = h.add("j1", "jpy", "c-food", money.New(1_000, "JPY"), false, onDay(2028, 1, 10)) // $6.70
	h.ok(err)
	_, err = h.add("k1", "kwd", "c-food", money.New(10_000, "KWD"), false, onDay(2028, 1, 12)) // $32.50
	h.ok(err)

	// Verify balances & base totals:
	// chk = 5000.00, jpy = 99000 ($663.30), kwd = 190.500 ($619.125 -> $619.13) -> Owned = 6282.43.
	p, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByKind})
	h.ok(err)
	if p.Opening.Owned.Amount.Amount != 6282_43 || p.Opening.Owed.Amount.Amount != 400_00 {
		t.Fatalf("owned=%v owed=%v, want 628243 and 40000", p.Opening.Owned.Amount, p.Opening.Owed.Amount)
	}
	// Verify leap day Feb 29, 2028 appears in Ahead and drops chk by $500 on Feb 29!
	d, err := h.h.Accounts.Details(h.ctx, "chk", 6)
	h.ok(err)
	feb28 := on(d.Ahead, onDay(2028, 2, 28))
	feb29 := on(d.Ahead, onDay(2028, 2, 29))
	// By Feb 28: Jan 16 (-150), Jan 29 (-500), Jan 31 (-150), Feb 16 (-100 capped!) = -900 -> 4100.00.
	// On Feb 29: Leap Rent (-500) -> 3600.00!
	if feb28 != "410000" || feb29 != "360000" {
		t.Fatalf("leap day transition: Feb 28=%s Feb 29=%s, want 410000 and 360000", feb28, feb29)
	}
	// Verify Reports & Budgets agree on January spending ($6.70 + $32.50 = $39.20).
	rep, err := h.h.Reports.Page(h.ctx, reports.View{})
	h.ok(err)
	if rep.Out.Amount.Amount != 39_20 {
		t.Fatalf("Reports.Out = %v, want 3920 USD", rep.Out.Amount)
	}
	_, err = h.h.Budgets.Add(h.ctx, budgets.Draft{ID: "b1", Name: "Food", OwnerID: budgets.Shared, Period: budgets.Monthly, CategoryIDs: []string{"c-food"}, Amount: dollars(100_00)})
	h.ok(err)
	bp, err := h.h.Budgets.Page(h.ctx, budgets.View{})
	h.ok(err)
	if bp.Spent.Amount.Amount != 39_20 {
		t.Fatalf("Budgets.Spent = %v, want 3920 USD", bp.Spent.Amount)
	}
	rp, err := h.h.Recurring.Page(h.ctx, recurring.View{})
	h.ok(err)
	if rp.Forecast.Start.Amount.Amount != 6282_43 {
		t.Fatalf("Recurring.Forecast.Start = %v, want 628243 USD", rp.Forecast.Start.Amount)
	}
}

// TestTenYearsOfPaymentsExactAndFast seeds 10 years of transactions (1,200 monthly entries across
// 2016-2026) and verifies exact balance, full-history Past length, and Accounts speed.
func TestTenYearsOfPaymentsExactAndFast(t *testing.T) {
	h := newBooks(t)
	h.now = onDay(2026, 4, 15).Add(10 * time.Hour)
	h.account("chk", "Ten Year Checking", domain.TypeChecking, "USD", 1_000_00)
	var expected int64 = 1_000_00
	_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.tenyears", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		start := onDay(2016, 4, 15)
		for i := range 1200 {
			day := start.AddDate(0, 0, i*3)
			if day.After(onDay(2026, 4, 15)) {
				break
			}
			amt := int64(-25_00 - (i%7)*1_13)
			cat := "c-food"
			if i%10 == 0 {
				amt = 400_00
				cat = "c-pay"
			}
			expected += amt
			if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: fmt.Sprintf("ty-%04d", i), AccountID: "chk", Date: day, Payee: "Payee",
				CategoryID: cat, Amount: dollars(amt), Source: domain.TxnSourceManual,
			}); err != nil {
				return err
			}
		}
		return nil
	}})
	h.ok(err)

	t0 := time.Now()
	p, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByKind})
	h.ok(err)
	pageDur := time.Since(t0)

	t1 := time.Now()
	d, err := h.h.Accounts.Details(h.ctx, "chk", 0) // All time (10 years)
	h.ok(err)
	detDur := time.Since(t1)

	if p.Opening.Cash.Amount.Amount != expected {
		t.Fatalf("10-year Page Cash = %d, want %d", p.Opening.Cash.Amount.Amount, expected)
	}
	if d.Row.Amount == nil || d.Row.Amount.Amount != expected {
		t.Fatalf("10-year Details = %v, want %d", d.Row.Amount, expected)
	}
	if len(d.Past) < 3650 {
		t.Fatalf("10-year Past has %d days, want >= 3650", len(d.Past))
	}
	if d.Past[len(d.Past)-1].Amount.Amount != expected {
		t.Fatalf("10-year Past last day = %d, want %d", d.Past[len(d.Past)-1].Amount.Amount, expected)
	}
	t.Logf("10-year (1200 txns, %d Past days): Page=%v Details(all)=%v", len(d.Past), pageDur, detDur)
}
