// SPDX-License-Identifier: MIT

package planning_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var ppCurrencies = []string{"USD", "JPY", "KWD"}

func ppInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

func ppInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func ppFormatPrice(amt int64, cur string) string {
	switch cur {
	case "JPY":
		return strconv.FormatInt(amt, 10)
	case "KWD":
		return fmt.Sprintf("%d.%03d", amt/1000, amt%1000)
	default:
		return fmt.Sprintf("%d.%02d", amt/100, amt%100)
	}
}

func ppFixture(t *testing.T, base string, today time.Time) (*kerneltest.Fixture, planning.API) {
	t.Helper()
	fix := kerneltest.New(t)
	fix.Clock.Set(today.Add(12 * time.Hour))
	if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base})
	}}); err != nil {
		t.Fatal(err)
	}
	return fix, planning.New(fix.Kernel)
}

// TestPlanningPagesMatchTheProvedModel compares planning.API (Purchase ahead/touched, Cash with
// everyday spending, and Year ahead/trying) against formal/lean/CashFlux/PlanningPages.lean via
// formal/lean/vectors/planning-pages.tsv.
func TestPlanningPagesMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "planning-pages.tsv")
	k0, k1, k2 := 0, 0, 0
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			k0++
			checkPurchaseAheadRow(t, i+1, f)
		case "1":
			k1++
			checkCashEverydayRow(t, i+1, f)
		case "2":
			k2++
			checkYearRow(t, i+1, f)
		}
	}
	if k0 < 20 || k1 < 5 || k2 < 15 {
		t.Fatalf("too few rows checked: k0=%d k1=%d k2=%d", k0, k1, k2)
	}
}

func checkPurchaseAheadRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 12 {
		t.Fatalf("row %d: got %d cols, want 12", row, len(f))
	}
	cur := ppCurrencies[ppInt(t, f[1])]
	startCash := ppInt64(t, f[2])
	billDay := ppInt(t, f[3])
	billAmt := ppInt64(t, f[4])
	asideAmt := ppInt64(t, f[5])
	keepAmt := ppInt64(t, f[6])
	price := ppInt64(t, f[7])
	wantKind := f[8]
	wantDayIdx := ppInt(t, f[9])
	wantShort := ppInt64(t, f[10])
	wantAlready := f[11] == "1"

	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	fix, api := ppFixture(t, cur, today)
	kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: cur, OpeningBalance: money.New(startCash, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	})
	if billDay > 0 && billAmt > 0 {
		// Use CadenceYearly so it fires exactly once in the 60-day window!
		kerneltest.Seed(t, fix, kernel.Recurring, domain.Recurring{
			ID: "bill", Label: "Bill", AccountID: "chk", Amount: money.New(-billAmt, cur),
			Cadence: domain.CadenceYearly, NextDue: today.AddDate(0, 0, billDay),
		})
	}
	if asideAmt > 0 {
		kerneltest.Seed(t, fix, kernel.Goals, domain.Goal{
			ID: "g1", Name: "Fund", TargetAmount: money.New(asideAmt*2, cur),
			Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: money.New(asideAmt, cur)}},
		})
	}
	if keepAmt > 0 {
		fix.Store.Write(t, "appkv", bills.KeepKey, fmt.Sprintf(`{"Amount":%d,"Currency":%q}`, keepAmt, cur))
	}
	got, err := api.Purchase(t.Context(), planning.PurchaseTry{Price: ppFormatPrice(price, cur)})
	if err != nil {
		t.Fatalf("row %d: Purchase: %v", row, err)
	}
	if got.Ahead == nil {
		t.Fatalf("row %d: Ahead is nil (state=%s)", row, got.State)
	}
	if wantKind == "none" {
		if got.Ahead.Touches != nil {
			t.Fatalf("row %d: Touches=%+v, want nil", row, got.Ahead.Touches)
		}
		return
	}
	if got.Ahead.Touches == nil {
		t.Fatalf("row %d: Touches=nil, want kind=%s dayIdx=%d short=%d", row, wantKind, wantDayIdx, wantShort)
	}
	gotDayIdx := int(got.Ahead.Touches.Day.Sub(today).Hours() / 24)
	if string(got.Ahead.Touches.Kind) != wantKind || gotDayIdx != wantDayIdx ||
		got.Ahead.Touches.Short.Amount != wantShort || got.Ahead.Touches.Already != wantAlready {
		t.Fatalf("row %d: Touches=(%s, day=%d, short=%d, already=%v), want (%s, day=%d, short=%d, already=%v)",
			row, got.Ahead.Touches.Kind, gotDayIdx, got.Ahead.Touches.Short.Amount, got.Ahead.Touches.Already,
			wantKind, wantDayIdx, wantShort, wantAlready)
	}
}

func checkCashEverydayRow(t *testing.T, row int, f []string) {
	t.Helper()
	cur := ppCurrencies[ppInt(t, f[1])]
	span := ppInt(t, f[2])
	startCash := ppInt64(t, f[3])
	billAmt := ppInt64(t, f[4])
	monthEv := ppInt64(t, f[5])
	wantEndEv := ppInt64(t, f[6])

	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	fix, api := ppFixture(t, cur, today)
	// Opening balance adjusted so today's balance is startCash after 3 prior months of everyday spending!
	kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: cur, OpeningBalance: money.New(startCash+3*monthEv, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	})
	kerneltest.Seed(t, fix, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	// 3 whole prior months (Mar, Apr, May) each spending monthEv on everyday food
	kerneltest.Seed(t, fix, kernel.Transactions,
		domain.Transaction{ID: "m1", AccountID: "chk", Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-monthEv, cur), CategoryID: "food"},
		domain.Transaction{ID: "m2", AccountID: "chk", Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-monthEv, cur), CategoryID: "food"},
		domain.Transaction{ID: "m3", AccountID: "chk", Date: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-monthEv, cur), CategoryID: "food"},
	)
	kerneltest.Seed(t, fix, kernel.Recurring, domain.Recurring{
		ID: "bill", Label: "Annual tax", AccountID: "chk", Amount: money.New(-billAmt, cur),
		Cadence: domain.CadenceYearly, NextDue: today.AddDate(0, 0, 5),
	})
	got, err := api.Cash(t.Context(), span)
	if err != nil {
		t.Fatalf("row %d: Cash: %v", row, err)
	}
	if got.WithEveryday == nil {
		t.Fatalf("row %d: WithEveryday is nil", row)
	}
	// Day 0 must match raw day 0 (0 everyday spending taken off on day 0).
	if got.DaysWithEveryday[0].Amount != got.Days[0].Amount {
		t.Fatalf("row %d: day 0 withEveryday=%v != raw=%v", row, got.DaysWithEveryday[0].Amount, got.Days[0].Amount)
	}
	if got.WithEveryday.Amount != wantEndEv {
		t.Fatalf("row %d: WithEveryday=%d, want %d", row, got.WithEveryday.Amount, wantEndEv)
	}
}

func checkYearRow(t *testing.T, row int, f []string) {
	t.Helper()
	cur := ppCurrencies[ppInt(t, f[1])]
	startNet := ppInt64(t, f[2])
	inc := ppInt64(t, f[3])
	spend := ppInt64(t, f[4])
	less := ppInt64(t, f[5])
	wantUsualEnd := ppInt64(t, f[6])
	wantEff := ppInt64(t, f[7])
	wantTriedEnd := ppInt64(t, f[8])
	wantMore := ppInt64(t, f[9])

	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	fix, api := ppFixture(t, cur, today)
	// Opening balance chosen so net worth today (after 3 prior months of inc - spend) is startNet!
	opening := startNet - 3*(inc-spend)
	kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: cur, OpeningBalance: money.New(opening, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	})
	kerneltest.Seed(t, fix, kernel.Categories,
		domain.Category{ID: "inc", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "exp", Name: "Living", Kind: domain.KindExpense},
	)
	var txns []domain.Transaction
	for m := 3; m <= 5; m++ {
		d := time.Date(2026, time.Month(m), 10, 0, 0, 0, 0, time.UTC)
		txns = append(txns,
			domain.Transaction{ID: fmt.Sprintf("i%d", m), AccountID: "chk", Date: d, Amount: money.New(inc, cur), CategoryID: "inc"},
			domain.Transaction{ID: fmt.Sprintf("e%d", m), AccountID: "chk", Date: d, Amount: money.New(-spend, cur), CategoryID: "exp"},
		)
	}
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)

	got, err := api.Year(t.Context(), ppFormatPrice(less, cur))
	if err != nil {
		t.Fatalf("row %d: Year: %v", row, err)
	}
	if got.End.Amount.Amount != wantUsualEnd {
		t.Fatalf("row %d: End=%d, want %d", row, got.End.Amount.Amount, wantUsualEnd)
	}
	if got.Tried == nil {
		t.Fatalf("row %d: Tried is nil", row)
	}
	if got.Tried.Less.Amount != wantEff || got.Tried.End.Amount.Amount != wantTriedEnd || got.Tried.More.Amount != wantMore {
		t.Fatalf("row %d: Tried=(less=%d,end=%d,more=%d), want (%d,%d,%d)",
			row, got.Tried.Less.Amount, got.Tried.End.Amount.Amount, got.Tried.More.Amount, wantEff, wantTriedEnd, wantMore)
	}
}
