// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func ruled(c *kernel.Config) { c.Reactions, c.Invariants = accounts.Reactions(), accounts.Invariants() }

// writes runs a command that puts one record, or removes it when there is none.
func writes[T any](t *testing.T, f *kerneltest.Fixture, c kernel.Collection[T], value T, there bool) kernel.Receipt {
	t.Helper()
	f.Clock.Set(f.Now().Add(1))
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.write", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if there {
			return kernel.Put(tx, c, value)
		}
		_, err := kernel.Delete(tx, c, c.ID(value))
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// back undoes an entry the way the Activity page does.
func back(t *testing.T, f *kerneltest.Fixture, entryID string) error {
	t.Helper()
	_, err := f.Reverse(t.Context(), entryID, func(*kernel.Tx, kernel.Reversal) error { return nil })
	return err
}

// An account changed while it was empty. Whatever was recorded in it since keeps it what it is.
func TestAnUndoKeepsWhatIsRecordedInAnAccount(t *testing.T) {
	euros := func(a *domain.Account) { a.Currency, a.OpeningBalance.Currency = "EUR", "EUR" }
	card := func(a *domain.Account) {
		a.Type, a.Class, a.LiabilitySign = domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed
	}
	retirement := func(a *domain.Account) { a.Type = domain.TypeRetirement }
	payment := func(t *testing.T, f *kerneltest.Fixture) {
		code := record(t, f, kernel.Accounts, "spare").Currency
		writes(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "spare", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, code)}, true)
	}
	for _, test := range []struct {
		name   string
		turn   func(*domain.Account)
		record func(*testing.T, *kerneltest.Fixture)
		want   string
	}{
		{"nothing recorded", euros, func(*testing.T, *kerneltest.Fixture) {}, ""},
		{"payment, currency", euros, payment, accounts.RuleCurrency},
		{"payment, owned or owed", card, payment, accounts.RuleKind},
		{"payment, taxes", retirement, payment, ""},
		{"holding", euros, func(t *testing.T, f *kerneltest.Fixture) {
			writes(t, f, kernel.Holdings, domain.Holding{ID: "h", AccountID: "spare", Ticker: "VTI"}, true)
		}, accounts.RuleCurrency},
		{"sale, taxes", retirement, func(t *testing.T, f *kerneltest.Fixture) {
			writes(t, f, kernel.RealizedSales, domain.RealizedSale{ID: "s", AccountID: "spare"}, true)
		}, accounts.RuleTaxKind},
		{"bill", euros, func(t *testing.T, f *kerneltest.Fixture) {
			writes(t, f, kernel.Recurring, domain.Recurring{ID: "r", Label: "Gym", AccountID: "spare", Amount: money.New(-5_00, "USD")}, true)
		}, accounts.RuleCurrency},
		{"money for a goal", euros, func(t *testing.T, f *kerneltest.Fixture) {
			trip := domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(50_00, "EUR"), CurrentAmount: money.New(5_00, "EUR"),
				Allocations: []domain.GoalAllocation{{AccountID: "spare", Amount: money.New(5_00, "EUR")}}}
			writes(t, f, kernel.Goals, trip, true)
		}, accounts.RuleCurrency},
		{"planned transfer", euros, func(t *testing.T, f *kerneltest.Fixture) {
			writes(t, f, kernel.Earmarks, domain.Earmark{ID: "e", FromID: "spare", DestinationID: "savings"}, true)
		}, accounts.RuleCurrency},
		{"in another account", euros, func(t *testing.T, f *kerneltest.Fixture) {
			writes(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "savings", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, "USD")}, true)
		}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, _ := household(t, ruled)
			spare := record(t, f, kernel.Accounts, "spare")
			test.turn(&spare)
			turned := writes(t, f, kernel.Accounts, spare, true)
			test.record(t, f)
			err := back(t, f, turned.EntryID)
			if test.want == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			wantProblems(t, err, test.want)
			if now := record(t, f, kernel.Accounts, "spare"); now.Type != spare.Type || now.Currency != spare.Currency {
				t.Errorf("the account is %+v all the same", now)
			}
		})
	}
}

// A payment does not come back into an account that is another kind by now, and does so when the account
// has only a new name.
func TestAPaymentComesBackIntoTheAccountItWasIn(t *testing.T) {
	for want, change := range map[string]func(*domain.Account){
		accounts.RuleKind: func(a *domain.Account) {
			a.Type, a.Class, a.LiabilitySign = domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed
		},
		"": func(a *domain.Account) { a.Name = "Everyday" },
	} {
		f, _ := household(t, ruled)
		payment := domain.Transaction{ID: "t", AccountID: "spare", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, "USD")}
		writes(t, f, kernel.Transactions, payment, true)
		gone := writes(t, f, kernel.Transactions, payment, false)
		spare := record(t, f, kernel.Accounts, "spare")
		change(&spare)
		writes(t, f, kernel.Accounts, spare, true)
		if err := back(t, f, gone.EntryID); want != "" {
			wantProblems(t, err, want)
		} else if err != nil {
			t.Errorf("refused: %v", err)
		}
	}
}

// withPayment is the account "spare" with a payment and a match with a statement that includes it.
func withPayment(t *testing.T) (*kerneltest.Fixture, domain.Transaction) {
	t.Helper()
	f, _ := household(t, ruled)
	payment := domain.Transaction{ID: "t", AccountID: "spare", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, "USD"), Cleared: true}
	writes(t, f, kernel.Transactions, payment, true)
	return f, payment
}

func match(t *testing.T, f *kerneltest.Fixture, cents int64) {
	t.Helper()
	spare := record(t, f, kernel.Accounts, "spare")
	spare.Reconciliations = append(spare.Reconciliations, domain.Reconciliation{At: f.Now(), StatementDate: day(12), StatementBalance: money.New(cents, "USD")})
	writes(t, f, kernel.Accounts, spare, true)
}

func matches(t *testing.T, f *kerneltest.Fixture) int {
	t.Helper()
	return len(record(t, f, kernel.Accounts, "spare").Reconciliations)
}

func TestAnUndoOpensWhatNoLongerAddsUp(t *testing.T) {
	f, payment := withPayment(t)
	payment.Amount = money.New(-7_00, "USD")
	corrected := writes(t, f, kernel.Transactions, payment, true)
	match(t, f, 93_00)
	for step, want := range []int{0, 1, 0} { // undone, put back, undone
		if err := back(t, f, corrected.EntryID); err != nil || matches(t, f) != want {
			t.Fatalf("step %d leaves %d matches, want %d: %v", step, matches(t, f), want, err)
		}
	}
}

// An account that was removed comes back with a match, right after and after one of its payments is gone.
func TestAMatchComesBackWithItsAccount(t *testing.T) {
	f, payment := withPayment(t)
	match(t, f, 95_00)
	corrected := payment
	corrected.Amount = money.New(-7_00, "USD")
	opened := writes(t, f, kernel.Transactions, corrected, true)
	if matches(t, f) != 0 {
		t.Fatal("set-up: the correction leaves the match")
	}
	if _, err := f.Undo(t.Context(), opened); err != nil || matches(t, f) != 1 {
		t.Fatalf("the undo at once leaves %d matches: %v", matches(t, f), err)
	}

	opened = writes(t, f, kernel.Transactions, corrected, true)
	writes(t, f, kernel.Transactions, domain.Transaction{ID: "u", AccountID: "spare", Date: day(11), Payee: "Bakery", Amount: money.New(-1_00, "USD"), Cleared: true}, true)
	if err := back(t, f, opened.EntryID); err != nil || matches(t, f) != 0 {
		t.Errorf("with another payment before the statement %d matches come back: %v", matches(t, f), err)
	}
}

// A match that was taken back can return through the history, while the books have another entry by now.
func TestAMatchThatReturnsAloneHasToAddUp(t *testing.T) {
	for want, later := range map[int]bool{1: false, 0: true} {
		f, _ := withPayment(t)
		match(t, f, 95_00)
		spare := record(t, f, kernel.Accounts, "spare")
		spare.Reconciliations = nil
		gone := writes(t, f, kernel.Accounts, spare, true)
		if later {
			writes(t, f, kernel.Transactions, domain.Transaction{ID: "u", AccountID: "spare", Date: day(11), Payee: "Bakery", Amount: usd(-1_00), Cleared: true}, true)
		}
		if err := back(t, f, gone.EntryID); err != nil || matches(t, f) != want {
			t.Errorf("another payment %v: %d matches come back: %v", later, matches(t, f), err)
		}
	}
}

// Undoing a command that turned an account's currency and booked a transaction in the same command
// removes that transaction together with turning the account back, so the undo is allowed.
func TestAnUndoAllowsTurningBackWhenItAlsoRemovesTheRecordedEntry(t *testing.T) {
	f, _ := household(t, ruled)
	spare := record(t, f, kernel.Accounts, "spare")
	spare.Currency, spare.OpeningBalance.Currency = "EUR", "EUR"
	f.Clock.Set(f.Now().Add(1))
	together, err := f.Do(t.Context(), kernel.Command{Name: "test.turnAndPay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, spare); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{
			ID: "same-cmd", AccountID: "spare", Date: day(10), Payee: "Shop", Amount: money.New(-5_00, "EUR"),
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := back(t, f, together.EntryID); err != nil {
		t.Fatalf("undoing both account turn and entry together was refused: %v", err)
	}
	if now := record(t, f, kernel.Accounts, "spare"); now.Currency != "USD" {
		t.Errorf("currency after undo = %q, want USD", now.Currency)
	}
}
