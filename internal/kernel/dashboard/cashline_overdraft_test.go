// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// Squad 1 Round 6 M2: cashBefore must include overdrawn cash accounts so the historical
// cash line matches CashLine.Start and never jumps artificially on today.
func TestCashBeforeIncludesOverdrawnAccounts(t *testing.T) {
	f, api := sample(t)
	basePast := home(t, api, "").Cash.Past
	if len(basePast) == 0 {
		t.Fatal("expected historical cash days")
	}

	// Add an overdrawn checking account (-$500) that has been -$500 all month.
	kerneltest.Seed(t, f, kernel.Accounts, account("overdrawn", "USD", -500_00))
	page := home(t, api, "")
	if page.Cash == nil {
		t.Fatal("expected CashLine")
	}
	wantStart := usd(2080_00 - 500_00)
	if page.Cash.Start.Amount != wantStart {
		t.Fatalf("Cash.Start = %v, want %v", page.Cash.Start.Amount, wantStart)
	}
	if len(page.Cash.Past) != len(basePast) {
		t.Fatalf("len(Cash.Past) = %d, want %d", len(page.Cash.Past), len(basePast))
	}
	for i, got := range page.Cash.Past {
		want, err := basePast[i].Amount.Sub(usd(500_00))
		if err != nil {
			t.Fatal(err)
		}
		if !got.Day.Equal(basePast[i].Day) || got.Amount != want {
			t.Fatalf("Cash.Past[%d] (%s) = %v, want %v", i, got.Day.Format(time.DateOnly), got.Amount, want)
		}
	}
}

// When a cash account crosses $0 (either into overdraft on today, into overdraft mid-month,
// or recovering back above $0), cashBefore and CashLine.Start stay continuous with exact
// day-to-day deltas.
func TestCashBeforeContinuousWhenCrossingZero(t *testing.T) {
	t.Run("crosses zero on today", func(t *testing.T) {
		f, api := fresh(t)
		savings := account("savings", "USD", 1000_00)
		savings.Type = domain.TypeSavings
		savings.BalanceAsOf = on(3, 1)
		checking := account("checking", "USD", 300_00)
		checking.BalanceAsOf = on(3, 1)
		kerneltest.Seed(t, f, kernel.Accounts, savings, checking)
		// Spending -$800 on March 18 (today) pushes checking from +$300 to -$500.
		kerneltest.Seed(t, f, kernel.Transactions, entry("big-spend", on(3, 18), -800_00, ""))

		page := home(t, api, "")
		if page.Cash == nil {
			t.Fatal("expected CashLine")
		}
		if len(page.Cash.Past) != 17 {
			t.Fatalf("len(Cash.Past) = %d, want 17", len(page.Cash.Past))
		}
		// Days 1..17 must include checking's +$300 (total $1,300), not drop checking!
		for i, day := range page.Cash.Past {
			if day.Amount != usd(1300_00) {
				t.Fatalf("Past[%d] (%s) = %v, want $1,300.00", i, day.Day.Format(time.DateOnly), day.Amount)
			}
		}
		// Today's start is $1,000 + (-$500) = $500 (exact -$800 delta from yesterday).
		if page.Cash.Start.Amount != usd(500_00) {
			t.Fatalf("Start = %v, want $500.00", page.Cash.Start.Amount)
		}
	})

	t.Run("crosses zero mid-month with no jump at today", func(t *testing.T) {
		f, api := fresh(t)
		savings := account("savings", "USD", 1000_00)
		savings.Type = domain.TypeSavings
		savings.BalanceAsOf = on(3, 1)
		checking := account("checking", "USD", 300_00)
		checking.BalanceAsOf = on(3, 1)
		kerneltest.Seed(t, f, kernel.Accounts, savings, checking)
		kerneltest.Seed(t, f, kernel.Transactions, entry("mid-spend", on(3, 10), -800_00, ""))

		page := home(t, api, "")
		if page.Cash == nil || len(page.Cash.Past) != 17 {
			t.Fatalf("Cash = %+v", page.Cash)
		}
		for d := 1; d <= 9; d++ {
			if got := page.Cash.Past[d-1].Amount; got != usd(1300_00) {
				t.Fatalf("day %d: got %v, want $1,300.00", d, got)
			}
		}
		for d := 10; d <= 17; d++ {
			if got := page.Cash.Past[d-1].Amount; got != usd(500_00) {
				t.Fatalf("day %d: got %v, want $500.00", d, got)
			}
		}
		if page.Cash.Start.Amount != usd(500_00) {
			t.Fatalf("Start = %v, want $500.00 (must match day 17 with zero jump)", page.Cash.Start.Amount)
		}
	})

	t.Run("recovers from negative to positive mid-month", func(t *testing.T) {
		f, api := fresh(t)
		checking := account("checking", "USD", -400_00)
		checking.BalanceAsOf = on(3, 1)
		kerneltest.Seed(t, f, kernel.Accounts, checking)
		kerneltest.Seed(t, f, kernel.Transactions, entry("paycheck", on(3, 10), 600_00, ""))

		page := home(t, api, "")
		if page.Cash == nil || len(page.Cash.Past) != 17 {
			t.Fatalf("Cash = %+v", page.Cash)
		}
		for d := 1; d <= 9; d++ {
			if got := page.Cash.Past[d-1].Amount; got != usd(-400_00) {
				t.Fatalf("day %d: got %v, want -$400.00", d, got)
			}
		}
		for d := 10; d <= 17; d++ {
			if got := page.Cash.Past[d-1].Amount; got != usd(200_00) {
				t.Fatalf("day %d: got %v, want $200.00", d, got)
			}
		}
		if page.Cash.Start.Amount != usd(200_00) {
			t.Fatalf("Start = %v, want $200.00", page.Cash.Start.Amount)
		}
	})
}

// When every counting cash account is overdrawn, CashLine still renders with the true negative
// balance instead of disappearing, and deducts upcoming bills accurately.
func TestCashLineWhenAllCashAccountsAreOverdrawn(t *testing.T) {
	f, api := fresh(t)
	checking := account("checking", "USD", -500_00)
	checking.BalanceAsOf = on(3, 1)
	kerneltest.Seed(t, f, kernel.Accounts, checking)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("electric", 100_00, on(3, 20)))

	page := home(t, api, "")
	if page.Cash == nil {
		t.Fatal("expected CashLine even when all cash accounts are overdrawn")
	}
	if page.Cash.Start.Amount != usd(-500_00) {
		t.Fatalf("Start = %v, want -$500.00", page.Cash.Start.Amount)
	}
	if len(page.Cash.Past) != 17 || page.Cash.Past[16].Amount != usd(-500_00) {
		t.Fatalf("Past = %+v", page.Cash.Past)
	}
	// Days: Mar 18 (-500), Mar 19 (-500), Mar 20 (-600) ... Mar 31 (-600).
	if len(page.Cash.Days) != 14 {
		t.Fatalf("len(Days) = %d, want 14", len(page.Cash.Days))
	}
	if page.Cash.Days[0].Amount != usd(-500_00) || page.Cash.Days[1].Amount != usd(-500_00) || page.Cash.Days[2].Amount != usd(-600_00) {
		t.Fatalf("Days[0..2] = %+v", page.Cash.Days[:3])
	}
	if page.Cash.Low.Amount != usd(-600_00) || !page.Cash.Low.Day.Equal(on(3, 20)) || page.Cash.Tight != dues.RunsOut {
		t.Fatalf("Low = %+v, Tight = %v", page.Cash.Low, page.Cash.Tight)
	}
}

func TestCashLineOverdrawnForeignCurrencies(t *testing.T) {
	f, api := sample(t)
	// sample() has EUR -> 2.0 USD rate and $2,080 positive cash ($1,980 USD + €50 EUR).
	overEUR := account("over-eur", "EUR", -200_00)
	overEUR.BalanceAsOf = on(3, 1)
	overJPY := account("over-jpy", "JPY", -5000)
	overJPY.BalanceAsOf = on(3, 1)
	kerneltest.Seed(t, f, kernel.Accounts, overEUR, overJPY)

	page := home(t, api, "")
	if page.Cash == nil {
		t.Fatal("expected CashLine")
	}
	wantStart := usd(2080_00 - 400_00)
	if page.Cash.Start.Amount != wantStart {
		t.Fatalf("Start = %v, want %v", page.Cash.Start.Amount, wantStart)
	}
	if !slices.Equal(page.Cash.Start.Missing, []string{"JPY"}) || !slices.Equal(page.Cash.Missing, []string{"JPY"}) {
		t.Fatalf("Missing = start:%v line:%v, want [JPY]", page.Cash.Start.Missing, page.Cash.Missing)
	}
	// On March 17, sample() had $2,090; minus €200 ($400) = $1,690.
	if got := page.Cash.Past[len(page.Cash.Past)-1].Amount; got != usd(2090_00-400_00) {
		t.Fatalf("last Past day = %v, want %v", got, usd(2090_00-400_00))
	}
}

// TestCashLineMatchesLeanVectors replays bills-only overdraft cases from formal/lean/vectors/cashline.tsv
// directly through dashboard.API.Page (without os I/O inside internal/kernel; internal/recurringview tests
// all 1,209 TSV rows directly) and verifies Spendable.Cash, CashLine.Start, CashLine.Past continuity,
// daily CashLine.Days, CashLine.Low, Tightness, and exact overdraft depth.
func TestCashLineMatchesLeanVectors(t *testing.T) {
	cases := []struct {
		accounts  []int64
		bills     []int64
		wantPos   int64
		wantStart int64
		wantBals  []int64
		wantLow   int64
		wantDepth int64
	}{
		{[]int64{208000, -50000}, []int64{0, 40000, 0, 150000}, 208000, 158000, []int64{158000, 118000, 118000, -32000}, -32000, 32000},
		{[]int64{-50000}, []int64{0, 10000, 25000}, 0, -50000, []int64{-50000, -60000, -85000}, -85000, 85000},
		{[]int64{100000, -100000}, []int64{0, 1, 0}, 100000, 0, []int64{0, -1, -1}, -1, 1},
		{[]int64{30000}, []int64{10000, 20000, 15000}, 30000, 30000, []int64{20000, 0, -15000}, -15000, 15000},
		{[]int64{0}, []int64{0, 0}, 0, 0, []int64{0, 0}, 0, 0},
		{[]int64{250000, -75000, 10000, -15000}, []int64{170000, 5000, 0}, 260000, 170000, []int64{0, -5000, -5000}, -5000, 5000},
		{[]int64{7325999, 23012536237, -9, 0, 0}, []int64{6, 0}, 23019862236, 23019862227, []int64{23019862221, 23019862221}, 23019862221, 0},
		{[]int64{-9, 0}, []int64{228, 0, 6360308, 19237, 1766993354}, 0, -9, []int64{-237, -237, -6360545, -6379782, -1773373136}, -1773373136, 1773373136},
	}

	for i, tc := range cases {
		// Choose today so [today .. March 31] has exactly len(tc.bills) days.
		nDays := len(tc.bills)
		today := time.Date(2026, 3, 32-nDays, 0, 0, 0, 0, time.UTC)
		f, api := fresh(t)
		f.Clock.Set(today.Add(12 * time.Hour))

		accts := make([]domain.Account, len(tc.accounts))
		for j, bal := range tc.accounts {
			a := account(fmt.Sprintf("a%d", j), "USD", bal)
			a.BalanceAsOf = on(3, 1)
			accts[j] = a
		}
		kerneltest.Seed(t, f, kernel.Accounts, accts...)

		var recs []domain.Recurring
		for j, bill := range tc.bills {
			if bill > 0 {
				recs = append(recs, repeating(fmt.Sprintf("b%d", j), bill, today.AddDate(0, 0, j)))
			}
		}
		if len(recs) > 0 {
			kerneltest.Seed(t, f, kernel.Recurring, recs...)
		}

		page := home(t, api, "")
		if page.Spendable.Cash.Amount != usd(tc.wantPos) {
			t.Fatalf("case %d: Spendable.Cash = %v, want %d", i, page.Spendable.Cash.Amount, tc.wantPos)
		}
		if page.Cash == nil {
			t.Fatalf("case %d: expected non-nil CashLine for accounts=%v", i, tc.accounts)
		}
		if page.Cash.Start.Amount != usd(tc.wantStart) {
			t.Fatalf("case %d: Cash.Start = %v, want %d", i, page.Cash.Start.Amount, tc.wantStart)
		}
		if len(page.Cash.Past) == 0 || page.Cash.Past[len(page.Cash.Past)-1].Amount != usd(tc.wantStart) {
			t.Fatalf("case %d: Cash.Past continuity broken: last=%+v, want %d", i, page.Cash.Past, tc.wantStart)
		}
		if len(page.Cash.Days) != len(tc.wantBals) {
			t.Fatalf("case %d: len(Cash.Days) = %d, want %d", i, len(page.Cash.Days), len(tc.wantBals))
		}
		for j, wantBal := range tc.wantBals {
			if page.Cash.Days[j].Amount != usd(wantBal) {
				t.Fatalf("case %d day %d: got %v, want %d", i, j, page.Cash.Days[j].Amount, wantBal)
			}
		}
		if page.Cash.Low.Amount != usd(tc.wantLow) {
			t.Fatalf("case %d: Low = %v, want %d", i, page.Cash.Low.Amount, tc.wantLow)
		}
		if gotDepth := max(-page.Cash.Low.Amount.Amount, 0); gotDepth != tc.wantDepth {
			t.Fatalf("case %d: overdraftDepth = %d, want %d", i, gotDepth, tc.wantDepth)
		}
		if tc.wantLow < 0 && page.Cash.Tight != dues.RunsOut {
			t.Fatalf("case %d: Low=%d < 0 but Tight=%v, want RunsOut", i, tc.wantLow, page.Cash.Tight)
		}
	}
}

// TestForecastTileIncludesOverdrawnCashAccounts verifies that the Home Forecast tile
// includes overdrawn counting cash accounts and their recurring paychecks/bills,
// matching CashLine.Start rather than silently dropping overdrawn accounts.
func TestForecastTileIncludesOverdrawnCashAccounts(t *testing.T) {
	t.Run("mixed overdrawn and positive cash accounts", func(t *testing.T) {
		f, api := fresh(t)
		chk := account("checking", "USD", -500_00)
		chk.BalanceAsOf = on(3, 1)
		sav := account("savings", "USD", 1000_00)
		sav.Type = domain.TypeSavings
		sav.BalanceAsOf = on(3, 1)
		kerneltest.Seed(t, f, kernel.Accounts, chk, sav)
		kerneltest.Seed(t, f, kernel.Recurring,
			domain.Recurring{ID: "pay", Label: "Paycheck", Amount: usd(3000_00), Cadence: domain.CadenceMonthly, NextDue: on(3, 25), AccountID: "checking"},
			domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-1200_00), Cadence: domain.CadenceMonthly, NextDue: on(4, 1), AccountID: "checking"},
		)
		page, err := api.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileForecast: {}}})
		if err != nil {
			t.Fatal(err)
		}
		if page.Tiles.Forecast == nil {
			t.Fatal("expected Forecast tile")
		}
		fc := page.Tiles.Forecast
		if fc.Accounts != 2 {
			t.Fatalf("Forecast.Accounts = %d, want 2", fc.Accounts)
		}
		if fc.Today.Amount != page.Cash.Start.Amount || fc.Today.Amount != usd(500_00) {
			t.Fatalf("Forecast.Today = %v, Cash.Start = %v, want $500.00", fc.Today.Amount, page.Cash.Start.Amount)
		}
		// 30 days from Mar 18 -> Apr 17 includes +$3,000 (Mar 25) and -$1,200 (Apr 1): $500 + $1,800 = $2,300.
		if fc.In30.Amount != usd(2300_00) {
			t.Fatalf("Forecast.In30 = %v, want $2,300.00", fc.In30.Amount)
		}
	})

	t.Run("all cash accounts overdrawn", func(t *testing.T) {
		f, api := fresh(t)
		chk := account("checking", "USD", -500_00)
		chk.BalanceAsOf = on(3, 1)
		kerneltest.Seed(t, f, kernel.Accounts, chk)
		bill := repeating("electric", 100_00, on(3, 20))
		bill.AccountID = "checking"
		kerneltest.Seed(t, f, kernel.Recurring, bill)

		page, err := api.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileForecast: {}}})
		if err != nil {
			t.Fatal(err)
		}
		fc := page.Tiles.Forecast
		if fc == nil || fc.Accounts != 1 || fc.Today.Amount != usd(-500_00) {
			t.Fatalf("Forecast = %+v, want Accounts=1 Today=-$500.00", fc)
		}
		if fc.In30.Amount != usd(-600_00) {
			t.Fatalf("Forecast.In30 = %v, want -$600.00", fc.In30.Amount)
		}
	})
}
