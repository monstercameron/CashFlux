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
// (including Uncovered deficit rows) and every Kind-2 row end-to-end through
// budgets.API.CoverOffer (asserting every individual donor's weighted share).
func TestOverflowPoolPartitionMatchesProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-overflow-pool.tsv")
	checkedPart, checkedCover := 0, 0
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		v := make([]int64, len(fields))
		for j, s := range fields {
			var err error
			if v[j], err = strconv.ParseInt(s, 10, 64); err != nil {
				t.Fatalf("line %d field %d: %v", idx+1, j, err)
			}
		}
		switch v[0] {
		case 0:
			checkedPart++
			checkOverflowPartitionVector(t, idx+1, v)
		case 2:
			checkedCover++
			checkOverflowCoverOfferVector(t, idx+1, v)
		}
	}
	if checkedPart < 60 || checkedCover < 30 {
		t.Fatalf("checked part=%d cover=%d, want >= 60 and >= 30", checkedPart, checkedCover)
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
	wantUncovered, wantPublicLeft := v[25], v[26]
	baseCur := budgetVectorCurrency(t, v[27])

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
	if got.NetLeft.Amount.Amount != wantAll ||
		got.Left.Amount.Amount != wantPublicLeft ||
		got.Stays.Amount.Amount != wantStays ||
		got.Pooled.Amount.Amount != wantPooled ||
		got.Goes.Amount.Amount != wantGoes ||
		got.Added.Amount.Amount != wantAdded ||
		got.Uncovered.Amount.Amount != wantUncovered {
		t.Fatalf("row %d (%s): got NetLeft=%d Left=%d Stays=%d Pooled=%d Goes=%d Added=%d Uncovered=%d, want %d/%d/%d/%d/%d/%d/%d",
			row, baseCur,
			got.NetLeft.Amount.Amount, got.Left.Amount.Amount, got.Stays.Amount.Amount, got.Pooled.Amount.Amount, got.Goes.Amount.Amount, got.Added.Amount.Amount, got.Uncovered.Amount.Amount,
			wantAll, wantPublicLeft, wantStays, wantPooled, wantGoes, wantAdded, wantUncovered)
	}
	signedSum := got.Stays.Amount.Amount + got.Pooled.Amount.Amount + got.Goes.Amount.Amount + got.Added.Amount.Amount - got.Uncovered.Amount.Amount
	if signedSum != got.NetLeft.Amount.Amount || max(got.NetLeft.Amount.Amount, 0) != got.Left.Amount.Amount {
		t.Fatalf("row %d: unconditional conservation broken: sum=%d netLeft=%d publicLeft=%d", row, signedSum, got.NetLeft.Amount.Amount, got.Left.Amount.Amount)
	}
}

func checkOverflowCoverOfferVector(t *testing.T, row int, v []int64) {
	t.Helper()
	need, poolAvail := v[1], v[2]
	d0, d1, d2 := v[3], v[4], v[5]
	wantPoolDraw, wantG0, wantG1, wantG2, wantDonorSum, wantShort := v[6], v[7], v[8], v[9], v[10], v[11]
	baseCur := budgetVectorCurrency(t, v[12])

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	f.Clock.Set(date(time.March, 15))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "poolcat", Name: "PoolCat", Kind: domain.KindExpense},
		domain.Category{ID: "target", Name: "Target", Kind: domain.KindExpense},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
	)
	feb := date(time.February, 1)
	mar := date(time.March, 1)
	var allBudgets []domain.Budget
	if poolAvail > 0 {
		// Contributor lived in February and ended March 1 so it contributes poolAvail without acting as a March donor.
		allBudgets = append(allBudgets, domain.Budget{
			ID: "pool-contrib", Name: "PoolContrib", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			CategoryID: "poolcat", Period: domain.PeriodMonthly, Limit: money.New(poolAvail, baseCur),
			EffectiveFrom: feb, EndedOn: mar, RolloverMode: domain.RolloverPool, RolloverStart: feb,
		})
	}
	allBudgets = append(allBudgets, domain.Budget{
		ID: "target", Name: "Target", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		CategoryID: "target", Period: domain.PeriodMonthly, Limit: money.New(1, baseCur),
		EffectiveFrom: mar, RolloverMode: domain.RolloverReset,
	})
	donorSpecs := []struct {
		id, cat string
		capAmt  int64
	}{
		{"d0", "c0", d0},
		{"d1", "c1", d1},
		{"d2", "c2", d2},
	}
	var fromIDs []string
	for _, ds := range donorSpecs {
		if ds.capAmt <= 0 {
			continue
		}
		// CoverSourceFunds keeps 1 minor unit so the budget remains active, so Limit = capAmt + 1 yields Free = capAmt.
		allBudgets = append(allBudgets, domain.Budget{
			ID: ds.id, Name: ds.id, OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			CategoryID: ds.cat, Period: domain.PeriodMonthly, Limit: money.New(ds.capAmt+1, baseCur),
			EffectiveFrom: mar, RolloverMode: domain.RolloverReset,
		})
		fromIDs = append(fromIDs, ds.id)
	}
	kerneltest.Seed(t, f, kernel.Budgets, allBudgets...)

	offer, err := api.CoverOffer(t.Context(), budgets.CoverAsk{
		Day:     date(time.March, 15),
		UsePool: true,
		FromIDs: fromIDs,
		To:      map[string]money.Money{"target": money.New(need, baseCur)},
	})
	if err != nil {
		t.Fatalf("row %d: CoverOffer err: %v", row, err)
	}
	var gotPool, g0, g1, g2 int64
	for _, mv := range offer.Moves {
		if mv.ToID != "target" {
			continue
		}
		gotPool += mv.FromPool.Amount
		g0 += mv.From["d0"].Amount
		g1 += mv.From["d1"].Amount
		g2 += mv.From["d2"].Amount
	}
	gotDonorSum := g0 + g1 + g2
	if gotPool != wantPoolDraw || g0 != wantG0 || g1 != wantG1 || g2 != wantG2 || gotDonorSum != wantDonorSum || offer.Short.Amount.Amount != wantShort {
		t.Fatalf("row %d (%s): CoverOffer got pool=%d shares=(%d,%d,%d) sum=%d short=%d, want pool=%d shares=(%d,%d,%d) sum=%d short=%d",
			row, baseCur, gotPool, g0, g1, g2, gotDonorSum, offer.Short.Amount.Amount,
			wantPoolDraw, wantG0, wantG1, wantG2, wantDonorSum, wantShort)
	}
}
