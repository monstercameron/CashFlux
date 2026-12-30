// SPDX-License-Identifier: MIT

package accountflow

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func acct(id string, opening int64) domain.Account {
	return domain.Account{ID: id, Currency: "USD", OpeningBalance: money.New(opening, "USD")}
}

func txn(id, acctID string, amount int64, when time.Time) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: acctID, Amount: money.New(amount, "USD"), Date: when}
}

func TestPeriodFlow(t *testing.T) {
	a := acct("chk", 0)
	start, end := day(2026, 7, 1), day(2026, 8, 1)
	txns := []domain.Transaction{
		txn("i1", "chk", 200000, day(2026, 7, 3)),    // income +2000
		txn("e1", "chk", -50000, day(2026, 7, 10)),   // spend 500
		txn("e2", "chk", -25000, day(2026, 7, 15)),   // spend 250
		txn("old", "chk", -99900, day(2026, 6, 30)),  // outside period
		txn("other", "sav", -10000, day(2026, 7, 5)), // other account
	}
	// A transfer OUT should not count as spending.
	tr := txn("t1", "chk", -100000, day(2026, 7, 20))
	tr.TransferAccountID = "sav"
	txns = append(txns, tr)

	f := PeriodFlow(a, txns, start, end)
	checked, err := PeriodFlowChecked(a, txns, start, end)
	if err != nil || !reflect.DeepEqual(checked, f) {
		t.Fatalf("checked period flow = %+v, %v; legacy = %+v", checked, err, f)
	}
	if f.In.Amount != 200000 {
		t.Errorf("In = %d, want 200000", f.In.Amount)
	}
	if f.Out.Amount != 75000 {
		t.Errorf("Out = %d, want 75000", f.Out.Amount)
	}
	if f.Net.Amount != 125000 {
		t.Errorf("Net = %d, want 125000", f.Net.Amount)
	}
	if f.Transfer.Amount != -100000 {
		t.Errorf("Transfer = %d, want -100000", f.Transfer.Amount)
	}
}

func TestPeriodFlowCheckedRejectsMagnitudeAndAggregateOverflow(t *testing.T) {
	a := acct("chk", 0)
	start, end := day(2026, 7, 1), day(2026, 8, 1)
	cases := []struct {
		name string
		rows []domain.Transaction
	}{
		{name: "income aggregate", rows: []domain.Transaction{txn("i1", "chk", math.MaxInt64, day(2026, 7, 2)), txn("i2", "chk", 1, day(2026, 7, 3))}},
		{name: "expense magnitude min int", rows: []domain.Transaction{txn("e1", "chk", math.MinInt64, day(2026, 7, 2))}},
		{name: "expense aggregate", rows: []domain.Transaction{txn("e1", "chk", -math.MaxInt64, day(2026, 7, 2)), txn("e2", "chk", -1, day(2026, 7, 3))}},
		{name: "transfer aggregate", rows: func() []domain.Transaction {
			first, second := txn("x1", "chk", math.MaxInt64, day(2026, 7, 2)), txn("x2", "chk", 1, day(2026, 7, 3))
			first.TransferAccountID, second.TransferAccountID = "sav", "sav"
			return []domain.Transaction{first, second}
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PeriodFlowChecked(a, tc.rows, start, end); err == nil {
				t.Fatal("overflowing flow accepted")
			}
		})
	}
}

func TestPeriodFlowEmpty(t *testing.T) {
	f := PeriodFlow(acct("chk", 0), nil, day(2026, 7, 1), day(2026, 8, 1))
	if f.In.Amount != 0 || f.Out.Amount != 0 || f.Net.Amount != 0 {
		t.Errorf("empty flow = %+v, want zeros", f)
	}
	if f.Net.Currency != "USD" {
		t.Errorf("Net currency = %q, want USD", f.Net.Currency)
	}
}

func TestBalanceSeries(t *testing.T) {
	a := acct("chk", 100000) // opening 1000
	txns := []domain.Transaction{
		txn("a", "chk", 50000, day(2026, 7, 2)),  // +500 -> 1500
		txn("b", "chk", -20000, day(2026, 7, 4)), // -200 -> 1300
	}
	// 5-day window ending Jul 5: days Jul 1..Jul 5.
	series := BalanceSeries(a, txns, day(2026, 7, 5), 5)
	want := []int64{100000, 150000, 150000, 130000, 130000}
	if len(series) != 5 {
		t.Fatalf("len = %d, want 5", len(series))
	}
	for i := range want {
		if series[i] != want[i] {
			t.Errorf("series[%d] = %d, want %d", i, series[i], want[i])
		}
	}
}

func TestBalanceSeriesFlat(t *testing.T) {
	a := acct("chk", 42000)
	series := BalanceSeries(a, nil, day(2026, 7, 30), 90)
	if len(series) != 90 {
		t.Fatalf("len = %d, want 90", len(series))
	}
	for i, v := range series {
		if v != 42000 {
			t.Fatalf("series[%d] = %d, want flat 42000", i, v)
		}
	}
}

func TestBalanceSeriesZeroDays(t *testing.T) {
	if s := BalanceSeries(acct("chk", 0), nil, day(2026, 7, 1), 0); s != nil {
		t.Errorf("days=0 = %v, want nil", s)
	}
}

func TestPolyline(t *testing.T) {
	// Ascending series maps to descending y (SVG y grows downward).
	pts := Polyline([]int64{0, 100}, 100, 20, 2)
	if pts != "0.00,18.00 100.00,2.00" {
		t.Errorf("Polyline = %q", pts)
	}
	// Flat series centers vertically.
	flat := Polyline([]int64{5, 5, 5}, 100, 20, 2)
	if flat != "0.00,10.00 50.00,10.00 100.00,10.00" {
		t.Errorf("flat Polyline = %q", flat)
	}
	// Too few points draws nothing.
	if Polyline([]int64{1}, 100, 20, 2) != "" {
		t.Error("single-point Polyline should be empty")
	}
}

// Money that is in none of the figures is named beside them: transfers by what they brought and took, and entries
// that are left out of reports by their number. Corrections of the balance are named by what they come to.
func TestFlowNamesWhatItLeavesOut(t *testing.T) {
	day := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	account := domain.Account{ID: "a", Currency: "USD"}
	entry := func(minor int64, change func(*domain.Transaction)) domain.Transaction {
		out := domain.Transaction{AccountID: "a", Date: day, Amount: money.New(minor, "USD")}
		change(&out)
		return out
	}
	moved := func(t *domain.Transaction) { t.TransferAccountID = "b" }
	hidden := func(t *domain.Transaction) { t.ExcludeFromReports = true }
	corrected := func(t *domain.Transaction) { t.ExcludeFromReports, t.BalanceCheckpointAt = true, day }
	got, err := PeriodFlowChecked(account, []domain.Transaction{
		entry(24300, moved), entry(700, moved), entry(-10000, moved), entry(-500, hidden), entry(900, corrected), entry(-1100, corrected), entry(-1200, func(*domain.Transaction) {}),
	}, day, day.AddDate(0, 0, 1))
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	want := Flow{In: usd(0), Out: usd(1200), Net: usd(-1200), Transfer: usd(15000), Brought: usd(25000), Took: usd(10000), LeftOut: 1, Corrected: usd(-200)}
	if err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if _, err := PeriodFlowChecked(account, []domain.Transaction{entry(math.MinInt64, moved)}, day, day.AddDate(0, 0, 1)); err == nil {
		t.Error("the smallest number of all has no opposite")
	}
}
