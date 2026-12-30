// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func date(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func spend(id, category string, day time.Time, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, Date: day, CategoryID: category, AccountID: "checking", Amount: usd(-amount)}
}

// household has groceries at 400.00 with 150.00 spent this month, dining at 200.00 with 260.00
// spent, and fun at 100.00 untouched.
func household(t *testing.T) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	api := budgets.New(f.Kernel)
	f.Clock.Set(kerneltest.Now.AddDate(0, -2, 0))
	for _, d := range []budgets.Draft{draft("groceries", 40000), draft("dining", 20000), draft("fun", 10000)} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Clock.Set(kerneltest.Now)
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("t1", "groceries", date(time.March, 3), 15000), spend("t2", "dining", date(time.March, 7), 26000))
	return f, api
}

func draft(category string, amount int64) budgets.Draft {
	return budgets.Draft{ID: category + "-budget", Name: category, OwnerID: budgets.Shared, CategoryIDs: []string{category}, Period: budgets.Monthly, Amount: usd(amount)}
}

func form(t *testing.T, api budgets.API, id string, day time.Time) budgets.Form {
	t.Helper()
	got, err := api.Form(t.Context(), id, day)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func amount(t *testing.T, api budgets.API, id string, month time.Month) int64 {
	t.Helper()
	return form(t, api, id, date(month, 10)).Amount.Amount
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Budget {
	t.Helper()
	for _, b := range kerneltest.All(t, f, kernel.Budgets) {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("no budget %q", id)
	return domain.Budget{}
}

func codes(err error) []string {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return nil
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Code)
	}
	return out
}

func TestAddStartsWithTheChosenPeriod(t *testing.T) {
	f, api := household(t)
	d := draft("travel", 30000)
	d.Name, d.Tags, d.Day, d.Method, d.CarryOver = "  Travel ", []string{" beach ", "beach", ""}, date(time.May, 20), budgets.Envelope, true
	if _, err := api.Add(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	b := stored(t, f, "travel-budget")
	if b.Name != "Travel" || !reflect.DeepEqual(b.TrackedTags, []string{"beach"}) || b.Scope != domain.ScopeShared || !b.EffectiveFrom.Equal(date(time.May, 1)) {
		t.Errorf("got %+v", b)
	}
	if got := amount(t, api, "travel-budget", time.April); got != 0 {
		t.Errorf("the budget changed the plan of a month before it: %d", got)
	}
	before := f.Store.Dump()
	again, err := api.Add(t.Context(), d)
	if err != nil || again.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("a repeated submit changed the dataset: %v", err)
	}
}

func TestAddWithNewCategoryIsOneStep(t *testing.T) {
	f, api := household(t)
	d := draft("", 5000)
	d.ID, d.Name, d.CategoryIDs, d.NewCategory = "pets-budget", "Pets", nil, "Pets"
	before := f.Store.Dump()
	f.Store.FailCommits(errors.New("disk full"))
	if _, err := api.Add(t.Context(), d); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("a failed save left something behind: %v", err)
	}
	f.Store.FailCommits(nil)
	added, err := api.Add(t.Context(), d)
	if err != nil || added.Category != "Pets" {
		t.Fatalf("got %+v, %v", added, err)
	}
	if again, err := api.Add(t.Context(), d); err != nil || again.Changed() {
		t.Errorf("a repeated submit changed the dataset: %v", err)
	}
	b := stored(t, f, "pets-budget")
	if _, err := f.Undo(t.Context(), added.Receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo left something of budget %s: %v", b.CategoryID, err)
	}
	d.ID, d.Name, d.NewCategory = "trips", "Trips", "travel"
	if added, err = api.Add(t.Context(), d); err != nil || added.Category != "" || stored(t, f, "trips").CategoryID != "travel" {
		t.Errorf("an existing category was not reused: %+v, %v", added, err)
	}
}

func TestDraftProblems(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "budget", Key: "why", Label: "Why", Type: customfields.TypeText, Required: true})
	for name, test := range map[string]struct {
		change func(*budgets.Draft)
		want   []string
	}{
		"nothing wrong":         {func(*budgets.Draft) {}, nil},
		"no name":               {func(d *budgets.Draft) { d.Name, d.CategoryIDs, d.Tags = " ", nil, []string{"x"} }, []string{budgets.ProblemName}},
		"formula name taken":    {func(d *budgets.Draft) { d.FormulaName = "Dining" }, []string{budgets.ProblemFormulaName}},
		"unknown owner":         {func(d *budgets.Draft) { d.OwnerID = "nobody" }, []string{budgets.ProblemOwner}},
		"counts nothing":        {func(d *budgets.Draft) { d.CategoryIDs = nil }, []string{budgets.ProblemCounts}},
		"unknown category":      {func(d *budgets.Draft) { d.CategoryIDs = []string{"gone"} }, []string{budgets.ProblemCategory}},
		"income category":       {func(d *budgets.Draft) { d.CategoryIDs = []string{"salary"} }, []string{budgets.ProblemCategory}},
		"already budgeted":      {func(d *budgets.Draft) { d.CategoryIDs = []string{"dining"} }, []string{budgets.ProblemDuplicate}},
		"unknown period":        {func(d *budgets.Draft) { d.Period = "daily" }, []string{budgets.ProblemPeriod}},
		"household method":      {func(d *budgets.Draft) { d.Method = budgets.Flex }, []string{budgets.ProblemMethod}},
		"negative carry":        {func(d *budgets.Draft) { d.CarryPeriods = -1 }, []string{budgets.ProblemCarryPeriods}},
		"no amount":             {func(d *budgets.Draft) { d.Amount = usd(0) }, []string{budgets.ProblemAmount}},
		"no currency":           {func(d *budgets.Draft) { d.Amount = money.Money{Amount: 5} }, []string{budgets.ProblemCurrency}},
		"custom field missing":  {func(d *budgets.Draft) { d.Custom = nil }, []string{budgets.ProblemCustom}},
		"unknown target":        {func(d *budgets.Draft) { d.Target = budgets.Target{Kind: "x"} }, []string{budgets.ProblemTarget}},
		"target without amount": {func(d *budgets.Draft) { d.Target = budgets.Target{Kind: budgets.SetAside, Amount: usd(0)} }, []string{budgets.ProblemTargetAmount}},
		"target without date":   {func(d *budgets.Draft) { d.Target = budgets.Target{Kind: budgets.ByDate, Amount: usd(5)} }, []string{budgets.ProblemTargetDate}},
		"unknown goal":          {func(d *budgets.Draft) { d.Target = budgets.Target{Kind: budgets.ByDate, GoalID: "gone"} }, []string{budgets.ProblemGoal}},
	} {
		t.Run(name, func(t *testing.T) {
			d := draft("travel", 100)
			d.Custom = map[string]any{"why": "rest"}
			test.change(&d)
			before := f.Store.Dump()
			added, err := api.Add(t.Context(), d)
			if !reflect.DeepEqual(codes(err), test.want) || (err == nil) != (test.want == nil) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if said := kerneltest.Sentences(t, err); name == "no currency" && !reflect.DeepEqual(said, []string{"Enter the amount in USD."}) {
				t.Errorf("says %q", said)
			}
			if err != nil && !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("a rejected budget was saved")
			}
			if err == nil {
				if _, err := f.Undo(t.Context(), added.Receipt); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestEditAmountCountsFromTheViewedPeriod(t *testing.T) {
	_, api := household(t)
	edit := func(month time.Month, amount int64) {
		t.Helper()
		f := form(t, api, "groceries-budget", date(month, 5))
		f.Amount = usd(amount)
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: f.Draft, Stamp: f.Stamp}); err != nil {
			t.Fatal(err)
		}
	}
	edit(time.April, 50000)
	for month, want := range map[time.Month]int64{time.February: 40000, time.March: 40000, time.April: 50000, time.June: 50000} {
		if got := amount(t, api, "groceries-budget", month); got != want {
			t.Errorf("%s: got %d, want %d", month, got, want)
		}
	}
	// The old code compared with the standing amount, which April had already changed.
	edit(time.March, 50000)
	if got := amount(t, api, "groceries-budget", time.March); got != 50000 {
		t.Errorf("setting March to April's amount changed nothing: %d", got)
	}
	if got := amount(t, api, "groceries-budget", time.February); got != 40000 {
		t.Errorf("February changed to %d", got)
	}
}

func TestEditDetailsKeepsPlannedAmounts(t *testing.T) {
	f, api := household(t)
	april := form(t, api, "groceries-budget", date(time.April, 1))
	april.Amount = usd(55000)
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: april.Draft, Stamp: april.Stamp}); err != nil {
		t.Fatal(err)
	}
	march := form(t, api, "groceries-budget", time.Time{})
	march.Note, march.CarryOver, march.CarryPeriods, march.OwnerID = " Weekly shop ", true, 2, "ana"
	march.Target = budgets.Target{Kind: budgets.ByDate, Amount: usd(90000), Date: date(time.December, 24)}
	edit := budgets.Edit{Draft: march.Draft, Stamp: march.Stamp}
	if _, err := api.Edit(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	b := stored(t, f, "groceries-budget")
	if b.Notes != "Weekly shop" || b.Scope != domain.ScopeIndividual || !b.RolloverStart.Equal(date(time.March, 1)) || !b.TargetDate.Equal(date(time.December, 24)) {
		t.Errorf("got %+v", b)
	}
	if since := form(t, api, "groceries-budget", time.Time{}).CarriesFrom; !since.Equal(date(time.March, 1)) {
		t.Errorf("it carries over since %s", since)
	}
	if amount(t, api, "groceries-budget", time.March) != 40000 || amount(t, api, "groceries-budget", time.April) != 55000 {
		t.Error("an edit that did not touch the amount changed it")
	}
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form: got %v, want ErrConflict", err)
	}
	edit.ID = "gone"
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a deleted budget: got %v, want ErrNotFound", err)
	}
}

func TestEditPeriodKeepsMovedMoney(t *testing.T) {
	f, api := household(t)
	cover := budgets.Cover{Moves: []budgets.Move{{ToID: "dining-budget", Stamp: form(t, api, "dining-budget", time.Time{}).Stamp, From: map[string]money.Money{"fun-budget": usd(6000)}}}}
	if _, err := api.Cover(t.Context(), cover); err != nil {
		t.Fatal(err)
	}
	dining := form(t, api, "dining-budget", time.Time{})
	dining.Period, dining.Amount = budgets.Quarterly, usd(60000)
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: dining.Draft, Stamp: dining.Stamp}); err != nil {
		t.Fatal(err)
	}
	b := stored(t, f, "dining-budget")
	if b.PeriodBoosts["2026-03-01"] != 6000 || b.Period != domain.PeriodQuarterly || b.LimitHistory["2026-03-01"] != 60000 {
		t.Errorf("got %+v", b)
	}
	for name, change := range map[string]func(*budgets.Form){
		budgets.ProblemCurrency: func(d *budgets.Form) { d.Amount = money.New(100, "EUR") },
		budgets.ProblemAmount:   func(d *budgets.Form) { d.Amount = usd(0) },
	} {
		bad := form(t, api, "dining-budget", time.Time{})
		change(&bad)
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: bad.Draft, Stamp: bad.Stamp}); !reflect.DeepEqual(codes(err), []string{name}) {
			t.Errorf("got %v, want %s", err, name)
		}
	}
}

func TestRemoveLeavesNothingPointingAtTheBudget(t *testing.T) {
	f, api := household(t)
	dining, fun := stored(t, f, "dining-budget"), stored(t, f, "fun-budget")
	dining.RecurringCover = &domain.RecurringCover{AmountMinor: 5, Sources: []domain.CoverShare{{BudgetID: "groceries-budget"}, {BudgetID: "fun-budget"}}}
	fun.RecurringCover = &domain.RecurringCover{AmountMinor: 5, Sources: []domain.CoverShare{{BudgetID: "groceries-budget"}}}
	kerneltest.Seed(t, f, kernel.Budgets, dining, fun)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", TargetAmount: usd(50000), BudgetIDs: []string{"fun-budget", "groceries-budget"}})
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "t", RelatedType: domain.RelatedBudget, RelatedID: "groceries-budget"}, domain.Task{ID: "u"})
	before := f.Store.Dump()
	stamp := form(t, api, "groceries-budget", time.Time{}).Stamp
	receipt, err := api.Remove(t.Context(), "groceries-budget", stamp)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(stored(t, f, "dining-budget").RecurringCover.Sources); n != 1 || stored(t, f, "fun-budget").RecurringCover != nil {
		t.Error("a standing cover still takes money from the deleted budget")
	}
	if g := kerneltest.All(t, f, kernel.Goals)[0]; !reflect.DeepEqual(g.BudgetIDs, []string{"fun-budget"}) {
		t.Errorf("the goal has %v", g.BudgetIDs)
	}
	if task := kerneltest.All(t, f, kernel.Tasks)[0]; task.RelatedID != "" || task.RelatedType != domain.RelatedNone {
		t.Errorf("the to-do points at %q", task.RelatedID)
	}
	if n := len(kerneltest.All(t, f, kernel.Transactions)); n != 2 {
		t.Errorf("%d transactions are left, want 2", n)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not restore everything: %v", err)
	}
	if _, err := api.Remove(t.Context(), "groceries-budget", "old"); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v, want ErrConflict", err)
	}
}

func TestPauseCarryAndStandingCoverSettings(t *testing.T) {
	f, api := household(t)
	b := stored(t, f, "fun-budget")
	b.RecurringCover = &domain.RecurringCover{AmountMinor: 5}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	steps := map[string]func() (kernel.Receipt, error){
		"pause": func() (kernel.Receipt, error) { return api.PauseTarget(t.Context(), "fun-budget", true) },
		"carry": func() (kernel.Receipt, error) {
			return api.StartCarryOver(t.Context(), "fun-budget", date(time.February, 14))
		},
		"stop": func() (kernel.Receipt, error) { return api.StopStandingCover(t.Context(), "fun-budget") },
	}
	for name, step := range steps {
		if receipt, err := step(); err != nil || !receipt.Changed() {
			t.Fatalf("%s: %v", name, err)
		}
		if receipt, err := step(); err != nil || receipt.Changed() {
			t.Errorf("%s twice changed something: %v", name, err)
		}
	}
	got := form(t, api, "fun-budget", time.Time{})
	if !got.PausedUntil.Equal(date(time.April, 18)) || got.StandingCover || !got.CarriesFrom.IsZero() || !stored(t, f, "fun-budget").RolloverStart.Equal(date(time.February, 1)) {
		t.Errorf("got %+v", got)
	}
	if _, err := api.PauseTarget(t.Context(), "fun-budget", false); err != nil || !form(t, api, "fun-budget", time.Time{}).PausedUntil.IsZero() {
		t.Errorf("the target did not resume: %v", err)
	}
	if _, err := api.PauseTarget(t.Context(), "gone", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestFormsUseTheHouseholdsCalendarAndCurrency(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "old", Name: "Old", Period: domain.PeriodWeekly, Limit: money.Money{Amount: 700}})
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"weekStart":"monday"}`); err != nil {
			return err
		}
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"})
	}}); err != nil {
		t.Fatal(err)
	}
	if got := form(t, api, "old", time.Time{}); got.Amount != money.New(700, "EUR") {
		t.Errorf("got %v", got.Amount)
	}
	if _, err := api.StartCarryOver(t.Context(), "old", date(time.March, 18)); err != nil || !stored(t, f, "old").RolloverStart.Equal(date(time.March, 16)) {
		t.Errorf("the week starts on %v, %v", stored(t, f, "old").RolloverStart, err)
	}
	forms, err := api.Forms(t.Context(), time.Time{})
	if err != nil || len(forms) != 4 {
		t.Fatalf("got %d forms, %v", len(forms), err)
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", "{")
	// The forms open with the usual calendar. The app names the preferences, and saving stops.
	if forms, err := api.Forms(t.Context(), time.Time{}); err != nil || len(forms) != 4 {
		t.Errorf("unreadable preferences close the forms: %d, %v", len(forms), err)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	f, api := household(t)
	seen := form(t, api, "dining-budget", time.Time{})
	f.Identity.Become(domain.RoleViewer)
	before := f.Store.Dump()
	ctx := t.Context()
	receipts := map[string]error{}
	note := func(name string, err error) { receipts[name] = err }
	_, err := api.Add(ctx, draft("travel", 1))
	note("add", err)
	_, err = api.Edit(ctx, budgets.Edit{Draft: seen.Draft, Stamp: seen.Stamp})
	note("edit", err)
	_, err = api.Remove(ctx, seen.ID, seen.Stamp)
	note("remove", err)
	_, err = api.SavePlan(ctx, budgets.Plan{New: []budgets.Draft{draft("travel", 1)}})
	note("plan", err)
	_, err = api.AdjustAll(ctx, budgets.Adjustment{Hundredths: 100})
	note("adjust", err)
	_, err = api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(1)})
	note("raise", err)
	_, err = api.Release(ctx, seen.ID, seen.Stamp, time.Time{})
	note("release", err)
	_, err = api.CopyRaises(ctx, time.Time{}, nil)
	note("copy", err)
	_, err = api.Cover(ctx, budgets.Cover{})
	note("cover", err)
	_, err = api.ApplyStandingCovers(ctx)
	note("standing", err)
	_, err = api.StopStandingCover(ctx, seen.ID)
	note("stop", err)
	_, err = api.PauseTarget(ctx, seen.ID, true)
	note("pause", err)
	_, err = api.StartCarryOver(ctx, seen.ID, time.Time{})
	note("carry", err)
	_, err = api.SetLeftoverRule(ctx, budgets.LeftoverRule{})
	note("leftoverRule", err)
	_, err = api.MoveLeftover(ctx, budgets.MoveLeftover{Month: date(time.February, 1), Amount: usd(1)})
	note("moveLeftover", err)
	_, err = api.SkipLeftover(ctx, "", date(time.February, 1))
	note("skipLeftover", err)
	_, err = api.SetIncome(ctx, budgets.Income{Kind: budgets.AllIncome, Months: 1})
	note("income", err)
	_, err = api.RemoveIncome(ctx)
	note("removeIncome", err)
	_, err = api.SetPoolLeftover(ctx, true)
	note("poolLeftover", err)
	_, err = api.SetMethod(ctx, budgets.Flex)
	note("method", err)
	_, err = api.SetFlexAmount(ctx, budgets.FlexAmount{Amount: usd(1), ForGood: true})
	note("flex", err)
	_, err = api.Classify(ctx, nil)
	note("classify", err)
	_, err = api.SetMonthlySavings(ctx, "a", usd(1))
	note("savings", err)
	_, err = api.SpreadSavings(ctx, budgets.Spread{})
	note("spread", err)
	_, err = api.MatchGoal(ctx, "g", usd(1))
	note("goal", err)
	for name, err := range receipts {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: got %v, want ErrForbidden", name, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a viewer changed the dataset")
	}
}
