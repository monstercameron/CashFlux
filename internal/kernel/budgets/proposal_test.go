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
		"a maximum below 0":   {budgets.PlanAsk{Max: ptr(usd(-1))}, budgets.ProblemAmountOrZero},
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
	// Then the row for it is like any other, so the maximum holds for it too, and all of them shrink alike.
	most := usd(35000)
	plain, rest := propose(t, api, budgets.PlanAsk{Day: april, Max: &most}), propose(t, api, budgets.PlanAsk{Day: april, Max: &most, RestID: "fun-budget"})
	if rest.Total.Amount != most || rest.NoRoom || !reflect.DeepEqual(rest.Rows, plain.Rows) {
		t.Errorf("without income and with a maximum of %v: %+v\nand without a budget for the rest: %+v", most, rest, plain)
	}
}

// Report R7-squad-2-2: The plan drawer and Budgets page must count weekly,
// biweekly, semimonthly, monthly, quarterly and yearly budgets identically when
// a budget begins or changes before, during, or after the planned month.
func TestProposalMatchesPageAcrossPeriodsAndMidMonthChanges(t *testing.T) {
	dec := budgets.View{From: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}
	jan := budgets.View{From: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, time.January, 31, 0, 0, 0, 0, time.UTC)}

	t.Run("steps B: new weekly budget begun mid-month matches page in Dec and Jan and undoes cleanly", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "rent", Name: "Rent", Kind: domain.KindExpense},
			domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
			domain.Category{ID: "coffee", Name: "Coffee", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Budgets,
			domain.Budget{ID: "rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(120000)},
			domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(60000)},
		)
		savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":300000}`)
		if _, err := api.Add(t.Context(), budgets.Draft{
			ID: "coffee", Name: "Coffee", OwnerID: budgets.Shared, CategoryIDs: []string{"coffee"},
			Period: budgets.Weekly, Amount: usd(2500), Day: time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
		before := page(t, api, dec)
		// Coffee ($25/wk = $108.33/mo) starts Dec 27 (5 of 31 days -> $17.47), plus Rent $1,200 + Food $600 = $1,817.47.
		if before.Planned.Amount != usd(181747) {
			t.Fatalf("before Planned = %v, want $1,817.47", before.Planned.Amount)
		}
		prop := propose(t, api, budgets.PlanAsk{Day: dec.From, Start: budgets.StartNow, RestID: "food"})
		coffeeRow := prop.Rows[slices.IndexFunc(prop.Rows, func(r budgets.ProposalRow) bool { return r.ID == "coffee" })]
		if coffeeRow.Current != usd(2500) {
			t.Errorf("drawer Coffee Current = %v, want $25.00 (not $0)", coffeeRow.Current)
		}
		if prop.Total.Amount != usd(300000) || prop.Unassigned == nil || *prop.Unassigned != usd(0) {
			t.Fatalf("proposal Total=%v Unassigned=%v, want $3,000 / $0", prop.Total.Amount, prop.Unassigned)
		}
		rec, err := api.SavePlan(t.Context(), prop.Plan)
		if err != nil {
			t.Fatal(err)
		}
		afterDec := page(t, api, dec)
		if afterDec.Unassigned == nil || *afterDec.Unassigned != usd(0) || afterDec.Planned.Amount != usd(300000) {
			t.Errorf("December after save: Planned=%v Unassigned=%v, want $3,000 / $0", afterDec.Planned.Amount, afterDec.Unassigned)
		}
		// In January, Coffee runs all 31 days ($108.33 instead of Dec's prorated $17.47 -> +$90.86).
		afterJan := page(t, api, jan)
		if afterJan.Unassigned == nil || *afterJan.Unassigned != usd(-9086) || afterJan.Planned.Amount != usd(309086) {
			t.Errorf("January after save: Planned=%v Unassigned=%v, want $3,090.86 / -$90.86", afterJan.Planned.Amount, afterJan.Unassigned)
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		undone := page(t, api, dec)
		if undone.Planned.Amount != before.Planned.Amount || !reflect.DeepEqual(undone.Unassigned, before.Unassigned) {
			t.Errorf("after undo: Planned=%v Unassigned=%v, want %v / %v", undone.Planned.Amount, undone.Unassigned, before.Planned.Amount, before.Unassigned)
		}
	})

	t.Run("all period kinds with change before, in, and after month plus revert and undo", func(t *testing.T) {
		periods := []domain.Period{
			domain.PeriodWeekly,
			domain.PeriodBiweekly,
			domain.PeriodSemimonthly,
			domain.PeriodMonthly,
			domain.PeriodQuarterly,
			domain.PeriodYearly,
		}
		changes := []struct {
			name string
			day  time.Time
		}{
			{"before-month", time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC)},
			{"in-month", time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC)},
			{"after-month", time.Date(2027, time.January, 15, 0, 0, 0, 0, time.UTC)},
		}
		for _, per := range periods {
			for _, ch := range changes {
				t.Run(string(per)+"/"+ch.name, func(t *testing.T) {
					f := kerneltest.New(t)
					f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
					api := budgets.New(f.Kernel)
					kerneltest.Seed(t, f, kernel.Categories,
						domain.Category{ID: "ent", Name: "Entertainment", Kind: domain.KindExpense},
						domain.Category{ID: "extras", Name: "Everyday extras", Kind: domain.KindExpense},
					)
					kerneltest.Seed(t, f, kernel.Budgets,
						domain.Budget{
							ID: "ent", Name: "Entertainment", CategoryID: "ent", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
							Period: per, Limit: usd(2500),
							EffectiveFrom: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
							LimitHistory:  map[string]int64{"2026-01-01": 2500},
						},
						domain.Budget{
							ID: "extras", Name: "Everyday extras", CategoryID: "extras", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
							Period: domain.PeriodMonthly, Limit: usd(100000),
							EffectiveFrom: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
						},
					)
					savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":706300}`)
					// Edit Entertainment from $25 to $100 on ch.day.
					form, err := api.Form(t.Context(), "ent", ch.day)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := api.Edit(t.Context(), budgets.Edit{
						Stamp: form.Stamp,
						Draft: budgets.Draft{
							ID: "ent", Name: "Entertainment", OwnerID: budgets.Shared, CategoryIDs: []string{"ent"},
							Period: budgets.Period(per), Amount: usd(10000), Day: ch.day,
						},
					}); err != nil {
						t.Fatal(err)
					}

					before := page(t, api, dec)
					// 1) Open plan with StartNow, give rest to extras, save: Page must match Proposal with $0 unassigned.
					prop := propose(t, api, budgets.PlanAsk{Day: dec.From, Start: budgets.StartNow, RestID: "extras"})
					entRow := prop.Rows[slices.IndexFunc(prop.Rows, func(r budgets.ProposalRow) bool { return r.ID == "ent" })]
					wantCurrent := usd(10000)
					if ch.name == "after-month" {
						wantCurrent = usd(2500)
					}
					if entRow.Current != wantCurrent {
						t.Errorf("Current = %v, want %v", entRow.Current, wantCurrent)
					}
					if prop.Unassigned == nil || *prop.Unassigned != usd(0) {
						t.Fatalf("Proposal Unassigned = %v, want $0", prop.Unassigned)
					}
					rec, err := api.SavePlan(t.Context(), prop.Plan)
					if err != nil {
						t.Fatal(err)
					}
					after := page(t, api, dec)
					if after.Unassigned == nil || *after.Unassigned != usd(0) {
						t.Errorf("Page Unassigned after save = %v, want $0 (Planned=%v Proposal.Total=%v)", after.Unassigned, after.Planned.Amount, prop.Total.Amount)
					}
					if after.Planned.Amount != prop.Total.Amount {
						t.Errorf("Page Planned = %v, Proposal Total = %v", after.Planned.Amount, prop.Total.Amount)
					}
					// Undo must restore exact prior page.
					if _, err := f.Undo(t.Context(), rec); err != nil {
						t.Fatal(err)
					}
					undone := page(t, api, dec)
					if undone.Planned.Amount != before.Planned.Amount || !reflect.DeepEqual(undone.Unassigned, before.Unassigned) {
						t.Errorf("after undo: Planned=%v Unassigned=%v, want %v / %v", undone.Planned.Amount, undone.Unassigned, before.Planned.Amount, before.Unassigned)
					}

					// 2) For mid-month change, also test changing Entertainment BACK to $25 in the plan drawer.
					if ch.name == "in-month" && (per == domain.PeriodWeekly || per == domain.PeriodBiweekly || per == domain.PeriodSemimonthly) {
						propBack := propose(t, api, budgets.PlanAsk{
							Day: dec.From, Start: budgets.StartNow,
							Kept:   map[string]money.Money{"ent": usd(2500)},
							RestID: "extras",
						})
						if propBack.Unassigned == nil || *propBack.Unassigned != usd(0) {
							t.Fatalf("revert Proposal Unassigned = %v, want $0", propBack.Unassigned)
						}
						recBack, err := api.SavePlan(t.Context(), propBack.Plan)
						if err != nil {
							t.Fatal(err)
						}
						afterBack := page(t, api, dec)
						if afterBack.Unassigned == nil || *afterBack.Unassigned != usd(0) || afterBack.Planned.Amount != propBack.Total.Amount {
							t.Errorf("after revert save: Planned=%v Unassigned=%v, want %v / $0", afterBack.Planned.Amount, afterBack.Unassigned, propBack.Total.Amount)
						}
						if _, err := f.Undo(t.Context(), recBack); err != nil {
							t.Fatal(err)
						}
					}
				})
			}
		}
	})
}
