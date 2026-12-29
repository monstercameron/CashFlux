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
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"balance=" + accounts.ProblemTooLarge}) {
		t.Errorf("statement: %v", got)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("a refused amount changed something")
	}
}

// Somebody who looks for an old account finds it, also when the archived ones are not on the page.
func TestTheSearchFindsArchivedAccounts(t *testing.T) {
	_, api := wealthy(t)
	name := page(t, api, accounts.View{Archived: true}).Archived[0].Name
	for _, archived := range []bool{false, true} {
		got := page(t, api, accounts.View{Search: name, Archived: archived})
		if len(got.Archived) != 1 || got.Archived[0].AccountID != "old" {
			t.Errorf("shown %v: a search for %q finds %+v", archived, name, got.Archived)
		}
		if got = page(t, api, accounts.View{Search: "fund", Archived: archived}); len(got.Archived) != 0 {
			t.Errorf("shown %v: a search for another account lists %+v", archived, got.Archived)
		}
	}
}

// The page knows of archived accounts before it lists them, so it offers to show them only when there are any.
func TestThePageCountsArchivedAccounts(t *testing.T) {
	_, api := wealthy(t)
	if got := page(t, api, accounts.View{}); got.PutAway != 1 || got.Archived != nil {
		t.Errorf("%d are archived, and %+v are listed", got.PutAway, got.Archived)
	}
	if _, err := api.SetArchived(t.Context(), "old", false); err != nil {
		t.Fatal(err)
	}
	if got := page(t, api, accounts.View{}); got.PutAway != 0 {
		t.Errorf("%d are archived after the only one came back", got.PutAway)
	}
}

// A page has nothing to list for a group without accounts in use, and yet somebody has to find it to rename or remove it.
func TestGroupsListsEveryGroup(t *testing.T) {
	f, api := organised(t)
	kerneltest.Seed(t, f, kernel.AccountGroups,
		domain.AccountGroup{ID: "past", Name: "Past", Order: 2, AccountIDs: []string{"old"}},
		domain.AccountGroup{ID: "later", Name: "Later", Order: 3})
	kerneltest.Seed(t, f, kernel.Institutions, domain.Institution{ID: "empty", Name: "Other bank"})
	want := accounts.Groups{CanEdit: true, Rows: []accounts.GroupRow{
		{ID: "daily", Name: "Daily", Accounts: 2, Archived: 1}, {ID: "past", Name: "Past", Accounts: 1, Archived: 1},
		{ID: "later", Name: "Later"}, {ID: "rest", Name: "Rest", Accounts: 2},
	}}
	if got, err := api.Groups(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
	f.Identity.Become(domain.RoleViewer)
	if got, err := api.Groups(t.Context()); err != nil || got.CanEdit || len(got.Rows) != 4 {
		t.Errorf("a viewer got %+v, %v", got, err)
	}
}

// The history and Undo call putting an account away and taking it back by their own names.
func TestTheHistoryTellsArchivingFromRestoring(t *testing.T) {
	f, api := household(t)
	for name, archived := range map[string]bool{"accounts.archive": true, "accounts.restore": false} {
		spare := asset("spare", "Spare", domain.TypeChecking)
		spare.Archived = !archived
		kerneltest.Seed(t, f, kernel.Accounts, spare)
		receipt, err := api.SetArchived(t.Context(), "spare", archived)
		if err != nil {
			t.Fatal(err)
		}
		if got := record(t, f, kernel.History, receipt.EntryID).Command; got != name {
			t.Errorf("archived %v is called %q", archived, got)
		}
	}
}
