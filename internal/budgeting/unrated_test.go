// SPDX-License-Identifier: MIT

package budgeting

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget needs the rate of what it counts, and of nothing else that was ever paid in its category.
func TestUnratedNamesOnlyWhatTheBudgetCounts(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	paid := func(code string, on time.Time, change func(*domain.Transaction)) domain.Transaction {
		out := domain.Transaction{ID: code, AccountID: "joint", CategoryID: "food", Date: on, Amount: money.New(-100, code)}
		if change != nil {
			change(&out)
		}
		return out
	}
	shared := domain.Budget{ID: "b", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1000, "USD")}
	anas := shared
	anas.OwnerID, anas.Scope, anas.TrackedTags = "ana", domain.ScopeIndividual, []string{"trip"}
	two, err := money.NewRate(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	carries, francs := shared, shared
	carries.Rollover, francs.Limit = true, money.New(1000, "CHF")

	later := day(11, 10)
	for _, c := range []struct {
		name   string
		budget domain.Budget
		paid   domain.Transaction
		want   []string
		in     time.Time // a day of the period in view, today when empty
	}{
		{"this month", shared, paid("JPY", day(10, 3), nil), []string{"JPY"}, time.Time{}},
		{"its own limit", francs, paid("USD", day(10, 3), nil), []string{"CHF"}, time.Time{}},
		{"with a rate", shared, paid("EUR", day(10, 3), nil), nil, time.Time{}},
		{"last month", shared, paid("JPY", day(9, 3), nil), nil, time.Time{}},
		{"last month, which is carried over", carries, paid("JPY", day(9, 3), nil), []string{"JPY"}, time.Time{}},
		{"before anything is carried over", carries, paid("JPY", day(7, 3), nil), nil, time.Time{}},
		{"dated ahead", shared, paid("JPY", day(10, 20), nil), nil, time.Time{}},
		{"left out of reports", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.ExcludeFromReports = true }), nil, time.Time{}},
		{"another category", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.CategoryID = "fun" }), nil, time.Time{}},
		{"a part of a split payment", shared, paid("JPY", day(10, 3), func(x *domain.Transaction) {
			x.CategoryID, x.Splits = "", []domain.CategorySplit{{CategoryID: "fun", Amount: money.New(-40, "JPY")}, {CategoryID: "food", Amount: money.New(-60, "JPY")}}
		}), []string{"JPY"}, time.Time{}},
		{"somebody else's", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.MemberID = "ben" }), nil, time.Time{}},
		{"from the owner's account", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.AccountID = "anas" }), []string{"JPY"}, time.Time{}},
		{"by its tag", anas, paid("JPY", day(10, 3), func(x *domain.Transaction) { x.CategoryID, x.Tags, x.MemberID = "fun", []string{"trip"}, "ana" }), []string{"JPY"}, time.Time{}},
		{"dated ahead, for the month after", carries, paid("JPY", day(10, 20), nil), nil, later},
		{"this month, for the month after", carries, paid("JPY", day(10, 3), nil), []string{"JPY"}, later},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := ViewInput{
				Transactions: []domain.Transaction{c.paid}, Base: "USD",
				Rates:      currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": two}},
				Accounts:   []domain.Account{{ID: "joint", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}, {ID: "anas", OwnerID: "ana", Scope: domain.ScopeIndividual}},
				Categories: []domain.Category{{ID: "food"}, {ID: "fun"}},
				Period:     ViewPeriod{Anchor: day(10, 10), Now: day(10, 10).Add(12 * time.Hour), WeekStart: time.Monday},
			}
			if !c.in.IsZero() {
				in.Period.Anchor = c.in
			}
			v := EvaluateViewBudget(c.budget, in)
			if got := in.Unrated(v); !slices.Equal(got, c.want) {
				t.Errorf("without a rate: %v, want %v", got, c.want)
			}
			if v.Valid != (c.want == nil) {
				t.Errorf("the budget has figures: %v (%v)", v.Valid, v.Error)
			}
		})
	}
}

// Deleting a multi-month budget sets EndedOn inside the running period. EvaluateViewBudget still
// counts the full period up to now so finished months match before deletion, so Unrated must keep
// naming unrated currencies on or after EndedOn inside that period instead of hiding them.
func TestUnratedKeepsMissingCurrencyAfterEndedOnInMultiMonthPeriod(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	yearly := domain.Budget{
		ID: "b-trips", CategoryID: "trips", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Period: domain.PeriodYearly, Limit: money.New(1000_00, "USD"),
		EffectiveFrom: day(2026, 1, 1), EndedOn: day(2026, 12, 1),
	}
	tx := domain.Transaction{
		ID: "chalet", AccountID: "joint", CategoryID: "trips", Date: day(2026, 12, 1),
		Amount: money.New(-90_00, "CHF"),
	}
	in := ViewInput{
		Transactions: []domain.Transaction{tx}, Base: "USD",
		Rates:      currency.Rates{Base: "USD"},
		Accounts:   []domain.Account{{ID: "joint", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}},
		Categories: []domain.Category{{ID: "trips"}},
		Period:     ViewPeriod{Anchor: day(2026, 10, 15), Now: day(2026, 12, 10).Add(12 * time.Hour), WeekStart: time.Sunday},
	}
	v := EvaluateViewBudget(yearly, in)
	if v.Valid {
		t.Fatalf("expected invalid view for unrated CHF transaction, got valid")
	}
	if got := in.Unrated(v); !slices.Equal(got, []string{"CHF"}) {
		t.Errorf("Unrated = %v, want [CHF]", got)
	}

	// Once a new period starts on or after EndedOn, the budget is inactive and reports no missing rate.
	nextYear := in
	nextYear.Period.Anchor = day(2027, 1, 10)
	nextYear.Period.Now = day(2027, 1, 10).Add(12 * time.Hour)
	vy := EvaluateViewBudget(yearly, nextYear)
	if !vy.Valid {
		t.Fatalf("expected valid inactive view in 2027, got error: %v", vy.Error)
	}
	if got := nextYear.Unrated(vy); got != nil {
		t.Errorf("2027 Unrated = %v, want nil", got)
	}
}

func TestRatedRecurringChecksHistoricalVersionCurrencies(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}}
	bill := domain.Recurring{
		ID:         "ins",
		Label:      "Insurance",
		Amount:     money.New(-120000, "USD"),
		Cadence:    domain.CadenceYearly,
		CategoryID: "cat-home",
		NextDue:    time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		History: []domain.BillVersion{
			{
				Until:      time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
				Amount:     money.New(-120000, ""),
				Cadence:    domain.CadenceYearly,
				CategoryID: "cat-home",
				Spread:     true,
			},
		},
	}

	rated, unrated := RatedRecurring([]domain.Recurring{bill}, rates)
	if len(rated) != 0 || len(unrated) != 1 {
		t.Fatalf("RatedRecurring with empty historical currency: rated=%d unrated=%d, want 0 and 1", len(rated), len(unrated))
	}

	bill.History[0].Amount = money.New(-120000, "CHF")
	rated, unrated = RatedRecurring([]domain.Recurring{bill}, rates)
	if len(rated) != 0 || len(unrated) != 1 {
		t.Fatalf("RatedRecurring with unrated CHF history: rated=%d unrated=%d, want 0 and 1", len(rated), len(unrated))
	}

	budget := domain.Budget{
		ID:         "b-home",
		Name:       "Home",
		CategoryID: "cat-home",
		Period:     domain.PeriodMonthly,
		Limit:      money.New(50000, "USD"),
	}
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	in := ViewInput{
		Base:      "USD",
		Rates:     rates,
		Recurring: []domain.Recurring{bill},
		Period:    ResolveViewPeriod(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), now, time.Sunday, time.Time{}),
	}
	view := EvaluateViewBudget(budget, in)
	if view.Error == nil {
		t.Fatal("expected EvaluateViewBudget to fail on unrated CHF spread history")
	}
	got := in.Unrated(view)
	if len(got) != 1 || got[0] != "CHF" {
		t.Fatalf("Unrated = %v, want [CHF]", got)
	}
}

func TestUnratedBetweenWithZeroPeriodBounds(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	budget := domain.Budget{
		ID: "b-trips", CategoryID: "trips", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: money.New(500_00, "USD"),
		EffectiveFrom: day(2026, 3, 1),
	}
	in := ViewInput{
		Transactions: []domain.Transaction{
			{ID: "early", AccountID: "joint", CategoryID: "trips", Date: day(2026, 2, 10), Amount: money.New(-50_00, "JPY")},
			{ID: "active", AccountID: "joint", CategoryID: "trips", Date: day(2026, 10, 5), Amount: money.New(-90_00, "CHF")},
		},
		Base:       "USD",
		Rates:      currency.Rates{Base: "USD"},
		Accounts:   []domain.Account{{ID: "joint", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}},
		Categories: []domain.Category{{ID: "trips"}},
	}
	covers := ViewBudget{Budget: budget, Covers: map[string]bool{"trips": true}}
	if got := in.UnratedBetween(covers, day(2026, 1, 1), day(2027, 1, 1)); !slices.Equal(got, []string{"CHF"}) {
		t.Errorf("UnratedBetween with zero period bounds = %v, want [CHF]", got)
	}
	ended := budget
	ended.EndedOn = day(2026, 1, 1)
	if got := in.UnratedBetween(ViewBudget{Budget: ended, Covers: covers.Covers}, day(2026, 1, 1), day(2027, 1, 1)); len(got) != 0 {
		t.Errorf("UnratedBetween for budget ended before window = %v, want empty", got)
	}
}
