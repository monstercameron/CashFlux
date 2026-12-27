// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestYear(t *testing.T) {
	for name, c := range map[string]struct {
		opening, in, out int64
		less             string
		state            YearState
		end, change      int64
		tried            int64
		most             bool
		below            time.Time
	}{
		"up":         {opening: 1000, in: 3000, out: 2000, state: YearUp, end: 16000, change: 12000},
		"less":       {opening: 1000, in: 3000, out: 2000, less: "500", state: YearUp, end: 16000, change: 12000, tried: 22000},
		"all of it":  {opening: 1000, in: 3000, out: 2000, less: "2500", state: YearUp, end: 16000, change: 12000, tried: 40000, most: true},
		"same":       {opening: 1000, in: 2000, out: 2000, state: YearSame, end: 1000},
		"down":       {opening: 9000, in: 2000, out: 2100, state: YearDown, end: 7500, change: 1200},
		"below zero": {opening: 1000, in: 2000, out: 2100, state: YearBelowZero, end: -500, change: 1200, below: day(11, 1)},
		"in the red": {opening: -9000, in: 2100, out: 2000, state: YearUp, end: -7500, change: 1200},
		"nothing in": {opening: 9000, out: 100, less: "nonsense", state: YearDown, end: 7500, change: 1200},
	} {
		t.Run(name, func(t *testing.T) {
			_, api := months(t, c.opening*100, c.in*100, c.out*100)
			got := must(api.Year(t.Context(), c.less))(t)
			if got.State != c.state || got.End != (DayAmount{day(15, 31), usd(c.end * 100)}) || got.Change != usd(c.change*100) || !got.BelowFrom.Equal(c.below) {
				t.Errorf("%s: %v, %v, below from %s", got.State, got.End, got.Change, got.BelowFrom)
			}
			if len(got.Usual) != 12 || len(got.Past) != 4 || got.Past[3] != (DayAmount{day(3, 18), got.Now.Amount}) || !got.Past[0].Day.Equal(day(1, 0)) || got.Inflation != 300 || got.Real == nil {
				t.Errorf("%+v", got)
			}
			if (got.Tried != nil) != (c.tried != 0) {
				t.Fatalf("tried %+v", got.Tried)
			}
			if got.Tried != nil && (got.Tried.End.Amount != usd(c.tried*100) || got.Tried.More.Amount != (c.tried-c.end)*100 || (got.Tried.Most != nil) != c.most) {
				t.Errorf("tried %+v", got.Tried)
			}
		})
	}
}

func TestYearInTodaysMoney(t *testing.T) {
	f, api := usual(t)
	if got := must(api.Year(t.Context(), ""))(t); *got.Real != usd(1553398) { // 16,000 / 1.03
		t.Errorf("%v", got.Real)
	}
	value(t, f, kernel.SettingValues, inflationKey, "0")
	if got := must(api.Year(t.Context(), ""))(t); got.Real != nil || got.Inflation != 0 {
		t.Errorf("%v at %d", got.Real, got.Inflation)
	}
	value(t, f, kernel.SettingValues, inflationKey, "a lot")
	if got := must(api.Year(t.Context(), ""))(t); got.Inflation != 300 {
		t.Errorf("%d", got.Inflation)
	}
}

func TestYearWithLittleToSay(t *testing.T) {
	f, api := setup(t, account("gbp", domain.TypeChecking, money.New(100, "GBP")))
	if got := must(api.Year(t.Context(), ""))(t); got.State != YearNoAccount || !slices.Equal(got.Missing, []string{"GBP"}) || got.Past != nil {
		t.Errorf("%+v", got)
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("chk", domain.TypeChecking, usd(500)))
	kerneltest.Seed(t, f, kernel.Transactions, row("one", day(2, 14), -100))
	got := must(api.Year(t.Context(), ""))(t)
	if got.State != YearNoPace || !got.Ready.Equal(day(4, 1)) || got.Pace != nil || got.Now.Amount != usd(400) || !slices.Equal(got.Missing, []string{"GBP"}) {
		t.Errorf("%+v", got)
	}
}

func draft(id string, change func(*PlanDraft)) PlanDraft {
	d := PlanDraft{ID: id, Name: " " + id + " ", StartsWith: StartAmount, Amount: some(usd(1000000)), From: day(4, 9), To: day(15, 1), Monthly: some(usd(100000)), Spends: true}
	if change != nil {
		change(&d)
	}
	return d
}

func once(id string, on time.Time, minor int64) Once {
	return Once{ID: id, Name: id, Amount: some(usd(max(minor, -minor))), GoesOut: minor < 0, Day: on}
}

func TestPlans(t *testing.T) {
	for name, c := range map[string]struct {
		change  func(*PlanDraft)
		state   PlanState
		end     int64
		runsOut time.Time
	}{
		"short":       {state: PlanShort, end: -2000, runsOut: day(14, 1)},
		"to the cent": {change: func(d *PlanDraft) { d.Once = []Once{once("bonus", day(6, 15), 200000)} }, state: PlanLasts, end: 0},
		"dips": {change: func(d *PlanDraft) {
			d.Once = []Once{once("car", day(4, 30), -1000000), once("sold", day(15, 31), 1500000)}
		}, state: PlanDips, end: 3000, runsOut: day(4, 1)},
		"only one":      {change: func(d *PlanDraft) { d.Monthly, d.Once = nil, []Once{once("car", day(5, 1), -250000)} }, state: PlanLasts, end: 7500},
		"money comes":   {change: func(d *PlanDraft) { d.Spends = false }, state: PlanLasts, end: 22000},
		"a raise later": {change: func(d *PlanDraft) { d.Spends, d.Growth, d.To = false, some(1000), day(16, 5) }, state: PlanLasts, end: 23100},
		"a debt":        {change: func(d *PlanDraft) { d.Amount, d.Spends = some(usd(-500000)), false }, state: PlanDips, end: 7000, runsOut: day(4, 1)},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, account("chk", domain.TypeChecking, usd(5)))
			d := draft("trip", c.change)
			for range 2 { // Sending it again changes nothing.
				if _, err := api.AddPlan(t.Context(), d); err != nil {
					t.Fatal(err)
				}
			}
			got := must(api.Plan(t.Context(), "trip"))(t)
			if got.Name != "trip" || got.State != c.state || got.End.Amount != usd(c.end*100) || !got.RunsOut.Equal(c.runsOut) || (got.Short != nil) != (c.end < 0) {
				t.Errorf("%+v", got.PlanRow)
			}
			if got.Start != (DayAmount{day(4, 1), *d.Amount}) || got.Undated || got.Household || got.Compared != nil || got.Usual != nil || len(got.Once) != len(d.Once) || !got.CanEdit {
				t.Errorf("%+v", got)
			}
			if rows := must(api.Year(t.Context(), ""))(t).Plans; len(rows) != 1 || !reflect.DeepEqual(rows[0], got.PlanRow) {
				t.Errorf("rows %+v", rows)
			}
			// The form has what was typed, and saving it changes nothing.
			form := must(api.PlanForm(t.Context(), "trip"))(t)
			before := read(t, f, "trip")
			if _, err := api.EditPlan(t.Context(), form.PlanEdit); err != nil {
				t.Fatal(err)
			}
			if after := read(t, f, "trip"); !reflect.DeepEqual(before, after) {
				t.Errorf("%+v became %+v", before, after)
			}
		})
	}
}

func read(t *testing.T, f *kerneltest.Fixture, id string) domain.Plan {
	t.Helper()
	plan, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Plan, error) { return kernel.Require(r, kernel.Plans, id) })
	return must(plan, err)(t)
}

// A year brings the percentage that was typed (#687).
func TestAPlanEarnsItsReturn(t *testing.T) {
	_, api := setup(t, account("chk", domain.TypeChecking, usd(5)))
	d := draft("nest", func(d *PlanDraft) {
		d.Amount, d.Monthly, d.Return, d.Once = some(usd(100000000)), nil, some(1200), []Once{once("fee", day(15, 31), -1)}
	})
	if _, err := api.AddPlan(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	got := must(api.Plan(t.Context(), "nest"))(t)
	if end := got.End.Amount.Amount; end < 111999980 || end > 112000020 || got.Return != 1200 {
		t.Errorf("%d", end)
	}
}

func TestPlansOfTheHousehold(t *testing.T) {
	_, api := usual(t)
	for _, c := range []struct {
		id     string
		change func(*PlanDraft)
		start  DayAmount
		first  DayAmount
		end    int64
		way    Way
		by     int64
	}{
		// $1,000 are kept and $500 spent on top.
		{"next", nil, DayAmount{day(4, 1), usd(400000)}, DayAmount{day(4, 30), usd(450000)}, 1000000, Less, 600000},
		{"same", func(d *PlanDraft) { d.Once = []Once{once("in", day(9, 1), 600000)} }, DayAmount{day(4, 1), usd(400000)}, DayAmount{day(4, 30), usd(450000)}, 1600000, Same, 0},
		// Two usual months pass before it begins.
		{"later", func(d *PlanDraft) { d.From, d.Spends = day(6, 1), false }, DayAmount{day(6, 1), usd(600000)}, DayAmount{day(6, 30), usd(750000)}, 2100000, More, 500000},
		// January and February are as they were, and March has what was entered for it only.
		{"begun", func(d *PlanDraft) {
			d.From, d.To = day(1, 1), day(4, 1)
			d.Once = []Once{once("gone", day(3, 2), -77700), once("soon", day(3, 30), -10000)}
		}, DayAmount{day(1, 1), usd(200000)}, DayAmount{day(1, 31), usd(300000)}, 390000, Less, 110000},
	} {
		d := draft(c.id, func(d *PlanDraft) { d.StartsWith, d.Amount, d.Monthly = StartHousehold, nil, some(usd(50000)) })
		if c.change != nil {
			c.change(&d)
		}
		if _, err := api.AddPlan(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		got := must(api.Plan(t.Context(), c.id))(t)
		if !got.Household || got.Start != c.start || got.Days[0] != c.first || got.End.Amount != usd(c.end) || len(got.Usual) != len(got.Days) {
			t.Errorf("%s: %+v", c.id, got)
		}
		if got.Compared == nil || *got.Compared != (Compared{Way: c.way, By: usd(c.by)}) {
			t.Errorf("%s: compared %+v", c.id, got.Compared)
		}
	}
}

func TestPlansOfOlderVersions(t *testing.T) {
	f, api := setup(t, account("chk", domain.TypeChecking, usd(100000)))
	kerneltest.Seed(t, f, kernel.Plans,
		domain.Plan{ID: "old", Name: "Old", HorizonMonths: 6, StartBalance: 1000, Items: []domain.PlanItem{
			{ID: "a", Label: "Pay", Kind: domain.PlanItemRecurring, Amount: 300, AnnualGrowthPct: 2.345}, {ID: "b", Label: "Food", Kind: domain.PlanItemRecurring, Amount: -100},
			{ID: "c", Label: "Car", Kind: domain.PlanItemOneTime, Amount: -500, Month: 3}}},
		domain.Plan{ID: "odd", Name: "Odd", HorizonMonths: 6, StartBalance: 1000, AnnualReturnPct: -150})
	got := must(api.Plan(t.Context(), "old"))(t)
	if !got.Undated || got.Start.Day != day(3, 1) || got.End != (DayAmount{day(8, 31), usd(1700)}) || got.Monthly != usd(200) || got.Growth != 235 || !got.Once[0].Day.Equal(day(5, 1)) {
		t.Errorf("%+v", got)
	}
	if rows := must(api.Year(t.Context(), ""))(t).Plans; len(rows) != 2 || rows[0].State != PlanUnknown || rows[1].ID != "old" {
		t.Errorf("%+v", rows)
	}
	// Giving it a first month keeps its items and the decimals of its percentages.
	form := must(api.PlanForm(t.Context(), "old"))(t)
	if !form.From.Equal(day(3, 1)) || !form.To.Equal(day(8, 31)) || form.StartsWith != StartAmount {
		t.Errorf("%+v", form)
	}
	if _, err := api.EditPlan(t.Context(), form.PlanEdit); err != nil {
		t.Fatal(err)
	}
	if after := read(t, f, "old"); !after.From.Equal(day(3, 1)) || len(after.Items) != 3 || after.Items[0].AnnualGrowthPct != 2.345 {
		t.Errorf("%+v", after)
	}
	// Another amount takes the place of all that came back each month.
	form = must(api.PlanForm(t.Context(), "old"))(t)
	form.Monthly, form.Spends = some(usd(50)), true
	if _, err := api.EditPlan(t.Context(), form.PlanEdit); err != nil {
		t.Fatal(err)
	}
	if after := read(t, f, "old"); len(after.Items) != 2 || after.Items[0].ID != "a" || after.Items[0].Amount != -50 {
		t.Errorf("%+v", after)
	}
}

func TestPlansOrderRunsOutSoonestFirst(t *testing.T) {
	_, api := setup(t, account("chk", domain.TypeChecking, usd(100000)))
	for _, d := range []PlanDraft{
		draft("safe", func(d *PlanDraft) { d.Name = "A-Safe plan"; d.Amount = some(usd(500000)); d.Spends = false }),
		draft("later", func(d *PlanDraft) {
			d.Name = "B-Runs out later"
			d.Amount = some(usd(600000))
			d.Monthly = some(usd(100000))
			d.Spends = true
		}),
		draft("soon", func(d *PlanDraft) {
			d.Name = "Z-Runs out soonest"
			d.Amount = some(usd(200000))
			d.Monthly = some(usd(150000))
			d.Spends = true
		}),
	} {
		if _, err := api.AddPlan(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	rows := must(api.Year(t.Context(), ""))(t).Plans
	if len(rows) != 3 {
		t.Fatalf("got %d plans, want 3", len(rows))
	}
	got := []string{rows[0].ID, rows[1].ID, rows[2].ID}
	want := []string{"soon", "later", "safe"}
	if !slices.Equal(got, want) {
		t.Fatalf("plan order = %v, want %v (runsOut: %v, %v, %v)", got, want, rows[0].RunsOut, rows[1].RunsOut, rows[2].RunsOut)
	}
}

func TestPlanForms(t *testing.T) {
	closed := account("closed", domain.TypeChecking, usd(5))
	closed.Archived = true
	_, api := setup(t, account("eur", domain.TypeSavings, money.New(1000, "EUR")), account("chk", domain.TypeChecking, usd(100)), account("gbp", domain.TypeCash, money.New(7, "GBP")), closed, account("car", domain.TypeLoan, usd(-5)))
	form := must(api.PlanForm(t.Context(), ""))(t)
	want := []Start{{"chk", "The chk", usd(100)}, {"eur", "The eur", money.New(1000, "EUR")}, {"gbp", "The gbp", money.New(7, "GBP")}}
	if form.ID != "" || form.StartsWith != StartHousehold || !form.From.Equal(day(4, 1)) || !form.To.Equal(day(15, 31)) || form.Currency != "USD" || !slices.Equal(form.Starts, want) {
		t.Errorf("%+v", form)
	}
	if _, err := api.AddPlan(t.Context(), draft("euros", func(d *PlanDraft) { d.StartsWith = "eur" })); err != nil {
		t.Fatal(err)
	}
	if got := must(api.Plan(t.Context(), "euros"))(t); got.Start.Amount != usd(1250) || got.Household {
		t.Errorf("%+v", got)
	}
}

func TestPlanProblems(t *testing.T) {
	_, api := setup(t, account("chk", domain.TypeChecking, usd(5)), account("gbp", domain.TypeChecking, money.New(5, "GBP")))
	for name, c := range map[string]struct {
		change      func(*PlanDraft)
		field, code string
	}{
		"no name":       {func(d *PlanDraft) { d.Name = " " }, "name", ProblemName},
		"no amount":     {func(d *PlanDraft) { d.Amount = nil }, "amount", ProblemAmount},
		"euros":         {func(d *PlanDraft) { d.Amount = some(money.New(5, "EUR")) }, "amount", ProblemCurrency},
		"no account":    {func(d *PlanDraft) { d.StartsWith = "gone" }, "startsWith", ProblemStart},
		"no rate":       {func(d *PlanDraft) { d.StartsWith = "gbp" }, "startsWith", ProblemRate},
		"no month":      {func(d *PlanDraft) { d.From = time.Time{} }, "from", ProblemMonth},
		"no last month": {func(d *PlanDraft) { d.To = time.Time{} }, "to", ProblemMonth},
		"far away":      {func(d *PlanDraft) { d.From = day(3, 1).AddDate(51, 0, 0) }, "from", ProblemMonth},
		"backwards":     {func(d *PlanDraft) { d.To = day(3, 1) }, "to", ProblemOrder},
		"too long":      {func(d *PlanDraft) { d.To = d.From.AddDate(50, 0, 0) }, "to", ProblemLong},
		"nothing in it": {func(d *PlanDraft) { d.Monthly = nil }, "monthly", ProblemEmpty},
		"below zero":    {func(d *PlanDraft) { d.Monthly = some(usd(-1)) }, "monthly", ProblemAmount},
		"euros a month": {func(d *PlanDraft) { d.Monthly = some(money.New(5, "EUR")) }, "monthly", ProblemCurrency},
		"growth":        {func(d *PlanDraft) { d.Growth = some(10001) }, "growth", ProblemPercent},
		"return":        {func(d *PlanDraft) { d.Return = some(-10000) }, "return", ProblemPercent},
		"too large":     {func(d *PlanDraft) { d.Amount, d.Spends = some(usd(math.MaxInt64)), false }, "monthly", ProblemTooLarge},
		"once: name":    {func(d *PlanDraft) { d.Once = []Once{{ID: "x", Amount: some(usd(5)), Day: day(5, 1)}} }, "once.x.name", ProblemName},
		"once: amount":  {func(d *PlanDraft) { d.Once = []Once{once("x", day(5, 1), 0)} }, "once.x.amount", ProblemAmount},
		"once: currency": {func(d *PlanDraft) {
			d.Once = []Once{{ID: "x", Name: "x", Amount: some(money.New(5, "EUR")), Day: day(5, 1)}}
		}, "once.x.amount", ProblemCurrency},
		"once: outside": {func(d *PlanDraft) { d.Once = []Once{once("x", day(3, 31), 5)} }, "once.x.day", ProblemOutside},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := api.AddPlan(t.Context(), draft("p", c.change))
			refused(t, err, c.field, c.code)
		})
	}
	if _, err := api.AddPlan(t.Context(), draft("p", func(d *PlanDraft) { d.Once = []Once{once("x", day(5, 1), 5), once("x", day(5, 1), 5)} })); err == nil {
		t.Error("two amounts with the same id")
	}
}

func TestPlanCommandsFail(t *testing.T) {
	f, api := setup(t, account("chk", domain.TypeChecking, usd(5)))
	if _, err := api.AddPlan(t.Context(), draft("trip", nil)); err != nil {
		t.Fatal(err)
	}
	form := must(api.PlanForm(t.Context(), "trip"))(t)
	form.Name = "Another"
	if _, err := api.EditPlan(t.Context(), form.PlanEdit); err != nil {
		t.Fatal(err)
	}
	if _, err := api.EditPlan(t.Context(), form.PlanEdit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an old stamp: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RemovePlan(t.Context(), "trip"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if must(api.Plan(t.Context(), "trip"))(t).CanEdit {
		t.Error("a viewer can edit")
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := api.RemovePlan(t.Context(), "trip"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"remove": second(api.RemovePlan(t.Context(), "trip")), "read": second(api.Plan(t.Context(), "trip")),
		"form": second(api.PlanForm(t.Context(), "trip")), "edit": second(api.EditPlan(t.Context(), form.PlanEdit)),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every query and command works cleanly on an empty household, refuses a viewer without changing
// anything, and restores the exact dataset on Undo (#345).
func TestCommandsUndoViewerAndEmptyHousehold(t *testing.T) {
	// 1. Completely empty household (no accounts, transactions, plans, or settings).
	f := kerneltest.New(t)
	api := New(f.Kernel)
	if got := must(api.Cash(t.Context(), 60))(t); got.State != CashNoAccount || !got.CanEdit {
		t.Errorf("empty cash: %+v", got)
	}
	if got := must(api.Purchase(t.Context(), PurchaseTry{Price: "100", Month: day(6, 1)}))(t); got.State != PurchaseNoAccount || !got.CanEdit {
		t.Errorf("empty purchase: %+v", got)
	}
	if got := must(api.Year(t.Context(), "100"))(t); got.State != YearNoAccount || len(got.Plans) != 0 || !got.CanEdit {
		t.Errorf("empty year: %+v", got)
	}
	if got := must(api.Retirement(t.Context(), nil))(t); got.State != RetirementNoAccount || !got.CanEdit {
		t.Errorf("empty retirement: %+v", got)
	}
	if got := must(api.PlanForm(t.Context(), ""))(t); got.Currency != "USD" || len(got.Starts) != 0 || got.StartsWith != StartHousehold {
		t.Errorf("empty form: %+v", got)
	}
	if _, err := api.Plan(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty plan: %v", err)
	}
	before := f.Store.Dump()
	if _, err := api.AddPlan(t.Context(), draft("trip", func(d *PlanDraft) { d.ID = "" })); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("empty id: %v", err)
	}
	if _, err := api.SetRetirement(t.Context(), Assumptions{Year: some(2040)}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("stale stamp on empty household: %v", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("failed commands changed the empty household")
	}

	// 2. Undo on AddPlan, EditPlan, RemovePlan, and SetRetirement (both setting and clearing inflation).
	undoCheck := func(name string, run func() (kernel.Receipt, error)) {
		t.Helper()
		snap := f.Store.Dump()
		receipt, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if reflect.DeepEqual(f.Store.Dump(), snap) {
			t.Fatalf("%s did not change the store", name)
		}
		if _, err := f.Undo(t.Context(), receipt); err != nil {
			t.Fatalf("%s undo: %v", name, err)
		}
		if !reflect.DeepEqual(f.Store.Dump(), snap) {
			t.Errorf("%s undo did not restore the store", name)
		}
	}
	undoCheck("AddPlan", func() (kernel.Receipt, error) { return api.AddPlan(t.Context(), draft("trip", nil)) })
	if _, err := api.AddPlan(t.Context(), draft("trip", nil)); err != nil {
		t.Fatal(err)
	}
	form := must(api.PlanForm(t.Context(), "trip"))(t)
	form.Name = "Renamed"
	undoCheck("EditPlan", func() (kernel.Receipt, error) { return api.EditPlan(t.Context(), form.PlanEdit) })
	undoCheck("RemovePlan", func() (kernel.Receipt, error) { return api.RemovePlan(t.Context(), "trip") })

	kerneltest.Seed(t, f, kernel.Accounts, pension(10000000))
	ret := must(api.Retirement(t.Context(), nil))(t)
	wanted := Assumptions{Stamp: ret.Saved.Stamp, Year: some(2045), Added: some(usd(500000)), Spent: some(usd(3000000)), Return: some(600), Inflation: some(250)}
	undoCheck("SetRetirement", func() (kernel.Receipt, error) { return api.SetRetirement(t.Context(), wanted) })
	if _, err := api.SetRetirement(t.Context(), wanted); err != nil {
		t.Fatal(err)
	}
	ret = must(api.Retirement(t.Context(), nil))(t)
	undoCheck("SetRetirement clear inflation", func() (kernel.Receipt, error) {
		return api.SetRetirement(t.Context(), Assumptions{Stamp: ret.Saved.Stamp})
	})

	// 3. Viewer without rights: every command is refused with ErrForbidden and leaves the store intact;
	// every read and try succeeds with CanEdit false.
	f.Identity.Become(domain.RoleViewer)
	snap := f.Store.Dump()
	for name, err := range map[string]error{
		"AddPlan":       second(api.AddPlan(t.Context(), draft("other", nil))),
		"EditPlan":      second(api.EditPlan(t.Context(), form.PlanEdit)),
		"RemovePlan":    second(api.RemovePlan(t.Context(), "trip")),
		"SetRetirement": second(api.SetRetirement(t.Context(), ret.Saved)),
	} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer %s: %v, want ErrForbidden", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), snap) {
		t.Error("a viewer changed the store")
	}
	if must(api.Cash(t.Context(), 60))(t).CanEdit || must(api.Purchase(t.Context(), PurchaseTry{Price: "50"}))(t).CanEdit ||
		must(api.Year(t.Context(), "50"))(t).CanEdit || must(api.Plan(t.Context(), "trip"))(t).CanEdit ||
		must(api.Retirement(t.Context(), &wanted))(t).CanEdit {
		t.Error("a viewer saw CanEdit true")
	}
	_ = must(api.PlanForm(t.Context(), "trip"))(t)
}

func second[T any](_ T, err error) error { return err }
