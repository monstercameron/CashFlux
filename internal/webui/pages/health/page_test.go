// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package health_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/health"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fixed answers with one page, or with an error.
type fixed struct {
	page health.Page
	err  error
}

func (f fixed) Page(context.Context) (health.Page, error) { return f.page, f.err }

// changed is the example with something different.
func changed(t *testing.T, change func(*health.Page)) health.API {
	t.Helper()
	p, err := page.Example().Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	change(&p)
	return fixed{page: p}
}

func open(t *testing.T, api health.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/health", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) bool { return strings.Contains(s.Text(), text) }

func sees(t *testing.T, s *webuitest.Screen, texts ...string) {
	t.Helper()
	for _, text := range texts {
		s.WaitFor(text, func() bool { return has(s, text) })
	}
}

func linksTo(t *testing.T, s *webuitest.Screen, name, address string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != address {
		t.Errorf("%s leads to %q, want %q", name, href, address)
	}
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func TestTheJudgementAndWhatItIsMadeOf(t *testing.T) {
	s := open(t, page.Example(), "/health")
	sees(t, s, "Your money health is 66 out of 100, and that is good.", "The biggest gap: your cash and savings would last 2.3 months.",
		"What counts", "Would last 2.3 months", "Good from 3 months", "12 of 25", "2 went over", "3 points better than a month ago.",
		"20% less income", "Your cash would last 25 months", "A bill of $2,000", "$6,096 of your cash would be left",
		"Card rates up 5 points", "$9.10 more interest a month, $109.25 a year")
	if s.Title() != "Health" {
		t.Errorf("title %q", s.Title())
	}
	if has(s, "Not counted") {
		t.Error("everything counts, so there is nothing to list as left out")
	}
	linksTo(t, s, "See what to do first", "/plan")
}

func TestEveryAnswer(t *testing.T) {
	score := func(points int, band health.Band, gap health.FactorKind) func(*health.Page) {
		return func(p *health.Page) { p.Score = &health.Score{Points: points, Band: band, Gap: gap} }
	}
	for name, tt := range map[string]struct {
		change func(*health.Page)
		want   string
	}{
		"excellent": {score(86, health.Excellent, health.KeptFactor), "86 out of 100, and that is excellent. The biggest gap: you keep 12% of what comes in."},
		"fair":      {score(48, health.Fair, health.CardsFactor), "48 out of 100, and that is fair. The biggest gap: you use 42% of your card limits."},
		"weak":      {score(30, health.Weak, health.BudgetsFactor), "30 out of 100. That needs some work. The biggest gap: 2 of your 10 budgets went over."},
		"critical":  {score(18, health.Critical, health.PaymentsFactor), "18 out of 100. That needs attention now. The biggest gap: debt payments take 14% of what comes in."},
		"full":      {score(100, health.Excellent, ""), "100 out of 100, and that is excellent. Nothing holds it back."},
		"net worth": {score(66, health.Good, health.WorthFactor), "The biggest gap: your net worth grew only 3.1% in 6 months."},
		"net worth fell": {func(p *health.Page) {
			score(60, health.Good, health.WorthFactor)(p)
			p.Worth.Way = health.Down
		}, "your net worth fell 3.1% in 6 months."},
		"overspending": {func(p *health.Page) {
			score(30, health.Weak, health.KeptFactor)(p)
			p.Kept.Case, p.Kept.Left = health.Overspends, usd(150000)
		}, "The biggest gap: you spend $1,500 a month more than comes in."},
		"no income": {func(p *health.Page) {
			score(30, health.Weak, health.KeptFactor)(p)
			p.Kept.Case = health.NothingIn
		}, "The biggest gap: nothing has come in lately."},
		"no cash": {func(p *health.Page) { p.Reserve.Cash = usd(-100) }, "The biggest gap: you have no cash to fall back on."},
		"debts without income": {func(p *health.Page) {
			score(30, health.Weak, health.PaymentsFactor)(p)
			p.Payments.Case = health.PaysFromNothing
		}, "The biggest gap: debts ask for $560 a month, and nothing has come in lately."},
		"no rate": {func(p *health.Page) { p.Missing = []string{"CHF", "NOK"} }, "and that is good. Amounts in CHF, NOK are not part of that, because they have no exchange rate."},
		"too early": {func(p *health.Page) { p.Score, p.Ready = nil, on(12, 23).AddDate(0, 0, 9) },
			"Your first score comes after a whole month of records: Jan 1, 2027."},
		"too little": {func(p *health.Page) { p.Score = nil }, "There is too little here for a score."},
	} {
		t.Run(name, func(t *testing.T) { sees(t, open(t, changed(t, tt.change), "/health"), tt.want) })
	}
}

func TestSpendingMoreThanComesIn(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Score.Deducted = 15 }), "/health")
	sees(t, s, "More going out than coming in", "\u221215")
}

func TestWithoutDebtsThereIsNoTargetForThem(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.Payments = &health.Payments{Case: health.NoDebts} }), "/health")
	sees(t, s, "You have no debts", "20 of 20")
	if has(s, "Good up to 36%") {
		t.Error("names a target for debts that are not there")
	}
}

func TestWhatIsNotCounted(t *testing.T) {
	left := []health.NotCounted{
		{Kind: health.BudgetsFactor, Reason: health.NoBudgets}, {Kind: health.CardsFactor, Reason: health.NoLimits, AccountID: "visa"},
		{Kind: health.PaymentsFactor, Reason: health.NoRate, Missing: []string{"CHF"}}, {Kind: health.WorthFactor, Reason: health.NoStart, Day: on(7, 1)},
	}
	without := func(p *health.Page) { p.Factors, p.NotCounted = p.Factors[:2], left }
	s := open(t, changed(t, without), "/health")
	sees(t, s, "Not counted", "You have no budgets", "No card has a limit entered",
		"No exchange rate for CHF", "No records from Jul 1 to compare with")
	linksTo(t, s, "Add budget", "/budgets?open=new")
	linksTo(t, s, "Add limit", "/accounts?edit=visa")
	linksTo(t, s, "Add rate", "/settings?view=currencies")

	s = open(t, changed(t, func(p *health.Page) { without(p); p.CanEdit = false; p.Missing = []string{"CHF"} }), "/health")
	sees(t, s, "Not counted")
	if has(s, "Add budget") || has(s, "Add rate") {
		t.Error("a member who may only look is offered changes")
	}
}

// Every reason has words of its own.
func TestEveryReason(t *testing.T) {
	for _, reason := range []health.Reason{
		health.NoMonth, health.NothingMoved, health.NoSpending, health.NoPayments, health.NoBudgets, health.NoCards, health.NoLimits,
		health.NoStart, health.Below, health.NoRate, health.Unread,
	} {
		if page.Copy.Messages["web.health.left."+string(reason)] == "" {
			t.Errorf("no words for %s", reason)
		}
	}
}

func TestBeforeThereIsAScore(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) {
		p.Score, p.History, p.Change, p.Shocks = nil, nil, health.Change{}, nil
		p.Factors = []health.Factor{{Kind: health.CardsFactor}}
		p.NotCounted = []health.NotCounted{{Kind: health.KeptFactor, Reason: health.NoMonth}}
	}), "/health")
	sees(t, s, "42% of your limits", "No whole month of records yet")
	for _, text := range []string{"Over time", "If something goes wrong", "0 of 0"} {
		if has(s, text) {
			t.Errorf("shows %q without a score", text)
		}
	}
}

func TestTheFirstMonthHasNothingToCompare(t *testing.T) {
	s := open(t, changed(t, func(p *health.Page) { p.History, p.Change = nil, health.Change{} }), "/health")
	sees(t, s, "Over time", "Next month you can compare.")
}

func TestEmpty(t *testing.T) {
	s := open(t, fixed{page: health.Page{Empty: true, CanEdit: true}}, "/health")
	sees(t, s, "See how your money is doing")
	linksTo(t, s, "Add account", "/accounts?open=new")
	s = open(t, fixed{page: health.Page{Empty: true}}, "/health")
	sees(t, s, "See how your money is doing")
	if has(s, "Add account") {
		t.Error("a member who may only look cannot add an account")
	}
}

func TestFailed(t *testing.T) {
	s := open(t, fixed{err: errors.New("disk")}, "/health")
	s.Find("button", "Try again")
}
