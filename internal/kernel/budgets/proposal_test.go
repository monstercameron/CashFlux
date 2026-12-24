// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func propose(t *testing.T, api budgets.API, ask budgets.PlanAsk) budgets.Proposal {
	t.Helper()
	got, err := api.Proposal(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// rows writes a proposal down: name, what is spent, now, proposed, and what is special about it.
func rows(p budgets.Proposal) []string {
	var out []string
	for _, r := range p.Rows {
		text := fmt.Sprintf("%s %s: %d, %d to %d", r.Name, r.Part, r.Spent.Amount, r.Current.Amount, r.Amount.Amount)
		for _, mark := range []struct {
			name string
			on   bool
		}{{"new", r.New}, {"left out", !r.Included}, {"kept", r.Kept}, {"running", r.Running}} {
			if mark.on {
				text += ", " + mark.name
			}
		}
		out = append(out, text)
	}
	return out
}

func planned(t *testing.T) (*kerneltest.Fixture, budgets.API) {
	yearly := limit("insurance", 120000)
	yearly.Period = domain.PeriodYearly
	f, api := small(t, limit("food", 40000), limit("fun", 10000), limit("rent", 100000), yearly, saving("pot", 20000))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "pets", Name: "Pets", Kind: domain.KindExpense}, domain.Category{ID: "vet", Name: "Vet", ParentID: "pets", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense}, domain.Category{ID: "hotel", Name: "Hotel", ParentID: "travel", Kind: domain.KindExpense})
	for month, amounts := range map[time.Month]map[string]int64{
		time.January:  {"food": 50000, "fun": 90000, "rent": 100000, "pets": 1000, "vet": 2000},
		time.February: {"food": 60000, "fun": 20000, "rent": 100000, "pets": 1000, "hotel": 7000},
		time.March:    {"food": 1234, "insurance": 5000},
	} {
		for id, amount := range amounts {
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint(id, month), id, date(month, 5), amount))
		}
	}
	kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(4, 1), 100000))
	jar := domain.Account{ID: "jar", Name: "Jar", Type: domain.TypeSavings, Currency: "USD", MonthlySavings: usd(5000)}
	kerneltest.Seed(t, f, kernel.Accounts, jar)
	return f, api
}

func TestProposal(t *testing.T) {
	_, api := planned(t)
	april := date(4, 1)
	for _, tt := range []struct {
		name         string
		ask          budgets.PlanAsk
		rows         []string
		total, fixed int64
		noRoom       bool
		changes, new int
	}{
		{name: "as it is", ask: budgets.PlanAsk{Day: april, Start: budgets.StartNow}, total: 185000, fixed: 15000, rows: []string{
			"food wants: 60000, 40000 to 40000", "fun wants: 20000, 10000 to 10000", "insurance wants: 0, 120000 to 120000, running", "pot saving: 0, 20000 to 20000", "rent needs: 100000, 100000 to 100000",
			"Hotel wants: 7000, 0 to 7000, new, left out", "Pets wants: 1000, 0 to 2000, new, left out"}},
		{name: "what is usual, with a category and a decision", total: 249000, fixed: 17000, changes: 3, new: 1,
			ask: budgets.PlanAsk{Day: april, Start: budgets.StartUsual, IncludeIDs: []string{"pets"}, Kept: map[string]money.Money{"insurance": usd(144000), "gone": usd(5)}}, rows: []string{
				"food wants: 60000, 40000 to 55000", "fun wants: 20000, 10000 to 55000", "insurance wants: 0, 120000 to 144000, kept, running", "pot saving: 0, 20000 to 20000", "rent needs: 100000, 100000 to 100000",
				"Hotel wants: 7000, 0 to 7000, new, left out", "Pets wants: 1000, 0 to 2000, new"}},
		{name: "half, 30 and 20", total: 300000, fixed: 15000, changes: 3, ask: budgets.PlanAsk{Day: april, Start: budgets.StartSplit}, rows: []string{
			"food wants: 60000, 40000 to 40000", "fun wants: 20000, 10000 to 40000", "insurance wants: 0, 120000 to 120000, running", "pot saving: 0, 20000 to 55000", "rent needs: 100000, 100000 to 150000",
			"Hotel wants: 7000, 0 to 7000, new, left out", "Pets wants: 1000, 0 to 2000, new, left out"}},
		{name: "a maximum", total: 100000, fixed: 55000, changes: 3, ask: budgets.PlanAsk{Day: april, Start: budgets.StartNow, Max: ptr(usd(100000)), Kept: map[string]money.Money{"food": usd(40000)}}, rows: []string{
			"food wants: 60000, 40000 to 40000, kept", "fun wants: 20000, 10000 to 3462", "insurance wants: 0, 120000 to 120000, running", "pot saving: 0, 20000 to 6923", "rent needs: 100000, 100000 to 34615",
			"Hotel wants: 7000, 0 to 7000, new, left out", "Pets wants: 1000, 0 to 2000, new, left out"}},
		{name: "a maximum nobody reaches", total: 185000, fixed: 15000, ask: budgets.PlanAsk{Day: april, Max: ptr(usd(185000))}},
		{name: "no room", total: 185000, fixed: 55000, noRoom: true, ask: budgets.PlanAsk{Day: april, Max: ptr(usd(54999)), Kept: map[string]money.Money{"food": usd(40000)}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := propose(t, api, tt.ask)
			if tt.rows != nil && !slices.Equal(rows(got), tt.rows) {
				t.Errorf("rows %q\nwant %q", rows(got), tt.rows)
			}
			if !reflect.DeepEqual(got.Total, total(tt.total)) || !reflect.DeepEqual(got.Fixed, total(tt.fixed)) || got.NoRoom != tt.noRoom {
				t.Errorf("total %v, fixed %v, no room %t", got.Total, got.Fixed, got.NoRoom)
			}
			if len(got.Plan.Changes) != tt.changes || len(got.Plan.New) != tt.new {
				t.Errorf("plan %+v", got.Plan)
			}
			if !reflect.DeepEqual(got.Income, total(300000)) || *got.Unassigned != usd(300000-tt.total) || !reflect.DeepEqual(got.Accounts, total(5000)) {
				t.Errorf("income %v, unassigned %v, accounts %v", got.Income, got.Unassigned, got.Accounts)
			}
			if !got.Month.Equal(april) || !got.SpentIn.Equal(date(2, 1)) {
				t.Errorf("month %v, spent in %v", got.Month, got.SpentIn)
			}
		})
	}
	for name, tt := range map[string]struct {
		ask  budgets.PlanAsk
		want string
	}{
		"another currency":    {budgets.PlanAsk{Kept: map[string]money.Money{"food": money.New(5, "EUR")}}, budgets.ProblemCurrency},
		"less than nothing":   {budgets.PlanAsk{Kept: map[string]money.Money{"food": usd(-5)}}, budgets.ProblemAmount},
		"a maximum below 0":   {budgets.PlanAsk{Max: ptr(usd(-1))}, budgets.ProblemAmount},
		"a maximum in euros":  {budgets.PlanAsk{Max: ptr(money.New(1, "EUR"))}, budgets.ProblemCurrency},
		"a new budget's euro": {budgets.PlanAsk{Kept: map[string]money.Money{"pets": money.New(5, "EUR")}}, budgets.ProblemCurrency},
	} {
		if _, err := api.Proposal(t.Context(), tt.ask); !slices.Equal(codes(err), []string{tt.want}) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A household without a budget gets one for everything it spends on.
func TestProposalForAnEmptyHousehold(t *testing.T) {
	f, api := small(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions, spend("1", "food", date(2, 5), 30000), spend("2", "fun", date(2, 5), 20000))
	got := propose(t, api, budgets.PlanAsk{Start: budgets.StartUsual})
	if len(got.Plan.New) != 2 || !reflect.DeepEqual(got.Total, total(50000)) {
		t.Fatalf("got %+v", got)
	}
	if _, err := api.SavePlan(t.Context(), got.Plan); err != nil {
		t.Fatal(err)
	}
	check(t, limits(t, f, time.March), map[string]int64{got.Plan.New[0].ID: 30000, got.Plan.New[1].ID: 20000})
	if again := propose(t, api, budgets.PlanAsk{Start: budgets.StartUsual}); len(again.Rows) != 2 || len(again.Plan.Changes)+len(again.Plan.New) != 0 {
		t.Errorf("planned again: %+v", again)
	}
}

// Whatever is planned: the page says the same as the proposal once it is saved, and a maximum is
// kept to the last cent.
func TestSavedProposalsAreWhatThePageShows(t *testing.T) {
	random := uint64(11)
	pick := func(n int64) int64 {
		random = random*6364136223846793005 + 1442695040888963407
		return int64(random>>33) % n
	}
	shrunk := 0
	for round := range 60 {
		var list []domain.Budget
		for i := range 7 {
			b := limit(fmt.Sprint("b", i), 1+pick(40000))
			switch b.Period = []domain.Period{domain.PeriodWeekly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly, domain.PeriodBiweekly, domain.PeriodSemimonthly}[pick(6)]; {
			case i == 0:
				b.Period = domain.PeriodMonthly
			case pick(3) == 0:
				b.Limit = money.New(b.Limit.Amount, "EUR")
			case pick(4) == 0:
				b.Direction = domain.DirectionSave
			}
			list = append(list, b)
		}
		f, api := small(t, list...)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "new", Name: "New", Kind: domain.KindExpense})
		for i := range 20 {
			id := fmt.Sprint("b", pick(7))
			if i < 3 {
				id = "new"
			}
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("t", i), id, date(time.Month(1+pick(3)), int(1+pick(17))), 1+pick(20000)))
		}
		ask := budgets.PlanAsk{Day: date(time.Month(3+pick(3)), 9), Start: []budgets.PlanStart{budgets.StartNow, budgets.StartUsual, budgets.StartSplit}[pick(3)]}
		if pick(2) == 0 {
			ask.IncludeIDs = []string{"new"}
		}
		if pick(2) == 0 {
			ask.Kept = map[string]money.Money{"b3": money.New(pick(5000), list[3].Limit.Currency)}
		}
		got := propose(t, api, ask)
		if pick(3) > 0 {
			open := got.Total.Amount.Amount
			ask.Max = ptr(usd(got.Fixed.Amount.Amount + pick(open-got.Fixed.Amount.Amount+1)))
			got = propose(t, api, ask)
			first := got.Rows[0]
			if exact := first.Current.IsPositive() && first.Amount.IsPositive(); got.Total.Amount.Amount > ask.Max.Amount || exact && got.Total.Amount != *ask.Max && open > ask.Max.Amount+8 {
				t.Errorf("round %d: %v is given out, at most %v", round, got.Total, ask.Max)
			}
			shrunk++
		}
		if len(got.Plan.Changes)+len(got.Plan.New) > 0 {
			if _, err := api.SavePlan(t.Context(), got.Plan); err != nil {
				t.Fatalf("round %d: %v\n%+v", round, err, got)
			}
		}
		view := budgets.View{From: got.Month, To: got.Month.AddDate(0, 1, -1)}
		after := page(t, api, view)
		sum, err := after.Planned.Amount.Add(after.Saved.Amount)
		if err != nil || sum != got.Total.Amount || !reflect.DeepEqual(after.Unassigned, got.Unassigned) {
			t.Errorf("round %d: the page gives out %v and has %v left, the proposal said %v and %v", round, sum, after.Unassigned, got.Total, got.Unassigned)
		}
	}
	if shrunk < 20 {
		t.Errorf("only %d plans had a maximum", shrunk)
	}
}

// The rest goes to one budget, so that all the income has a job.
func TestAProposalGivesTheRestAway(t *testing.T) {
	_, api := planned(t)
	april := date(4, 1)
	for _, tt := range []struct {
		name  string
		ask   budgets.PlanAsk
		id    string
		want  int64
		takes bool
		free  int64
	}{
		{"to one that saves up", budgets.PlanAsk{RestID: "pot"}, "pot", 135000, true, 0},
		{"to a category without a budget", budgets.PlanAsk{RestID: "pets"}, "pets", 115000, true, 0},
		{"no more than the maximum", budgets.PlanAsk{RestID: "fun", Max: ptr(usd(200000))}, "fun", 25000, true, 100000},
		{"others shrink first and leave nothing", budgets.PlanAsk{RestID: "fun", Max: ptr(usd(100000))}, "fun", 0, true, 200000},
		{"somebody typed an amount", budgets.PlanAsk{RestID: "fun", Kept: map[string]money.Money{"fun": usd(700)}}, "fun", 700, false, 124300},
		{"nothing is left", budgets.PlanAsk{RestID: "fun", Kept: map[string]money.Money{"rent": usd(400000)}}, "fun", 0, true, -175000},
		{"not to one that runs on", budgets.PlanAsk{RestID: "insurance"}, "insurance", 120000, false, 115000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.ask.Day, tt.ask.Start = april, budgets.StartNow
			got := propose(t, api, tt.ask)
			row := got.Rows[slices.IndexFunc(got.Rows, func(r budgets.ProposalRow) bool { return r.ID == tt.id })]
			if row.Amount.Amount != tt.want || row.TakesRest != tt.takes || !row.Included {
				t.Errorf("the row is %+v, want %d", row, tt.want)
			}
			if got.Unassigned == nil || got.Unassigned.Amount != tt.free || got.Total.Amount.Amount != 300000-tt.free {
				t.Errorf("%v of the income is left after giving out %v", got.Unassigned, got.Total.Amount)
			}
		})
	}
	// Without income there is no rest.
	_, api = household(t)
	if got := propose(t, api, budgets.PlanAsk{Day: april, RestID: "fun-budget"}); got.Rows[1].TakesRest || got.Total.Amount != usd(70000) || !got.Rows[1].CanTakeRest {
		t.Errorf("without income: %+v", got)
	}
}
