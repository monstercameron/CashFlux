// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedModelRates(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	change(t, f, func(s *settings.Settings) {
		s.BaseCurrency = "USD"
		s.FXRates = currency.Quotes(map[string]float64{
			"EUR": 1.13,
			"JPY": 0.0067,
			"KWD": 3.25,
			"VND": 0.00004,
		})
	})
}

func modelCurrency(t *testing.T, id int64) string {
	t.Helper()
	switch id {
	case 0:
		return "USD"
	case 1:
		return "EUR"
	case 2:
		return "JPY"
	case 3:
		return "KWD"
	case 4:
		return "VND"
	case 5:
		return "PLN"
	default:
		t.Fatalf("unknown currency id %d", id)
		return ""
	}
}

func modelPeriod(t *testing.T, code int64) domain.Period {
	t.Helper()
	switch code {
	case 0:
		return domain.PeriodMonthly
	case 1:
		return domain.PeriodWeekly
	case 2:
		return domain.PeriodBiweekly
	case 3:
		return domain.PeriodSemimonthly
	case 4:
		return domain.PeriodQuarterly
	case 5:
		return domain.PeriodYearly
	default:
		t.Fatalf("unknown period code %d", code)
		return ""
	}
}

func parseVectorInts(t *testing.T, row int, line string) []int64 {
	t.Helper()
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	out := make([]int64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			t.Fatalf("row %d field %d (%q): %v", row, i, f, err)
		}
		out[i] = n
	}
	return out
}

// TestCoverOfferMatchesTheProvedModel compares budgets.API.CoverOffer, budgets.API.Cover,
// and Undo against formal/lean/CashFlux/BudgetMoves.lean via budget-moves-cover.tsv (kinds 0
// and 1), verifying conservation, source caps, multi-currency totals/missing rates, FromNext
// undo restoration, and zero-based exact remainder planning.
func TestCoverOfferMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-cover.tsv")
	checkedSingle, checkedMulti := 0, 0
	for idx, line := range lines {
		v := parseVectorInts(t, idx+1, line)
		switch v[0] {
		case 0:
			checkedSingle++
			checkCoverSingleVector(t, idx+1, v)
		case 1:
			checkedMulti++
			checkCoverMultiVector(t, idx+1, v)
		}
	}
	if checkedSingle < 80 || checkedMulti < 40 {
		t.Fatalf("checked single=%d multi=%d, want >= 80 and >= 40", checkedSingle, checkedMulti)
	}
	checkFromNextAndZeroBasedRest(t)
}

func checkCoverSingleVector(t *testing.T, row int, v []int64) {
	t.Helper()
	cur, few := modelCurrency(t, v[1]), v[2] == 1
	n0, n1 := v[3], v[4]
	f0, e0, f1, e1 := v[5], v[6] == 1, v[7], v[8] == 1
	wantG0, wantG1 := v[9], v[10]
	wantM00, wantM01, wantM10, wantM11 := v[11], v[12], v[13], v[14]
	wantTot, wantShort := v[15], v[16]

	f, api := seedCoverHousehold(t, cur, n0, n1, f0, f1)
	ask := budgets.CoverAsk{To: map[string]money.Money{"d0": money.New(n0, cur)}}
	if n1 > 0 {
		ask.To["d1"] = money.New(n1, cur)
	}
	if !few {
		fromIDs := []string{}
		if e0 {
			fromIDs = append(fromIDs, "s0")
		}
		if e1 {
			fromIDs = append(fromIDs, "s1")
		}
		ask.FromIDs = fromIDs
	} else if !e0 || !e1 {
		seedSourceNearLimit(t, f, cur, e0, e1, f0, f1)
	}
	got := offer(t, api, ask)
	if got.Total.Amount.Amount != wantTot || got.Short.Amount.Amount != wantShort {
		t.Fatalf("row %d (%s): total=%v short=%v, want %d, %d", row, cur, got.Total, got.Short, wantTot, wantShort)
	}
	verifyOfferMovesAndUndo(t, row, f, api, got, cur, wantG0, wantG1, wantM00, wantM01, wantM10, wantM11)
}

func seedCoverHousehold(t *testing.T, cur string, n0, n1, f0, f1 int64) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	seedModelRates(t, f)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "d0", Name: "D0", Kind: domain.KindExpense},
		domain.Category{ID: "d1", Name: "D1", Kind: domain.KindExpense},
		domain.Category{ID: "s0", Name: "S0", Kind: domain.KindExpense},
		domain.Category{ID: "s1", Name: "S1", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "acct", Name: "Acct", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: cur, OwnerID: budgets.Shared})
	bs := []domain.Budget{
		{ID: "d0", Name: "D0", CategoryID: "d0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, cur)},
		{ID: "s0", Name: "S0", CategoryID: "s0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(f0+1, cur)},
		{ID: "s1", Name: "S1", CategoryID: "s1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(f1+1, cur)},
	}
	if n1 > 0 {
		bs = append(bs, domain.Budget{ID: "d1", Name: "D1", CategoryID: "d1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, cur)})
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)
	return f, budgets.New(f.Kernel)
}

func seedSourceNearLimit(t *testing.T, f *kerneltest.Fixture, cur string, e0, e1 bool, f0, f1 int64) {
	t.Helper()
	for _, spec := range []struct {
		id  string
		ok  bool
		fre int64
	}{{"s0", e0, f0}, {"s1", e1, f1}} {
		if spec.ok {
			continue
		}
		extra := spec.fre*2 + 100
		b := stored(t, f, spec.id)
		b.Limit = money.New(spec.fre+extra, cur)
		kerneltest.Seed(t, f, kernel.Budgets, b)
		for day := range 2 { // one payment would be no pace
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
				ID: fmt.Sprint("tx-", spec.id, day), AccountID: "acct", CategoryID: spec.id,
				Date: date(time.March, 2+day), Amount: money.New(-extra/2, cur),
			})
		}
	}
}

func verifyOfferMovesAndUndo(t *testing.T, row int, f *kerneltest.Fixture, api budgets.API, got budgets.CoverOffer, cur string, wantG0, wantG1, wantM00, wantM01, wantM10, wantM11 int64) {
	t.Helper()
	gives := map[string]int64{}
	for _, s := range got.Sources {
		gives[s.ID] = s.Gives.Amount
	}
	if gives["s0"] != wantG0 || gives["s1"] != wantG1 {
		t.Fatalf("row %d: gives=(s0:%d, s1:%d), want (%d, %d)", row, gives["s0"], gives["s1"], wantG0, wantG1)
	}
	moves := map[string]map[string]int64{}
	for _, m := range got.Moves {
		moves[m.ToID] = map[string]int64{}
		for src, amt := range m.From {
			moves[m.ToID][src] = amt.Amount
		}
	}
	if moves["d0"]["s0"] != wantM00 || moves["d0"]["s1"] != wantM01 || moves["d1"]["s0"] != wantM10 || moves["d1"]["s1"] != wantM11 {
		t.Fatalf("row %d: moves=%v, want d0:(%d,%d) d1:(%d,%d)", row, moves, wantM00, wantM01, wantM10, wantM11)
	}
	if len(got.Moves) == 0 {
		return
	}
	before := page(t, api, monthView(time.March, ""))
	rec, err := api.Cover(t.Context(), budgets.Cover{Moves: got.Moves})
	if err != nil {
		t.Fatalf("row %d (%s): Cover(offer.Moves) failed: %v", row, cur, err)
	}
	after := page(t, api, monthView(time.March, ""))
	if line(t, after, "s0").Limit.Amount != line(t, before, "s0").Limit.Amount-wantG0 ||
		line(t, after, "s1").Limit.Amount != line(t, before, "s1").Limit.Amount-wantG1 ||
		line(t, after, "d0").Limit.Amount != line(t, before, "d0").Limit.Amount+wantM00+wantM01 {
		t.Fatalf("row %d: post-cover limits mismatch", row)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("row %d: Undo Cover failed: %v", row, err)
	}
	undone := page(t, api, monthView(time.March, ""))
	for _, id := range []string{"d0", "s0", "s1"} {
		if line(t, undone, id).Limit != line(t, before, id).Limit {
			t.Fatalf("row %d: Undo did not restore %s: got %v, want %v", row, id, line(t, undone, id).Limit, line(t, before, id).Limit)
		}
	}
}

func checkCoverMultiVector(t *testing.T, row int, v []int64) {
	t.Helper()
	c0, n0, f0 := modelCurrency(t, v[1]), v[2], v[3]
	c1, n1, f1 := modelCurrency(t, v[4]), v[5], v[6]
	wantTot, wantTotMiss, wantSh, wantShMiss := v[8], v[9] == 1, v[10], v[11] == 1

	f := kerneltest.New(t)
	seedModelRates(t, f)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "d0", Name: "D0", Kind: domain.KindExpense},
		domain.Category{ID: "d1", Name: "D1", Kind: domain.KindExpense},
		domain.Category{ID: "s0", Name: "S0", Kind: domain.KindExpense},
		domain.Category{ID: "s1", Name: "S1", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "d0", Name: "D0", CategoryID: "d0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, c0)},
		domain.Budget{ID: "d1", Name: "D1", CategoryID: "d1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, c1)},
		domain.Budget{ID: "s0", Name: "S0", CategoryID: "s0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(f0+1, c0)},
		domain.Budget{ID: "s1", Name: "S1", CategoryID: "s1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(f1+1, c1)},
	)
	api := budgets.New(f.Kernel)
	if c0 == "PLN" || c1 == "PLN" {
		_, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
			To: map[string]money.Money{"d0": money.New(n0, c0), "d1": money.New(n1, c1)},
		})
		if err == nil {
			t.Fatalf("row %d (%s+%s): expected ProblemUnavailable for unrated currency, got nil", row, c0, c1)
		}
		return
	}
	if c0 == c1 {
		got := offer(t, api, budgets.CoverAsk{
			To: map[string]money.Money{"d0": money.New(n0, c0), "d1": money.New(n1, c1)},
		})
		if got.Total.Amount.Currency != c0 || !got.Total.Complete() || !got.Short.Complete() {
			t.Fatalf("row %d (%s+%s): expected same-currency complete totals, got total=%+v short=%+v", row, c0, c1, got.Total, got.Short)
		}
		if got.Total.Amount.Amount+got.Short.Amount.Amount != n0+n1 {
			t.Fatalf("row %d (%s+%s): total+short != need: %d+%d != %d", row, c0, c1, got.Total.Amount.Amount, got.Short.Amount.Amount, n0+n1)
		}
		return
	}
	got := offer(t, api, budgets.CoverAsk{
		To: map[string]money.Money{"d0": money.New(n0, c0), "d1": money.New(n1, c1)},
	})
	if (!got.Total.Complete()) != wantTotMiss || (!got.Short.Complete()) != wantShMiss {
		t.Fatalf("row %d (%s+%s): miss total=%v short=%v, want (%t, %t)", row, c0, c1, got.Total.Missing, got.Short.Missing, wantTotMiss, wantShMiss)
	}
	if !wantTotMiss && got.Total.Amount.Amount != wantTot {
		t.Fatalf("row %d (%s+%s): Total=%v, want %d", row, c0, c1, got.Total, wantTot)
	}
	if !wantShMiss && got.Short.Amount.Amount != wantSh {
		t.Fatalf("row %d (%s+%s): Short=%v, want %d", row, c0, c1, got.Short, wantSh)
	}
}

func checkFromNextAndZeroBasedRest(t *testing.T) {
	t.Helper()
	f, api := small(t, limit("food", 10000))
	kerneltest.Seed(t, f, kernel.Transactions, spend("tx1", "food", date(3, 5), 14000))
	got := offer(t, api, budgets.CoverAsk{FromNext: true})
	if len(got.Moves) != 1 || got.Moves[0].FromNext != usd(4000) {
		t.Fatalf("FromNext offer = %+v, want 4000", got)
	}
	rec, err := api.Cover(t.Context(), budgets.Cover{Moves: got.Moves})
	if err != nil {
		t.Fatalf("Cover FromNext: %v", err)
	}
	if line(t, page(t, api, monthView(time.March, "")), "food").Limit != usd(14000) ||
		line(t, page(t, api, monthView(time.April, "")), "food").Limit != usd(6000) {
		t.Fatalf("FromNext cover did not conserve across March/April")
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("Undo FromNext: %v", err)
	}
	if line(t, page(t, api, monthView(time.March, "")), "food").Limit != usd(10000) ||
		line(t, page(t, api, monthView(time.April, "")), "food").Limit != usd(10000) {
		t.Fatalf("Undo FromNext did not restore March/April")
	}

	// Zero-based: planning exact Unassigned remainder yields Unassigned == 0.
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":250000}`)
	p0 := page(t, api, monthView(time.March, ""))
	if p0.Unassigned == nil || p0.Unassigned.Amount != 240000 {
		t.Fatalf("Unassigned before planning rest = %v, want 240000", p0.Unassigned)
	}
	if _, err := api.Add(t.Context(), budgets.Draft{
		ID: "rest", Name: "Rest", OwnerID: budgets.Shared, NewCategory: "Rest",
		Period: budgets.Monthly, Amount: *p0.Unassigned,
	}); err != nil {
		t.Fatalf("Add exact rest: %v", err)
	}
	p1 := page(t, api, monthView(time.March, ""))
	if p1.Unassigned == nil || !p1.Unassigned.IsZero() {
		t.Fatalf("Unassigned after planning exact rest = %v, want 0", p1.Unassigned)
	}
}
