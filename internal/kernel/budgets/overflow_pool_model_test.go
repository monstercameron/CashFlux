// SPDX-License-Identifier: MIT

package budgets_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func modeFromVector(code int64) domain.RolloverMode {
	switch code {
	case 1:
		return domain.RolloverCategory
	case 2:
		return domain.RolloverPool
	default:
		return domain.RolloverReset
	}
}

// TestOverflowPoolPartitionMatchesProvedModel verifies every Kind-0 row in
// formal/lean/vectors/budgets-overflow-pool.tsv end-to-end through budgets.API.Closing
// (stays, pooled, goes, added, and non-negative left across mixed modes, overlapping
// categories, unfunded top-ups, and isolated saving/tracking-only budgets).
func TestOverflowPoolPartitionMatchesProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-overflow-pool.tsv")
	checked := 0
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		v := make([]int64, len(fields))
		for j, s := range fields {
			var err error
			if v[j], err = strconv.ParseInt(s, 10, 64); err != nil {
				t.Fatalf("line %d field %d: %v", idx+1, j, err)
			}
		}
		if v[0] != 0 {
			continue
		}
		checked++
		checkOverflowPartitionVector(t, idx+1, v)
	}
	if checked < 60 {
		t.Fatalf("checked %d kind-0 partition vectors, want >= 60", checked)
	}
}

func checkOverflowPartitionVector(t *testing.T, row int, v []int64) {
	t.Helper()
	m1, lim1, top1, sav1, trk1 := modeFromVector(v[1]), v[2], v[3], v[4] == 1, v[5] == 1
	m2, lim2, top2 := modeFromVector(v[6]), v[7], v[8]
	m3, lim3, top3 := modeFromVector(v[9]), v[10], v[11]
	amt1, c1, p1, r1 := v[12], v[13] == 1, v[14] == 1, v[15] == 1
	amt2, c2, p2, r2 := v[16], v[17] == 1, v[18] == 1, v[19] == 1
	wantAll, wantStays, wantPooled, wantGoes, wantAdded := v[20], v[21], v[22], v[23], v[24]
	baseCur := budgetVectorCurrency(t, v[25])

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	f.Clock.Set(date(time.March, 15))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "p1", Name: "P1", Kind: domain.KindExpense},
		domain.Category{ID: "p2", Name: "P2", Kind: domain.KindExpense},
		domain.Category{ID: "none", Name: "None", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
	)

	feb := date(time.February, 1)
	febKey := feb.Format(time.DateOnly)
	catsFor := func(m domain.RolloverMode, isolated bool) []string {
		if isolated {
			return []string{"none"}
		}
		var ids []string
		if (m == domain.RolloverCategory && c1) || (m == domain.RolloverPool && p1) || (m == domain.RolloverReset && r1) {
			ids = append(ids, "p1")
		}
		if (m == domain.RolloverCategory && c2) || (m == domain.RolloverPool && p2) || (m == domain.RolloverReset && r2) {
			ids = append(ids, "p2")
		}
		if len(ids) == 0 {
			return []string{"none"}
		}
		return ids
	}
	makeBudget := func(id string, m domain.RolloverMode, lim, top int64, sav, trk bool) domain.Budget {
		cats := catsFor(m, sav || trk)
		base := max(lim-top, 1)
		boost := lim - base
		b := domain.Budget{
			ID: id, Name: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			CategoryID: cats[0], CategoryIDs: cats, Period: domain.PeriodMonthly,
			Limit: money.New(base, baseCur), EffectiveFrom: feb,
			RolloverMode: m, Rollover: m == domain.RolloverCategory, RolloverStart: feb,
			TrackingOnly: trk,
		}
		if sav {
			b.Direction = domain.DirectionSave
		}
		if boost != 0 {
			b.PeriodBoosts = map[string]int64{febKey: boost}
		}
		if top > 0 {
			b.PeriodTopups = map[string]int64{febKey: top}
		}
		return b
	}

	b1 := makeBudget("b1", m1, lim1, top1, sav1, trk1)
	b2 := makeBudget("b2", m2, lim2, top2, false, false)
	b3 := makeBudget("b3", m3, lim3, top3, false, false)
	kerneltest.Seed(t, f, kernel.Budgets, b1, b2, b3)

	// Guard against cases where no spending budget tracks a mode that a purchase flag sets:
	// the Lean model counts a purchase if a mode flag is true, so only seed a purchase when at
	// least one spending budget actually covers its category (otherwise it's unbudgeted spend).
	hasSpendingMode := func(m domain.RolloverMode) bool {
		return (!sav1 && !trk1 && m1 == m) || m2 == m || m3 == m
	}
	purchaseTracked := func(inC, inP, inR bool) bool {
		return (inC && hasSpendingMode(domain.RolloverCategory)) ||
			(inP && hasSpendingMode(domain.RolloverPool)) ||
			(inR && hasSpendingMode(domain.RolloverReset))
	}
	// If the Lean vector set a mode flag whose mode has no spending budget in this row, add a $0
	// sentinel budget in that mode so the category coverage matches Lean's EndedPurchase flags exactly.
	for _, spec := range []struct {
		id   string
		mode domain.RolloverMode
		need bool
	}{
		{"s-cat", domain.RolloverCategory, (c1 || c2) && !hasSpendingMode(domain.RolloverCategory)},
		{"s-pool", domain.RolloverPool, (p1 || p2) && !hasSpendingMode(domain.RolloverPool)},
		{"s-reset", domain.RolloverReset, (r1 || r2) && !hasSpendingMode(domain.RolloverReset)},
	} {
		if spec.need {
			kerneltest.Seed(t, f, kernel.Budgets, makeBudget(spec.id, spec.mode, 0, 0, false, false))
		}
	}
	_ = purchaseTracked

	var txns []domain.Transaction
	if amt1 > 0 && (c1 || p1 || r1) {
		txns = append(txns, domain.Transaction{
			ID: "t1", Date: date(time.February, 10), CategoryID: "p1", AccountID: "checking",
			Amount: money.New(-amt1, baseCur),
		})
	}
	if amt2 > 0 && (c2 || p2 || r2) {
		txns = append(txns, domain.Transaction{
			ID: "t2", Date: date(time.February, 12), CategoryID: "p2", AccountID: "checking",
			Amount: money.New(-amt2, baseCur),
		})
	}
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	got, err := api.Closing(t.Context(), date(time.February, 15), "")
	if err != nil {
		t.Fatalf("row %d: Closing err: %v", row, err)
	}
	wantLeft := max(wantAll, 0)
	if got.Left.Amount.Amount != wantLeft ||
		got.Stays.Amount.Amount != wantStays ||
		got.Pooled.Amount.Amount != wantPooled ||
		got.Goes.Amount.Amount != wantGoes ||
		got.Added.Amount.Amount != wantAdded {
		t.Fatalf("row %d (%s): got Left=%d Stays=%d Pooled=%d Goes=%d Added=%d, want %d/%d/%d/%d/%d",
			row, baseCur,
			got.Left.Amount.Amount, got.Stays.Amount.Amount, got.Pooled.Amount.Amount, got.Goes.Amount.Amount, got.Added.Amount.Amount,
			wantLeft, wantStays, wantPooled, wantGoes, wantAdded)
	}
}
