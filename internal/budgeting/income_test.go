// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// makeRates builds a Rates table with USD as base and optional additional
// currencies mapped to their USD value per unit.
func makeRates(extras map[string]float64) currency.Rates {
	return currency.Rates{Base: "USD", Rates: currency.Quotes(extras)}
}

// jan builds a UTC time in January 2024 for test fixtures.
func jan(day int) time.Time {
	return time.Date(2024, time.January, day, 0, 0, 0, 0, time.UTC)
}

// incomeTxn returns an income Transaction (positive, non-transfer) on the given
// date in the given currency code.
func incomeTxn(dateDay int, amountMinor int64, curr string) domain.Transaction {
	return domain.Transaction{
		ID:     "t-inc",
		Date:   jan(dateDay),
		Amount: money.New(amountMinor, curr),
	}
}

// incomeTxnCat is incomeTxn with a CategoryID, for the by-category income basis.
func incomeTxnCat(dateDay int, amountMinor int64, curr, catID string) domain.Transaction {
	t := incomeTxn(dateDay, amountMinor, curr)
	t.CategoryID = catID
	return t
}

// expenseTxn returns an expense Transaction (negative, non-transfer).
func expenseTxn(dateDay int, amountMinor int64, curr string) domain.Transaction {
	return domain.Transaction{
		ID:     "t-exp",
		Date:   jan(dateDay),
		Amount: money.New(-amountMinor, curr),
	}
}

// transferTxn returns a transfer Transaction (TransferAccountID set).
func transferTxn(dateDay int, amountMinor int64, curr string) domain.Transaction {
	return domain.Transaction{
		ID:                "t-xfer",
		Date:              jan(dateDay),
		Amount:            money.New(amountMinor, curr),
		TransferAccountID: "acc-other",
	}
}

func TestAveragedIncome(t *testing.T) {
	rates := makeRates(nil)
	monthStart := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	mk := func(y int, m time.Month, minor int64) domain.Transaction {
		return domain.Transaction{ID: "t", Date: time.Date(y, m, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(minor, "USD"), CategoryID: "salary"}
	}
	txns := []domain.Transaction{
		mk(2023, time.October, 300000),  // Oct — in the 3-month window
		mk(2023, time.November, 360000), // Nov
		mk(2023, time.December, 240000), // Dec (last month)
		mk(2024, time.January, 999999),  // Jan — at/after monthStart, excluded (half-open)
	}
	cases := []struct {
		name   string
		mode   string
		cfg    int64
		cats   []string
		months int
		want   int64
	}{
		{"3-mo average of all income", IncomeModeAll, 0, nil, 3, 300000},     // (3000+3600+2400)/3
		{"months<1 means last month only", IncomeModeAll, 0, nil, 0, 240000}, // Dec only
		{"categories averaged over 3 months", IncomeModeCategories, 0, []string{"salary"}, 3, 300000},
		{"fixed is never averaged", IncomeModeFixed, 500000, nil, 3, 500000},
	}
	for _, tc := range cases {
		if got := checkedAveragedIncome(t, tc.mode, 0, tc.cfg, NewIncomeSources(nil, tc.cats), txns, monthStart, tc.months, "USD", rates); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestAveragedIncomeCheckedReportsFXAndOverflow(t *testing.T) {
	monthStart := time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		txns    []domain.Transaction
		rates   currency.Rates
		want    int64
		wantErr bool
	}{
		{name: "converts and averages", txns: []domain.Transaction{incomeTxn(15, 300, "EUR")}, rates: makeRates(map[string]float64{"EUR": 1.1}), want: 330},
		{name: "missing FX is an error", txns: []domain.Transaction{incomeTxn(15, 300, "EUR")}, rates: makeRates(nil), wantErr: true},
		{name: "overflow is an error", txns: []domain.Transaction{incomeTxn(15, int64(^uint64(0)>>1), "USD"), incomeTxn(16, 1, "USD")}, rates: makeRates(nil), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AveragedIncomeChecked(IncomeModeAll, 0, 0, IncomeSources{}, tc.txns, monthStart, 1, "USD", tc.rates)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, wantErr %t", err, tc.wantErr)
			}
			if err == nil && got != tc.want {
				t.Errorf("income = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestIncomeForBudgets(t *testing.T) {
	rates := makeRates(map[string]float64{
		"EUR": 1.10, // 1 EUR = 1.10 USD
	})

	start := jan(1)
	end := jan(31) // half-open: [Jan 1, Jan 31)

	tests := []struct {
		name            string
		configuredMinor int64
		txns            []domain.Transaction
		wantMinor       int64
	}{
		{
			name:            "configured>0 returns configured, ignores txns",
			configuredMinor: 500_00, // $500.00
			txns: []domain.Transaction{
				incomeTxn(15, 1000_00, "USD"), // $1000 income in window — must be ignored
			},
			wantMinor: 500_00,
		},
		{
			name:            "configured==0 sums actual income in window",
			configuredMinor: 0,
			txns: []domain.Transaction{
				incomeTxn(5, 300_00, "USD"),  // $300 in window
				incomeTxn(10, 200_00, "USD"), // $200 in window
			},
			wantMinor: 500_00, // $500 total
		},
		{
			name:            "out-of-window txns excluded",
			configuredMinor: 0,
			txns: []domain.Transaction{
				incomeTxn(5, 300_00, "USD"),  // Jan  5 — in window
				incomeTxn(31, 999_00, "USD"), // Jan 31 — at end boundary, excluded (half-open)
			},
			wantMinor: 300_00,
		},
		{
			name:            "expense txns not counted as income",
			configuredMinor: 0,
			txns: []domain.Transaction{
				incomeTxn(5, 400_00, "USD"),  // income
				expenseTxn(6, 150_00, "USD"), // expense — must not reduce the income sum
			},
			wantMinor: 400_00,
		},
		{
			name:            "transfer txns excluded from income",
			configuredMinor: 0,
			txns: []domain.Transaction{
				incomeTxn(5, 400_00, "USD"),   // genuine income
				transferTxn(6, 250_00, "USD"), // transfer — IsIncome() returns false, must be excluded
			},
			wantMinor: 400_00,
		},
		{
			name:            "FX conversion applied for non-base income txn",
			configuredMinor: 0,
			txns: []domain.Transaction{
				// 100 EUR × 1.10 = 110 USD (minor: 110_00 cents)
				incomeTxn(10, 100_00, "EUR"),
			},
			wantMinor: 110_00,
		},
		{
			name:            "configured<0 treated as 0 — falls back to actual",
			configuredMinor: -1,
			txns: []domain.Transaction{
				incomeTxn(5, 250_00, "USD"),
			},
			wantMinor: 250_00,
		},
		{
			name:            "no txns and configured==0 returns zero",
			configuredMinor: 0,
			txns:            nil,
			wantMinor:       0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkedIncomeForBudgets(t, tc.configuredMinor, tc.txns, start, end, "USD", rates)
			if got != tc.wantMinor {
				t.Errorf("checkedIncomeForBudgets(t, ) = %d, want %d", got, tc.wantMinor)
			}
		})
	}
}

func TestIncomeForBudgetsCheckedReportsExclusionsAndFXFailure(t *testing.T) {
	rates := makeRates(nil)
	start, end := jan(1), jan(31)
	excluded := incomeTxn(5, 30000, "USD")
	excluded.ExcludeFromReports = true
	got, err := IncomeForBudgetsChecked(0, []domain.Transaction{excluded, incomeTxn(6, 12000, "USD")}, start, end, "USD", rates)
	if err != nil {
		t.Fatal(err)
	}
	if got != 12000 {
		t.Fatalf("excluded deposit included: got %d want 12000", got)
	}
	if _, err := IncomeForBudgetsChecked(0, []domain.Transaction{incomeTxn(7, 10000, "EUR")}, start, end, "USD", rates); err == nil {
		t.Fatal("missing FX rate must be reported instead of returning a partial total")
	}
}

func checkedAveragedIncome(t *testing.T, mode string, paycheckMinMinor, configuredMinor int64, sources IncomeSources, txns []domain.Transaction, monthStart time.Time, months int, base string, rates currency.Rates) int64 {
	t.Helper()
	got, err := AveragedIncomeChecked(mode, paycheckMinMinor, configuredMinor, sources, txns, monthStart, months, base, rates)
	if err != nil {
		t.Fatalf("AveragedIncomeChecked: %v", err)
	}
	return got
}

func checkedIncomeForBudgets(t *testing.T, configuredMinor int64, txns []domain.Transaction, start, end time.Time, base string, rates currency.Rates) int64 {
	t.Helper()
	got, err := IncomeForBudgetsChecked(configuredMinor, txns, start, end, base, rates)
	if err != nil {
		t.Fatalf("IncomeForBudgetsChecked: %v", err)
	}
	return got
}
