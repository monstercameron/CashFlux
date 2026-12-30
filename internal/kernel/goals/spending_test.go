// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func withHooks(cfg *kernel.Config) { cfg.Reactions, cfg.Invariants = Reactions(), Invariants() }

func fixture(t *testing.T, all ...domain.Goal) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, withHooks)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(200000)},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(500000)})
	kerneltest.Seed(t, f, kernel.Goals, all...)
	return f
}

func repairs(loose int64, set ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: "repairs", Name: "Car repairs", IsSinkingFund: true, CategoryID: "car",
		TargetAmount: usd(100000), CurrentAmount: usd(loose), Allocations: set}
}

func purchase(f *kerneltest.Fixture, id string, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", CategoryID: "car", Date: f.Today(), Amount: usd(-amount)}
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(tx *kernel.Tx) error) (kernel.Receipt, error) {
	t.Helper()
	return f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
}

func put(t *testing.T, f *kerneltest.Fixture, transactions ...domain.Transaction) kernel.Receipt {
	t.Helper()
	receipt, err := do(t, f, func(tx *kernel.Tx) error {
		for _, txn := range transactions {
			if err := kernel.Put(tx, kernel.Transactions, txn); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func remove(t *testing.T, f *kerneltest.Fixture, id string) kernel.Receipt {
	t.Helper()
	receipt, err := do(t, f, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Goal {
	t.Helper()
	for _, g := range kerneltest.All(t, f, kernel.Goals) {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("there is no goal %q", id)
	return domain.Goal{}
}

// TestSpendingFollowsTheSpecification replays the events of formal/goals/Spending.tla.
func TestSpendingFollowsTheSpecification(t *testing.T) {
	f := fixture(t, repairs(50000))
	holds := func(what string, want int64) {
		t.Helper()
		if got := stored(t, f, "repairs").CurrentAmount; got != usd(want) {
			t.Errorf("%s: the fund holds %v, want %d", what, got, want)
		}
	}
	put(t, f, purchase(f, "a", 12000))
	second := put(t, f, purchase(f, "b", 12000))
	holds("the same repair typed in twice", 26000)
	remove(t, f, "b")
	holds("the copy is deleted", 38000)
	put(t, f, purchase(f, "a", 60000))
	holds("it cost more than there is", 0)
	other := purchase(f, "a", 60000)
	other.CategoryID = "food"
	moved := put(t, f, other)
	holds("it was food", 50000)
	if _, err := f.Undo(t.Context(), moved); err != nil {
		t.Fatal(err)
	}
	holds("undone", 0)
	remove(t, f, "a")
	holds("nothing is left", 50000)
	if _, err := f.Undo(t.Context(), second); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an undo of something that changed since: %v", err)
	}
	holds("a refused undo", 50000)
	if spent := stored(t, f, "repairs").Spent; spent != nil {
		t.Errorf("the fund remembers %v", spent)
	}
}

func TestAPurchaseAndItsFundAreSavedTogether(t *testing.T) {
	f := fixture(t, repairs(0, domain.GoalAllocation{AccountID: "checking", Amount: usd(5000)}))
	before := f.Store.Dump()
	failure := errors.New("the disk is full")
	f.Store.FailCommits(failure)
	if _, err := do(t, f, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, purchase(f, "a", 100)) }); !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a failed commit changed something")
	}
	f.Store.FailCommits(nil)
	receipt := put(t, f, purchase(f, "a", 100))
	if len(receipt.Changes) != 2 || stored(t, f, "repairs").Allocations[0].Amount != usd(4900) {
		t.Errorf("%d changes, %v", len(receipt.Changes), stored(t, f, "repairs").Allocations)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not restore the household: %v", err)
	}
}

func TestTheHouseholdHearsWhatWasLeftOut(t *testing.T) {
	fund := repairs(0, domain.GoalAllocation{AccountID: "euro", Amount: money.New(5000, "EUR")})
	f := fixture(t, fund)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(9000, "EUR")})
	receipt := put(t, f, purchase(f, "a", 100), purchase(f, "b", 100))
	if want := []kernel.Notice{{Code: NoticeSpendingRate, Args: []any{"Car repairs", "EUR"}}}; !reflect.DeepEqual(receipt.Notices, want) {
		t.Errorf("without a rate: %v", receipt.Notices)
	}
	if got := stored(t, f, "repairs").Allocations; !reflect.DeepEqual(got, fund.Allocations) {
		t.Errorf("the fund holds %v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, purchase(f, "old", 100))
	receipt = remove(t, f, "old")
	if want := []kernel.Notice{{Code: NoticeSpendingUnrecorded, Args: []any{"Car repairs"}}}; !reflect.DeepEqual(receipt.Notices, want) {
		t.Errorf("without a record: %v", receipt.Notices)
	}
}

func TestPurchasesWithoutAFund(t *testing.T) {
	f := fixture(t, domain.Goal{ID: "trip", Name: "Trip", CategoryID: "car", TargetAmount: usd(1000), CurrentAmount: usd(500)})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	if receipt := put(t, f, purchase(f, "a", 100)); len(receipt.Changes) != 1 {
		t.Errorf("%d changes", len(receipt.Changes))
	}
}

func TestFutureAndExcludedPurchasesWaitAndSettleOnTheirDay(t *testing.T) {
	f := fixture(t, repairs(0, domain.GoalAllocation{AccountID: "checking", Amount: usd(50000)}))
	api := New(f.Kernel)

	// Excluded purchase takes nothing.
	excl := purchase(f, "excl", 10000)
	excl.ExcludeFromReports = true
	put(t, f, excl)
	if got := stored(t, f, "repairs").Allocations[0].Amount; got != usd(50000) {
		t.Fatalf("excluded purchase drained fund to %v", got)
	}

	// Future purchase waits as pending without draining today.
	fut := purchase(f, "fut", 30000)
	fut.Date = f.Today().AddDate(0, 0, 5)
	put(t, f, fut)
	if got := stored(t, f, "repairs").Allocations[0].Amount; got != usd(50000) {
		t.Fatalf("future purchase drained fund early to %v", got)
	}

	// Advance past fut's day and trigger spend with a second purchase: both settle cleanly.
	f.Clock.Set(f.Clock.Now().AddDate(0, 0, 6))
	put(t, f, purchase(f, "now", 5000))
	if got := stored(t, f, "repairs").Allocations[0].Amount; got != usd(15000) {
		t.Fatalf("after due pending + new purchase: fund holds %v, want $150.00", got)
	}

	// Second future purchase settled by TakeOut once its day arrives.
	fut2 := purchase(f, "fut2", 10000)
	fut2.Date = f.Today().AddDate(0, 0, 5)
	put(t, f, fut2)
	f.Clock.Set(f.Clock.Now().AddDate(0, 0, 6))
	amt := usd(2000)
	if _, err := api.TakeOut(t.Context(), TakeOut{ID: "to-1", GoalID: "repairs", AccountID: "checking", Amount: &amt}); err != nil {
		t.Fatalf("TakeOut after due pending: %v", err)
	}
	if got := stored(t, f, "repairs").Allocations[0].Amount; got != usd(3000) {
		t.Fatalf("after pending ($100) + TakeOut ($20): fund holds %v, want $30.00", got)
	}

	// Creating a sinking fund when a future purchase already exists records it as pending.
	fut3 := purchase(f, "fut3", 4000)
	fut3.CategoryID = "travel"
	fut3.Date = f.Today().AddDate(0, 0, 10)
	put(t, f, fut3)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "travel", Name: "Travel", Kind: domain.KindExpense})
	target := usd(20000)
	if _, err := api.Add(t.Context(), Draft{ID: "trip", Name: "Trip", Measure: Money, Currency: "USD", Target: &target, CategoryID: "travel", OwnerID: Shared}); err != nil {
		t.Fatalf("Add sinking fund with existing future purchase: %v", err)
	}
	if len(stored(t, f, "trip").Spent) != 1 || !stored(t, f, "trip").Spent[0].Pending {
		t.Fatalf("expected pending entry on new sinking fund, got %+v", stored(t, f, "trip").Spent)
	}
	// Editing a plain goal to link a sinking-fund category also records existing future purchases as pending.
	if _, err := api.Add(t.Context(), Draft{ID: "plain", Name: "Plain", Measure: Money, Currency: "USD", Target: &target, OwnerID: Shared}); err != nil {
		t.Fatalf("Add plain: %v", err)
	}
	plainDetail, err := api.Goal(t.Context(), "plain")
	if err != nil {
		t.Fatalf("Goal plain: %v", err)
	}
	edit := plainDetail.Form
	edit.CategoryID = "travel"
	if _, err := api.Edit(t.Context(), Edit{Draft: edit.Draft, Stamp: edit.Stamp}); err != nil {
		t.Fatalf("Edit plain to sinking fund: %v", err)
	}
	if len(stored(t, f, "plain").Spent) != 1 || !stored(t, f, "plain").Spent[0].Pending {
		t.Fatalf("expected pending entry after Edit, got %+v", stored(t, f, "plain").Spent)
	}

	// Multiple pending entries where one becomes due while another stays in the future:
	// reading Page/Goal reflects the due entry immediately without saving, and editing
	// the due transaction itself on its day settles it cleanly while keeping the later pending entry.
	setTrip := usd(10000)
	if _, err := api.SetAside(t.Context(), SetAside{ID: "sa-trip", GoalID: "trip", AccountID: "checking", Amount: &setTrip}); err != nil {
		t.Fatalf("SetAside trip: %v", err)
	}
	futLater := purchase(f, "fut4", 2500)
	futLater.CategoryID = "travel"
	futLater.Date = f.Today().AddDate(0, 0, 20)
	put(t, f, futLater)

	// Advance past fut3 (+10d) while fut4 (+20d) is still in the future.
	f.Clock.Set(f.Clock.Now().AddDate(0, 0, 12))
	tripDetail, err := api.Goal(t.Context(), "trip")
	if err != nil {
		t.Fatalf("Goal trip after fut3 due: %v", err)
	}
	if tripDetail.Have == nil || *tripDetail.Have != usd(6000) {
		t.Fatalf("Goal trip before save: Have = %v, want $60.00", tripDetail.Have)
	}
	// Editing fut3 directly on its day triggers collectDuePending with fut3 in skip and fut4 still kept.
	fut3Edited := fut3
	fut3Edited.Amount = usd(-4500)
	put(t, f, fut3Edited)
	tripStored := stored(t, f, "trip")
	if tripStored.Allocations[0].Amount != usd(5500) {
		t.Fatalf("after editing due fut3 to $45: fund holds %v, want $55.00", tripStored.Allocations[0].Amount)
	}
	if len(tripStored.Spent) != 2 {
		t.Fatalf("expected settled fut3 + still-pending fut4, got %+v", tripStored.Spent)
	}
}

// A purchase is corrected before its day, or money is linked to it. Its day comes, and the goal pays with the next
// change of a goal. Then the correction is taken back, which puts back the purchase and not the goal.
func TestAnUndoOfWhatHappenedBeforeTheDay(t *testing.T) {
	const before, after = 50000, 50000 - 30000
	for name, first := range map[string]func(f *kerneltest.Fixture) kernel.Receipt{
		"the price": func(f *kerneltest.Fixture) kernel.Receipt {
			dearer := purchase(f, "a", 45000)
			dearer.Date = f.Today().AddDate(0, 0, 5)
			return put(t, f, dearer)
		},
		"money back": func(f *kerneltest.Fixture) kernel.Receipt {
			back := purchase(f, "back", 0)
			back.Amount, back.Date = usd(8000), f.Today()
			put(t, f, back)
			receipt, err := do(t, f, func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.TxnLinks, domain.RefundLink("a", "back", tx.Now()))
			})
			if err != nil {
				t.Fatal(err)
			}
			return receipt
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture(t, repairs(0, domain.GoalAllocation{AccountID: "checking", Amount: usd(before)}))
			bought := purchase(f, "a", 30000)
			bought.Date = f.Today().AddDate(0, 0, 5)
			put(t, f, bought)
			correction := first(f)
			f.Clock.Set(f.Clock.Now().AddDate(0, 0, 6))
			other := purchase(f, "other", 100)
			other.CategoryID = "food"
			put(t, f, other)
			undone, err := f.Undo(t.Context(), correction)
			if err != nil {
				t.Fatal(err)
			}
			if got := stored(t, f, "repairs").Allocations[0].Amount; got != usd(after) {
				t.Errorf("after the Undo the goal holds %v, want %v", got, usd(after))
			}
			if _, err := f.Undo(t.Context(), undone); err != nil {
				t.Fatal(err)
			}
			if got := stored(t, f, "repairs").Allocations[0].Amount; got == usd(after) {
				t.Errorf("after putting it back the goal still holds %v", got)
			}
		})
	}
}
