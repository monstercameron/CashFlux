// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// The constants of formal/recurring/Rest.cfg.
const (
	restDues    = 2
	restMost    = 3
	restAsk     = 3
	restSkipped = -1
)

var restSums = []int{1, 3, 4}

// restPay is a payment of formal/recurring/Rest.tla: a day, a sum, and the due date that Pay named, or 0.
type restPay struct{ day, sum, due int }

// restState is what the specification says about the payments and marks. A due date is settled on a day, or skipped.
type restState struct {
	day     int
	pays    []restPay
	settled [restDues + 1]int // from 1
}

func (s restState) withPayment(k int) bool {
	return slices.ContainsFunc(s.pays, func(p restPay) bool { return p.due == k || p.due == 0 && p.day == s.settled[k] })
}

// lateFor is LateFor: whether money of a day still makes up what a due date before its own lacks.
func (s restState) lateFor(day, k int) bool {
	on := s.settled[k]
	if day < 4*(k+1) {
		return day >= 4*k+2 && (on == 0 || s.withPayment(k) && day <= on)
	}
	return on == 0 || day <= on && s.withPayment(k)
}

func (s restState) passedOver(day, k int) bool {
	return k <= restDues && s.settled[k] == restSkipped && (day < 4*k-1 || day > 4*k+1)
}

// given is Given: what each due date got. Of transfers of one day the code takes the largest first.
func (s restState) given() (out [restDues + 1]int) {
	pays := slices.Clone(s.pays)
	slices.SortStableFunc(pays, func(x, y restPay) int { return cmp.Or(cmp.Compare(x.day, y.day), cmp.Compare(y.sum, x.sum)) })
	for _, p := range pays {
		out[p.due] += p.sum
	}
	out[0] = 0
	for _, p := range pays {
		if p.due != 0 {
			continue
		}
		left := p.sum
		for k := 1; k <= restDues; k++ {
			if s.lateFor(p.day, k) {
				part := min(left, max(0, restAsk-out[k]))
				out[k], left = out[k]+part, left-part
			}
		}
		to := (p.day + 2) / 4
		over := s.passedOver(p.day, to)
		if !over && to <= restDues && out[to] > 0 {
			on := s.settled[to]
			over = out[to] >= restAsk || on != 0 && s.withPayment(to) && p.day > on
		}
		if over && !s.passedOver(p.day, to+1) {
			to++
		}
		if to <= restDues {
			out[to] += left
		}
	}
	return out
}

func (s restState) rest(k int) int {
	if s.settled[k] != 0 {
		return 0
	}
	return max(0, restAsk-s.given()[k])
}

// next are the states after each step of the specification, first the one in which a day passes.
func (s restState) next() (out []restState) {
	step := func(change func(*restState)) {
		to := s
		to.pays = slices.Clone(s.pays)
		change(&to)
		out = append(out, to)
	}
	if s.day < 4*restDues+3 {
		step(func(to *restState) { to.day++ })
	}
	open := 0
	for k := restDues; k > 0; k-- {
		if s.rest(k) > 0 {
			open = k
		}
	}
	if len(s.pays) < restMost {
		for _, sum := range restSums {
			step(func(to *restState) { to.pays = append(to.pays, restPay{s.day, sum, 0}) })
			if open > 0 && sum >= s.rest(open) { // with less it is a transfer that names nothing
				step(func(to *restState) { to.pays, to.settled[open] = append(to.pays, restPay{s.day, sum, 0}), s.day })
			}
		}
	}
	for k := 1; k <= restDues; k++ {
		rest := s.rest(k)
		if rest == 0 {
			continue
		}
		if len(s.pays) < restMost {
			step(func(to *restState) { to.pays, to.settled[k] = append(to.pays, restPay{s.day, rest, k}), s.day })
		}
		step(func(to *restState) { to.settled[k] = s.day })
		step(func(to *restState) { to.settled[k] = restSkipped })
	}
	return out
}

// restDay is the date of a day of the specification: a due date on the 14th, its days of grace, late money, and money
// just before the next one.
func restDay(n int) time.Time {
	return day(2026, time.Month(4+n/4), []int{14, 17, 30, 42}[n%4])
}

// household is a loan with a bill of $300.00 that pays it, more than the $100.00 that the lender asks for.
func (s restState) household() (Household, domain.Account) {
	loan := domain.Account{ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
		DueDayOfMonth: 14, MinPayment: money.New(100_00, "USD"), OpeningBalance: money.New(-90_000_00, "USD")}
	bill := domain.Recurring{ID: "x", Label: "Loan", AccountID: "checking", PaysAccountID: "loan", Amount: money.New(-300_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: restDay(4)}
	var rows []domain.Transaction
	for i, p := range s.pays {
		id := fmt.Sprint("t", i)
		if p.due != 0 {
			id = transfer.RowID(bills.BookingID(bill.ID, restDay(4*p.due)), "in")
		}
		rows = append(rows, domain.Transaction{ID: id, AccountID: "loan", TransferAccountID: "checking", Date: restDay(p.day), Amount: money.New(int64(p.sum)*100_00, "USD")})
	}
	mark := func(id string, due time.Time) int {
		for k := 1; k <= restDues; k++ {
			if id == bills.RecurringBill(bill.ID) && due.Equal(restDay(4*k)) {
				return s.settled[k]
			}
		}
		return 0
	}
	h := household(restDay(s.day), -90_000_00, nil, rows, []domain.Recurring{bill}, loan)
	h.Dealt = func(id string, due time.Time) (bool, error) { return mark(id, due) != 0, nil }
	h.DealtOn = func(id string, due time.Time) (time.Time, error) {
		if on := mark(id, due); on > 0 {
			return restDay(on), nil
		}
		return time.Time{}, nil
	}
	return h, h.Accounts[0]
}

// compare reports what the code says otherwise than the specification about what each due date got and has left.
func (s restState) compare(t *testing.T) {
	t.Helper()
	h, loan := s.household()
	payments, err := h.Payments(loan)
	if err != nil {
		t.Fatal(err)
	}
	given := s.given()
	for k := 1; k <= restDues; k++ {
		bill := bills.Bill{AccountID: bills.RecurringBill("x"), AnchorAccountID: "loan", Amount: money.New(300_00, "USD"), DueDate: restDay(4 * k)}
		got, err := payments.PaidToward(bill.DueDate)
		if err != nil {
			t.Fatal(err)
		}
		done, err := h.Settled(bill.AccountID, bill.DueDate)
		if err != nil {
			t.Fatal(err)
		}
		rest := money.Zero("USD")
		if !done {
			if rest, err = h.Rest(bill); err != nil {
				t.Fatal(err)
			}
		}
		if want := s.rest(k); got != int64(given[k])*100_00 || rest.Amount != int64(want)*100_00 {
			t.Errorf("payments {day sum due} %v, settled %v: due date %d got %d and has %d left, and the model says %d and %d",
				s.pays, s.settled[1:], k, got/100_00, rest.Amount/100_00, given[k], want)
		}
	}
}

// What is left of a bill, on random ways through the specification: two due dates that are paid whole or in parts, late
// or ahead, by name or without one, marked as paid or skipped.
func TestWhatIsLeftOfABillMatchesItsModel(t *testing.T) {
	const walks = 600
	random := rand.New(rand.NewPCG(8, 15))
	compared := map[string]bool{}
	for range walks {
		for s := (restState{day: 2}); !t.Failed(); {
			steps := s.next()
			if len(steps) == 0 {
				break
			}
			at := random.IntN(len(steps))
			if random.IntN(2) == 0 {
				at = 0 // mostly a day passes, or money for a due date that is long over would be rare
			}
			s = steps[at]
			if key := fmt.Sprint(s.pays, s.settled); !compared[key] { // it does not depend on today
				compared[key] = true
				s.compare(t)
			}
		}
	}
	if len(compared) < walks {
		t.Errorf("only %d different cases", len(compared))
	}
}
