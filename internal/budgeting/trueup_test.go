// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// monthly builds one expense txn on the 10th of the month `offset` months before base.
func monthlyTxn(id, cat string, base time.Time, offset int, minor int64) domain.Transaction {
	d := time.Date(base.Year(), base.Month(), 10, 0, 0, 0, 0, time.UTC).AddDate(0, -offset, 0)
	return domain.Transaction{ID: id, CategoryID: cat, Date: d, Amount: money.New(-minor, "USD")}
}

func TestSuggestTrueUpsTrailing(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", Name: "Groceries", CategoryID: "groceries",
		Period: domain.PeriodMonthly, Limit: money.New(40000, "USD")}

	// 6 completed months at ~$480 against a $400 limit.
	var txns []domain.Transaction
	for k := 1; k <= 6; k++ {
		txns = append(txns, monthlyTxn(string(rune('a'+k)), "groceries", now, k, 48000))
	}

	ups, err := SuggestTrueUps([]domain.Budget{budget}, txns, cats, now, rates)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(ups) != 1 {
		t.Fatalf("want 1 true-up, got %d", len(ups))
	}
	u := ups[0]
	if u.Seasonal {
		t.Error("6 months of data should not be seasonal")
	}
	if u.BasisMonths != 6 {
		t.Errorf("basis months = %d, want 6", u.BasisMonths)
	}
	if u.LearnedMinor != 48000 {
		t.Errorf("learned = %d, want 48000", u.LearnedMinor)
	}
	if u.SuggestedMinor != 48000 {
		t.Errorf("suggested = %d, want 48000", u.SuggestedMinor)
	}
}

func TestSuggestTrueUpsWithinToleranceSkipped(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "groceries", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", CategoryID: "groceries",
		Period: domain.PeriodMonthly, Limit: money.New(40000, "USD")}
	// Spending just 5% over — within tolerance, no flag.
	var txns []domain.Transaction
	for k := 1; k <= 6; k++ {
		txns = append(txns, monthlyTxn(string(rune('a'+k)), "groceries", now, k, 42000))
	}
	ups, err := SuggestTrueUps([]domain.Budget{budget}, txns, cats, now, rates)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(ups) != 0 {
		t.Errorf("within-tolerance drift should not flag, got %+v", ups)
	}
}

func TestSuggestTrueUpsSeasonal(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "gifts", Kind: domain.KindExpense}}
	budget := domain.Budget{ID: "b1", CategoryID: "gifts",
		Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")}

	var txns []domain.Transaction
	// 24 months of low spend everywhere ($20/mo) to establish >=13 months history...
	for k := 1; k <= 24; k++ {
		txns = append(txns, monthlyTxn("low"+string(rune(k)), "gifts", now, k, 2000))
	}
	// ...but the past two Julys (12 and 24 months ago) spiked to $600.
	txns = append(txns, monthlyTxn("jul1", "gifts", now, 12, 60000))
	txns = append(txns, monthlyTxn("jul2", "gifts", now, 24, 60000))

	ups, err := SuggestTrueUps([]domain.Budget{budget}, txns, cats, now, rates)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(ups) != 1 {
		t.Fatalf("want 1 seasonal true-up, got %d: %+v", len(ups), ups)
	}
	u := ups[0]
	if !u.Seasonal {
		t.Error("with >=13 months, July should use a seasonal basis")
	}
	// Past Julys were 60000 + 62000 (the low July also present at k=12/24? No — those months
	// carry both the low and the spike). Each prior July = 2000 + 60000 = 62000; avg = 62000.
	if u.LearnedMinor != 62000 {
		t.Errorf("seasonal learned = %d, want 62000", u.LearnedMinor)
	}
}

func TestSuggestTrueUpsSkipsTrackingOnly(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "coffee", Kind: domain.KindExpense}}
	watch := domain.Budget{
		ID: "watch", Name: "Coffee", CategoryID: "coffee",
		Period: domain.PeriodMonthly, TrackingOnly: true, Limit: money.New(10000, "USD"),
	}
	var txns []domain.Transaction
	for k := 1; k <= 6; k++ {
		txns = append(txns, monthlyTxn(string(rune('a'+k)), "coffee", now, k, 40000))
	}
	ups, err := SuggestTrueUps([]domain.Budget{watch}, txns, cats, now, rates)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(ups) != 0 {
		t.Fatalf("tracking-only budget got true-up suggestions: %+v", ups)
	}
}

func TestSuggestTrueUpsUsesCurrencyDecimals(t *testing.T) {
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	cats := []domain.Category{{ID: "food", Kind: domain.KindExpense}}
	for _, tc := range []struct {
		name        string
		base        string
		budgetCur   string
		twoDec      currency.Units
		limit       int64
		learned     int64
		wantSuggest int64
		wantFound   bool
	}{
		{"JPY rounds to whole yen with 10-yen threshold", "JPY", "JPY", nil, 500, 575, 575, true},
		{"JPY skips raise below 10 yen", "JPY", "JPY", nil, 50, 58, 0, false},
		{"JPY fires at exact 10-yen raise", "JPY", "JPY", nil, 50, 60, 60, true},
		{"USD rounds to whole dollar with $10 threshold", "USD", "USD", nil, 40000, 48040, 48000, true},
		{"USD skips raise below $10", "USD", "USD", nil, 5000, 5800, 0, false},
		{"KWD skips 8.400 dinar raise below 10 dinar threshold", "KWD", "KWD", nil, 40000, 48400, 0, false},
		{"KWD rounds to whole dinar with 10-dinar threshold", "KWD", "KWD", nil, 40000, 50600, 51000, true},
		{"blank budget currency inherits base currency decimals", "KWD", "", nil, 40000, 50600, 51000, true},
		{"legacy two-decimal KWD household uses 2 decimals", "KWD", "KWD", currency.OnceTwoDecimals(), 40000, 48440, 48400, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cur := tc.budgetCur
			if cur == "" {
				cur = tc.base
			}
			rates := currency.Rates{Base: tc.base, TwoDecimals: tc.twoDec}
			budget := domain.Budget{
				ID: "b1", CategoryID: "food", Period: domain.PeriodMonthly,
				Limit: money.New(tc.limit, tc.budgetCur),
			}
			var txns []domain.Transaction
			for k := 1; k <= 6; k++ {
				d := time.Date(now.Year(), now.Month(), 10, 0, 0, 0, 0, time.UTC).AddDate(0, -k, 0)
				txns = append(txns, domain.Transaction{
					ID: string(rune('a' + k)), CategoryID: "food", Date: d, Amount: money.New(-tc.learned, cur),
				})
			}
			ups, err := SuggestTrueUps([]domain.Budget{budget}, txns, cats, now, rates)
			if err != nil {
				t.Fatalf("SuggestTrueUps: %v", err)
			}
			if !tc.wantFound {
				if len(ups) != 0 {
					t.Fatalf("expected no suggestion, got %+v", ups)
				}
				return
			}
			if len(ups) != 1 || ups[0].SuggestedMinor != tc.wantSuggest {
				t.Fatalf("got %+v, want suggested=%d", ups, tc.wantSuggest)
			}
		})
	}
}
