package localqa

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type monthBudgetResult struct {
	total, over int
	worst       string
	worstOver   int64
	hasActivity bool
	ok          bool
}

type monthAwareStubSource struct {
	budgetTotal   int
	budgetOver    int
	budgetWorst   string
	budgetOverAmt int64
	budgetOK      bool
	monthResults  map[string]monthBudgetResult
}

func (m *monthAwareStubSource) LiquidBalanceMinor() int64                         { return 0 }
func (m *monthAwareStubSource) NetWorthMinor() (int64, int64)                     { return 0, 0 }
func (m *monthAwareStubSource) SafeToSpendMinor() int64                           { return 0 }
func (m *monthAwareStubSource) SpendingOnCategoryMinor(string) int64              { return 0 }
func (m *monthAwareStubSource) UpcomingBillsMinor() (int, int64)                  { return 0, 0 }
func (m *monthAwareStubSource) TopGoal() (string, int64, int64, bool)             { return "", 0, 0, false }
func (m *monthAwareStubSource) HealthScore() (int, string, bool)                  { return 0, "", false }
func (m *monthAwareStubSource) RecentTransactions() []RecentTxn                   { return nil }
func (m *monthAwareStubSource) Subscriptions() (int, int64)                       { return 0, 0 }
func (m *monthAwareStubSource) LargestExpense() (string, int64, bool)             { return "", 0, false }
func (m *monthAwareStubSource) BudgetStatus() (int, int, string, int64, bool) {
	return m.budgetTotal, m.budgetOver, m.budgetWorst, m.budgetOverAmt, m.budgetOK
}

func (m *monthAwareStubSource) BudgetStatusForMonth(year int, month time.Month) (string, int, int, string, int64, bool, bool) {
	key := fmt.Sprintf("%04d-%02d", year, int(month))
	label := fmt.Sprintf("%s %d", month.String(), year)
	if res, found := m.monthResults[key]; found {
		return label, res.total, res.over, res.worst, res.worstOver, res.hasActivity, res.ok
	}
	return label, m.budgetTotal, 0, "", 0, false, m.budgetOK
}

func TestParseExplicitMonth179(t *testing.T) {
	cases := []struct {
		q     string
		year  int
		month time.Month
		ok    bool
	}{
		{"How are my budgets for November 2026?", 2026, time.November, true},
		{"How are my budgets for January 2040?", 2040, time.January, true},
		{"budget status for Nov 2026", 2026, time.November, true},
		{"budget check 2027-03", 2027, time.March, true},
		{"How are my budgets doing?", 0, 0, false},
	}
	for _, tc := range cases {
		y, m, ok := ParseExplicitMonth(tc.q)
		if ok != tc.ok || y != tc.year || m != tc.month {
			t.Errorf("ParseExplicitMonth(%q) = (%d, %v, %v), want (%d, %v, %v)", tc.q, y, m, ok, tc.year, tc.month, tc.ok)
		}
	}
}

func TestAnswerBudgetStatusExplicitMonth179(t *testing.T) {
	src := &monthAwareStubSource{
		budgetTotal: 3, budgetOver: 1, budgetWorst: "Groceries", budgetOverAmt: 5000, budgetOK: true,
		monthResults: map[string]monthBudgetResult{
			"2026-11": {total: 3, over: 1, worst: "Dining", worstOver: 4200, hasActivity: true, ok: true},
			"2040-01": {total: 3, over: 0, worst: "", worstOver: 0, hasActivity: false, ok: true},
		},
	}
	fmtMoney := func(minor int64) string { return fmt.Sprintf("$%.2f", float64(minor)/100) }

	novAns, ok := Answer(IntentBudgetStatus, src, "How are my budgets for November 2026?", fmtMoney)
	if !ok {
		t.Fatal("expected answer for November 2026")
	}
	if !strings.Contains(novAns, "November 2026") || !strings.Contains(novAns, "Dining") {
		t.Fatalf("unexpected November 2026 answer: %q", novAns)
	}

	janAns, ok := Answer(IntentBudgetStatus, src, "How are my budgets for January 2040?", fmtMoney)
	if !ok {
		t.Fatal("expected answer for January 2040")
	}
	if !strings.Contains(janAns, "January 2040") || !strings.Contains(janAns, "No budget activity") {
		t.Fatalf("unexpected January 2040 answer: %q", janAns)
	}
	if novAns == janAns {
		t.Fatalf("expected distinct answers for November 2026 and January 2040, both were %q", novAns)
	}
}
