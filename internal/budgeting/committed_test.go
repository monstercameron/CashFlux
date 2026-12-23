// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func cmtDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestCommittedWithRatesConvertsRecurringToBudgetCurrency(t *testing.T) {
	b := cmtBudget(domain.PeriodMonthly, 10000)
	r := cmtRec("eur", -1000, domain.CadenceMonthly, cmtDate(2026, 6, 15), false)
	r.Amount.Currency = "EUR"
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	got, err := CommittedWithRates(b, []domain.Recurring{r}, nil, money.New(9000, "USD"), cmtDate(2026, 6, 1), cmtDate(2026, 7, 1), rates)
	if err != nil {
		t.Fatal(err)
	}
	if got.Committed.Amount != 1100 || got.Committed.Currency != "USD" || len(got.Items) != 1 || got.Items[0].Amount.Currency != "USD" {
		t.Fatalf("recurring should convert to $11.00, got %+v", got)
	}
	if _, err := CommittedWithRates(b, []domain.Recurring{r}, nil, money.New(9000, "USD"), cmtDate(2026, 6, 1), cmtDate(2026, 7, 1), currency.Rates{Base: "USD"}); err == nil {
		t.Fatal("missing recurring FX rate must return an error")
	}
}

// A payment in yen says nothing about a bill in dollars as long as nobody knows what a yen is worth.
func TestAPaymentWithoutARatePaysNoBill(t *testing.T) {
	b, start, end := cmtBudget(domain.PeriodMonthly, 10000), cmtDate(2026, 6, 1), cmtDate(2026, 7, 1)
	bill := cmtRec("rent", -1000, domain.CadenceMonthly, cmtDate(2026, 6, 15), false)
	paid := domain.Transaction{ID: "yen", CategoryID: bill.CategoryID, Date: cmtDate(2026, 6, 20), Amount: money.New(-1000, "JPY")}
	rates := currency.Rates{Base: "USD"}
	got, err := CommittedWithRates(b, []domain.Recurring{bill}, []domain.Transaction{paid}, money.New(9000, "USD"), start, end, rates)
	if err != nil || got.Committed != money.New(1000, "USD") {
		t.Errorf("still to pay: %+v, %v", got, err)
	}
	posted, err := PostedRecurring(b, []domain.Recurring{bill}, []domain.Transaction{paid}, start, end, "USD", rates)
	if err != nil || !posted.IsZero() {
		t.Errorf("already paid: %v, %v", posted, err)
	}
	paid.Amount.Currency = "USD"
	if got, err = CommittedWithRates(b, []domain.Recurring{bill}, []domain.Transaction{paid}, money.New(9000, "USD"), start, end, rates); err != nil || !got.Committed.IsZero() {
		t.Errorf("paid in dollars: %+v, %v", got, err)
	}
}

func TestCommittedWithRatesScalesSmoothedAccrualToBudgetCadence(t *testing.T) {
	annual := cmtRec("insurance", -60000, domain.CadenceYearly, cmtDate(2026, 12, 15), true)
	for _, tc := range []struct {
		period domain.Period
		end    time.Time
		want   int64
	}{
		{domain.PeriodWeekly, cmtDate(2026, 6, 8), 1167}, // seven of the thirty days of June
		{domain.PeriodMonthly, cmtDate(2026, 7, 1), 5000},
		{domain.PeriodQuarterly, cmtDate(2026, 9, 1), 15000},
		{domain.PeriodYearly, cmtDate(2027, 6, 1), 60000},
	} {
		t.Run(string(tc.period), func(t *testing.T) {
			budget := cmtBudget(tc.period, 100_000)
			got, err := CommittedWithRates(budget, []domain.Recurring{annual}, nil,
				money.New(100_000, "USD"), cmtDate(2026, 6, 1), tc.end, currency.Rates{Base: "USD"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Items[0].Amount.Amount != tc.want || got.Committed.Amount != tc.want {
				t.Fatalf("period %s set-aside = %+v; committed=%d, want %d", tc.period, got.Items[0].Amount, got.Committed.Amount, tc.want)
			}
		})
	}
}

func cmtBudget(period domain.Period, limitMinor int64) domain.Budget {
	return domain.Budget{
		ID: "b1", Name: "Entertainment", CategoryID: "cat1",
		Period: period, Limit: money.New(limitMinor, "USD"),
	}
}

func cmtRec(id string, minor int64, cadence domain.RecurringCadence, next time.Time, smooth bool) domain.Recurring {
	return domain.Recurring{
		ID: id, Label: id, Amount: money.New(minor, "USD"),
		Cadence: cadence, NextDue: next, CategoryID: "cat1",
		SmoothIntoBudgets: smooth,
	}
}

func cmtTxn(minor int64, date time.Time) domain.Transaction {
	return domain.Transaction{
		ID: "t" + date.Format("0102"), AccountID: "a1", CategoryID: "cat1",
		Amount: money.New(minor, "USD"), Date: date,
	}
}

func TestCommitted(t *testing.T) {
	start := cmtDate(2026, 6, 1)
	end := cmtDate(2026, 7, 1)

	tests := []struct {
		name          string
		budget        domain.Budget
		recurrings    []domain.Recurring
		posted        []domain.Transaction
		remaining     int64
		wantCommitted int64
		wantFree      int64
	}{
		{
			name:          "monthly: Netflix+Spotify uncommitted",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("netflix", -1600, domain.CadenceMonthly, cmtDate(2026, 6, 15), false), cmtRec("spotify", -1000, domain.CadenceMonthly, cmtDate(2026, 6, 20), false)},
			remaining:     10000,
			wantCommitted: 2600,
			wantFree:      7400,
		},
		{
			name:          "recurring already posted -> not committed",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("netflix", -1600, domain.CadenceMonthly, cmtDate(2026, 6, 15), false)},
			posted:        []domain.Transaction{cmtTxn(-1600, cmtDate(2026, 6, 10))},
			remaining:     8400,
			wantCommitted: 0,
			wantFree:      8400,
		},
		{
			name:          "multi-recurring one category",
			budget:        cmtBudget(domain.PeriodMonthly, 20000),
			recurrings:    []domain.Recurring{cmtRec("a", -3000, domain.CadenceMonthly, cmtDate(2026, 6, 5), false), cmtRec("b", -2000, domain.CadenceMonthly, cmtDate(2026, 6, 12), false), cmtRec("c", -1000, domain.CadenceMonthly, cmtDate(2026, 6, 25), false)},
			remaining:     20000,
			wantCommitted: 6000,
			wantFree:      14000,
		},
		{
			name:          "smoothed annual off-month accrues set-aside",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("ins", -60000, domain.CadenceYearly, cmtDate(2026, 12, 15), true)},
			remaining:     10000,
			wantCommitted: 5000,
			wantFree:      5000,
		},
		{
			name:          "the month a yearly bill lands in sets its part aside too",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("ins", -60000, domain.CadenceYearly, cmtDate(2026, 6, 15), true)},
			remaining:     10000,
			wantCommitted: 5000,
			wantFree:      5000,
		},
		{
			name:          "committed capped at remaining",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("big", -9000, domain.CadenceMonthly, cmtDate(2026, 6, 15), false)},
			remaining:     5000,
			wantCommitted: 5000,
			wantFree:      0,
		},
		{
			name:          "over budget: no committed, free carries negative",
			budget:        cmtBudget(domain.PeriodMonthly, 10000),
			recurrings:    []domain.Recurring{cmtRec("netflix", -1600, domain.CadenceMonthly, cmtDate(2026, 6, 15), false)},
			remaining:     -500,
			wantCommitted: 0,
			wantFree:      -500,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CommittedWithRates(tt.budget, tt.recurrings, tt.posted, money.New(tt.remaining, "USD"), start, end, currency.Rates{Base: "USD"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Committed.Amount != tt.wantCommitted {
				t.Errorf("Committed = %d, want %d", got.Committed.Amount, tt.wantCommitted)
			}
			if got.Free.Amount != tt.wantFree {
				t.Errorf("Free = %d, want %d", got.Free.Amount, tt.wantFree)
			}
			// Committed + Free must reconcile to remaining.
			if got.Committed.Amount+got.Free.Amount != tt.remaining {
				t.Errorf("committed+free = %d, want remaining %d", got.Committed.Amount+got.Free.Amount, tt.remaining)
			}
		})
	}
}

func TestCommittedWeeklyBudget(t *testing.T) {
	// Weekly budget window; a weekly recurring should be expected once.
	start := cmtDate(2026, 6, 1)
	end := cmtDate(2026, 6, 8)
	budget := cmtBudget(domain.PeriodWeekly, 5000)
	rs := []domain.Recurring{cmtRec("gym", -2000, domain.CadenceWeekly, cmtDate(2026, 6, 4), false)}
	got, err := CommittedWithRates(budget, rs, nil, money.New(5000, "USD"), start, end, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Committed.Amount != 2000 {
		t.Errorf("weekly committed = %d, want 2000", got.Committed.Amount)
	}
	if got.Free.Amount != 3000 {
		t.Errorf("weekly free = %d, want 3000", got.Free.Amount)
	}
}

func TestCommittedSinglePostingClearsOnlyOneBill138(t *testing.T) {
	start := cmtDate(2026, 11, 1)
	end := cmtDate(2026, 12, 1)
	budget := cmtBudget(domain.PeriodMonthly, 10000)
	music := cmtRec("r-music", -2000, domain.CadenceMonthly, cmtDate(2026, 11, 4), false)
	music.Label = "Music Co"
	video := cmtRec("r-video", -2000, domain.CadenceMonthly, cmtDate(2026, 11, 18), false)
	video.Label = "Video Co"
	rs := []domain.Recurring{music, video}
	rates := currency.Rates{Base: "USD"}

	// Neither posted: $40 committed, $60 free.
	got0, err := CommittedWithRates(budget, rs, nil, money.New(10000, "USD"), start, end, rates)
	if err != nil || got0.Committed.Amount != 4000 || got0.Free.Amount != 6000 {
		t.Fatalf("neither posted = (%+v, %v), want committed=4000 free=6000", got0, err)
	}

	// Only Music Co posted: Video Co ($20) must remain committed, $60 free.
	txMusic := domain.Transaction{
		ID: "tx-1", Date: cmtDate(2026, 11, 4), CategoryID: budget.CategoryID,
		Note: "Music Co", Amount: money.New(-2000, "USD"),
	}
	got1, err := CommittedWithRates(budget, rs, []domain.Transaction{txMusic}, money.New(8000, "USD"), start, end, rates)
	if err != nil || got1.Committed.Amount != 2000 || got1.Free.Amount != 6000 {
		t.Fatalf("music only = (%+v, %v), want committed=2000 free=6000", got1, err)
	}
	if len(got1.Items) != 1 || got1.Items[0].Label != "Video Co" {
		t.Fatalf("remaining item = %+v, want Video Co", got1.Items)
	}

	// Both posted: $0 committed, $60 free.
	txVideo := domain.Transaction{
		ID: "tx-2", Date: cmtDate(2026, 11, 18), CategoryID: budget.CategoryID,
		Note: "Video Co", Amount: money.New(-2000, "USD"),
	}
	got2, err := CommittedWithRates(budget, rs, []domain.Transaction{txMusic, txVideo}, money.New(6000, "USD"), start, end, rates)
	if err != nil || got2.Committed.Amount != 0 || got2.Free.Amount != 6000 {
		t.Fatalf("both posted = (%+v, %v), want committed=0 free=6000", got2, err)
	}
}

// A bill says when it is due: the first date that is still open, and for a set-aside the next one.
func TestCommittedDueDays(t *testing.T) {
	budget := domain.Budget{ID: "b", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD")}
	weekly := domain.Recurring{ID: "w", CategoryID: "home", Amount: money.New(-1000, "USD"), Cadence: domain.CadenceWeekly, NextDue: cmtDate(2026, 6, 1)}
	yearly := domain.Recurring{ID: "y", CategoryID: "home", Amount: money.New(-1200, "USD"), Cadence: domain.CadenceYearly, NextDue: cmtDate(2026, 11, 20), SmoothIntoBudgets: true}
	paid := domain.Transaction{ID: "t", CategoryID: "home", Amount: money.New(-1000, "USD"), Date: cmtDate(2026, 6, 1)}
	got, err := CommittedWithRates(budget, []domain.Recurring{weekly, yearly}, []domain.Transaction{paid}, budget.Limit, cmtDate(2026, 6, 1), cmtDate(2026, 7, 1), currency.Rates{Base: "USD"})
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	if !got.Items[0].Due.Equal(cmtDate(2026, 6, 8)) || got.Items[0].Amount.Amount != 4000 || !got.Items[1].Due.Equal(cmtDate(2026, 11, 20)) {
		t.Errorf("bills %+v", got.Items)
	}
}
