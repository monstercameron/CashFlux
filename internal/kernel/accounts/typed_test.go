// SPDX-License-Identifier: MIT

package accounts_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// On the statement of a card people read what they owe, without a minus.
func TestAStatementAsTyped(t *testing.T) {
	for minor, want := range map[int64]accounts.Statement{
		-5_00: {Balance: new(usd(5_00)), Owed: true, Day: day(4)},
		0:     {Balance: new(usd(0)), Owed: true, Day: day(4)},
		7_00:  {Balance: new(usd(7_00)), Day: day(4)},
	} {
		got, err := accounts.Statement{Balance: new(usd(minor)), Day: day(4)}.AsTyped()
		if err != nil || *got.Balance != *want.Balance || got.Owed != want.Owed || got.Day != want.Day {
			t.Errorf("%d: %v owed %v, %v", minor, got.Balance, got.Owed, err)
		}
	}
	if got, err := (accounts.Statement{Day: day(4)}).AsTyped(); err != nil || got != (accounts.Statement{Day: day(4)}) {
		t.Errorf("nothing typed yet: %+v, %v", got, err)
	}
}

func TestAStartWithItsSign(t *testing.T) {
	for want, start := range map[money.Money]accounts.Start{usd(-5_00): {Amount: usd(5_00), Owed: true}, usd(5_00): {Amount: usd(5_00)}} {
		if got, err := start.Signed(); err != nil || got != want {
			t.Errorf("%+v: %v, %v", start, got, err)
		}
	}
}

// Ticking everything at once is offered when that settles the difference, and when there is more than one to tick.
func TestAllOfThemFit(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("few", "Few", domain.TypeChecking))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "f1", AccountID: "few", Date: day(3), Amount: usd(-1_00)},
		domain.Transaction{ID: "f2", AccountID: "few", Date: day(5), Amount: usd(-2_00)})
	for _, c := range []struct {
		minor int64
		on    int
		want  bool
	}{{97_00, 10, true}, {96_00, 10, false}, {100_00, 10, false}, {99_00, 4, false}} {
		got, err := api.Reconciliation(t.Context(), "few", &accounts.Statement{Balance: new(usd(c.minor)), Day: day(c.on)})
		if err != nil || got.AllFit != c.want {
			t.Errorf("%d on the %d.: all fit %v, %v", c.minor, c.on, got.AllFit, err)
		}
	}
	if got, err := api.Reconciliation(t.Context(), "few", nil); err != nil || got.AllFit {
		t.Errorf("without a statement: %v, %v", got.AllFit, err)
	}
}

// A card paid in full ($0 to $0) already has zero difference before anything is ticked, yet ticking
// all of its offsetting transactions still makes it match and should be offered.
func TestAllFitWhenPaidInFullCardMatchesAtZero(t *testing.T) {
	f, api := household(t)
	paid := debt("paid", "Paid Card", domain.TypeCreditCard, domain.LiabilityNegativeOwed)
	paid.OpeningBalance = usd(0)
	kerneltest.Seed(t, f, kernel.Accounts, paid)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "paid", Date: day(3), Amount: usd(-240_00)},
		domain.Transaction{ID: "c2", AccountID: "paid", Date: day(5), Amount: usd(-60_00)},
		domain.Transaction{ID: "p1", AccountID: "paid", Date: day(8), Amount: usd(300_00)},
	)
	got, err := api.Reconciliation(t.Context(), "paid", &accounts.Statement{Balance: new(usd(0)), Owed: true, Day: day(10)})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Matches || len(got.Open) != 3 || !got.AllFit {
		t.Fatalf("matches=%v open=%d allFit=%v; want true, 3, true", got.Matches, len(got.Open), got.AllFit)
	}
}

func TestABalanceOfAnEarlierDay(t *testing.T) {
	_, api := household(t)
	for on, want := range map[int]bool{17: true, 18: false} {
		got, err := api.PreviewBalance(t.Context(), "checking", accounts.BalanceUpdate{Target: usd(1_00), Day: day(on)})
		if err != nil || got.Earlier != want {
			t.Errorf("the %d.: earlier %v, %v", on, got.Earlier, err)
		}
	}
	if got, err := api.PreviewBalance(t.Context(), "checking", accounts.BalanceUpdate{Target: usd(1_00)}); err != nil || got.Earlier {
		t.Errorf("no day: earlier %v, %v", got.Earlier, err)
	}
}

// What is owed is said in words, but only while both amounts are owed.
func TestATransferThatPaysTooMuch(t *testing.T) {
	_, api := household(t)
	for minor, want := range map[int64]bool{99_00: true, 100_00: true, 101_00: false} {
		got, err := api.PreviewTransfer(t.Context(), accounts.Transfer{FromAccountID: "checking", ToAccountID: "card", Amount: usd(minor), Day: day(18)})
		if err != nil || got.To.Owing != want || got.From.Owing {
			t.Errorf("%d: owing %v, from %v, %v", minor, got.To.Owing, got.From.Owing, err)
		}
	}
}

func TestDebtsThatWaitForAPerson(t *testing.T) {
	all := accounts.DebtRepairs{}
	for _, state := range []accounts.DebtState{accounts.DebtLeft, accounts.DebtReady, accounts.DebtWaits, accounts.DebtDone, accounts.DebtAsks} {
		all.Rows = append(all.Rows, accounts.DebtRepairRow{State: state})
	}
	var got []accounts.DebtState
	for _, row := range all.Waiting() {
		got = append(got, row.State)
	}
	if want := []accounts.DebtState{accounts.DebtAsks, accounts.DebtWaits, accounts.DebtLeft}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
