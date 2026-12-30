// SPDX-License-Identifier: MIT

package saving_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Without one kind of record nobody can say what is free, so there is no figure at all.
func TestABookNeedsAllItsRecords(t *testing.T) {
	for _, table := range []string{kernel.Accounts.Table(), kernel.Goals.Table(), kernel.Earmarks.Table(), kernel.TxnLinks.Table(), kernel.Transactions.Table(), kernel.Recurring.Table()} {
		f := home(t, account("chk", domain.TypeChecking, usd(500000)))
		f.Unreadable("every kind of record in turn cannot be read")
		f.Store.Write(t, table, "zz-broken", "not a record")
		if b, err := tryRead(t, f); err == nil {
			t.Errorf("%s cannot be read, and the goals are %+v", table, b.Goals)
		}
	}
}

// What does not add up in whole cents is an error, never a figure that wrapped around.
func TestHugeAmountsAreNeverAFigure(t *testing.T) {
	most := usd(math.MaxInt64)
	entry := func(id string, amount money.Money) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: day(2, 3), Amount: amount}
	}
	for name, c := range map[string]struct {
		opening money.Money
		rows    []domain.Transaction
		items   []domain.Recurring
		moves   []domain.Earmark
	}{
		"income":   {opening: usd(0), rows: []domain.Transaction{entry("a", most), entry("b", most)}},
		"balances": {opening: most, rows: []domain.Transaction{entry("a", usd(1))}},
		"bills":    {opening: usd(0), items: []domain.Recurring{bill("rent", usd(-math.MaxInt64), day(3, 25)), bill("power", usd(-math.MaxInt64), day(3, 26))}},
		"transfers": {opening: usd(0), moves: []domain.Earmark{{ID: "a", FromID: "chk", DestinationID: "x", Amount: most, Currency: "USD"},
			{ID: "b", FromID: "chk", DestinationID: "y", Amount: most, Currency: "USD"}}},
	} {
		f := home(t, account("chk", domain.TypeChecking, c.opening))
		if len(c.rows) > 0 {
			f.Broken("the amounts are too large to add up", integrity.CheckBalance)
		}
		kerneltest.Seed(t, f, kernel.Transactions, c.rows...)
		kerneltest.Seed(t, f, kernel.Recurring, c.items...)
		kerneltest.Seed(t, f, kernel.Earmarks, c.moves...)
		if b, err := tryRead(t, f); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: %v, with %+v", name, err, b.Month)
		}
	}

	f := home(t, account("chk", domain.TypeChecking, most), account("cash", domain.TypeCash, most))
	f.Broken("the amounts are too large to add up", integrity.CheckNetWorth)
	b := read(t, f)
	if _, err := b.ToSpend(saving.View{}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("what can be spent: %v", err)
	}
	if _, _, err := b.FreeForGoals(saving.View{}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("what is free for goals: %v", err)
	}

	f = home(t, account("chk", domain.TypeChecking, usd(100000)))
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-60000), day(3, 22)), bill("pay", usd(200000), day(3, 28)))
	kerneltest.Seed(t, f, kernel.Goals, dated("a", "ann", 100), dated("b", "ann", 100))
	b = read(t, f)
	ahead, err := b.Forecast(day(3, 31))
	if err != nil {
		t.Fatal(err)
	}
	b.Goals[0].Needs, b.Goals[1].Needs = most, most
	if got, err := b.Daily(ahead); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("what can be spent a day: %+v, %v", got, err)
	}
}

// A payment that somebody matched to a bill is not everyday spending, whatever its name is.
func TestEverydayLeavesMatchedPaymentsOut(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)))
	usual(t, f, 300000, 100000)
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", usd(-60000), day(3, 31)))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "odd", AccountID: "chk", Date: day(2, 28), Amount: usd(-60000), Payee: "J. Landlord"})
	before, err := read(t, f).Everyday()
	if err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "m", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"odd"}, RecurringID: "rent", OccurrenceDate: day(2, 28)})
	after, err := read(t, f).Everyday()
	if err != nil || after == nil || *after != usd(100000) || *before == *after {
		t.Errorf("it was %v and is %v: %v", before, after, err)
	}
	f.Broken("two devices matched a payment each before they synced", integrity.CheckPaidTwice)
	// Books of an earlier version have a second payment for that due date. It is none of the everyday spending either.
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "again", AccountID: "chk", Date: day(2, 27), Amount: usd(-60000), Payee: "Somebody"})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"again"}, RecurringID: "rent", OccurrenceDate: day(2, 28)})
	if got, err := read(t, f).Everyday(); err != nil || got == nil || *got != *after {
		t.Errorf("with two payments of one due date it is %v: %v", got, err)
	}
}

// $500.00 are left in a month. A repair of $400.00 is paid from a fund that has to be full by December, so
// the fund asks for more in the months after this one, and the goal behind it gets less then (#753).
func TestTheMonthsAfterAPurchase(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(500000)))
	usual(t, f, 300000, 250000)
	fund := goal("repairs", money.Money{})
	fund.TargetAmount, fund.CurrentAmount, fund.TargetDate, fund.FundingOrder = usd(120000), usd(20000), day(12, 31), 1
	fund.Moves = []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: day(3, 18), Amount: usd(40000)}}
	kerneltest.Seed(t, f, kernel.Goals, fund, monthly("trip", 2, usd(44000)))
	b := read(t, f)
	now, known, err := b.Shares()
	if err != nil || !known || now["repairs"] != usd(6000) || now["trip"] != usd(44000) {
		t.Errorf("this month: %v, %v, %v", now, known, err)
	}
	later, known, err := b.NextShares()
	if err != nil || !known || later["repairs"] != usd(10445) || later["trip"] != usd(39555) {
		t.Errorf("the months after it: %v, %v, %v", later, known, err)
	}
}
