// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/tasksuggest"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// flagOver is an automation of these tests that adds a to-do for every budget that is over.
const flagOver = "test-flag-over"

// judged is what the pages say about the budgets that limit spending.
type judged struct {
	Over map[string]money.Money // by how much, in the currency of the budget
	Near map[string]money.Money // what is left
	Used map[string]int         // in whole percent, of every one
	Gone map[string]money.Money // what is spent and paid by transfer, of every one
}

// onEveryPage reads the budgets from Budgets and holds every other page against them.
func onEveryPage(t *testing.T, k *kernel.Kernel, about string) judged {
	t.Helper()
	ctx := t.Context()
	page := answered(budgets.New(k).Page(ctx, budgets.View{}))(t)
	want, names, saving := judged{map[string]money.Money{}, map[string]money.Money{}, map[string]int{}, map[string]money.Money{}}, map[string]string{}, map[string]bool{}
	for _, line := range page.Budgets {
		if saving[line.ID] = line.Saving || line.TrackingOnly; saving[line.ID] {
			continue
		}
		names[line.ID], want.Used[line.ID], want.Gone[line.ID] = line.Name, line.Percent, line.Gone()
		if used := budgeting.PercentSpent(line.Gone(), line.Limit); used != line.Percent {
			t.Errorf("%s, Budgets: %v of %v is gone from %s, which is %d%%, and it says %d%%", about, line.Gone(), line.Limit, line.Name, used, line.Percent)
		}
		switch {
		case line.Standing == budgets.OverLimit:
			want.Over[line.ID] = line.By
		case line.Group() == budgets.NeedsLook:
			want.Near[line.ID] = line.LeftAfterTransfer()
		}
	}
	same := func(where string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s, %s:\n got %v\nwant %v", about, where, got, want)
		}
	}
	var all []domain.Budget
	var rates currency.Rates
	answered(kernel.Query(ctx, k, func(r kernel.Reader) (struct{}, error) {
		household, err := kernel.Settings(r)
		if err != nil {
			return struct{}{}, err
		}
		rates = currency.Rates{Base: household.BaseCurrency, Rates: household.FXRates, TwoDecimals: household.TwoDecimals}
		all, err = kernel.List(r, kernel.Budgets)
		return struct{}{}, err
	}))(t)
	inBase := func(amount money.Money) money.Money { return answered(rates.Convert(amount, rates.Base))(t) }
	overInBase := map[string]money.Money{}
	for id, by := range want.Over {
		overInBase[id] = inBase(by)
	}

	// Home: the tile and what needs attention.
	home := answered(dashboard.New(k).Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}}))(t)
	same("Home, how many are over and need a look", []int{home.Tiles.Budgets.Over, home.Tiles.Budgets.Look}, []int{len(want.Over), len(want.Near)})
	for _, row := range home.Tiles.Budgets.Rows {
		if saving[row.ID] {
			continue
		}
		same("Home, percent of "+row.Name, row.Percent, want.Used[row.ID])
		same("Home, gone from "+row.Name, row.Spent, want.Gone[row.ID])
		if by, over := want.Over[row.ID]; over != (row.State == budgeting.StateOver) || over && row.Lacking != by {
			t.Errorf("%s, Home: %s is %s by %v, want %v", about, row.Name, row.State, row.Lacking, by)
		}
	}
	needs := judged{Over: map[string]money.Money{}, Near: map[string]money.Money{}}
	for _, need := range home.Needs {
		switch need.Kind {
		case dashboard.NeedOver:
			needs.Over[need.RecordID] = need.Amount
		case dashboard.NeedNear:
			needs.Near[need.RecordID] = need.Amount
		}
	}
	same("Home, needs of budgets that are over", needs.Over, want.Over)
	same("Home, needs of budgets that are near", needs.Near, want.Near)

	// Health: "Budgets kept".
	score := answered(health.New(k).Page(ctx))(t)
	if score.Budgets == nil || score.Budgets.Last {
		t.Fatalf("%s: Health does not judge the budgets of this month: %+v", about, score.Budgets)
	}
	kept := map[string]money.Money{}
	for _, over := range score.Budgets.Over {
		kept[over.ID] = over.Amount
	}
	same("Health", kept, overInBase)
	same("Health, how many are kept", []int{score.Budgets.Kept, score.Budgets.Count}, []int{len(want.Used) - len(want.Over), len(want.Used)})

	// Notifications.
	alerts := judged{Over: map[string]money.Money{}, Near: map[string]money.Money{}}
	for _, alert := range answered(notifications.New(k).Preview(ctx, notify.RuleBudget))(t) {
		for id := range names {
			switch {
			case strings.Contains(alert.ID, id+":over@"):
				alerts.Over[id] = *alert.Amount
			case strings.Contains(alert.ID, id+":near@"):
				alerts.Near[id] = *alert.Amount
			}
		}
	}
	same("Notifications, over", alerts.Over, want.Over)
	same("Notifications, near", alerts.Near, want.Near)

	// Studio: the list of budgets, and the figures that formulas use.
	made := studio.New(k, studio.Deeds{})
	list := answered(made.Preview(ctx, studio.Draft{ID: "t", Kind: studio.Records, List: studio.List{Of: studio.Budgets, Rows: 10}}, studio.View{}))(t)
	if len(list.Rows) == 0 {
		t.Fatalf("%s: Studio lists no budget: %+v", about, list)
	}
	for _, row := range list.Rows {
		if saving[row.ID] {
			continue
		}
		same("Studio, percent of "+row.Title, row.Used, want.Used[row.ID])
		same("Studio, gone from "+row.Title, *row.Amount, want.Gone[row.ID])
		if by, over := want.Over[row.ID]; over && answered(row.Amount.Sub(*row.Of))(t) != by {
			t.Errorf("%s, Studio: %v of %v is spent from %s, and it is over by %v", about, row.Amount, row.Of, row.Title, by)
		}
	}
	for _, base := range engineenv.BudgetVarBases(all) {
		if _, limits := want.Used[base.Budget.ID]; !limits {
			continue
		}
		by, over := overInBase[base.Budget.ID]
		if !over {
			by = money.Zero(rates.Base)
		}
		checked := answered(made.Check(ctx, base.Prefix+"over"))(t)
		if checked.Problem != nil || checked.Value == nil || checked.Value.Money != by {
			t.Errorf("%s, Studio: %sover is %+v, want %v", about, base.Prefix, checked.Value, by)
		}
	}

	// To-dos: at most three budgets are looked at, and one with an open to-do is not suggested again.
	open := func() map[string]bool {
		out := map[string]bool{}
		for _, task := range answered(kernel.Query(ctx, k, func(r kernel.Reader) ([]domain.Task, error) { return kernel.List(r, kernel.Tasks) }))(t) {
			if _, limits := want.Used[task.RelatedID]; limits && task.RelatedType == domain.RelatedBudget && task.Status == domain.StatusOpen {
				out[task.RelatedID] = true
			}
		}
		return out
	}
	listed, suggested, already := open(), 0, 0
	for id := range want.Over {
		if listed[id] {
			already++
		}
	}
	for _, s := range answered(tasks.New(k).Suggestions(ctx))(t) {
		if s.Kind != tasksuggest.KindOverspentBudget {
			continue
		}
		if suggested++; want.Over[s.Link.ID].Amount <= 0 {
			t.Errorf("%s: a to-do is suggested for %s, which is not over", about, s.Name)
		}
	}
	if suggested > 3 || suggested < min(len(want.Over), 3)-already {
		t.Errorf("%s: %d to-dos are suggested for %d budgets that are over, %d of them with one", about, suggested, len(want.Over), already)
	}

	// The assistant, asked for each budget.
	talk := assistant.New(k)
	for id, name := range names {
		says := answered(talk.Answer(ctx, "how is the "+name+" budget"))(t)
		by, over := want.Over[id]
		if says[0].Kind == assistant.CannotSay && name == "Subscriptions" {
			continue // It takes the name for a question about subscriptions, and leaves it to the AI service.
		}
		if over != (says[0].Kind == assistant.SayBudgetOver) || over && says[0].Amount != by {
			t.Errorf("%s: the assistant says %+v about %s, which is over by %v", about, says[0], name, by)
		}
	}

	// Automations: one to-do for each budget that is over. The run is taken back.
	ran := answered(workflows.NewOld(k, nil).Run(ctx, "run-"+about, flagOver))(t)
	flagged := slices.Collect(maps.Keys(open()))
	for id := range listed {
		if _, over := want.Over[id]; !over {
			flagged = slices.DeleteFunc(flagged, func(other string) bool { return other == id })
		}
	}
	same("Automations", slices.Sorted(slices.Values(flagged)), slices.Sorted(maps.Keys(want.Over)))
	if len(ran.Changes) > 0 {
		answered(k.Undo(ctx, ran.Receipt))(t)
	}
	return want
}

// toldOver is an automation of these tests that tells when a budget goes over its limit.
const toldOver = "test-goes-over"

// timesTold is how often it started.
func timesTold(t *testing.T, k *kernel.Kernel) int {
	t.Helper()
	runs := answered(kernel.Query(t.Context(), k, func(r kernel.Reader) ([]workflow.Run, error) { return kernel.List(r, kernel.WorkflowRuns) }))(t)
	return len(slices.DeleteFunc(runs, func(run workflow.Run) bool { return run.WorkflowID != toldOver }))
}

// inCoverFormulas holds what a repeating cover takes for each budget against what it is over by, and other
// names against Studio. A cover settles the month that has ended, so it is read a month later and taken back.
func inCoverFormulas(t *testing.T, f *kerneltest.Fixture, code string, want map[string]money.Money) {
	t.Helper()
	now := f.Kernel.Now()
	defer f.Clock.Set(now)
	big := func(id string) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(5_000_000, code)}
	}
	for i, formula := range []string{"budget_car_over", "budget_food_over", "budget_boat_over", "remaining_discretionary - budget_giver_limit - budget_taker_limit", "daily_allowance - budget_giver_limit - budget_taker_limit"} {
		f.Clock.Set(time.Date(2026, time.March, 31, 23, 59, 59, 0, time.UTC))
		takes := fmt.Sprint("taker", i) // a cover that somebody took back is not done again in its period
		setUp := edited(t, f.Kernel, func(tx *kernel.Tx) error {
			for _, id := range []string{"giver", takes} {
				if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense}); err != nil {
					return err
				}
			}
			taker := big(takes)
			taker.Name = "taker"
			taker.RecurringCover = &domain.RecurringCover{AmountFormula: formula, Sources: []domain.CoverShare{{BudgetID: "giver", Weight: 1}}}
			return errors.Join(kernel.Put(tx, kernel.Budgets, big("giver")), kernel.Put(tx, kernel.Budgets, taker))
		})
		checked := answered(studio.New(f.Kernel, studio.Deeds{}).Check(t.Context(), formula))(t)
		if checked.Problem != nil || checked.Value == nil {
			t.Fatalf("Studio does not know %s: %+v", formula, checked)
		}
		f.Clock.Set(time.Date(2026, time.April, 2, 12, 0, 0, 0, time.UTC))
		covered := answered(budgets.New(f.Kernel).ApplyStandingCovers(t.Context()))(t)
		taker := answered(kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (domain.Budget, error) { return kernel.Require(r, kernel.Budgets, takes) }))(t)
		got := taker.PeriodBoosts["2026-03-01"]
		if got != max(checked.Value.Money.Amount, 0) || len(covered.Notices) != 0 {
			t.Errorf("%s is %d in a cover formula and %v in Studio (%+v)", formula, got, checked.Value.Money, covered.Notices)
		}
		if name, over := strings.CutSuffix(strings.TrimPrefix(formula, "budget_"), "_over"); over && got != want[name].Amount {
			t.Errorf("a cover formula says that %s is over by %d, want %v", name, got, want[name])
		}
		answered(f.Undo(t.Context(), covered))(t)
		answered(f.Undo(t.Context(), setUp))(t)
	}
}

// answered returns a value, or ends the test with its error.
func answered[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

// edited runs a command of a test that can be taken back.
func edited(t *testing.T, k *kernel.Kernel, plan func(*kernel.Tx) error) kernel.Receipt {
	t.Helper()
	return answered(k.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan}))(t)
}

func addFlagOver(t *testing.T, k *kernel.Kernel) {
	t.Helper()
	edited(t, k, func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Workflows, workflow.Workflow{ID: toldOver, Name: "Tell", Enabled: true,
			Trigger: workflow.Trigger{Kind: workflow.TriggerBudgetExceeded}, Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "over"}}}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Workflows, workflow.Workflow{ID: flagOver, Name: "Flag", Enabled: true,
			Trigger: workflow.Trigger{Kind: workflow.TriggerManual}, Actions: []workflow.Action{{Kind: workflow.ActionFlagBudgetOver}}})
	})
}

// TestEveryPageJudgesABudgetAlike pays the car loan of a budget by transfer. Its money is gone although it
// is in no category, so 205.14 of gas and 1,100.00 for the loan are over a limit of 1,300.00 by 5.14, on
// every page. The same loan leaves the budget of the boat nearly used and that of the truck in order.
// Undo brings back exactly what every page said before.
func TestEveryPageJudgesABudgetAlike(t *testing.T) {
	for _, tc := range []struct{ base, car, boat, truck string }{
		{"JPY", "JPY", "JPY", "JPY"}, {"USD", "USD", "USD", "USD"}, {"KWD", "KWD", "KWD", "KWD"}, {"USD", "JPY", "KWD", "USD"},
	} {
		about := strings.Join([]string{tc.base, tc.car, tc.boat, tc.truck}, "-")
		t.Run(about, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
			known := settings.Settings{BaseCurrency: tc.base}
			if tc.base == "USD" { // a yen is a cent, and so is a fils
				known.FXRates = currency.Quotes(map[string]float64{"JPY": 0.01, "KWD": 10})
			}
			edited(t, f.Kernel, func(tx *kernel.Tx) error { return kernel.PutSettings(tx, known) })
			addFlagOver(t, f.Kernel)
			day := func(n int) time.Time { return time.Date(2026, time.March, n, 0, 0, 0, 0, time.UTC) }
			pay := map[string][]domain.Transaction{}
			for _, one := range []struct {
				id, code     string
				limit, spent int64
			}{{"Car", tc.car, 130_000, 20_514}, {"Boat", tc.boat, 150_000, 20_000}, {"Truck", tc.truck, 300_000, 20_000}} {
				id, amount := strings.ToLower(one.id), func(n int64) money.Money { return money.New(n, one.code) }
				bank, loan, bill := id+"-bank", id+"-loan", one.id+" payment"
				kerneltest.Seed(t, f, kernel.Accounts,
					domain.Account{ID: bank, Name: one.id + " bank", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Currency: one.code, OpeningBalance: amount(900_000), BalanceAsOf: day(1)},
					domain.Account{ID: loan, Name: one.id + " loan", Type: domain.TypeLoan, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID, Currency: one.code, OpeningBalance: amount(-2_000_000), BalanceAsOf: day(1)})
				kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: id, Name: one.id, Kind: domain.KindExpense}, domain.Category{ID: id + "-gas", Name: one.id + " gas", Kind: domain.KindExpense, ParentID: id})
				kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: id, Name: one.id, CategoryID: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amount(one.limit)})
				kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: loan, Label: bill, Amount: amount(-110_000), Cadence: domain.CadenceMonthly, NextDue: day(15), AccountID: bank, CategoryID: id})
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id + "-gas", AccountID: bank, CategoryID: id + "-gas", Payee: "Gas", Date: day(10), Amount: amount(-one.spent)})
				pay[id] = []domain.Transaction{
					{ID: id + "-out", AccountID: bank, TransferAccountID: loan, Desc: bill, Date: day(15), Amount: amount(-110_000), Source: domain.TxnSourceRecurring},
					{ID: id + "-in", AccountID: loan, TransferAccountID: bank, Desc: bill, Date: day(15), Amount: amount(110_000), Source: domain.TxnSourceRecurring}}
			}
			// One that is over by what was bought, and one for saving, which is never over.
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Budgets,
				domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(1_000, tc.car)},
				domain.Budget{ID: "trip", Name: "Trip", CategoryID: "food", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(50_000, tc.car), Direction: domain.DirectionSave})
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "food", AccountID: "car-bank", CategoryID: "food", Payee: "Market", Date: day(11), Amount: money.New(-1_001, tc.car)})

			before := onEveryPage(t, f.Kernel, "before")
			told := timesTold(t, f.Kernel)
			food := money.New(1, tc.car)
			if want := map[string]money.Money{"food": food}; !maps.Equal(before.Over, want) {
				t.Errorf("before the loans are paid, over: %+v", before)
			}
			// car has $1,094.86 left with $1,100 of open bills, so it is short for bills (needs a look).
			if want := map[string]money.Money{"car": money.New(109486, tc.car)}; !maps.Equal(before.Near, want) {
				t.Errorf("before the loans are paid, need a look: %+v", before)
			}
			paid := edited(t, f.Kernel, func(tx *kernel.Tx) error {
				for _, legs := range pay {
					for _, leg := range legs {
						if err := kernel.Put(tx, kernel.Transactions, leg); err != nil {
							return err
						}
					}
				}
				return nil
			})
			after := onEveryPage(t, f.Kernel, "after")
			if times := timesTold(t, f.Kernel) - told; times != 1 {
				t.Errorf("the automation for a budget that goes over started %d times when the loans were paid, want once", times)
			}
			if tc.car == tc.base && tc.boat == tc.base { // a formula counts in the main currency
				inCoverFormulas(t, f, tc.car, after.Over)
			}
			if want := map[string]money.Money{"food": food, "car": money.New(514, tc.car)}; !maps.Equal(after.Over, want) {
				t.Errorf("after the loans are paid, over are %v, want %v", after.Over, want)
			}
			if want := map[string]money.Money{"boat": money.New(20_000, tc.boat)}; !maps.Equal(after.Near, want) {
				t.Errorf("after the loans are paid, near are %v, want %v", after.Near, want)
			}
			answered(f.Undo(t.Context(), paid))(t)
			if times := timesTold(t, f.Kernel) - told; times != 0 {
				t.Errorf("Undo left %d of its runs", times)
			}
			if undone := onEveryPage(t, f.Kernel, "undone"); !reflect.DeepEqual(undone, before) {
				t.Errorf("after Undo:\n got %+v\nwant %+v", undone, before)
			}
		})
	}
}

// TestEveryPageJudgesTheBudgetsOfTheSampleAlike does the same with the sample household, in the middle of
// March and in the last days of December, when most budgets have been used, and takes the two car payments
// of the month away and brings them back.
func TestEveryPageJudgesTheBudgetsOfTheSampleAlike(t *testing.T) {
	t.Parallel()
	for _, now := range []time.Time{kerneltest.Now, time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)} {
		t.Run(now.Format(time.DateOnly), func(t *testing.T) {
			db := answered(store.NewMemory())(t)
			clock, owner := new(kerneltest.Clock), new(kerneltest.Identity)
			clock.Set(now)
			owner.Become(domain.RoleOwner)
			k := answered(kernel.New(kernel.Config{Storage: storage{db}, Clock: clock, Identity: owner, Reactions: reactions(), Invariants: invariants()}))(t)
			if err := db.Load(store.SampleDatasetAt(k.Today())); err != nil {
				t.Fatal(err)
			}
			addFlagOver(t, k)
			before := onEveryPage(t, k, "before")
			taken := 0
			receipt := edited(t, k, func(tx *kernel.Tx) error {
				entries, err := kernel.List(tx, kernel.Transactions)
				if err != nil {
					return err
				}
				for _, entry := range entries {
					if entry.IsTransfer() && strings.HasPrefix(entry.Desc, "Car payment") && entry.Date.Format("2006-01") == now.Format("2006-01") {
						if _, err := kernel.Delete(tx, kernel.Transactions, entry.ID); err != nil {
							return err
						}
						taken++
					}
				}
				return nil
			})
			if taken != 4 {
				t.Fatalf("%d halves of car payments were taken away, want 4", taken)
			}
			without := onEveryPage(t, k, "without")
			var changed []string
			for id, used := range before.Used {
				if without.Used[id] != used {
					changed = append(changed, fmt.Sprintf("%s from %d%% to %d%%", id, used, without.Used[id]))
				}
			}
			if len(changed) != 1 {
				t.Errorf("without the car payments changed %v, want one budget", changed)
			}
			answered(k.Undo(t.Context(), receipt))(t)
			if undone := onEveryPage(t, k, "undone"); !reflect.DeepEqual(undone, before) {
				t.Errorf("after Undo:\n got %+v\nwant %+v", undone, before)
			}
		})
	}
}
