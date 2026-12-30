// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// amComes is something that is known to move an account on a day, in its own currency.
type amComes struct {
	day   time.Time
	minor int64
	code  string
}

// TestTheExpectedCourseOfAnAccountAddsUp makes households with bills, income and payments for later days in several
// currencies, and works out what each account of cash holds on each of the next ninety days a second way.
func TestTheExpectedCourseOfAnAccountAddsUp(t *testing.T) {
	courses, short, without := 0, 0, 0
	for seed := range uint64(30) {
		h := newAMHome(t, seed+9000, map[string]int{})
		coming := map[string][]amComes{}
		for range 14 {
			h.comes(coming)
		}
		b := h.books()
		for _, a := range b.accounts {
			if kind := b.kind(a); kind != "cash" && kind != "locked" {
				continue
			}
			got, err := h.host.Accounts.Details(h.ctx, a.ID, 1)
			h.must(err)
			if len(coming[a.ID]) == 0 {
				h.is(a.Name+", nothing expected", len(got.Ahead)+len(got.Soon), 0)
				continue
			}
			courses++
			ran, lacks := h.course(b, a, coming[a.ID], got)
			short += ran
			without += lacks
		}
	}
	if courses < 40 || short < 5 || without < 10 {
		t.Errorf("only %d accounts with something ahead, %d that run short and %d that lack a rate", courses, short, without)
	}
}

// comes adds a bill, income or a payment for a later day to an account of cash, and notes when it moves the account.
func (h *amHome) comes(coming map[string][]amComes) {
	h.Helper()
	a := h.someAccount()
	if a.Type != domain.TypeChecking && a.Type != domain.TypeSavings {
		return
	}
	today, minor := h.today(), 1+h.rnd.Int64N(90_000)
	first := today.AddDate(0, 0, h.rnd.IntN(70))
	if h.rnd.IntN(4) == 0 {
		draft := transactions.Draft{ID: h.id("t"), AccountID: a.ID, Day: first.AddDate(0, 0, 1), Payee: "Later", Amount: mcAmt(minor, a.Currency), CategoryID: "fun"}
		if h.do("later", func() (kernel.Receipt, error) { return h.host.Transactions.Add(h.ctx, draft) }) {
			coming[a.ID] = append(coming[a.ID], amComes{draft.Day, -minor, a.Currency})
		}
		return
	}
	if h.rnd.IntN(3) > 0 {
		minor = -minor
	}
	id, code := h.id("r"), amOne(h, a.Currency, a.Currency, "USD", "EUR", "JPY", "KWD")
	cadence := amOne(h, domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceFourWeeks, domain.CadenceMonthly, domain.CadenceMonthly, domain.CadenceQuarterly, domain.CadenceYearly)
	if h.rnd.IntN(3) == 0 { // the last day of a month, to which it returns after a shorter one
		first = mcDay(today.Year(), today.Month()+1, 0)
	}
	draft := recurring.Draft{ID: id, Name: "Thing " + id, Amount: money.New(minor, code), Cadence: cadence, NextDue: first, AccountID: a.ID, PaysNoDebt: minor < 0}
	if !h.do("repeats", func() (kernel.Receipt, error) { return h.host.Recurring.Add(h.ctx, draft) }) {
		return
	}
	for n := range 14 {
		day := amTurn(first, cadence, n)
		if !day.After(today.AddDate(0, 0, 90)) {
			coming[a.ID] = append(coming[a.ID], amComes{day, minor, code})
		}
	}
}

// amTurn is the day on which something that repeats comes for the nth time after the first.
func amTurn(first time.Time, cadence domain.RecurringCadence, n int) time.Time {
	if days := map[domain.RecurringCadence]int{domain.CadenceWeekly: 7, domain.CadenceBiweekly: 14, domain.CadenceFourWeeks: 28}[cadence]; days > 0 {
		return first.AddDate(0, 0, days*n)
	}
	months := n * map[domain.RecurringCadence]int{domain.CadenceMonthly: 1, domain.CadenceQuarterly: 3, domain.CadenceYearly: 12}[cadence]
	last := mcDay(first.Year(), first.Month()+time.Month(months)+1, 0)
	return last.AddDate(0, 0, min(first.Day(), last.Day())-last.Day())
}

// course holds the days ahead of an account against what comes. It says whether the account runs short, and whether a
// currency has no rate.
func (h *amHome) course(b *amBooks, a domain.Account, comes []amComes, got accounts.Details) (short, lacks int) {
	h.Helper()
	missing := map[string]bool{}
	held, low, lowest, warned := b.now(a), time.Time{}, int64(0), ""
	h.is(a.Name+", days ahead", len(got.Ahead), 90)
	for i := range len(got.Ahead) + 1 {
		day := b.today.AddDate(0, 0, i)
		for _, c := range comes {
			if !c.day.Equal(day) {
				continue
			}
			value, ok := b.in(c.minor, c.code, a.Currency)
			held += value
			if !ok {
				missing[c.code] = true
			}
		}
		if i > 0 { // the past ends with today
			point := got.Ahead[i-1]
			h.is(fmt.Sprint(a.Name, ", day ", i), fmt.Sprint(point.Day.Format(time.DateOnly), point.Amount), fmt.Sprint(day.Format(time.DateOnly), money.New(held, a.Currency)))
		}
		if i == 0 || held < lowest {
			low, lowest = day, held
		}
		if i <= 30 && held < 0 && warned == "" && b.now(a) >= 0 {
			warned, short = fmt.Sprint(day.Format(time.DateOnly), -held), 1
		}
	}
	lowPoint := ""
	if got.Low != nil {
		lowPoint = fmt.Sprint(got.Low.Day.Format(time.DateOnly), got.Low.Amount.Amount)
	}
	want := ""
	if lowest < b.now(a) { // also today: what is late or due today has not left yet
		want = fmt.Sprint(low.Format(time.DateOnly), lowest)
	}
	h.is(a.Name+", lowest", lowPoint, want)
	h.is(a.Name+", without a rate", fmt.Sprint(got.AheadMissing), fmt.Sprint(slices.Sorted(maps.Keys(missing))))
	says := ""
	for _, c := range got.Concerns {
		if c.Kind == accounts.WillRunShort {
			says = fmt.Sprint(c.Day.Format(time.DateOnly), c.Amount.Amount)
		}
	}
	h.is(a.Name+", runs short", says, warned)
	h.soon(b, a, comes, got.Soon)
	return short, min(len(missing), 1)
}

// soon holds the next three payments against what comes: by day, and what comes in first.
func (h *amHome) soon(b *amBooks, a domain.Account, comes []amComes, got []accounts.Coming) {
	h.Helper()
	comes = slices.Clone(comes)
	slices.SortFunc(comes, func(x, y amComes) int {
		return cmp.Or(x.day.Compare(y.day), cmp.Compare(min(y.minor, 1), min(x.minor, 1)), cmp.Compare(x.minor, y.minor))
	})
	h.is(a.Name+", coming up", len(got), min(3, len(comes)))
	for i, c := range got {
		var same []string // several of one day come in any order
		for _, other := range comes {
			value, code := other.minor, other.code
			if in, ok := b.in(value, code, a.Currency); ok {
				value, code = in, a.Currency
			}
			if other.day.Equal(comes[i].day) {
				same = append(same, fmt.Sprint(money.New(value, code)))
			}
		}
		h.is(fmt.Sprint(a.Name, ", coming ", i), slices.Contains(same, fmt.Sprint(c.Amount)) && c.Day.Equal(comes[i].day), true)
	}
}
