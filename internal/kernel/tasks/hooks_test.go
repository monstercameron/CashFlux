// SPDX-License-Identifier: MIT

package tasks_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
)

// change runs a command of another area.
func change(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) kernel.Receipt {
	t.Helper()
	receipt, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func post(t *testing.T, f *kerneltest.Fixture, txns ...domain.Transaction) kernel.Receipt {
	t.Helper()
	return change(t, f, func(tx *kernel.Tx) error {
		for _, txn := range txns {
			if err := kernel.Put(tx, kernel.Transactions, txn); err != nil {
				return err
			}
		}
		return nil
	})
}

func txn(id, payee string, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", CategoryID: "groceries", Date: today, Payee: payee, Amount: money.New(amount, "USD")}
}

func closesWhen(rule domain.TaskResolve) func(*domain.Task) {
	return func(t *domain.Task) { t.Resolve = &rule }
}

func TestATaskClosesWhenItsRefundArrives(t *testing.T) {
	refund := domain.TaskResolve{MatchPayee: "acme", MatchAmountMinor: 2500, MatchToleranceMinor: 100, MatchRefund: true}
	f, _ := household(t, task("chase", due(today), every(tasks.Weekly), closesWhen(refund)), task("done", done, closesWhen(refund)))
	if got := post(t, f, txn("1", "Acme", -2500)); len(got.Notices) != 0 {
		t.Errorf("a charge closed a task that waits for a refund: %+v", got.Notices)
	}
	nameless := txn("2", "", 2480)
	nameless.Desc = "ACME returns"
	got := post(t, f, txn("3", "Someone", 5), nameless)
	if len(got.Notices) != 1 || got.Notices[0].Code != tasks.NoticeDoneForYou || got.Notices[0].Args[0] != "chase" {
		t.Fatalf("got %+v", got.Notices)
	}
	if stored(t, f, "chase").Status != domain.StatusDone || !stored(t, f, "chase~2").Due.Equal(day(time.March, 25)) {
		t.Error("a repeating task did not continue with its next one")
	}
	if _, err := f.Kernel.Undo(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if stored(t, f, "chase").Status != domain.StatusOpen || slices.Contains(ids(t, f), "chase~2") {
		t.Error("undoing the transaction left the task closed")
	}
}

func TestATaskClosesWhenItsConditionHolds(t *testing.T) {
	f, _ := household(t,
		task("review", closesWhen(domain.TaskResolve{Condition: "txns_review_queue == 0"})),
		task("budget", closesWhen(domain.TaskResolve{Condition: "budget_food_over <= 0"})),
		task("gym", closesWhen(domain.TaskResolve{Condition: `and(txn_abs > 50, contains(txn_payee, "Gym"))`})),
		task("broken", closesWhen(domain.TaskResolve{Condition: "nonsense ("})),
		task("text", closesWhen(domain.TaskResolve{Condition: `"yes"`})),
		task("empty", closesWhen(domain.TaskResolve{})))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense})
	unsorted := txn("1", "Shop", -15000)
	kerneltest.Seed(t, f, kernel.Transactions, unsorted, func() domain.Transaction { x := txn("2", "?", -1); x.CategoryID = ""; return x }())

	closed := func() []string {
		var out []string
		for _, id := range []string{"review", "budget", "gym", "broken", "text", "empty"} {
			if stored(t, f, id).Status == domain.StatusDone {
				out = append(out, id)
			}
		}
		return out
	}
	post(t, f, txn("3", "Gym", -4000))
	if got := closed(); len(got) != 0 {
		t.Fatalf("closed too early: %v", got)
	}
	// Sorting the last transaction empties the queue: an edit is enough, nothing has to be added.
	post(t, f, txn("2", "?", -1))
	if got := closed(); !slices.Equal(got, []string{"review"}) {
		t.Fatalf("closed %v, want the review", got)
	}
	change(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")})
	})
	if got := closed(); !slices.Equal(got, []string{"review", "budget"}) {
		t.Fatalf("closed %v, want the budget as well", got)
	}
	post(t, f, txn("4", "Gym", -6000))
	if got := closed(); !slices.Equal(got, []string{"review", "budget", "gym"}) {
		t.Fatalf("closed %v, want the gym as well", got)
	}
}

func TestDeletedRecordsAreUnlinked(t *testing.T) {
	link := func(kind tasks.LinkKind, id string) func(*domain.Task) {
		return func(t *domain.Task) { t.RelatedType, t.RelatedID = kind, id }
	}
	f, _ := household(t, task("a", link(tasks.ToAccount, "checking")), task("b", link(tasks.ToBudget, "food")),
		task("g", link(tasks.ToGoal, "roof")), task("t", link(tasks.ToTransaction, "1")),
		task("m", func(t *domain.Task) { t.MemberID = "ana" }), task("same-id", link(tasks.ToGoal, "food")))
	kerneltest.Seed(t, f, kernel.Transactions, txn("1", "Shop", -100))
	post(t, f, txn("1", "Shop", -200))
	if stored(t, f, "t").RelatedID != "1" {
		t.Error("an edited transaction was unlinked")
	}
	receipt := change(t, f, func(tx *kernel.Tx) error {
		_, a := kernel.Delete(tx, kernel.Accounts, "checking")
		_, b := kernel.Delete(tx, kernel.Budgets, "food")
		_, g := kernel.Delete(tx, kernel.Goals, "roof")
		_, x := kernel.Delete(tx, kernel.Transactions, "1")
		_, m := kernel.Delete(tx, kernel.Members, "ana")
		return errors.Join(a, b, g, x, m)
	})
	for _, id := range []string{"a", "b", "g", "t", "m"} {
		if got := stored(t, f, id); got.RelatedID != "" || got.RelatedType != tasks.Unlinked || got.MemberID != "" {
			t.Errorf("%s still refers to something deleted: %+v", id, got)
		}
	}
	if stored(t, f, "same-id").RelatedID != "food" {
		t.Error("a link of another kind was removed because it has the same id")
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if stored(t, f, "a").RelatedID != "checking" || stored(t, f, "m").MemberID != "ana" {
		t.Error("undo did not bring the links back")
	}
}

func circles(err error) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && invalid.Problems[0].Code == tasks.RuleCircle
}

func TestNoTaskBecomesAStepOfItself(t *testing.T) {
	f, _ := household(t, task("loose"))
	put := func(task domain.Task) error {
		_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.nest", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Tasks, task)
		}})
		return err
	}
	if err := put(task("move", under("fuel"))); !circles(err) {
		t.Errorf("a loop of three was accepted: %v", err)
	}
	if err := put(task("move", under("move"))); !circles(err) {
		t.Errorf("a loop of one was accepted: %v", err)
	}
	if err := put(task("move", under("loose"))); err != nil {
		t.Errorf("a sound move was refused: %v", err)
	}
}

func TestUndoDoesNotOrphanSteps(t *testing.T) {
	f, api := household(t)
	added, err := api.Add(t.Context(), rent())
	if err != nil {
		t.Fatal(err)
	}
	step := tasks.Draft{ID: "step", ParentID: "rent", Fields: tasks.Fields{Title: "Find the letter"}}
	stepAdded, err := api.Add(t.Context(), step)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Undo(t.Context(), added); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("undo took a task away from its step: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), stepAdded); err != nil {
		t.Fatal(err)
	}
	removed, err := api.Remove(t.Context(), "fuel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Remove(t.Context(), "van"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Undo(t.Context(), removed.Receipt); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("undo brought a step back without its task: %v", err)
	}
}

// Old data has two to-dos that are steps of each other, and one that is a step of itself.
func TestOldCirclesAreTakenApart(t *testing.T) {
	old := func(t *testing.T) (*kerneltest.Fixture, tasks.API) {
		f, api := household(t)
		kerneltest.Seed(t, f, kernel.Tasks, task("hen", under("egg")), task("egg", under("hen")), task("tail", under("tail")))
		return f, api
	}
	for _, id := range []string{"hen", "egg", "tail"} {
		t.Run(id, func(t *testing.T) {
			f, api := old(t)
			before := []domain.Task{stored(t, f, "hen"), stored(t, f, "egg"), stored(t, f, "tail")}
			receipt, err := api.Separate(t.Context(), id)
			if err != nil {
				t.Fatalf("nobody can take them apart: %v", err)
			}
			if got := stored(t, f, id); got.ParentID != "" {
				t.Fatalf("%s is a step of %q still", id, got.ParentID)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatalf("the Undo right after: %v", err)
			}
			for i, was := range before {
				if got := stored(t, f, was.ID); got.ParentID != was.ParentID || got.Order != was.Order {
					t.Errorf("%d: got %+v, want %+v", i, got, was)
				}
			}
			removed, err := api.Remove(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Kernel.Undo(t.Context(), removed.Receipt); err != nil {
				t.Errorf("the Undo right after removing: %v", err)
			}
		})
	}
	f, api := old(t)
	if _, err := api.Prioritize(t.Context(), tasks.High, "hen"); err != nil {
		t.Errorf("a change that has nothing to do with it: %v", err)
	}
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.nest", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Tasks, task("move", under("move")))
	}})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !slices.Equal(invalid.Problems[0].Args, []any{"move", "move"}) {
		t.Errorf("a new circle: %v, want one that names the to-do", err)
	}
}

func TestSeparate(t *testing.T) {
	f, api := household(t)
	receipt, err := api.Separate(t.Context(), "fuel")
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(t, f, "fuel"); got.ParentID != "" {
		t.Errorf("it is a step still: %+v", got)
	}
	if again, err := api.Separate(t.Context(), "fuel"); err != nil || len(again.Changes) != 0 {
		t.Errorf("one that is on its own already: %+v, %v", again, err)
	}
	if _, err := api.Separate(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("one that is gone: %v", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || stored(t, f, "fuel").ParentID != "van" {
		t.Errorf("the Undo: %v, %+v", err, stored(t, f, "fuel"))
	}
}

// Only an area that forgets the steps could do this. Nobody would see them again.
func TestNoCommandLeavesAStepBehind(t *testing.T) {
	f, _ := household(t)
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.drop", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Tasks, "van")
		return err
	}})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != tasks.RuleStep {
		t.Errorf("got %v, want %s", err, tasks.RuleStep)
	}
}
