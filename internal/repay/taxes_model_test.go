// SPDX-License-Identifier: MIT

package repay

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// taxPay is a payment of formal/loans/TaxesPerDue.tla: the half month in which it is made, and one or two halves of a
// regular payment. Its place in a list is its id there.
type taxPay struct{ at, size int }

// taxDue is an entry that the model asks for: the month of the payment, how many come before it there, and the due date.
type taxDue struct{ month, nth, due int }

// taxModel is Wanted of the specification, with its names.
type taxModel struct {
	pays []taxPay
	said []int         // the half months at the beginning of which what is owed was confirmed
	got  map[int]int   // due date -> halves
	by   map[int]int   // due date -> the payment that completed it
	top  map[int][]int // due date -> the payments on top of it
}

// before orders two payments: by day, and the larger one of a day first.
func (m *taxModel) before(i, j int) int {
	x, y := m.pays[i], m.pays[j]
	return cmp.Or(cmp.Compare(x.at, y.at), cmp.Compare(y.size, x.size), cmp.Compare(i, j))
}

func (m *taxModel) month(i int) int { return m.pays[i].at / 2 }

func (m *taxModel) give(due, i, halves int) {
	if halves == 0 {
		return
	}
	if _, done := m.by[due]; done {
		if m.got[due+1]+halves < 2 {
			m.got[due+1] += halves
		} else {
			m.top[due] = append(m.top[due], i)
		}
		return
	}
	if m.got[due] += halves; m.got[due] >= 2 {
		m.by[due] = i
	}
}

func (m *taxModel) wanted() []taxDue {
	order := make([]int, len(m.pays))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, m.before)
	for _, i := range order {
		month, late, own := m.month(i), 0, m.month(i)
		if m.pays[i].at%2 == 1 {
			own++
			at := m.pays[i].at
			open := slices.ContainsFunc(m.said, func(c int) bool { return c <= 2*month })
			over := slices.ContainsFunc(m.said, func(c int) bool { return 2*month < c && c <= at })
			if !over && (open || m.got[month] > 0 || slices.ContainsFunc(m.pays, func(p taxPay) bool { return p.at < 2*month-1 })) {
				late = min(m.pays[i].size, 2-min(2, m.got[month]))
			}
		}
		m.give(month, i, late)
		m.give(own, i, m.pays[i].size-late)
	}
	type whole struct {
		due, by int
		again   bool
	}
	var all []whole
	for _, due := range slices.Sorted(maps.Keys(m.by)) {
		all = append(all, whole{due: due, by: m.by[due]})
	}
	byPayment := func(x, y whole) int {
		if x.by != y.by {
			return m.before(x.by, y.by)
		}
		return cmp.Compare(x.due, y.due)
	}
	done := slices.Clone(all)
	// second reports whether a due date was completed with the second payment of a month.
	second := func(w whole) bool {
		return slices.ContainsFunc(done, func(v whole) bool { return v != w && m.month(v.by) == m.month(w.by) && byPayment(v, w) < 0 })
	}
	for _, due := range slices.Sorted(maps.Keys(m.top)) {
		halves := map[int]int{}
		for _, i := range m.top[due] {
			month := m.month(i)
			if halves[month] >= 2 {
				continue
			}
			if halves[month] += m.pays[i].size; halves[month] < 2 ||
				slices.ContainsFunc(done, func(w whole) bool { return m.month(w.by) == month || w.due == due && second(w) }) {
				continue
			}
			all = append(all, whole{due, i, true})
		}
	}
	slices.SortStableFunc(all, byPayment)
	var out []taxDue
	count := map[int]int{}
	for _, w := range all {
		month := m.month(w.by)
		out = append(out, taxDue{month, count[month], w.due})
		count[month]++
	}
	return sortedDues(out)
}

func sortedDues(dues []taxDue) []taxDue {
	slices.SortFunc(dues, func(x, y taxDue) int { return cmp.Or(cmp.Compare(x.month, y.month), cmp.Compare(x.nth, y.nth)) })
	return dues
}

// Which due dates of a loan get an entry for taxes and insurance, for every way to make up to three payments in
// three months: whole or in halves, on time, late, ahead or on top, and after what is owed was confirmed or before.
func TestTaxesPerDueDateMatchTheirModel(t *testing.T) {
	for _, said := range [][]int{nil, {2}, {3}, {5}, {2, 5}, {3, 6}} {
		t.Run(fmt.Sprint(said), func(t *testing.T) { taxesMatchTheirModel(t, said) })
	}
}

func taxesMatchTheirModel(t *testing.T, said []int) {
	part := money.New(120_00, "USD")
	loan := bookLoan(7.4)
	loan.PaymentIncludes, loan.DueDayOfMonth = &part, 8
	paidOn := func(at int) time.Time { return day(2026, time.Month(at/2), 8+12*(at%2)) } // the due date, or after its days
	for i, half := range said {                                                          // before the due date, or after it
		at := day(2026, time.Month(half/2), 7+7*(half%2))
		if i < len(said)-1 {
			loan.PastConfirmed = append(loan.PastConfirmed, at)
		} else {
			loan.BalanceAsOf = at
		}
	}
	choices := []taxPay{{}}
	for at := 2; at <= 7; at++ {
		choices = append(choices, taxPay{at, 1}, taxPay{at, 2})
	}
	wrong := 0
	for _, a := range choices {
		for _, b := range choices {
			for _, c := range choices {
				var pays []taxPay
				var rows []domain.Transaction
				for i, p := range []taxPay{a, b, c} {
					if p != (taxPay{}) {
						pays = append(pays, p)
						rows = append(rows, payment(fmt.Sprintf("p%d", i), paidOn(p.at), int64(p.size)*310_00))
					}
				}
				paid, err := NewBook(loan, rows, day(2026, 6, 20)).paidDues()
				if err != nil {
					t.Fatal(err)
				}
				var got []taxDue
				for _, p := range paid {
					got = append(got, taxDue{int(p.by.Date.Month()), p.nth, int(p.due.Month())})
				}
				model := taxModel{pays, said, map[int]int{}, map[int]int{}, map[int][]int{}}
				if want := model.wanted(); !slices.Equal(sortedDues(got), want) {
					if wrong++; wrong <= 12 {
						t.Errorf("payments %v: {month of payment, how many before, due date} are %v, and the model has %v", pays, got, want)
					}
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d differ", wrong)
	}
}
