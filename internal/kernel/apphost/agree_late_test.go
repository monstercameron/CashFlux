// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// someLate runs a check on many households in which bills are late and payments missed about as often as not, with what
// Bills calls late in each. least is how many late payments have to be among them.
func someLate(t *testing.T, least int, check func(t *testing.T, about string, f *kerneltest.Fixture, bills map[late]recurring.Due) int) {
	t.Helper()
	compared := 0
	for seed := range uint64(250) {
		f := pressed(t, seed)
		compared += check(t, fmt.Sprintf("household %d", seed), f, lateOnBills(t, f))
	}
	if compared < least {
		t.Errorf("%d late payments: this tests too little", compared)
	}
}

func sameLate(t *testing.T, about, page string, got, want map[late]bool) int {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("%s: %s says %v is late, Bills %v", about, page, got, want)
	}
	return len(want)
}

// lateWhere picks some of what Bills calls late.
func lateWhere(bills map[late]recurring.Due, keep func(recurring.Due) bool) map[late]bool {
	out := map[late]bool{}
	for l, due := range bills {
		if keep(due) {
			out[l] = true
		}
	}
	return out
}

func paidDebt(due recurring.Due) string {
	if due.DebtID != "" {
		return due.DebtID
	}
	return strings.TrimPrefix(due.ItemID, "pays-")
}

// Credit asks for the late payments of cards.
func TestCreditKnowsWhichPaymentsAreLate(t *testing.T) {
	someLate(t, 20, func(t *testing.T, about string, f *kerneltest.Fixture, bills map[late]recurring.Due) int {
		page := answered(credit.New(f.Kernel).Page(t.Context(), credit.View{}))(t)
		cards, got, rows := map[string]bool{}, map[late]bool{}, map[late]bool{}
		for _, card := range page.Cards {
			cards[card.AccountID] = true
			for _, l := range card.Late {
				rows[lateOn(l.BillID, l.Day, l.Amount)] = true
			}
		}
		for _, l := range page.Late {
			got[lateOn(l.BillID, l.Day, l.Amount)] = true
		}
		if !maps.Equal(got, rows) {
			t.Errorf("%s: Credit names %v and its rows %v", about, got, rows)
		}
		return sameLate(t, about, "Credit", got, lateWhere(bills, func(d recurring.Due) bool { return cards[paidDebt(d)] }))
	})
}

// Planning marks the late ones among what moves the cash. What is paid from another account is no part of it.
func TestPlanningKnowsWhichPaymentsAreLate(t *testing.T) {
	someLate(t, 100, func(t *testing.T, about string, f *kerneltest.Fixture, bills map[late]recurring.Due) int {
		page := answered(planning.New(f.Kernel).Cash(t.Context(), 60))(t)
		if page.State == planning.CashNoAccount {
			return 0
		}
		got := map[late]bool{}
		for _, move := range page.Moves {
			if move.Overdue {
				got[lateOn(move.ItemID, move.Day, move.Amount)] = true
			}
		}
		want := map[late]bool{}
		for l, due := range bills {
			if !due.OutsideCash {
				l.bill = strings.TrimPrefix(l.bill, "recurring:")
				want[l] = true
			}
		}
		return sameLate(t, about, "Planning", got, want)
	})
}

// A tile of Studio with bills lists the late ones too. Besides them it has only one kind of payment with a day that has
// passed: one that Bills still waits for.
func TestStudioListsTheLateBills(t *testing.T) {
	someLate(t, 100, func(t *testing.T, about string, f *kerneltest.Fixture, bills map[late]recurring.Due) int {
		draft := studio.Draft{Title: "Bills", Kind: studio.Records, List: studio.List{Of: studio.Bills, Rows: 50}}
		tile := answered(studio.New(f.Kernel, studio.Deeds{}).Preview(t.Context(), draft, studio.View{}))(t)
		waits := inState(t, f, recurring.Waiting)
		got := map[late]bool{}
		for _, row := range tile.Rows {
			l := lateOn(row.ID, row.Day, *row.Amount)
			if _, waiting := waits[l]; row.Day.Before(f.Kernel.Today()) && !waiting {
				got[l] = true
			}
		}
		return sameLate(t, about, "Studio", got, lateWhere(bills, func(recurring.Due) bool { return true }))
	})
}

// What can be spent is the same amount on Home, for "Can we afford it?" and on Allocate, also when it is below zero.
//
// These say nothing about an account that lacks money or a payment that is late, so there is nothing to compare:
//   - the suggested to-dos, which are about old balances, transactions to look at and budgets;
//   - the search, which finds records by their names;
//   - Reports, which is about what came in and went out;
//   - Events, which is about its own costs.
//
// What the browser announces are the alerts of Notifications, word for word (routines.NotifyOutside). Planning is about all
// cash together and for 30, 60 or 90 days, and says so: a single account can run short while the cash lasts.
func TestWhatCanBeSpentWhileMoneyIsShort(t *testing.T) {
	below := 0
	for seed := range uint64(250) {
		f, about := pressed(t, seed), fmt.Sprintf("household %d", seed)
		home := answered(dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{}))(t)
		if home.Spendable.State == dashboard.Unknown {
			continue
		}
		left := home.Spendable.Left
		if left.Amount.IsNegative() {
			below++
		}
		if got := answered(planning.New(f.Kernel).Purchase(t.Context(), planning.PurchaseTry{Price: "100"}))(t); got.State != planning.PurchaseNoAccount &&
			(got.Free.Amount != left.Amount || !slices.Equal(got.Free.Missing, left.Missing)) {
			t.Errorf("%s: Home has %+v to spend, Planning %+v", about, left, got.Free)
		}
		got := answered(allocation.New(f.Kernel).Plan(t.Context(), allocation.Ask{}))(t)
		if got.Spendable.Amount != max(left.Amount.Amount, 0) || (got.Short != nil) != home.Spendable.Lacking.IsPositive() || got.Short != nil && got.Short.Amount != home.Spendable.Lacking {
			t.Errorf("%s: Home has %+v to spend and lacks %v, Allocate has %v and lacks %+v", about, left, home.Spendable.Lacking, got.Spendable, got.Short)
		}
	}
	if below < 50 {
		t.Errorf("%d households have less than nothing to spend: this tests too little", below)
	}
}

// The assistant counts the late bills, names the oldest, and never calls a passed day the next one.
func TestTheAssistantKnowsWhichBillsAreLate(t *testing.T) {
	since := 0
	someLate(t, 100, func(t *testing.T, about string, f *kerneltest.Fixture, bills map[late]recurring.Due) int {
		says := answered(assistant.NewWith(f.Kernel, assistantOutside(f.Kernel, nil)).Answer(t.Context(), "Which bills are due?"))(t)
		days := slices.Sorted(maps.Keys(lateDays(bills)))
		at := slices.IndexFunc(says, func(s assistant.Fact) bool { return s.Kind == assistant.SayLate })
		if (at >= 0) != (len(bills) > 0) {
			t.Fatalf("%s: Bills has %v late, the assistant says %+v", about, bills, says)
		}
		if at >= 0 && (says[at].Count != len(bills) || says[at].Day.Format(time.DateOnly) != days[0]) {
			t.Errorf("%s: Bills has %v late, the assistant says %+v", about, bills, says[at])
		}
		for _, s := range says {
			if s.Kind == assistant.SayBill && s.Day.Before(f.Kernel.Today()) {
				t.Errorf("%s: the assistant says that the next bill is one of %v", about, s.Day)
			}
			if s.Kind == assistant.SayBillSince {
				since++
			}
		}
		return len(bills)
	})
	if since == 0 {
		t.Error("no payment that may still be booked is the only one: this tests too little")
	}
}

func lateDays(bills map[late]recurring.Due) map[string]bool {
	out := map[string]bool{}
	for l := range bills {
		out[l.day] = true
	}
	return out
}
