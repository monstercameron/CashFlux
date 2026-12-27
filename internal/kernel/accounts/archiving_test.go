// SPDX-License-Identifier: MIT

package accounts_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Archiving a debt links the bill that only its name and amount connected to it, so that it waits with the debt.
// Every other bill stays as it is, and Undo takes the link back.
func TestArchivingADebtLinksOnlyTheBillThatPaysIt(t *testing.T) {
	f, api := household(t)
	loan := debt("loan", "Harbor Loan", domain.TypeLoan, domain.LiabilityNegativeOwed)
	loan.MinPayment = usd(150_00)
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	bill := func(id, label string, amount int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: label, Amount: usd(amount), AccountID: "checking", Cadence: domain.CadenceMonthly, NextDue: day(25)}
	}
	denied, other := bill("denied", "Harbor Loan", -150_00), bill("other", "Harbor Loan", -150_00)
	denied.PaysNoDebt, other.PaysAccountID = true, "card"
	kerneltest.Seed(t, f, kernel.Recurring,
		bill("guessed", "Harbor Loan payment", -150_00), bill("rent", "Rent", -900_00), denied, other)
	before := f.Store.Dump()

	receipt, err := api.SetArchived(t.Context(), "loan", true)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"guessed": "loan", "rent": "", "denied": "", "other": "card"} {
		if got := record(t, f, kernel.Recurring, id).PaysAccountID; got != want {
			t.Errorf("%s pays %q, want %q", id, got, want)
		}
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("undo did not take the link back")
	}
}

// The smallest number has no opposite, so what is owed cannot be turned into a balance.
func TestAnOwedAmountWithoutAnOppositeIsRefused(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	least := usd(math.MinInt64)

	_, err := api.SetBalance(t.Context(), "card", accounts.BalanceUpdate{EntryID: "fix", Target: least, Owed: true})
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"balance=" + accounts.ProblemTooLarge}) {
		t.Errorf("balance: %v", got)
	}
	_, err = api.KeepStatement(t.Context(), "card", accounts.Statement{Balance: &least, Owed: true, Day: day(18)})
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"balance=" + accounts.ProblemUnusable}) {
		t.Errorf("statement: %v", got)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("a refused amount changed something")
	}
}
