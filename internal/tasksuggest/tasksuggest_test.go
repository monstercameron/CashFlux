// SPDX-License-Identifier: MIT

package tasksuggest

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
)

var now = time.Date(2026, 7, 17, 0, 0, 0, 0, time.UTC)

func input(txns []domain.Transaction) budgeting.ViewInput {
	return budgeting.ViewInput{Period: budgeting.ViewPeriod{Anchor: now, Now: now}, Transactions: txns,
		Rates: currency.Rates{Base: "USD"}, Base: "USD"}
}

func usd(m int64) money.Money { return money.New(m, "USD") }

func TestScanStaleAccounts(t *testing.T) {
	stale := domain.Account{ID: "a1", Name: "Old Card", Class: domain.ClassAsset,
		Type: domain.TypeCreditCard, Currency: "USD", BalanceAsOf: now.AddDate(0, 0, -60)}
	fresh := domain.Account{ID: "a2", Name: "Fresh", Class: domain.ClassAsset,
		Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: now}
	got := Scan([]domain.Account{stale, fresh}, nil, freshness.DefaultWindows(), input(nil))
	if len(got) != 1 {
		t.Fatalf("suggestions = %d, want 1: %+v", len(got), got)
	}
	s := got[0]
	if s.Kind != KindStaleAccount || s.Key != "stale:a1" || s.Name != "Old Card" ||
		s.RelatedType != domain.RelatedAccount || s.RelatedID != "a1" {
		t.Errorf("stale suggestion = %+v", s)
	}
	if s.Resolve != nil {
		t.Error("stale suggestions have no engine-var resolve condition")
	}
}

func TestScanUnreviewedThreshold(t *testing.T) {
	mk := func(n int) []domain.Transaction {
		out := make([]domain.Transaction, n)
		for i := range out {
			out[i] = domain.Transaction{ID: string(rune('a' + i)), AccountID: "x", Amount: usd(-100)}
		}
		return out
	}
	// Below threshold: silent.
	if got := Scan(nil, nil, freshness.Windows{}, input(mk(UnreviewedThreshold-1))); len(got) != 0 {
		t.Errorf("below threshold: %+v", got)
	}
	// At threshold: one aggregate suggestion counting the Review-inbox
	// population (UX-10), linked to the inbox, with a self-resolve condition
	// on the matching engine var.
	got := Scan(nil, nil, freshness.Windows{}, input(mk(UnreviewedThreshold)))
	if len(got) != 1 || got[0].Kind != KindUnreviewed || got[0].Count != UnreviewedThreshold {
		t.Fatalf("at threshold: %+v", got)
	}
	if got[0].RelatedType != domain.RelatedReviewQueue || got[0].RelatedID != ReviewInboxRelatedID {
		t.Errorf("review suggestion link = %s/%s", got[0].RelatedType, got[0].RelatedID)
	}
	if got[0].Resolve == nil || got[0].Resolve.Condition != "txns_review_queue == 0" {
		t.Errorf("resolve = %+v", got[0].Resolve)
	}
	// Categorized-untagged and transfer rows are NOT in the inbox population;
	// a categorized row tagged #needs-review is.
	txns := mk(UnreviewedThreshold)
	txns[0].CategoryID = "cat1"
	txns[1].TransferAccountID = "y"
	if got := Scan(nil, nil, freshness.Windows{}, input(txns)); len(got) != 0 {
		t.Errorf("non-queue rows counted: %+v", got)
	}
	txns[0].Tags = []string{"needs-review"}
	txns[1].TransferAccountID = ""
	got = Scan(nil, nil, freshness.Windows{}, input(txns))
	if len(got) != 1 || got[0].Count != UnreviewedThreshold {
		t.Errorf("tagged row not counted: %+v", got)
	}
}

func TestScanOverspentBudgets(t *testing.T) {
	b := domain.Budget{ID: "b1", Name: "Dining Out", Period: domain.PeriodMonthly,
		Limit: usd(10000), CategoryID: "cat1"}
	spend := domain.Transaction{ID: "t1", AccountID: "x", CategoryID: "cat1",
		Amount: usd(-15000), Date: now}
	got := Scan(nil, []domain.Budget{b}, freshness.Windows{}, input([]domain.Transaction{spend}))
	// The spend row is also unreviewed but below the threshold, so only the
	// overspend suggestion appears.
	if len(got) != 1 {
		t.Fatalf("suggestions = %d, want 1: %+v", len(got), got)
	}
	s := got[0]
	if s.Kind != KindOverspentBudget || s.Key != "overspent:b1" || s.RelatedID != "b1" {
		t.Errorf("overspend suggestion = %+v", s)
	}
	if s.Resolve == nil || s.Resolve.Condition == "" {
		t.Fatalf("overspend must self-resolve, got %+v", s.Resolve)
	}
	// Under-limit budgets stay silent.
	b.Limit = usd(20000)
	if got := Scan(nil, []domain.Budget{b}, freshness.Windows{}, input([]domain.Transaction{spend})); len(got) != 0 {
		t.Errorf("under-limit budget suggested: %+v", got)
	}
}

func TestScanAgreesWithTheBudgetsPage(t *testing.T) {
	spend := domain.Transaction{ID: "t1", AccountID: "x", CategoryID: "food", Date: now.AddDate(0, 0, -2), Amount: usd(-5000)}
	budget := domain.Budget{ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(4000)}

	boosted := budget
	boosted.PeriodBoosts = map[string]int64{"2026-07-01": 2000}
	if got := Scan(nil, []domain.Budget{boosted}, freshness.Windows{}, input([]domain.Transaction{spend})); len(got) != 0 {
		t.Errorf("a budget topped up above its spending was called overspent: %+v", got)
	}
	saving := budget
	saving.Direction = domain.DirectionSave
	if got := Scan(nil, []domain.Budget{saving}, freshness.Windows{}, input([]domain.Transaction{spend})); len(got) != 0 {
		t.Errorf("a savings target was called overspent: %+v", got)
	}
	reduced := budget
	reduced.Limit = usd(6000)
	reduced.PeriodBoosts = map[string]int64{"2026-07-01": -2000}
	got := Scan(nil, []domain.Budget{reduced}, freshness.Windows{}, input([]domain.Transaction{spend}))
	if len(got) != 1 {
		t.Fatalf("a budget over after money was moved out of it: %+v", got)
	}
	if got[0].Resolve != nil {
		t.Error("its task would close at once, because the standing limit was not passed")
	}
}

// A car loan paid by transfer is in no category, but its money is gone, so the budget it belongs to is overspent.
func TestScanCountsBillsPaidByTransfer(t *testing.T) {
	accounts := []domain.Account{{ID: "bank", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", BalanceAsOf: now},
		{ID: "loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", BalanceAsOf: now}}
	in := input([]domain.Transaction{
		{ID: "gas", AccountID: "bank", CategoryID: "car", Date: now.AddDate(0, 0, -3), Amount: usd(-2000)},
		{ID: "out", AccountID: "bank", TransferAccountID: "loan", Desc: "Car loan", Date: now.AddDate(0, 0, -2), Amount: usd(-9000)},
		{ID: "in", AccountID: "loan", TransferAccountID: "bank", Desc: "Car loan", Date: now.AddDate(0, 0, -2), Amount: usd(9000)},
	})
	in.Accounts = accounts
	in.Recurring = []domain.Recurring{{ID: "loan", Label: "Car loan", Amount: usd(-9000), Cadence: domain.CadenceMonthly, NextDue: now.AddDate(0, 0, -2), AccountID: "bank", CategoryID: "car"}}
	for limit, want := range map[int64]int{10000: 1, 11000: 0} {
		budget := domain.Budget{ID: "car", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly, Limit: usd(limit)}
		got := Scan(accounts, []domain.Budget{budget}, freshness.Windows{}, in)
		if len(got) != want {
			t.Fatalf("with a limit of %d: %+v, want %d suggestions", limit, got, want)
		}
		if want == 1 && (got[0].Key != "overspent:car" || got[0].Resolve == nil) {
			t.Errorf("got %+v", got[0])
		}
	}
}
