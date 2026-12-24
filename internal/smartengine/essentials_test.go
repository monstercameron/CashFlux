// SPDX-License-Identifier: MIT

package smartengine

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A household that spends $2,000 a month on rent and food and $1,500 on fun has essentials of $2,000,
// on the Goals page and in every insight.
func TestEssentialsLeaveOutTheFun(t *testing.T) {
	in := baseInput()
	in.Accounts = []domain.Account{acct("chk", "Checking", domain.TypeChecking, 100_000, ref)}
	in.Categories = []domain.Category{
		{ID: "home", Name: "Home", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
	}
	for m := time.March; m <= time.May; m++ {
		day := time.Date(2026, m, 10, 0, 0, 0, 0, time.UTC)
		home, fun := txn("h"+m.String(), "chk", day, -200_000), txn("f"+m.String(), "chk", day, -150_000)
		home.CategoryID, fun.CategoryID = "home", "fun"
		in.Transactions = append(in.Transactions, home, fun)
	}
	if got := in.EssentialBasis().EssentialMonthlyMinor(); got != 200_000 {
		t.Fatalf("the Goals page says %d, want $2,000.00", got)
	}
	for code, want := range map[string]money.Money{
		"SMART-P4":  usd(200_000),   // one month
		"SMART-AL3": usd(1_200_000), // six months
		"SMART-G12": usd(600_000),   // three months to start with
	} {
		if got, ok := findInsight(Run(in, enable(code)), code); !ok || got.Amount != want {
			t.Errorf("%s: got %v %q, want %v", code, got.Amount, got.Detail, want)
		}
	}

	in.Goals = []domain.Goal{goal("f", "Emergency fund", 1_200_000, 1_200_000, time.Time{})}
	if got, ok := findInsight(Run(in, enable("SMART-G11")), "SMART-G11"); ok {
		t.Errorf("six months are saved, and the insight says %q: %q", got.Title, got.Detail)
	}
	in.Goals = []domain.Goal{goal("f", "Emergency fund", 1_200_000, 600_000, time.Time{})}
	if got, ok := findInsight(Run(in, enable("SMART-G11")), "SMART-G11"); !ok || got.Amount != usd(600_000) || !strings.Contains(got.Title, "3.0 months") {
		t.Errorf("got %q and %v, want three months, and $6,000.00 to go", got.Title, got.Amount)
	}
	if got, ok := findInsight(Run(in, enable("SMART-AL1")), "SMART-AL1"); !ok || got.Key == "SMART-AL1:safety" {
		t.Errorf("three months are not thin, got %q", got.Key)
	}
}

func TestGoalInsightsConvertTheMoneyOfTheMonth(t *testing.T) {
	yen := func(minor int64) money.Money { return money.New(minor, "JPY") }
	in := baseInput().withBaseline(300_000, 250_000) // $500 a month left over
	in.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"JPY": 0.0065})}
	japan := func(due time.Time) []domain.Goal {
		return []domain.Goal{{ID: "j", Name: "Japan", TargetAmount: yen(500_000), CurrentAmount: yen(0), TargetDate: due}}
	}

	// $500 are ¥76,923, so ¥500,000 take seven payments, the first of them now.
	in.Goals = japan(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC))
	if got, ok := findInsight(Run(in, enable("SMART-G2")), "SMART-G2"); !ok || !strings.Contains(got.Detail, "lands around Dec 2026") {
		t.Errorf("SMART-G2: got %q, want December 2026", got.Detail)
	}
	in.Goals = japan(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	if got, ok := findInsight(Run(in, enable("SMART-G2")), "SMART-G2"); ok {
		t.Errorf("the day it is planned for is not late: %q", got.Detail)
	}
	// ¥20,834 a month end in 24 payments, and with $100 (¥15,385) more in 14.
	in.Goals = japan(time.Date(2028, 6, 15, 0, 0, 0, 0, time.UTC))
	if got, ok := findInsight(Run(in, enable("SMART-G10")), "SMART-G10"); !ok || !strings.Contains(got.Detail, "10 months sooner") {
		t.Errorf("SMART-G10: got %q, want 10 months", got.Detail)
	}
	in.Rates = currency.Rates{Base: "USD"}
	for _, code := range []string{"SMART-G2", "SMART-G10"} {
		if got, ok := findInsight(Run(in, enable(code)), code); ok {
			t.Errorf("%s without a rate: %q", code, got.Detail)
		}
	}
}
