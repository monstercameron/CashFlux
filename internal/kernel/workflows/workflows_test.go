// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func day(month time.Month, n int) time.Time { return time.Date(2026, month, n, 0, 0, 0, 0, time.UTC) }

func at(month time.Month, n int) time.Time {
	return time.Date(2026, month, n, 9, 0, 0, 0, kerneltest.Now.Location())
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// alone is this area without the others: nothing is due.
func alone(*kernel.Tx) (int, error) { return 0, nil }

// asBefore makes the runs look as an earlier version left them, which booked bills after a run and not in it.
func asBefore(t *testing.T, f *kerneltest.Fixture) {
	t.Helper()
	for _, run := range kerneltest.All(t, f, kernel.WorkflowRuns) {
		for i := range run.Effects {
			if run.Effects[i].Kind == workflow.ActionPostRecurring && run.Effects[i].State == workflow.EffectDone {
				run.Effects[i].State = workflow.EffectWaiting
			}
		}
		kerneltest.Seed(t, f, kernel.WorkflowRuns, run)
	}
}

// household has money in dollars and euros, a budget for food of $100 and a goal of $1,000.
func household(t *testing.T, flows ...workflow.Workflow) (*kerneltest.Fixture, workflows.OldAPI) {
	t.Helper()
	return working(t, alone, flows...)
}

// working is household with other areas that work in its runs.
func working(t *testing.T, book workflows.BookDue, flows ...workflow.Workflow) (*kerneltest.Fixture, workflows.OldAPI) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = workflows.Reactions(book, nil), workflows.Invariants()
	})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.25})})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "euro", Name: "Euro account", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		domain.Account{ID: "yen", Name: "Yen account", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "JPY"},
		domain.Account{ID: "old", Name: "Old account", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Archived: true})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(10000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "roof", Name: "New roof", AccountID: "savings", TargetAmount: usd(100000), CurrentAmount: usd(90000)})
	kerneltest.Seed(t, f, kernel.Workflows, flows...)
	return f, workflows.NewOld(f.Kernel, book)
}

type option func(*workflow.Workflow)

func flow(id string, trigger workflow.TriggerKind, options ...option) workflow.Workflow {
	w := workflow.Workflow{ID: id, Name: "Name of " + id, Enabled: true, Trigger: workflow.Trigger{Kind: trigger}}
	for _, o := range options {
		o(&w)
	}
	return w
}

func when(condition string) option { return func(w *workflow.Workflow) { w.Condition = condition } }
func off(w *workflow.Workflow)     { w.Enabled = false }

func does(actions ...workflow.Action) option {
	return func(w *workflow.Workflow) { w.Actions = append(w.Actions, actions...) }
}

func every(cadence domain.RecurringCadence, next time.Time) option {
	return func(w *workflow.Workflow) { w.Trigger.Cadence, w.Trigger.NextRun = cadence, next }
}

func notify(message string) option {
	return does(workflow.Action{Kind: workflow.ActionNotify, Message: message})
}

func todo(title string) option {
	return does(workflow.Action{Kind: workflow.ActionCreateTask, Title: title})
}

func move(from, to string, amount int64, key string) option {
	return does(workflow.Action{Kind: workflow.ActionTransfer, TransferFromAccountID: from, TransferToAccountID: to, TransferAmount: amount, DedupeKey: key})
}

func purchase(id, payee string, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", CategoryID: "food", Date: day(time.March, 18), Payee: payee, Desc: payee, Amount: usd(amount)}
}

// change runs a command of another area.
func change(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) kernel.Receipt {
	t.Helper()
	receipt, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func put[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], values ...T) kernel.Receipt {
	t.Helper()
	return change(t, f, func(tx *kernel.Tx) error {
		for _, value := range values {
			if err := kernel.Put(tx, c, value); err != nil {
				return err
			}
		}
		return nil
	})
}

func find[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], id string) T {
	t.Helper()
	for _, value := range kerneltest.All(t, f, c) {
		if c.ID(value) == id {
			return value
		}
	}
	t.Fatalf("%s %q is gone", c.Table(), id)
	panic("unreachable")
}

func codes(t *testing.T, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("want a problem with the input, got %v", err)
	}
	return fields(invalid.Problems)
}

func fields(problems []kernel.Problem) []string {
	var out []string
	for _, p := range problems {
		out = append(out, p.Field+" "+p.Code)
	}
	return out
}

func notices(receipt kernel.Receipt) []string {
	var out []string
	for _, n := range receipt.Notices {
		out = append(out, n.Code+" "+n.Args[0].(string))
	}
	return out
}

func page(t *testing.T, api workflows.OldAPI) workflows.OldPage {
	t.Helper()
	p, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func rowOf(t *testing.T, api workflows.OldAPI, id string) workflows.OldRow {
	t.Helper()
	for _, row := range page(t, api).Workflows {
		if row.Draft.ID == id {
			return row
		}
	}
	t.Fatalf("workflow %q is not on the page", id)
	return workflows.OldRow{}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func draft() workflows.OldDraft {
	return workflows.OldDraft{ID: "new", Name: " Flag big ones ", Enabled: true, Trigger: workflow.TriggerTxnAdded, Condition: " txn_abs > 500 ",
		Actions: []workflows.OldAction{
			{Kind: workflow.ActionFlagReview, Tag: "left over from another kind"},
			{Kind: workflow.ActionSetCategory, CategoryID: "fun"},
			{Kind: workflow.ActionCreateTask, Title: " Look at {{txn_payee}} ", Notes: "n", ResolveCondition: "txns_review_queue == 0"},
			{Kind: workflow.ActionAddTag, Tag: " big "},
			{Kind: workflow.ActionNotify, Message: "Big one"},
		}}
}

func TestAWorkflowIsAddedOnceAndShown(t *testing.T) {
	f, api := household(t)
	receipt := must[kernel.Receipt](t)(api.Add(t.Context(), draft()))
	row := rowOf(t, api, "new")
	want := draft()
	want.Stamp, want.Name, want.Condition = row.Draft.Stamp, "Flag big ones", "txn_abs > 500"
	want.Actions[0].Tag, want.Actions[1].Category = "", "Fun"
	want.Actions[2].Title, want.Actions[3].Tag = "Look at {{txn_payee}}", "big"
	if !reflect.DeepEqual(row.Draft, want) {
		t.Errorf("got  %+v\nwant %+v", row.Draft, want)
	}
	if row.CanRun || row.Saving || row.Last != nil || len(row.Problems) != 0 || !reflect.DeepEqual(row.Clause, &workflows.OldClause{Variable: "txn_abs", Compare: workflow.Over, Value: "500"}) {
		t.Errorf("got %+v", row)
	}
	if again := must[kernel.Receipt](t)(api.Add(t.Context(), draft())); len(again.Changes) != 0 {
		t.Error("pressing the button twice changed something")
	}
	other := draft()
	other.Name = "Something else"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another workflow took the id: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || len(page(t, api).Workflows) != 0 {
		t.Errorf("undo left it there: %v", err)
	}
}

func TestAFormSaysWhatIsWrongWithIt(t *testing.T) {
	_, api := household(t)
	base := func(trigger workflow.TriggerKind, actions ...workflows.OldAction) workflows.OldDraft {
		return workflows.OldDraft{ID: "x", Name: "X", Trigger: trigger, Actions: actions}
	}
	pay := func(from, to string, amount money.Money) workflows.OldAction {
		return workflows.OldAction{Kind: workflow.ActionTransfer, FromAccountID: from, ToAccountID: to, Amount: amount}
	}
	say := workflows.OldAction{Kind: workflow.ActionNotify, Message: "hi"}
	formula := func(condition string) workflows.OldDraft {
		d := base(workflow.TriggerManual, say)
		d.Condition = condition
		return d
	}
	badRhythm := base(workflow.TriggerScheduled, say)
	badRhythm.Cadence = "hourly"
	for name, test := range map[string]struct {
		draft workflows.OldDraft
		want  []string
	}{
		"nothing filled in": {workflows.OldDraft{}, []string{"id " + workflows.ProblemID, "name " + workflows.ProblemName, "start.kind " + workflows.ProblemTrigger, "actions " + workflows.ProblemActions}},
		"empty actions": {base(workflow.TriggerTxnAdded, workflows.OldAction{Kind: workflow.ActionCreateTask}, workflows.OldAction{Kind: workflow.ActionNotify},
			workflows.OldAction{Kind: workflow.ActionSetCategory}, workflows.OldAction{Kind: workflow.ActionAddTag}, workflows.OldAction{Kind: "dance"}),
			[]string{"actions.0.title " + workflows.ProblemTaskTitle, "actions.1.text " + workflows.ProblemMessage, "actions.2.categoryId " + workflows.ProblemCategory, "actions.3.tag " + workflows.ProblemTag, "actions.4.kind " + workflows.ProblemUnknownAction}},
		"needs a transaction":    {base(workflow.TriggerManual, workflows.OldAction{Kind: workflow.ActionFlagReview}), []string{"actions.0.kind " + workflows.ProblemNeedsTransaction}},
		"money on each purchase": {base(workflow.TriggerTxnAdded, pay("checking", "savings", usd(1))), []string{"actions.0.kind " + workflows.ProblemTransferTrigger}},
		"question missing":       {base(workflow.TriggerManual, workflows.OldAction{Kind: workflow.ActionAgentRun}), []string{"actions.0.text " + workflows.ProblemQuestion}},
		"no accounts":            {base(workflow.TriggerManual, pay("", "", usd(0))), []string{"actions.0.fromAccountId " + workflows.ProblemTransferFrom, "actions.0.toAccountId " + workflows.ProblemTransferTo, "actions.0.amount " + workflows.ProblemTransferAmount}},
		"same account":           {base(workflow.TriggerManual, pay("checking", "checking", usd(5))), []string{"actions.0.toAccountId " + workflows.ProblemTransferSame}},
		"account gone":           {base(workflow.TriggerManual, pay("nowhere", "savings", usd(5))), []string{"actions.0.fromAccountId " + workflows.ProblemAccountGone}},
		"account closed":         {base(workflow.TriggerManual, pay("checking", "old", usd(5))), []string{"actions.0.toAccountId " + workflows.ProblemAccountUnusable}},
		"no exchange rate":       {base(workflow.TriggerManual, pay("checking", "yen", usd(500))), []string{"actions.0.toAccountId " + workflows.ProblemNoRate}},
		"other currency":         {base(workflow.TriggerManual, pay("euro", "savings", usd(500))), []string{"actions.0.amount " + workflows.ProblemTransferAmount}},
		"category gone":          {base(workflow.TriggerTxnAdded, workflows.OldAction{Kind: workflow.ActionSetCategory, CategoryID: "gone"}), []string{"actions.0.categoryId " + workflows.ProblemCategoryGone}},
		"unknown rhythm":         {badRhythm, []string{"start.every " + workflows.ProblemSchedule}},
		"unreadable condition":   {formula("net_worth >"), []string{"condition " + workflows.ProblemCondition}},
		"unknown name":           {formula("nett_worth > 1"), []string{"condition " + workflows.ProblemUnknown}},
		"name of a transaction":  {formula("txn_abs > 1"), []string{"condition " + workflows.ProblemNeedsTransaction}},
		"unknown name in a text": {base(workflow.TriggerManual, workflows.OldAction{Kind: workflow.ActionNotify, Message: "{{ oops }}"}), []string{"actions.0.text " + workflows.ProblemUnknown}},
	} {
		_, err := api.Add(t.Context(), test.draft)
		if got := codes(t, err); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
		check := must[workflows.Check](t)(api.Check(t.Context(), test.draft))
		if got := fields(check.Problems); !slices.Equal(got, test.want) {
			t.Errorf("%s while typing: got %q, want %q", name, got, test.want)
		}
	}
}

func TestAFormShowsTheFirstDayOfASchedule(t *testing.T) {
	_, api := household(t)
	d := workflows.OldDraft{ID: "x", Name: "X", Enabled: true, Trigger: workflow.TriggerScheduled, Condition: "budget_food_spent >= 50",
		Actions: []workflows.OldAction{{Kind: workflow.ActionNotify, Message: "{{safe_to_spend}}"}}}
	for name, test := range map[string]struct{ first, want time.Time }{
		"left out": {time.Time{}, day(time.April, 18)},
		"today":    {day(time.March, 18), day(time.March, 18)},
		"chosen":   {day(time.March, 31), day(time.March, 31)},
		"past":     {day(time.January, 31), day(time.March, 31)},
	} {
		d.FirstDay = test.first
		check := must[workflows.Check](t)(api.Check(t.Context(), d))
		if len(check.Problems) != 0 || !check.FirstDay.Equal(test.want) || check.Clause == nil || check.Clause.Variable != "budget_food_spent" {
			t.Errorf("%s: got %+v", name, check)
		}
	}
	d.FirstDay = day(time.January, 31)
	must[kernel.Receipt](t)(api.Add(t.Context(), d))
	if row := rowOf(t, api, "x"); !row.NextRun.Equal(day(time.March, 31)) || !row.Draft.FirstDay.Equal(row.NextRun) || row.Draft.Cadence != domain.CadenceMonthly || !row.CanRun {
		t.Errorf("got %+v", row)
	}
}

func TestEditingKeepsWhatATransferIsToldApartBy(t *testing.T) {
	f, api := household(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 20)), move("checking", "savings", 5000, "pyf:pay:{period}")))
	row := rowOf(t, api, "pay")
	if !row.Saving || row.Draft.Actions[0].Amount != usd(5000) || row.Draft.Actions[0].From != "Checking" || row.Draft.Actions[0].To != "Savings" {
		t.Fatalf("got %+v", row)
	}
	d := row.Draft
	d.Actions[0].Amount = usd(7500)
	receipt := must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	got := find(t, f, kernel.Workflows, "pay")
	if a := got.Actions[0]; a.TransferAmount != 7500 || a.DedupeKey != "pyf:pay:{period}" || !got.Trigger.NextRun.Equal(day(time.March, 20)) {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Edit(t.Context(), d); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form was saved: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || find(t, f, kernel.Workflows, "pay").Actions[0].TransferAmount != 5000 {
		t.Errorf("undo: %v", err)
	}
	bad := rowOf(t, api, "pay").Draft
	bad.Name = ""
	if _, err := api.Edit(t.Context(), bad); codes(t, err)[0] != "name "+workflows.ProblemName {
		t.Error("a workflow lost its name")
	}
}

func TestTurningAScheduleOnAgainDoesNotCatchUp(t *testing.T) {
	f, api := household(t,
		flow("late", workflow.TriggerScheduled, off, every(domain.CadenceMonthly, day(time.January, 31)), notify("late")),
		flow("broken", workflow.TriggerManual, off, when("gone > 1"), notify("x")))
	must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "late", true))
	if got := find(t, f, kernel.Workflows, "late"); !got.Enabled || !got.Trigger.NextRun.Equal(day(time.March, 31)) {
		t.Errorf("got %+v", got)
	}
	if ran := must[workflows.OldRan](t)(api.RunDue(t.Context())); len(ran.Runs) != 0 {
		t.Errorf("it caught up: %+v", ran.Runs)
	}
	if again := must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "late", true)); len(again.Changes) != 0 {
		t.Error("turning it on twice changed something")
	}
	if _, err := api.SetEnabled(t.Context(), "broken", true); codes(t, err)[0] != "condition "+workflows.ProblemUnknown {
		t.Error("a workflow that cannot work was turned on")
	}
	must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "late", false))
	if row := rowOf(t, api, "late"); row.Draft.Enabled || row.CanRun {
		t.Errorf("got %+v", row)
	}
	if _, err := api.SetEnabled(t.Context(), "nobody", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestRemovingKeepsTheRecordOfRuns(t *testing.T) {
	f, api := household(t, flow("tip", workflow.TriggerManual, todo("Save more")))
	must[workflows.OldRan](t)(api.Run(t.Context(), "r1", "tip"))
	receipt := must[kernel.Receipt](t)(api.Remove(t.Context(), "tip"))
	if p := page(t, api); len(p.Workflows) != 0 || len(p.Runs) != 1 || p.Runs[0].Workflow != "" {
		t.Errorf("got %+v", p)
	}
	if again := must[kernel.Receipt](t)(api.Remove(t.Context(), "tip")); len(again.Changes) != 0 {
		t.Error("removing it twice changed something")
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || rowOf(t, api, "tip").Last == nil {
		t.Errorf("undo: %v", err)
	}
}

func TestPresetsWorkAndStartWithTheirNextDay(t *testing.T) {
	f, api := household(t)
	presets := page(t, api).Presets
	if len(presets) == 0 {
		t.Fatal("no presets")
	}
	for _, preset := range presets {
		if _, err := api.AddPreset(t.Context(), workflows.NewPreset{ID: preset.ID, PresetID: preset.ID, Name: preset.NameKey}); err != nil {
			t.Errorf("%s: %v", preset.ID, err)
			continue
		}
		row := rowOf(t, api, preset.ID)
		if row.Draft.Trigger != preset.Trigger || len(row.Problems) != 0 || len(row.Draft.Actions) != len(preset.Actions) {
			t.Errorf("%s: got %+v", preset.ID, row)
		}
	}
	if ran := must[workflows.OldRan](t)(api.RunDue(t.Context())); len(ran.Runs) != 0 {
		t.Errorf("a new preset ran at once: %+v", ran.Runs)
	}
	f.Clock.Set(at(time.April, 18))
	if ran := must[workflows.OldRan](t)(api.RunDue(t.Context())); len(ran.Runs) != 1 || ran.Runs[0].WorkflowID != "monthly-reconciliation" {
		t.Errorf("got %+v", ran.Runs)
	}
	if ran := must[workflows.OldRan](t)(api.RunDue(t.Context())); len(ran.Runs) != 0 {
		t.Errorf("it ran twice: %+v", ran.Runs)
	}
	if _, err := api.AddPreset(t.Context(), workflows.NewPreset{ID: "x", PresetID: "x"}); codes(t, err)[0] != "preset "+workflows.ProblemReady {
		t.Error("an unknown preset was added")
	}
}

func TestAViewerCanLookButNotChange(t *testing.T) {
	f, api := household(t, flow("tip", workflow.TriggerManual, todo("Save more")))
	f.Identity.Become(domain.RoleViewer)
	before := f.Store.Dump()
	_, run := api.Run(t.Context(), "r", "tip")
	_, due := api.RunDue(t.Context())
	_, follow := api.Follow(t.Context(), workflows.Change{Event: workflow.TriggerGoalReached})
	var errs []error
	for _, do := range []func() (kernel.Receipt, error){
		func() (kernel.Receipt, error) { return api.Add(t.Context(), draft()) },
		func() (kernel.Receipt, error) { return api.Edit(t.Context(), draft()) },
		func() (kernel.Receipt, error) { return api.AddPreset(t.Context(), workflows.NewPreset{}) },
		func() (kernel.Receipt, error) { return api.AddSaving(t.Context(), workflows.SavingDraft{}) },
		func() (kernel.Receipt, error) { return api.SetEnabled(t.Context(), "tip", false) },
		func() (kernel.Receipt, error) { return api.Remove(t.Context(), "tip") },
		func() (kernel.Receipt, error) { return api.SetSweep(t.Context(), workflows.Sweep{}) },
		func() (kernel.Receipt, error) { return api.SetRoundUp(t.Context(), workflows.RoundUp{}) },
		func() (kernel.Receipt, error) { return api.Begin(t.Context(), workflows.Errand{}) },
		func() (kernel.Receipt, error) { return api.Finish(t.Context(), workflows.Errand{}, "") },
	} {
		_, err := do()
		errs = append(errs, err)
	}
	for i, err := range append(errs, run, due, follow) {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%d: got %v", i, err)
		}
	}
	if p := page(t, api); p.CanEdit || p.Workflows[0].CanRun {
		t.Errorf("got %+v", p)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a viewer changed something")
	}
}

func TestAFailedSaveLeavesEverythingAsItWas(t *testing.T) {
	f, api := household(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 1)), move("checking", "savings", 5000, "k:{period}"), todo("Check")))
	before := f.Store.Dump()
	failure := errors.New("disk full")
	f.Store.FailCommits(failure)
	if _, err := api.RunDue(t.Context()); !errors.Is(err, failure) {
		t.Errorf("got %v", err)
	}
	if _, err := api.Add(t.Context(), draft()); !errors.Is(err, failure) {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("half of it was saved")
	}
	f.Store.FailCommits(nil)
	if ran := must[workflows.OldRan](t)(api.RunDue(t.Context())); len(ran.Runs) != 1 || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("trying again did not work: %+v", ran)
	}
}
