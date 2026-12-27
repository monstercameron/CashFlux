// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

var hmCurrencies = []string{"USD", "JPY", "KWD"}

func hmInt(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

func hmInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func hmInt64s(t *testing.T, s string) []int64 {
	t.Helper()
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = hmInt64(t, p)
	}
	return out
}

func hmFixture(t *testing.T, base string, today time.Time) (*kerneltest.Fixture, dashboard.API) {
	t.Helper()
	fix := kerneltest.New(t)
	fix.Clock.Set(today.Add(12 * time.Hour))
	if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base})
	}}); err != nil {
		t.Fatal(err)
	}
	return fix, dashboard.New(fix.Kernel)
}

// TestHomeMetricsMatchTheProvedModel compares dashboard.API.Page (TileMonth, TileBreakdown, and
// Spendable.After) against formal/lean/CashFlux/HomeMetrics.lean via
// formal/lean/vectors/home-metrics.tsv.
func TestHomeMetricsMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "home-metrics.tsv")
	if len(rows) < 90 {
		t.Fatalf("home-metrics.tsv has only %d lines", len(rows))
	}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			checkHomeMonthRow(t, i+1, f)
		case "1":
			checkHomeBreakdownRow(t, i+1, f)
		case "2":
			checkHomeComingAfterRow(t, i+1, f)
		default:
			t.Fatalf("row %d: unknown kind %q", i+1, f[0])
		}
	}
}

func checkHomeMonthRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 20 {
		t.Fatalf("row %d: got %d cols, want 20", row, len(f))
	}
	base := hmCurrencies[hmInt(t, f[1])]
	today := time.Date(hmInt(t, f[2]), time.Month(hmInt(t, f[3])), hmInt(t, f[4]), 0, 0, 0, 0, time.UTC)
	began := f[5] == "1"
	prevMiss, nowMiss := f[6] == "1", f[7] == "1"
	p1, p2, n1, n2 := hmInt64(t, f[8]), hmInt64(t, f[9]), hmInt64(t, f[10]), hmInt64(t, f[11])
	prevEnd := time.Date(hmInt(t, f[12]), time.Month(hmInt(t, f[13])), hmInt(t, f[14]), 0, 0, 0, 0, time.UTC)
	wantComp := dashboard.Comparison(f[15])
	wantDiff := hmInt64(t, f[16])
	wantMoverID := hmInt(t, f[17])
	wantMoverUp := f[18] == "1"
	wantMoverDiff := hmInt64(t, f[19])

	fix, api := hmFixture(t, base, today)
	acct := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: base, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	unratedAcct := domain.Account{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	kerneltest.Seed(t, fix, kernel.Accounts, acct, unratedAcct)
	kerneltest.Seed(t, fix, kernel.Categories,
		domain.Category{ID: "cat1", Name: "Cat1", Kind: domain.KindExpense},
		domain.Category{ID: "cat2", Name: "Cat2", Kind: domain.KindExpense},
	)
	prevStart := time.Date(prevEnd.Year(), prevEnd.Month(), 1, 0, 0, 0, 0, time.UTC)
	var txns []domain.Transaction
	if began {
		// Marker before prevStart ensures began <= prevStart without affecting either month.
		txns = append(txns, domain.Transaction{ID: "early", AccountID: "chk", Date: prevStart.AddDate(0, 0, -5), Amount: money.New(-1, base), CategoryID: "cat1"})
	}
	txDay := prevEnd
	if !began && prevEnd.Equal(prevStart) {
		// Ensure first transaction is strictly after prevStart when !began on day 1.
		txDay = prevStart.AddDate(0, 0, 1)
	}
	if p1 != 0 {
		txns = append(txns, domain.Transaction{ID: "p1", AccountID: "chk", Date: txDay, Amount: money.New(-p1, base), CategoryID: "cat1"})
	}
	if p2 != 0 {
		txns = append(txns, domain.Transaction{ID: "p2", AccountID: "chk", Date: txDay, Amount: money.New(-p2, base), CategoryID: "cat2"})
	}
	// Distractor in prior month strictly after prevEnd (must NOT count in same-day comparison).
	if nextDay := prevEnd.AddDate(0, 0, 1); nextDay.Month() == prevEnd.Month() && began {
		txns = append(txns, domain.Transaction{ID: "p-after", AccountID: "chk", Date: nextDay, Amount: money.New(-77777, base), CategoryID: "cat1"})
	}
	if prevMiss {
		txns = append(txns, domain.Transaction{ID: "p-miss", AccountID: "eur", Date: prevEnd, Amount: money.New(-500, "EUR"), CategoryID: "cat1"})
	}
	curStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if n1 != 0 {
		// Place n1 on day 1 of the current month so unclamped prevEnd leaking into this month is caught!
		txns = append(txns, domain.Transaction{ID: "n1", AccountID: "chk", Date: curStart, Amount: money.New(-n1, base), CategoryID: "cat1"})
	}
	if n2 != 0 {
		txns = append(txns, domain.Transaction{ID: "n2", AccountID: "chk", Date: today, Amount: money.New(-n2, base), CategoryID: "cat2"})
	}
	// Future-dated distractor after today (must NOT count).
	txns = append(txns, domain.Transaction{ID: "n-future", AccountID: "chk", Date: today.AddDate(0, 0, 1), Amount: money.New(-99999, base), CategoryID: "cat2"})
	if nowMiss {
		txns = append(txns, domain.Transaction{ID: "n-miss", AccountID: "eur", Date: today, Amount: money.New(-500, "EUR"), CategoryID: "cat1"})
	}
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)

	page, err := api.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil}})
	if err != nil {
		t.Fatalf("row %d: Page: %v", row, err)
	}
	m := page.Tiles.Month
	if m == nil {
		t.Fatalf("row %d: Month tile is nil", row)
	}
	if !m.Before.Equal(prevStart) {
		t.Fatalf("row %d: Before=%s, want %s", row, m.Before, prevStart)
	}
	if m.Compared != wantComp || m.Difference.Amount != wantDiff {
		t.Fatalf("row %d: compared=(%q,%d), want (%q,%d)", row, m.Compared, m.Difference.Amount, wantComp, wantDiff)
	}
	wantID := ""
	if wantMoverID == 1 {
		wantID = "cat1"
	} else if wantMoverID == 2 {
		wantID = "cat2"
	}
	if m.MoverID != wantID || m.MoverChange.Amount != wantMoverDiff || (wantMoverID != 0 && m.MoverUp != wantMoverUp) {
		t.Fatalf("row %d: mover=(%q, up=%v, diff=%d), want (%q, up=%v, diff=%d)",
			row, m.MoverID, m.MoverUp, m.MoverChange.Amount, wantID, wantMoverUp, wantMoverDiff)
	}
}

func checkHomeBreakdownRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 7 {
		t.Fatalf("row %d: got %d cols, want 7", row, len(f))
	}
	base := hmCurrencies[hmInt(t, f[1])]
	largest := hmInt(t, f[2])
	amts := hmInt64s(t, f[3])
	wantTotal := hmInt64(t, f[4])
	wantSlices := hmInt64s(t, f[5])
	wantPcts := hmInt64s(t, f[6])

	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	fix, api := hmFixture(t, base, today)
	kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: base, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	})
	var cats []domain.Category
	var txns []domain.Transaction
	for i, amt := range amts {
		cid := fmt.Sprintf("c%02d", i)
		cats = append(cats, domain.Category{ID: cid, Name: cid, Kind: domain.KindExpense})
		tx := domain.Transaction{ID: fmt.Sprintf("t%02d", i), AccountID: "chk", Date: today, Amount: money.New(-amt, base), CategoryID: cid}
		if amt < 0 {
			// Negative category spending via MoneyBack credit.
			tx.MoneyBack = true
		}
		txns = append(txns, tx)
	}
	kerneltest.Seed(t, fix, kernel.Categories, cats...)
	kerneltest.Seed(t, fix, kernel.Transactions, txns...)

	page, err := api.Page(t.Context(), dashboard.View{
		Tiles: map[string]widgetcfg.Config{dashboard.TileBreakdown: {"topN": strconv.Itoa(largest)}},
	})
	if err != nil {
		t.Fatalf("row %d: Page: %v", row, err)
	}
	bd := page.Tiles.Breakdown
	if bd == nil {
		t.Fatalf("row %d: Breakdown is nil", row)
	}
	if bd.Total.Amount.Amount != wantTotal {
		t.Fatalf("row %d: total=%d, want %d", row, bd.Total.Amount.Amount, wantTotal)
	}
	if len(bd.Slices) != len(wantSlices) {
		t.Fatalf("row %d: len(Slices)=%d, want %d", row, len(bd.Slices), len(wantSlices))
	}
	for i, s := range bd.Slices {
		if s.Amount.Amount != wantSlices[i] || int64(s.Percent) != wantPcts[i] {
			t.Fatalf("row %d slice %d: got (%d, %d%%), want (%d, %d%%)", row, i, s.Amount.Amount, s.Percent, wantSlices[i], wantPcts[i])
		}
	}
}

func checkHomeComingAfterRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 9 {
		t.Fatalf("row %d: got %d cols, want 9", row, len(f))
	}
	base := hmCurrencies[hmInt(t, f[1])]
	cashAmt := hmInt64(t, f[2])
	thisBill := hmInt64(t, f[3])
	thisMiss := f[4] == "1"
	nextBill := hmInt64(t, f[5])
	nextMiss := f[6] == "1"
	incBefore := f[7] == "1"
	wantWarn := f[8] == "1"

	today := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	dec29 := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	dec30 := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	fix, api := hmFixture(t, base, today)
	kerneltest.Seed(t, fix, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: base, OpeningBalance: money.New(cashAmt, base), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
	})
	var recs []domain.Recurring
	if thisBill > 0 {
		recs = append(recs, domain.Recurring{ID: "this-bill", Label: "This bill", Amount: money.New(-thisBill, base), Cadence: domain.CadenceMonthly, NextDue: dec29})
	}
	if thisMiss {
		recs = append(recs, domain.Recurring{ID: "this-miss", Label: "Unrated bill", Amount: money.New(-5000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: dec29})
	}
	if nextBill > 0 || nextMiss {
		cur, amt := base, nextBill
		if nextMiss {
			cur, amt = "EUR", 5000
		}
		recs = append(recs, domain.Recurring{ID: "next-bill", Label: "Next bill", Amount: money.New(-amt, cur), Cadence: domain.CadenceMonthly, NextDue: jan1})
	}
	if incBefore {
		recs = append(recs, domain.Recurring{ID: "pay", Label: "Paycheck", Amount: money.New(50000, base), Cadence: domain.CadenceMonthly, NextDue: dec30})
	}
	if len(recs) > 0 {
		kerneltest.Seed(t, fix, kernel.Recurring, recs...)
	}
	page, err := api.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatalf("row %d: Page: %v", row, err)
	}
	gotWarn := page.Spendable.After != nil
	if gotWarn != wantWarn {
		t.Fatalf("row %d: After!=nil is %v, want %v (Left=%+v, After=%+v)", row, gotWarn, wantWarn, page.Spendable.Left, page.Spendable.After)
	}
}
