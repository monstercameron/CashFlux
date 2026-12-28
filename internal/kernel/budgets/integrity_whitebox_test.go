// SPDX-License-Identifier: MIT

package budgets

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCoverWeightNoOverflow(t *testing.T) {
	if got := coverWeight(0, 100); got != 1 {
		t.Errorf("zero amount weight = %d, want 1", got)
	}
	huge := int64(math.MaxInt64)
	got := coverWeight(huge, huge)
	if got <= 0 || got > math.MaxInt {
		t.Errorf("huge weight = %d, want positive int <= MaxInt", got)
	}
	half := coverWeight(huge/2, huge)
	if half <= 0 || half > got {
		t.Errorf("half weight = %d, got = %d", half, got)
	}
}

func TestNonRateIssueErrAndIssueErr(t *testing.T) {
	rateIssue := budgeting.ViewIssue{Err: currency.ErrUnknownRate}
	if err := nonRateIssueErr([]budgeting.ViewIssue{rateIssue}); err != nil {
		t.Errorf("rate issue returned error: %v", err)
	}
	boom := errors.New("overflow")
	if err := nonRateIssueErr([]budgeting.ViewIssue{rateIssue, {Err: boom}}); !errors.Is(err, boom) {
		t.Errorf("nonRateIssueErr = %v, want %v", err, boom)
	}
	if err := issueErr([]budgeting.ViewIssue{rateIssue}, "fallback"); !errors.Is(err, currency.ErrUnknownRate) {
		t.Errorf("issueErr = %v, want ErrUnknownRate", err)
	}
	if err := issueErr(nil, "fallback"); err == nil || err.Error() != "fallback" {
		t.Errorf("issueErr(nil) = %v, want fallback", err)
	}
}

func TestRunsOutPreservesOddBillRemainder(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	weekly := domain.Recurring{ID: "b", Cadence: domain.CadenceWeekly, NextDue: day(time.March, 20), Amount: money.New(-2500, "USD")}
	p := picture{
		calendar: calendar{now: day(time.March, 18), base: "USD"},
		from:     day(time.March, 1),
		to:       day(time.April, 1),
		figures:  budgeting.ViewInput{Recurring: []domain.Recurring{weekly}},
	}
	whole := Whole{
		Spent: kernel.Total{Amount: money.Zero("USD")},
		Left:  kernel.Total{Amount: money.New(5000, "USD")},
		Bills: kernel.Total{Amount: money.New(5001, "USD")},
	}
	pace := budgeting.Pace{Projected: money.New(5001, "USD")}
	open := []budgeting.CommittedItem{{RecurringID: "b", Due: day(time.March, 20), Amount: money.New(5001, "USD"),
		Payments: []budgeting.OpenPayment{{Day: day(time.March, 20), Amount: money.New(2500, "USD")}, {Day: day(time.March, 27), Amount: money.New(2501, "USD")}}}}
	got, err := p.runsOut(whole, pace, open)
	if err != nil {
		t.Fatal(err)
	}
	if want := day(time.March, 27); !got.Equal(want) {
		t.Fatalf("runsOut = %v, want %v (remainder cent was truncated)", got, want)
	}
}

func TestAddUpDetectsOverflow(t *testing.T) {
	p := picture{calendar: calendar{base: "USD"}}
	out := CoverOffer{
		Moves: []Move{{
			ToID: "dest",
			From: map[string]money.Money{
				"a": money.New(math.MaxInt64, "USD"),
				"b": money.New(1, "USD"),
			},
		}},
	}
	err := p.addUp(nil, []need{{budget: domain.Budget{ID: "dest"}, amount: money.New(100, "USD")}}, &out)
	if !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("addUp overflow err = %v, want ErrOverflow", err)
	}
}
