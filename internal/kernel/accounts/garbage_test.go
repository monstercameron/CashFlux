// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// refuses checks that a command says what is wrong, as field=code, and that everything is as it was before.
func refuses(t *testing.T, f *kerneltest.Fixture, name string, want []string, command func() error) {
	t.Helper()
	before := f.Store.Dump()
	if got := problemCodes(t, command()); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: problems = %v, want %v", name, got, want)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("%s: it was refused, and changed something", name)
	}
}

// Somebody chooses a bank for a new account while the other window deletes that bank.
func TestABankThatIsGoneIsRefused(t *testing.T) {
	f, api := household(t)
	draft := wallet()
	draft.InstitutionID = "deleted"
	refuses(t, f, "add", []string{"institution=accounts.problem.bankGone"}, func() error { return dropRec(api.Add(t.Context(), draft)) })

	change := edit(t, api, "savings")
	change.InstitutionID = "deleted"
	refuses(t, f, "edit", []string{"institution=accounts.problem.bankGone"}, func() error { return dropRec(api.Edit(t.Context(), change)) })

	savings := record(t, f, kernel.Accounts, "savings")
	savings.InstitutionID = "deleted" // an earlier version kept it
	kerneltest.Seed(t, f, kernel.Accounts, savings)
	change = edit(t, api, "savings")
	change.Notes = "The blue card"
	if _, err := api.Edit(t.Context(), change); err != nil {
		t.Fatalf("an account from before cannot be edited: %v", err)
	}
	if got := record[domain.Account](t, f, kernel.Accounts, "savings"); got.Notes != "The blue card" {
		t.Errorf("the note is %q", got.Notes)
	}
}

// A bank whose name holds only characters that nobody can see was a blank where its name belongs.
func TestABankThatShowsNothingIsRefused(t *testing.T) {
	const unseen = "\u202e\u200b"
	want := []string{"institution=kernel.problem.unseen"}
	f, api := household(t)
	draft := wallet()
	draft.Institution = unseen
	refuses(t, f, "add", want, func() error { return dropRec(api.Add(t.Context(), draft)) })
	change := edit(t, api, "savings")
	change.Institution = unseen
	refuses(t, f, "edit", want, func() error { return dropRec(api.Edit(t.Context(), change)) })

	savings := record(t, f, kernel.Accounts, "savings")
	savings.Institution = unseen // an earlier version kept it
	kerneltest.Seed(t, f, kernel.Accounts, savings)
	change = edit(t, api, "savings")
	change.Notes = "The blue card"
	if _, err := api.Edit(t.Context(), change); err != nil {
		t.Errorf("an account from before cannot be edited: %v", err)
	}
}

// A balance on a statement that is larger than any amount was kept, and then the form could not be opened again.
func TestAStatementBeyondTheLargestAmountIsRefused(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	for name, minor := range map[string]int64{"one more": money.MaxMinor + 1, "one less": -money.MaxMinor - 1, "most": math.MaxInt64, "least": math.MinInt64} {
		s := statement(minor, 18)
		want := []string{"balance=accounts.problem.tooLarge"}
		refuses(t, f, "keep "+name, want, func() error { return dropRec(api.KeepStatement(ctx, "checking", s)) })
		refuses(t, f, "compare "+name, want, func() error { _, err := api.Reconciliation(ctx, "checking", &s); return err })
		refuses(t, f, "adjust "+name, want, func() error {
			return dropRec(api.AdjustToStatement(ctx, "checking", accounts.Adjustment{EntryID: "a", Statement: s}))
		})
		refuses(t, f, "finish "+name, want, func() error {
			_, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: s})
			return err
		})
	}
	if _, err := api.KeepStatement(ctx, "checking", statement(money.MaxMinor, 18)); err != nil {
		t.Errorf("the largest amount: %v", err)
	}
}

// A browser hands over the year 0202 while somebody still types 2026.
func TestAStatementOfAMistypedYearIsRefused(t *testing.T) {
	f, api := household(t)
	s := statement(0, 18)
	s.Day = time.Date(202, time.March, 1, 0, 0, 0, 0, time.UTC)
	refuses(t, f, "keep", []string{"day=kernel.problem.day"}, func() error { return dropRec(api.KeepStatement(t.Context(), "checking", s)) })
}

// Every group that the page shows can be folded, however the accounts are grouped, and no other.
func TestOnlyAGroupOfThePageIsFolded(t *testing.T) {
	f, api := organised(t)
	ctx := t.Context()
	spare := record(t, f, kernel.Accounts, "spare")
	spare.Institution = "Élan Bank"
	kerneltest.Seed(t, f, kernel.Accounts, spare)
	folded := 0
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		for _, side := range page(t, api, accounts.View{By: by}).Sides {
			for _, group := range side.Groups {
				if _, err := api.SetFolded(ctx, group.ID, true); err != nil {
					t.Errorf("%s, %q: %v", by, group.ID, err)
				}
				folded++
			}
		}
		for _, side := range page(t, api, accounts.View{By: by}).Sides {
			for _, group := range side.Groups {
				if !group.Folded {
					t.Errorf("%s: %q is not folded", by, group.ID)
				}
			}
		}
	}
	if folded < 8 {
		t.Errorf("only %d groups were tried", folded)
	}
	before := f.Store.Dump()
	for _, id := range []string{"deleted", "own:", "own:gold", "all:cash", "bank:nobody", "bank", " ", "checking"} {
		if _, err := api.SetFolded(ctx, id, true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a group that is not there left something behind")
	}
}

// What no form would send for a rule about spare money, and what somebody can type.
func TestARuleForSpareMoneyRefusesWhatCannotBeMeant(t *testing.T) {
	f, api := household(t)
	euro := asset("euro", "Euro", domain.TypeSavings)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(0, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro, asset("house", "House", domain.TypeProperty))
	good := accounts.SweepDraft{ID: "new", FromAccountID: "checking", ToAccountID: "savings", Keep: usd(50_00), Cadence: domain.SweepWeekly}
	for name, tt := range map[string]struct {
		change func(*accounts.SweepDraft)
		want   string
	}{
		"no id":                      {func(d *accounts.SweepDraft) { d.ID = "" }, "id=accounts.problem.missing"},
		"one cent more than fits":    {func(d *accounts.SweepDraft) { d.Keep.Amount = money.MaxMinor + 1 }, "keep=accounts.problem.tooLarge"},
		"the largest number":         {func(d *accounts.SweepDraft) { d.Keep.Amount = math.MaxInt64 }, "keep=accounts.problem.tooLarge"},
		"less than nothing":          {func(d *accounts.SweepDraft) { d.Keep.Amount = -1 }, "keep=accounts.problem.negative"},
		"the smallest number":        {func(d *accounts.SweepDraft) { d.Keep.Amount = math.MinInt64 }, "keep=accounts.problem.negative"},
		"an amount in euros":         {func(d *accounts.SweepDraft) { d.Keep.Currency = "EUR" }, "keep=accounts.problem.unusable"},
		"an amount without currency": {func(d *accounts.SweepDraft) { d.Keep.Currency = "" }, "keep=accounts.problem.unusable"},
		"every full moon":            {func(d *accounts.SweepDraft) { d.Cadence = "moon" }, "cadence=accounts.problem.unusable"},
		"to itself":                  {func(d *accounts.SweepDraft) { d.ToAccountID = "checking" }, "to=accounts.problem.sameAccount"},
		"to another currency":        {func(d *accounts.SweepDraft) { d.ToAccountID = "euro" }, "to=accounts.problem.otherCurrency"},
		"to a house":                 {func(d *accounts.SweepDraft) { d.ToAccountID = "house" }, "to=accounts.problem.noCash"},
		"from a house":               {func(d *accounts.SweepDraft) { d.FromAccountID = "house" }, "from=accounts.problem.notSpendable"},
		"from an archived account":   {func(d *accounts.SweepDraft) { d.FromAccountID = "old" }, "from=accounts.problem.archived"},
	} {
		draft := good
		tt.change(&draft)
		refuses(t, f, name, []string{tt.want}, func() error { return dropRec(api.AddSweepRule(t.Context(), draft)) })
	}
	good.Keep = usd(money.MaxMinor)
	if _, err := api.AddSweepRule(t.Context(), good); err != nil {
		t.Errorf("the largest amount: %v", err)
	}
}

// An unknown reason for another rate was taken as "the old rate was wrong", and all interest was worked out anew.
func TestAnUnknownReasonForAnotherRateChangesNothing(t *testing.T) {
	loan := domain.Account{
		ID: "loan", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-10_000_00), MinPayment: usd(300_00),
	}.WithRateAPR(6)
	f, api := seedLoanWithInterest(t, loan)
	change := edit(t, api, "loan")
	change.APR, change.RateKind = aprPtr(9), "maybe"
	want := []string{"rateKind=accounts.problem.rateKind"}
	refuses(t, f, "edit", want, func() error { return dropRec(api.Edit(t.Context(), change)) })
	refuses(t, f, "preview", want, func() error { _, err := api.PreviewEdit(t.Context(), change); return err })
}

// A statement of today is one of tomorrow on a device further west, and after the clock was put back. The match
// could then not be opened any more, and the form is the only place where its day can be changed.
func TestAKeptStatementOfTomorrowCanBeOpenedAndPutRight(t *testing.T) {
	f, api := household(t)
	s := statement(100_00, kerneltest.Now.Day())
	if _, err := api.KeepStatement(t.Context(), "checking", s); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(f.Clock.Now().AddDate(0, 0, -1))
	open, err := api.Reconciliation(t.Context(), "checking", nil)
	if err != nil || !open.Resumed || !open.Statement.Day.Equal(s.Day) || *open.Statement.Balance != *s.Balance {
		t.Fatalf("the kept statement = %+v, %v", open.Statement, err)
	}
	refuses(t, f, "finish", []string{"day=" + string(accounts.ProblemFutureBalance)}, func() error {
		_, err := api.FinishReconciliation(t.Context(), "checking", accounts.Finish{Statement: open.Statement, Accepted: &open.Difference})
		return err
	})
	s.Day = s.Day.AddDate(0, 0, -1)
	if _, err := api.KeepStatement(t.Context(), "checking", s); err != nil {
		t.Error("its day cannot be put right: ", err)
	}
}

// One unreadable match closed the whole page of accounts.
func TestAMatchThatCannotBeReadKeepsThePageOpen(t *testing.T) {
	for _, saved := range []string{
		"", "|", "||", "|||", "100.00|2026-03-05|", "100.00|2026-03-05|{", "100.00|2026-03-05|[]", `100.00|2026-03-05|{"ticked":"coffee"}`,
		`100.00|2026-03-05|{"ticked":[1]}`, `100.00|2026-03-05|{"ticked":["coffee","gone",""],"booked":null,"later":{}}`,
		"1e9|05.03.2026|null", "-99999999999999999999|20266-03-05", "[", "[]", "[1]", `[{"draft":7}]`, "\x00|\xff", strings.Repeat("|", 5000),
	} {
		f, api := household(t)
		f.Store.Write(t, "appkv", reconcile.DraftKey("checking"), saved)
		if got := page(t, api, accounts.View{}); len(got.Sides) == 0 {
			t.Errorf("%.40q: the page is empty", saved)
		}
		if _, err := api.Details(t.Context(), "checking", 90); err != nil {
			t.Errorf("%.40q: the account does not open: %v", saved, err)
		}
		if _, err := api.Reconciliation(t.Context(), "checking", nil); err != nil {
			t.Errorf("%.40q: the match does not open: %v", saved, err)
		}
		before := f.Store.Dump()
		done, err := api.KeepStatement(t.Context(), "checking", statement(100_00, 5))
		if err != nil {
			t.Errorf("%.40q: no other statement can be kept: %v", saved, err)
			continue
		}
		if now, err := api.Reconciliation(t.Context(), "checking", nil); err != nil || now.Statement.Balance == nil || *now.Statement.Balance != usd(100_00) {
			t.Errorf("%.40q: afterwards the statement is %+v, %v", saved, now.Statement, err)
		}
		if _, err := f.Kernel.Undo(t.Context(), done); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%.40q: Undo does not bring it back: %v", saved, err)
		}
	}
}

// The money was moved, and a bill that was gone or paid another debt was marked as paid with it.
func TestATransferPaysOnlyABillOfItsDebt(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, debt("loan", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed))
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "rate", Label: "Loan payment", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(9), PaysAccountID: "loan"},
		domain.Recurring{ID: "free", Label: "Payment", Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: day(9)})
	before := f.Store.Dump()
	for name, bill := range map[string]accounts.BillDue{
		"no bill": {}, "a bill that never was": {ID: "gone", Day: day(9)}, "an item that is gone": {ID: "recurring:gone", Day: day(9)},
		"an item without a name": {ID: "recurring:", Day: day(9)}, "another debt": {ID: "loan", Day: day(9)},
		"an item that pays another debt": {ID: "recurring:rate", Day: day(9)}, "no day": {ID: "card"},
		"a mistyped year": {ID: "card", Day: day(9).AddDate(18000, 0, 0)},
	} {
		ask := payCard()
		ask.Bill = &bill
		if _, err := api.Transfer(t.Context(), ask); !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: %v, want it refused and nothing changed", name, err)
		}
	}
	ask := payCard()
	ask.Bill = &accounts.BillDue{ID: "recurring:free", Day: day(9)}
	if _, err := api.Transfer(t.Context(), ask); err != nil {
		t.Errorf("a bill of which nobody said what it pays: %v", err)
	}
}

// "Check the year of this date" was said about the whole form, which has several days, some of them folded away.
func TestAMistypedYearIsSaidAtItsField(t *testing.T) {
	loan := domain.Account{
		ID: "loan", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability,
		Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-10_000_00), MinPayment: usd(300_00),
	}.WithRateAPR(6)
	f, api := seedLoanWithInterest(t, loan)
	mistyped := day(1).AddDate(800, 0, 0)
	change := edit(t, api, "loan")
	change.APR, change.RateKind, change.RateFrom = aprPtr(9), accounts.RateChanged, mistyped
	refuses(t, f, "the first day of a rate", []string{"rateFrom=" + kernel.ProblemDay}, func() error { return dropRec(api.Edit(t.Context(), change)) })

	f, api = household(t)
	change = edit(t, api, "savings")
	change.LockUntil = mistyped
	refuses(t, f, "locked until", []string{"lock-until=" + kernel.ProblemDay}, func() error { return dropRec(api.Edit(t.Context(), change)) })
	ask := payCard()
	ask.Day = mistyped
	refuses(t, f, "the day of a transfer", []string{"day=" + kernel.ProblemDay}, func() error { _, err := api.Transfer(t.Context(), ask); return err })

	for _, year := range []time.Time{mistyped, day(1).AddDate(-800, 0, 0), time.Date(1, 1, 1, 5, 0, 0, 0, time.UTC)} {
		refuses(t, f, "the day of a balance", []string{"day=" + kernel.ProblemDay}, func() error {
			return dropRec(api.SetBalance(t.Context(), "savings", accounts.BalanceUpdate{EntryID: "e", Target: usd(1), Day: year}))
		})
		refuses(t, f, "until when a document is valid", []string{"expires=" + kernel.ProblemDay}, func() error {
			return dropRec(api.AttachDocument(t.Context(), pdf("savings", "policy", year), renewal))
		})
	}

	old := record(t, f, kernel.Accounts, "savings")
	old.LockUntil = mistyped
	f.Store.Write(t, "accounts", "savings", old)
	change = edit(t, api, "savings")
	change.Name = "Rainy days"
	if _, err := api.Edit(t.Context(), change); err != nil {
		t.Errorf("a day that an earlier version let through stops another change: %v", err)
	}
}
