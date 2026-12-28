// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var moveRhythms = []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}

// moveHome has a budget that gives and one that needs money, in one currency, on a day in March.
type moveHome struct {
	*testing.T
	f   *kerneltest.Fixture
	api budgets.API
	env parityEnv
	day time.Time
}

// newMoveHome gives the first budget another rhythm since this month when it is cut, so that its period is not a whole
// one. used says what of its limit is gone: nothing, a part, or a part with a bill that is still to come.
func newMoveHome(t *testing.T, env parityEnv, gives, gets domain.Period, day time.Time, cut bool, used string) *moveHome {
	t.Helper()
	h := &moveHome{T: t, f: kerneltest.New(t), env: env, day: day}
	h.f.Clock.Set(day.Add(12 * time.Hour))
	if _, err := h.f.Do(t.Context(), kernel.Command{Name: "test.setup", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: env.cur})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, h.f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, OwnerID: budgets.Shared, Currency: env.cur})
	seed := func(id string, period domain.Period, amount int64) domain.Budget {
		kerneltest.Seed(t, h.f, kernel.Categories, domain.Category{ID: id, Name: id, Kind: domain.KindExpense})
		return domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: period, Limit: money.New(amount, env.cur), EffectiveFrom: date(time.January, 1)}
	}
	from, to := seed("from", gives, 1205*env.unit+1), seed("to", gets, 300*env.unit)
	if cut {
		since := budgeting.RhythmStart(gives, day, time.Sunday, time.Time{})
		from.PeriodHistory = map[string]domain.Period{"2026-01-01": domain.PeriodMonthly, since.Format(time.DateOnly): gives}
		if gives == domain.PeriodMonthly {
			from.PeriodHistory["2026-01-01"] = domain.PeriodYearly
		}
	}
	kerneltest.Seed(t, h.f, kernel.Budgets, from, to)
	paid := func(id, category string, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, Date: day, CategoryID: category, AccountID: "checking", Amount: money.New(-amount, env.cur)}
	}
	kerneltest.Seed(t, h.f, kernel.Transactions, paid("over", "to", 340*env.unit))
	if used != "nothing" {
		kerneltest.Seed(t, h.f, kernel.Transactions, paid("part", "from", 7*env.unit+3))
	}
	if used == "bill" {
		kerneltest.Seed(t, h.f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Bill", CategoryID: "from", AccountID: "checking", Amount: money.New(-5*env.unit, env.cur), Cadence: domain.CadenceMonthly, NextDue: day})
	}
	h.api = budgets.New(h.f.Kernel)
	return h
}

// counts is how much of an amount for the period of a budget the month has: a sum on paper that shares nothing with the
// app but the first and the last day of the period. A month has a twelfth of a year, and each day its part of that.
func (h *moveHome) counts(l budgets.Line, amount int64) int64 {
	perYear := map[budgets.Period]int64{budgets.Weekly: 52, budgets.EveryTwoWeeks: 26, budgets.TwiceAMonth: 24, budgets.Monthly: 12, budgets.Quarterly: 4, budgets.Yearly: 1}[l.Period]
	days := func(from, to time.Time) int64 { return int64(to.Sub(from).Hours())/24 + 1 }
	whole := map[budgets.Period]int64{budgets.Weekly: 7, budgets.EveryTwoWeeks: 14, budgets.TwiceAMonth: 15, budgets.Monthly: 31, budgets.Quarterly: 90, budgets.Yearly: 365}[l.Period]
	if l.Period == budgets.TwiceAMonth && h.day.Day() > 15 {
		whole = 16
	}
	first, last := date(time.March, 1), date(time.March, 31)
	if l.From.After(first) {
		first = l.From
	}
	if l.To.Before(last) {
		last = l.To
	}
	part := big.NewRat(amount*perYear*whole*days(first, last), 12*31*days(l.From, l.To))
	two := new(big.Int).Mul(part.Denom(), big.NewInt(2))
	up := new(big.Int).Add(new(big.Int).Mul(new(big.Int).Abs(part.Num()), big.NewInt(2)), part.Denom())
	return int64(part.Sign()) * up.Quo(up, two).Int64()
}

func (h *moveHome) move(moves []budgets.Move, forGood bool) kernel.Receipt {
	h.Helper()
	receipt, err := h.api.Cover(h.Context(), budgets.Cover{Moves: moves, ForGood: forGood})
	if err != nil {
		h.Fatal(err)
	}
	return receipt
}

// check asks for an amount, moves it, and compares the form with the page and the page with the sum on paper.
func (h *moveHome) check(same bool, asks int64) {
	h.Helper()
	before := page(h.T, h.api, budgets.View{})
	from, to := line(h.T, before, "from"), line(h.T, before, "to")
	got, err := h.api.CoverOffer(h.Context(), budgets.CoverAsk{To: map[string]money.Money{"to": money.New(asks, h.env.cur)}})
	if err != nil || len(got.Sources) != 1 || !got.Total.Amount.IsPositive() {
		h.Fatalf("%+v, %v", got, err)
	}
	source, moved := got.Sources[0], got.Total.Amount.Amount
	receipt := h.move(got.Moves, false)
	after := page(h.T, h.api, budgets.View{})
	if left := line(h.T, after, "from").LeftAfterTransfer(); source.After != left || source.Gives.Amount != moved {
		h.Errorf("the form says %v gives %v and has %v left, the page says %v", source.ID, source.Gives, source.After, left)
	}
	if source.Gives == source.Free && source.After.Amount != max(source.Kept.Amount, from.LeftAfterTransfer().Amount-from.Limit.Amount+1) {
		h.Errorf("it gives all it can and has %v left, with %v for bills", source.After, source.Kept)
	}
	want := before.Whole.Limit.Amount.Amount + h.counts(from, -moved) + h.counts(to, moved)
	if is := after.Whole.Limit.Amount.Amount; is != want || same && is != before.Whole.Limit.Amount.Amount {
		h.Errorf("all budgets had %d, and after moving %d have %d, want %d", before.Whole.Limit.Amount.Amount, moved, is, want)
	}
	if after.Planned.Amount != before.Planned.Amount {
		h.Errorf("a move for one period changed the plan from %v to %v", before.Planned.Amount, after.Planned.Amount)
	}
	if _, err := h.f.Undo(h.Context(), receipt); err != nil {
		h.Fatal(err)
	}
	if is := page(h.T, h.api, budgets.View{}).Whole.Limit; is.Amount != before.Whole.Limit.Amount {
		h.Errorf("undone, all budgets have %v and had %v", is.Amount, before.Whole.Limit.Amount)
	}
}

// Money moves between budgets of every rhythm, in dollars, yen and dinars. The form says what the budget that gives has
// left as the page does afterwards, also when nothing was spent or a bill is still to come. In the month the money counts
// as the limits do from which and to which it goes.
func TestAMoveCountsAsTheLimitsDo(t *testing.T) {
	t.Parallel()
	for _, env := range []parityEnv{{cur: "USD", unit: 100}, {cur: "JPY", unit: 1}, {cur: "KWD", unit: 1000}} {
		for _, gives := range moveRhythms {
			t.Run(fmt.Sprint(env.cur, " ", gives), func(t *testing.T) {
				t.Parallel()
				for _, gets := range moveRhythms {
					for i, day := range []int{1, 14, 18, 31} {
						for _, cut := range []bool{false, true} {
							used := []string{"nothing", "part", "bill"}[(i+len(gets))%3]
							h := newMoveHome(t, env, gives, gets, date(time.March, day), cut, used)
							for _, asks := range []int64{1, 10 * env.unit, 33*env.unit + 7*env.unit/10, 9999 * env.unit} {
								h.check(gives == gets && !cut, asks)
							}
							if t.Failed() {
								t.Fatalf("from %s to %s on March %d, cut %t, spent: %s", gives, gets, day, cut, used)
							}
						}
					}
				}
			})
		}
	}
}

// For a budget of a month or longer it is the same for the month whether money moves for this period or for good, but for
// the smallest unit by which a limit itself is rounded.
func TestAMoveForOnePeriodCountsAsOneForGood(t *testing.T) {
	for _, env := range []parityEnv{{cur: "USD", unit: 100}, {cur: "JPY", unit: 1}, {cur: "KWD", unit: 1000}} {
		for _, gives := range moveRhythms[3:] {
			for _, gets := range moveRhythms[3:] {
				h := newMoveHome(t, env, gives, gets, date(time.March, 14), false, "nothing")
				moves := func() []budgets.Move {
					return []budgets.Move{{ToID: "to", Stamp: stamps(t, h.api)["to"], From: map[string]money.Money{"from": env.amt(10)}}}
				}
				receipt := h.move(moves(), false)
				once := page(t, h.api, budgets.View{}).Whole.Limit.Amount.Amount
				if _, err := h.f.Undo(t.Context(), receipt); err != nil {
					t.Fatal(err)
				}
				h.move(moves(), true)
				if always := page(t, h.api, budgets.View{}).Whole.Limit.Amount.Amount; max(once-always, always-once) > 2 {
					t.Errorf("%s from %s to %s: %d for this period and %d for good", env.cur, gives, gets, once, always)
				}
			}
		}
	}
}

// A budget that spent nothing gives all but the smallest unit. One that spent something can give all it has left, and one
// with a bill keeps that.
func TestTheUnitThatStaysInABudget(t *testing.T) {
	for used, last := range map[string]bool{"nothing": true, "part": false, "bill": false} {
		h := newMoveHome(t, parityEnv{cur: "USD", unit: 100}, domain.PeriodMonthly, domain.PeriodMonthly, date(time.March, 14), false, used)
		for _, asks := range []int64{10_00, 9999_00} {
			got, err := h.api.CoverOffer(t.Context(), budgets.CoverAsk{To: map[string]money.Money{"to": money.New(asks, "USD")}})
			if err != nil || len(got.Sources) != 1 {
				t.Fatalf("%+v, %v", got, err)
			}
			if s := got.Sources[0]; s.KeepsLast() != (last && asks > 10_00) {
				t.Errorf("spent: %s, asked for %d: %+v", used, asks, s)
			}
		}
	}
}
