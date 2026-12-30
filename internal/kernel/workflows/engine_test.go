// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func states(run workflows.OldRun) []string {
	var out []string
	for _, e := range run.Effects {
		parts := []string{string(e.Kind)}
		if e.State != workflow.EffectDone {
			parts = append(parts, string(e.State))
		}
		if e.Problem != "" {
			parts = append(parts, strings.TrimPrefix(e.Problem, "workflows.problem."))
		}
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\ngot  %q\nwant %q", what, got, want)
	}
}

func TestAPurchaseAndWhatItStartsAreSavedTogether(t *testing.T) {
	sort := flow("sort", workflow.TriggerTxnAdded, when(`contains(txn_payee, "Cinema")`),
		does(workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "fun"}, workflow.Action{Kind: workflow.ActionAddTag, Tag: "evening"}, workflow.Action{Kind: workflow.ActionFlagReview}),
		notify("{{txn_payee}} cost {{txn_abs}}"), todo("Ask about {{txn_payee}}"))
	f, api := household(t, sort, flow("sleeping", workflow.TriggerTxnAdded, off, notify("no")), flow("broken", workflow.TriggerTxnAdded, when("gone > 1"), notify("no")))
	receipt := put(t, f, kernel.Transactions, purchase("1", "Cinema", -2500), purchase("2", "Shop", -100))
	same(t, "notices", notices(receipt), []string{workflows.NoticeMessage + " Cinema cost $25"})
	if got := find(t, f, kernel.Transactions, "1"); got.CategoryID != "fun" || !slices.Equal(got.Tags, []string{"evening", workflow.ReviewTag}) {
		t.Errorf("got %+v", got)
	}
	if got := find(t, f, kernel.Transactions, "2"); got.CategoryID != "food" || len(got.Tags) != 0 {
		t.Errorf("a purchase that does not match changed: %+v", got)
	}
	p := page(t, api)
	if len(p.Runs) != 1 {
		t.Fatalf("got %+v", p.Runs)
	}
	run := p.Runs[0]
	if run.Event != workflow.TriggerTxnAdded || run.Workflow != "Name of sort" || run.Transaction == nil || run.Transaction.Payee != "Cinema" ||
		run.Transaction.Amount != usd(-2500) || !run.At.Equal(kerneltest.Now) || run.DayOnly || run.Idle() || run.Effects[4].Title != "Ask about Cinema" {
		t.Errorf("got %+v", run)
	}
	same(t, "effects", states(run), []string{"setCategory", "addTag", "flagReview", "notify", "createTask"})

	edited := find(t, f, kernel.Transactions, "1")
	edited.Desc = "edited"
	if again := put(t, f, kernel.Transactions, edited); len(again.Notices) != 0 || len(page(t, api).Runs) != 1 {
		t.Error("editing a transaction counted as adding one")
	}
}

func TestTakingAPurchaseBackTakesBackWhatItStarted(t *testing.T) {
	f, api := working(t, func(tx *kernel.Tx) (int, error) {
		return 1, kernel.Put(tx, kernel.Transactions, purchase("rent", "Rent", -900))
	}, flow("sort", workflow.TriggerTxnAdded, todo("Look"), does(workflow.Action{Kind: workflow.ActionPostRecurring})))
	receipt := put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
	if len(kerneltest.All(t, f, kernel.Transactions)) != 2 || len(must[[]workflows.Errand](t)(api.Errands(t.Context()))) != 0 {
		t.Error("what is due was not booked in the same step")
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(page(t, api).Runs) != 0 || len(kerneltest.All(t, f, kernel.Transactions)) != 0 {
		t.Error("something stayed behind")
	}
}

func TestWhatDoesNotStartAnAddition(t *testing.T) {
	f, api := household(t, flow("any", workflow.TriggerTxnAdded, todo("Look at {{txn_payee}}")))
	leg, other := purchase("leg", "Move", -100), purchase("other", "Move", 100)
	leg.TransferAccountID, leg.CategoryID, other.AccountID, other.TransferAccountID, other.CategoryID = "savings", "", "savings", "checking", ""
	correction := purchase("correction", "Balance", -100)
	correction.BalanceCheckpointAt = day(time.March, 18)
	put(t, f, kernel.Transactions, leg, other, correction)
	if runs := page(t, api).Runs; len(runs) != 0 {
		t.Errorf("got %+v", runs)
	}
}

func TestAnActionThatCannotBeDoneSaysWhy(t *testing.T) {
	change := func(kind workflow.ActionKind, category, tag string) option {
		return does(workflow.Action{Kind: kind, CategoryID: category, Tag: tag})
	}
	f, api := household(t, flow("w", workflow.TriggerTxnAdded,
		change(workflow.ActionSetCategory, "food", ""), change(workflow.ActionSetCategory, "gone", ""), change(workflow.ActionAddTag, "", "seen"),
		change("dance", "", ""), move("checking", "savings", 100, ""), does(workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "why?"}),
		todo("Twice"), todo("Twice")))
	receipt := put(t, f, kernel.Transactions, purchase("1", "Shop", -100))
	same(t, "notices", notices(receipt), []string{workflows.NoticeFailed + " Name of w"})
	want := []string{"setCategory skipped alreadySo", "setCategory failed categoryGone", "addTag skipped stopped", "dance failed unknownAction",
		"transfer failed transferTrigger", "agentRun failed transferTrigger", "createTask skipped stopped", "createTask skipped taskOpen"}
	same(t, "effects", states(page(t, api).Runs[0]), want)
	if len(kerneltest.All(t, f, kernel.Transactions)) != 1 {
		t.Error("a purchase moved money")
	}
	if len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(find(t, f, kernel.Transactions, "1").Tags) != 0 {
		t.Error("half of a run that failed was done")
	}
	if problems := rowOf(t, api, "w").Problems; len(problems) < 4 {
		t.Errorf("the page does not say what is wrong with it: %+v", problems)
	}

	split := purchase("2", "Shop", -100)
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-60)}, {CategoryID: "fun", Amount: usd(-40)}}
	split.CategoryID = ""
	put(t, f, kernel.Transactions, split)
	runs := page(t, api).Runs
	i := slices.IndexFunc(runs, func(r workflows.OldRun) bool { return r.Transaction.ID == "2" })
	if got := states(runs[i])[0]; got != "setCategory skipped split" {
		t.Errorf("got %q", got)
	}
}

// A budget that begins next month has no limit yet, so what is spent this month is not over it.
func TestABudgetOfNextMonthIsNotOver(t *testing.T) {
	f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "next", Name: "Next", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(10000),
		EffectiveFrom: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)})
	game := purchase("game", "Shop", -500)
	game.CategoryID = "fun"
	put(t, f, kernel.Transactions, game)
	if n := len(page(t, api).Runs); n != 0 {
		t.Errorf("a budget of next month started %d workflows", n)
	}
	// Another budget that is over starts one, which does not make a to-do of this one.
	put(t, f, kernel.Transactions, purchase("big", "Shop", -11000))
	if tasks := kerneltest.All(t, f, kernel.Tasks); len(tasks) != 1 || tasks[0].RelatedID != "food" {
		t.Errorf("to-dos: %+v", tasks)
	}
}

func TestABudgetGoingOverItsLimitCountsOnce(t *testing.T) {
	f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	runs := func() int { return len(page(t, api).Runs) }
	put(t, f, kernel.Transactions, purchase("1", "Shop", -9000))
	if runs() != 0 {
		t.Fatal("it started before the limit")
	}
	receipt := put(t, f, kernel.Transactions, purchase("2", "Shop", -2000))
	tasks := kerneltest.All(t, f, kernel.Tasks)
	if runs() != 1 || len(tasks) != 1 || tasks[0].RelatedID != "food" || !strings.Contains(tasks[0].Title, "Food") {
		t.Fatalf("got %d runs and %+v", runs(), tasks)
	}
	put(t, f, kernel.Transactions, purchase("3", "Shop", -500))
	if runs() != 1 {
		t.Error("a budget that was over already counted again")
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || runs() != 0 || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Errorf("undo: %v", err)
	}

	// Editing a purchase and lowering a limit count as well.
	put(t, f, kernel.Transactions, purchase("3", "Shop", -5000))
	if runs() != 1 {
		t.Error("an edited purchase did not count")
	}
	budget := find(t, f, kernel.Budgets, "food")
	budget.Limit = usd(20000)
	put(t, f, kernel.Budgets, budget)
	f.Clock.Set(kerneltest.Now.Add(time.Minute))
	budget.Limit = usd(5000)
	put(t, f, kernel.Budgets, budget)
	if runs() != 2 || len(kerneltest.All(t, f, kernel.Tasks)) != 1 {
		t.Errorf("got %d runs and %d to-dos", runs(), len(kerneltest.All(t, f, kernel.Tasks)))
	}
	same(t, "with a to-do still open", states(page(t, api).Runs[0]), []string{"flagBudgetOver skipped noneOver"})
}

func TestAWorkflowCanPushABudgetOver(t *testing.T) {
	f, api := household(t,
		flow("sort", workflow.TriggerTxnAdded, does(workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "food"})),
		flow("over", workflow.TriggerBudgetExceeded, notify("Over")))
	txn := purchase("1", "Shop", -20000)
	txn.CategoryID = "fun"
	receipt := put(t, f, kernel.Transactions, txn)
	same(t, "notices", notices(receipt), []string{workflows.NoticeMessage + " Over"})
	if len(page(t, api).Runs) != 2 {
		t.Error("not both runs are recorded")
	}
}

func TestReachingAGoalCountsOnce(t *testing.T) {
	f, api := household(t, flow("party", workflow.TriggerGoalReached, notify("You did it")))
	goal := find(t, f, kernel.Goals, "roof")
	for _, step := range []struct{ saved, runs int64 }{{95000, 0}, {100000, 1}, {120000, 1}, {80000, 1}, {100000, 2}} {
		goal.CurrentAmount = usd(step.saved)
		put(t, f, kernel.Goals, goal)
		if got := len(page(t, api).Runs); int64(got) != step.runs {
			t.Errorf("at %d: %d runs, want %d", step.saved, got, step.runs)
		}
	}
	goal.ID, goal.CurrentAmount = "yen", money.New(5, "JPY")
	put(t, f, kernel.Goals, goal)
	if got := len(page(t, api).Runs); got != 2 {
		t.Errorf("a goal without an exchange rate counted as reached: %d", got)
	}
}

func TestRunningByHandHappensOnce(t *testing.T) {
	f, api := household(t,
		flow("tip", workflow.TriggerManual, when("net_worth <= 0"), todo("Save more")),
		flow("rich", workflow.TriggerManual, when("net_worth > 1000000"), todo("Retire")),
		flow("sleeping", workflow.TriggerManual, off, todo("x")),
		flow("added", workflow.TriggerTxnAdded, todo("x")),
		flow("broken", workflow.TriggerManual, when("gone > 1"), todo("x")))
	ran := must[workflows.OldRan](t)(api.Run(t.Context(), "r1", "tip"))
	if len(ran.Runs) != 1 || !ran.Runs[0].Matched || ran.Runs[0].Effects[0].Title != "Save more" || ran.Runs[0].Event != workflow.TriggerManual {
		t.Errorf("got %+v", ran)
	}
	again := must[workflows.OldRan](t)(api.Run(t.Context(), "r1", "tip"))
	if len(again.Changes) != 0 || len(again.Runs) != 1 || len(kerneltest.All(t, f, kernel.Tasks)) != 1 {
		t.Errorf("pressing twice ran it twice: %+v", again)
	}
	if none := must[workflows.OldRan](t)(api.Run(t.Context(), "r2", "rich")); len(none.Changes) != 0 || none.Runs[0].Matched {
		t.Errorf("got %+v", none)
	}
	if _, err := api.Run(t.Context(), "r1", "rich"); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	for id, want := range map[string]string{"sleeping": workflows.ProblemOff, "added": workflows.ProblemNeedsTransaction, "broken": workflows.ProblemCondition} {
		if _, err := api.Run(t.Context(), "r3", id); codes(t, err)[0] != "condition "+want {
			t.Errorf("%s: got %v", id, err)
		}
	}
	if _, err := api.Run(t.Context(), "", "tip"); codes(t, err)[0] != "condition "+workflows.ProblemID {
		t.Errorf("got %v", err)
	}
	if _, err := api.Run(t.Context(), "r3", "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), ran.Receipt); err != nil || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Errorf("undo: %v", err)
	}
}

func TestAMissingExchangeRateIsNotSilent(t *testing.T) {
	f, api := household(t, flow("rich", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), when("liquid_cash > 10"), notify("x")))
	yen := purchase("1", "Bank", 100000)
	yen.AccountID, yen.Amount = "yen", money.New(100000, "JPY")
	put(t, f, kernel.Transactions, yen)
	row := rowOf(t, api, "rich")
	same(t, "problems", fields(row.Problems), []string{"condition " + workflows.ProblemNoFigure})
	ran := must[workflows.OldRan](t)(api.RunDue(t.Context()))
	same(t, "notices", notices(ran.Receipt), []string{workflows.NoticeFailed + " Name of rich"})
}

func TestAPreviewChangesNothing(t *testing.T) {
	f, api := household(t,
		flow("added", workflow.TriggerTxnAdded, when("txn_vs_typical >= 0"), todo("{{txn_payee}}"), does(workflow.Action{Kind: workflow.ActionApplyRules})),
		flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 20)), move("euro", "savings", 5000, "k:{period}"), notify("{{ 1 + 1 }}")),
		flow("broken", workflow.TriggerManual, when("gone > 1"), todo("x")))
	if _, err := api.Preview(t.Context(), "added"); codes(t, err)[0] != "condition "+workflows.ProblemNoTransactions {
		t.Errorf("without a transaction: %v", err)
	}
	older, leg, other := purchase("1", "Older", -5), purchase("3", "Leg", -5), purchase("4", "Leg", 5)
	older.Date, leg.Date, leg.TransferAccountID, leg.CategoryID = day(time.March, 1), day(time.March, 19), "savings", ""
	other.Date, other.AccountID, other.TransferAccountID, other.CategoryID = leg.Date, "savings", "checking", ""
	kerneltest.Seed(t, f, kernel.Transactions, older, purchase("2", "Latest", -5), leg, other)
	before := f.Store.Dump()
	run := must[workflows.OldRun](t)(api.Preview(t.Context(), "added"))
	if !run.Matched || run.Transaction == nil || run.Transaction.ID != "2" || run.Effects[0].Title != "Latest" {
		t.Errorf("got %+v", run)
	}
	run = must[workflows.OldRun](t)(api.Preview(t.Context(), "pay"))
	if move := run.Effects[0]; move.From != "Euro account" || move.To != "Savings" || move.Amount != money.New(5000, "EUR") || run.Effects[1].Message != "2" {
		t.Errorf("got %+v", run)
	}
	if _, err := api.Preview(t.Context(), "broken"); codes(t, err)[0] != "condition "+workflows.ProblemCondition {
		t.Errorf("got %v", err)
	}
	if _, err := api.Preview(t.Context(), "nobody"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a preview changed something")
	}
}

func TestWhatWasSavedWithoutTheKernelCountsOnce(t *testing.T) {
	f, api := household(t,
		flow("added", workflow.TriggerTxnAdded, todo("Look at {{txn_payee}}")),
		flow("goal", workflow.TriggerGoalReached, notify("You did it")))
	kerneltest.Seed(t, f, kernel.Transactions, purchase("1", "Shop", -5))
	change := workflows.Change{Event: workflow.TriggerTxnAdded, TransactionIDs: []string{"1", "gone"}}
	if ran := must[workflows.OldRan](t)(api.Follow(t.Context(), change)); len(ran.Runs) != 1 {
		t.Errorf("got %+v", ran)
	}
	if ran := must[workflows.OldRan](t)(api.Follow(t.Context(), change)); len(ran.Changes) != 0 {
		t.Errorf("it counted twice: %+v", ran)
	}
	ran := must[workflows.OldRan](t)(api.Follow(t.Context(), workflows.Change{Event: workflow.TriggerGoalReached}))
	same(t, "notices", notices(ran.Receipt), []string{workflows.NoticeMessage + " You did it"})
	kerneltest.Seed(t, f, kernel.Workflows, flow("bill", workflow.TriggerBillDue, notify("x")))
	if _, err := api.Follow(t.Context(), workflows.Change{Event: workflow.TriggerBillDue}); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("got %v", err)
	}
	if ran := must[workflows.OldRan](t)(api.Follow(t.Context(), workflows.Change{Event: workflow.TriggerBudgetExceeded})); len(ran.Changes) != 0 {
		t.Errorf("got %+v", ran)
	}
}

// A text can turn out empty once its figures are filled in. That is said, not carried out.
func TestAnEmptyTextIsAFailure(t *testing.T) {
	f, api := household(t, flow("empty", workflow.TriggerTxnAdded, todo("{{txn_payee}}"), notify(" {{txn_payee}} "), todo("Look")))
	receipt := put(t, f, kernel.Transactions, purchase("1", "", -100))
	same(t, "notices", notices(receipt), []string{workflows.NoticeFailed + " Name of empty"})
	same(t, "effects", states(page(t, api).Runs[0]), []string{"createTask failed taskTitle", "notify failed message", "createTask skipped stopped"})
}

// A car loan paid by transfer is in no category, but its money is gone: the budget it belongs to is over.
func TestABudgetOverThroughATransferIsFlagged(t *testing.T) {
	f, api := household(t, flow("flag", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "loan", Label: "Car loan", Amount: usd(-9000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 15), AccountID: "checking", CategoryID: "food"})
	out, in := purchase("out", "Car loan", -9000), purchase("in", "Car loan", 9000)
	out.CategoryID, out.TransferAccountID, out.Date = "", "loan", day(time.March, 15)
	in.CategoryID, in.AccountID, in.TransferAccountID, in.Date = "", "loan", "checking", day(time.March, 15)
	kerneltest.Seed(t, f, kernel.Transactions, purchase("1", "Shop", -2000), out, in)
	must[workflows.OldRan](t)(api.Run(t.Context(), "r1", "flag"))
	if tasks := kerneltest.All(t, f, kernel.Tasks); len(tasks) != 1 || tasks[0].RelatedID != "food" || !strings.Contains(tasks[0].Notes, "110%") {
		t.Errorf("to-dos: %+v", tasks)
	}
}

// The automation that waits for a budget to go over its limit starts when a transfer that pays a bill does it:
// once for each time, not for what is spent after that, and again when it happens again.
func TestATransferThatPushesABudgetOverCountsOnce(t *testing.T) {
	f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "loan", Label: "Car loan", Amount: usd(-9000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 15), AccountID: "checking", CategoryID: "food"})
	out, in := purchase("out", "Car loan", -9000), purchase("in", "Car loan", 9000)
	out.CategoryID, out.TransferAccountID, out.Date = "", "loan", day(time.March, 15)
	in.CategoryID, in.AccountID, in.TransferAccountID, in.Date = "", "loan", "checking", day(time.March, 15)
	runs := func() int { return len(page(t, api).Runs) }
	pay := func() kernel.Receipt {
		t.Helper()
		return must[kernel.Receipt](t)(f.Do(t.Context(), kernel.Command{Name: "test.pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if err := kernel.Put(tx, kernel.Transactions, out); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Transactions, in)
		}}))
	}

	put(t, f, kernel.Transactions, purchase("1", "Shop", -1000))
	paid := pay() // $10 and $90 of $100
	if runs() != 0 {
		t.Fatal("it started at the limit and not over it")
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), paid))
	put(t, f, kernel.Transactions, purchase("2", "Shop", -1500))
	if runs() != 0 {
		t.Fatal("it started before the bill was paid")
	}
	paid = pay()
	tasks := kerneltest.All(t, f, kernel.Tasks)
	if runs() != 1 || len(tasks) != 1 || tasks[0].RelatedID != "food" {
		t.Fatalf("the bill was paid: %d runs and %+v", runs(), tasks)
	}
	later := put(t, f, kernel.Transactions, purchase("3", "Shop", -500))
	if runs() != 1 {
		t.Error("what was spent after that started it again")
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), later))
	must[kernel.Receipt](t)(f.Undo(t.Context(), paid))
	if runs() != 0 || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Error("Undo left the run or its to-do")
	}
	if pay(); runs() != 1 {
		t.Errorf("paid again: %d runs, want 1", runs())
	}
}

func TestWorkflowNeverSetsIncomeCategoryOnExpense(t *testing.T) {
	f, api := household(t, flow("bad", workflow.TriggerTxnAdded,
		does(workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "salary"})))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome})
	put(t, f, kernel.Transactions, purchase("exp", "Shop", -1500))
	if got := find(t, f, kernel.Transactions, "exp"); got.CategoryID == "salary" {
		t.Fatalf("workflow set income category on expense: %+v", got)
	}
	runs := page(t, api).Runs
	if len(runs) != 1 || runs[0].Effects[0].State != workflow.EffectSkipped {
		t.Fatalf("expected skipped setCategory effect, got %+v", runs)
	}
}

// In the flex method the everyday amount is the budget: going over it starts the workflow and leaves one to-do,
// and the budget for food, which is over long before, does neither.
func TestTheEverydayAmountGoingOverCountsOnce(t *testing.T) {
	f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver})))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "flex", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.BudgetMethodology, household.FlexBudget = string(budgeting.MethodFlex), 200_00
		return kernel.PutSettings(tx, household)
	}}); err != nil {
		t.Fatal(err)
	}
	put(t, f, kernel.Transactions, purchase("1", "Shop", -150_00)) // over the 100 dollars for food
	if n := len(page(t, api).Runs); n != 0 {
		t.Fatalf("the budget for food started %d workflows", n)
	}
	put(t, f, kernel.Transactions, purchase("2", "Shop", -60_00))
	put(t, f, kernel.Transactions, purchase("3", "Shop", -60_00))
	tasks := kerneltest.All(t, f, kernel.Tasks)
	if n := len(page(t, api).Runs); n != 1 || len(tasks) != 1 {
		t.Fatalf("%d runs and %+v", n, tasks)
	}
	if got := kerneltext.Say(tasks[0].Custom["titleKey"].(string)); got != tasks[0].Title || tasks[0].RelatedID != "" {
		t.Errorf("the to-do %+v", tasks[0])
	}
	if _, err := api.Run(t.Context(), "press", "over"); err != nil {
		t.Fatal(err)
	}
	if n := len(kerneltest.All(t, f, kernel.Tasks)); n != 1 {
		t.Errorf("%d to-dos after the second run", n)
	}
}

// TestARunThatBreaksInTheMiddleLeavesNothing fails when a run keeps what it did before it broke off, or its record.
func TestARunThatBreaksInTheMiddleLeavesNothing(t *testing.T) {
	odd := errors.New("odd")
	f, api := working(t, func(tx *kernel.Tx) (int, error) {
		return 0, errors.Join(kernel.Put(tx, kernel.Transactions, purchase("rent", "Rent", -900)), odd)
	}, flow("w", workflow.TriggerManual, todo("Look"), does(workflow.Action{Kind: workflow.ActionPostRecurring})))
	if _, err := api.Run(t.Context(), "press", "w"); !errors.Is(err, odd) {
		t.Errorf("it says %v", err)
	}
	if len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(kerneltest.All(t, f, kernel.Transactions)) != 0 || len(page(t, api).Runs) != 0 {
		t.Error("something stayed behind")
	}
}

// Limits are in the main currency. What has no exchange rate is not compared: it is neither flagged by its
// bare number nor passed over in silence, and it says so once however many came.
func TestALimitIsInTheMainCurrency(t *testing.T) {
	large := flow("large", workflow.TriggerTxnAdded, when("txn_abs >= 100"), does(workflow.Action{Kind: workflow.ActionFlagReview}))
	f, api := household(t, large)
	in := func(id, account string, amount money.Money) domain.Transaction {
		txn := purchase(id, "Shop "+id, 0)
		txn.AccountID, txn.Amount = account, amount
		return txn
	}
	receipt := put(t, f, kernel.Transactions, in("euro-small", "euro", money.New(-7900, "EUR")), in("euro-large", "euro", money.New(-8000, "EUR")),
		in("yen1", "yen", money.New(-9000, "JPY")), in("yen2", "yen", money.New(-50, "JPY")))
	same(t, "notices", notices(receipt), []string{workflows.NoticeNotCompared + " Name of large"})
	if args := receipt.Notices[0].Args; !slices.Equal(args, []any{"Name of large", "JPY"}) {
		t.Errorf("the notice says %v", args)
	}
	for id, flagged := range map[string]bool{"euro-small": false, "euro-large": true, "yen1": false, "yen2": false} {
		if got := slices.Contains(find(t, f, kernel.Transactions, id).Tags, workflow.ReviewTag); got != flagged {
			t.Errorf("%s is flagged: %v", id, got)
		}
	}
	var seen []string
	for _, run := range kerneltest.All(t, f, kernel.WorkflowRuns) {
		seen = append(seen, strings.Join(run.CauseIDs, " ")+" "+run.Problem)
	}
	slices.Sort(seen)
	same(t, "runs", seen, []string{"euro-large ", "yen1 " + workflows.ProblemNotCompared, "yen2 " + workflows.ProblemNotCompared})
	// Nothing is wrong with the workflow itself, and a try passes over what it cannot compare.
	same(t, "problems", fields(rowOf(t, api, "large").Problems), nil)
	if run := must[workflows.OldRun](t)(api.Preview(t.Context(), "large")); !run.Matched || run.Transaction.ID != "euro-large" {
		t.Errorf("tried with %+v", run.Transaction)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(page(t, api).Runs) != 0 {
		t.Errorf("undo: %v", err)
	}
}

// A workflow that filed a refund under a category for spending left it as income.
func TestAWorkflowMarksMoneyBack(t *testing.T) {
	f, _ := household(t, flow("sort", workflow.TriggerTxnAdded, does(workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "fun"})))
	put(t, f, kernel.Transactions, purchase("back", "Shop", 1500))
	put(t, f, kernel.Transactions, purchase("bought", "Shop", -1500))
	for id, want := range map[string]bool{"back": true, "bought": false} {
		if got := find(t, f, kernel.Transactions, id); got.CategoryID != "fun" || got.MoneyBack != want {
			t.Errorf("%s: %+v, want money back %v", id, got, want)
		}
	}
}
