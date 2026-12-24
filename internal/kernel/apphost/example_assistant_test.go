// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestAssistantMatchesPagesOnTheExample checks that the assistant answers from the same figures as
// the pages on the example household, including subscriptions and recent transactions (#573).
func TestAssistantMatchesPagesOnTheExample(t *testing.T) {
	e := theExample(t)
	ask := assistant.NewWith(e.Kernel, assistantOutside(e.Kernel, nil))
	answer := func(question string) []assistant.Fact {
		t.Helper()
		says, err := ask.Answer(t.Context(), question)
		if err != nil || len(says) == 0 {
			t.Fatalf("%q: %+v, %v", question, says, err)
		}
		return says
	}

	// Subscriptions match recurring.Page in count, monthly total, and groups.
	rec, err := recurring.New(e.Kernel).Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	var wantSubs recurring.KindTotal
	for _, k := range rec.Kinds {
		if k.Kind == recurring.Subscription {
			wantSubs = k
		}
	}
	var wantGroup recurring.ItemGroup
	for _, g := range rec.Groups {
		if g.Kind == recurring.Subscription {
			wantGroup = g
		}
	}
	if wantSubs.Count == 0 || wantGroup.Month.Amount != wantSubs.Month.Amount || !slices.Equal(wantGroup.Month.Missing, wantSubs.Month.Missing) {
		t.Fatalf("recurring page subscriptions inconsistent: kind %+v, group %+v", wantSubs, wantGroup.Regular)
	}
	subs := answer("How many subscriptions do I have?")
	if subs[0].Kind != assistant.SaySubscriptions || subs[0].Count != wantSubs.Count || subs[0].Amount != wantSubs.Month.Amount {
		t.Errorf("subscriptions: assistant says %+v, recurring page says count %d, %v/mo (%v/yr)", subs, wantSubs.Count, wantSubs.Month.Amount, wantSubs.Year.Amount)
	}

	// Net worth, cash, spendable, open tasks, and health score match their pages.
	worth, err := networth.New(e.Kernel).Page(t.Context(), networth.View{Months: 1})
	if err != nil {
		t.Fatal(err)
	}
	nw := answer("What is our net worth?")
	if nw[0].Kind != assistant.SayWorth || nw[0].Amount != worth.Net.Amount {
		t.Errorf("net worth: assistant says %+v, page says %v", nw, worth.Net)
	}
	home, err := dashboard.New(e.Kernel).Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileRecent: {"count": "20"}}})
	if err != nil {
		t.Fatal(err)
	}
	cash := answer("How much cash do we have?")
	if cash[0].Kind != assistant.SayCash || cash[0].Amount != home.Spendable.Cash.Amount {
		t.Errorf("cash: assistant says %+v, Home says %v", cash, home.Spendable.Cash)
	}
	spend := answer("What can we spend?")
	if spend[0].Kind != assistant.SaySpendable || spend[0].Amount != home.Spendable.Left.Amount {
		t.Errorf("spendable: assistant says %+v, Home says %v", spend, home.Spendable.Left)
	}
	todo, err := tasks.New(e.Kernel).Page(t.Context(), tasks.View{})
	if err != nil {
		t.Fatal(err)
	}
	openTasks := answer("What are my tasks?")
	if openTasks[0].Kind != assistant.SayTasks || openTasks[0].Count != todo.Counts.Open {
		t.Errorf("tasks: assistant says %+v, page says %d", openTasks, todo.Counts.Open)
	}
	hp, err := health.New(e.Kernel).Page(t.Context())
	if err != nil || hp.Score == nil {
		t.Fatalf("health page: %+v, %v", hp.Score, err)
	}
	if inMonth, err := recurringview.Monthly(rec.In.Year.Amount); err != nil || rec.In.Month.Amount != inMonth {
		t.Errorf("recurring.In.Month = %v, rounded from %v = %v (%v)", rec.In.Month.Amount, rec.In.Year.Amount, inMonth, err)
	}
	if outMonth, err := recurringview.Monthly(rec.Out.Year.Amount); err != nil || rec.Out.Month.Amount != outMonth {
		t.Errorf("recurring.Out.Month = %v, rounded from %v = %v (%v)", rec.Out.Month.Amount, rec.Out.Year.Amount, outMonth, err)
	}
	if hp.Kept.Bills.Amount != rec.Out.Month.Amount || !slices.Equal(hp.Kept.Bills.Missing, rec.Out.Month.Missing) {
		t.Errorf("health bills = %+v, recurring.Out.Month = %+v", hp.Kept.Bills, rec.Out.Month)
	}
	hs := answer("What is our health score?")
	if hs[0].Kind != assistant.SayHealth || hs[0].Count != hp.Score.Points || hs[0].Other != string(hp.Score.Band) {
		t.Errorf("health: assistant says %+v, page says %+v", hs, *hp.Score)
	}

	// Recent transactions stop at today, keep their sign, and ignore future entries.
	if _, err := ask.Ask(t.Context(), assistant.Question{ID: "q-rec", AnswerID: "a-rec", ConversationID: "c-rec", Text: "Show my recent transactions"}); err != nil {
		t.Fatal(err)
	}
	explained, err := ask.Explain(t.Context(), "a-rec")
	if err != nil {
		t.Fatal(err)
	}
	recent := answer("Show my recent transactions")
	if len(recent) == 0 || len(explained.Figures) != len(recent) {
		t.Fatalf("recent transactions: %+v, explained %+v", recent, explained.Figures)
	}
	today := e.Kernel.Today()
	for i, f := range recent {
		if f.Kind != assistant.SayPaid && f.Kind != assistant.SayReceived {
			t.Errorf("recent[%d]: unexpected kind %+v", i, f)
		}
		if f.Day.After(today) {
			t.Errorf("recent[%d]: dated after today (%s): %+v", i, day(today), f)
		}
		if i > 0 && f.Day.After(recent[i-1].Day) {
			t.Errorf("recent[%d]: out of order (%s after %s)", i, day(f.Day), day(recent[i-1].Day))
		}
	}
	for _, row := range home.Tiles.Recent {
		if row.Day.After(today) {
			t.Errorf("Home recent row %s is dated after today (%s)", row.ID, day(today))
		}
	}
	// None of the latest non-transfer, non-excluded transactions up to today may be skipped for a future payment.
	futureDay := today.AddDate(0, 0, 5)
	if _, err := e.Do(t.Context(), kernel.Command{Name: "test.future", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "future-rent", AccountID: "acct-checking", Date: futureDay, Payee: "Future Landlord", Desc: "Future rent",
			Amount: money.New(-185000, "USD"),
		})
	}}); err != nil {
		t.Fatal(err)
	}
	afterFuture := answer("Show my recent transactions")
	if !slices.EqualFunc(recent, afterFuture, func(a, b assistant.Fact) bool {
		return a.Kind == b.Kind && a.Name == b.Name && a.Amount == b.Amount && a.Day.Equal(b.Day)
	}) {
		t.Errorf("future payment changed recent transactions:\nbefore: %+v\nafter:  %+v", recent, afterFuture)
	}
}

// TestSubscriptionsAgreeWhenRoundedOnceAtTheEnd proves that recurring.Page and the assistant agree
// on the monthly cost of three yearly $10.00 subscriptions ($2.50, not $2.49) (#573).
func TestSubscriptionsAgreeWhenRoundedOnceAtTheEnd(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = reactions(), invariants() })
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	due := time.Date(2026, time.April, 9, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD",
		OwnerID: domain.GroupOwnerID, OpeningBalance: usd(100000), BalanceAsOf: f.Today(),
	})
	for back := 1; back <= 3; back++ {
		on := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC).AddDate(0, -back, 0)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "in-" + on.Format("200601"), AccountID: "chk", Date: on, Payee: "Employer", Amount: usd(500000)},
			domain.Transaction{ID: "out-" + on.Format("200601"), AccountID: "chk", Date: on.AddDate(0, 0, 1), Payee: "Store", Amount: usd(-400000)},
		)
	}
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{ID: "a", Label: "Cloud Storage", Amount: usd(-1000), Cadence: domain.CadenceYearly, NextDue: due, AccountID: "chk"},
		domain.Recurring{ID: "b", Label: "Music Plus", Amount: usd(-1000), Cadence: domain.CadenceYearly, NextDue: due, AccountID: "chk"},
		domain.Recurring{ID: "c", Label: "News Pass", Amount: usd(-1000), Cadence: domain.CadenceYearly, NextDue: due, AccountID: "chk"},
	)
	page, err := recurring.New(f.Kernel).Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	var subsKind recurring.KindTotal
	for _, k := range page.Kinds {
		if k.Kind == recurring.Subscription {
			subsKind = k
		}
	}
	var subsGroup recurring.ItemGroup
	for _, g := range page.Groups {
		if g.Kind == recurring.Subscription {
			subsGroup = g
		}
	}
	said, err := assistant.NewWith(f.Kernel, assistantOutside(f.Kernel, nil)).Answer(t.Context(), "How many subscriptions do I have?")
	if err != nil {
		t.Fatal(err)
	}
	hp, err := health.New(f.Kernel).Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if page.Out.Year.Amount != usd(3000) || page.Out.Month.Amount != usd(250) {
		t.Errorf("recurring.Page Out: month %v, year %v (want $2.50, $30.00)", page.Out.Month.Amount, page.Out.Year.Amount)
	}
	if hp.Kept == nil || hp.Kept.Bills.Amount != usd(250) {
		t.Errorf("health.Page Kept.Bills: %+v (want $2.50)", hp.Kept)
	}
	if subsKind.Count != 3 || subsKind.Month.Amount != usd(250) || subsGroup.Month.Amount != usd(250) {
		t.Errorf("recurring.Page subscriptions: kind count %d month %v, group month %v (want 3, $2.50)", subsKind.Count, subsKind.Month.Amount, subsGroup.Month.Amount)
	}
	if said[0].Kind != assistant.SaySubscriptions || said[0].Count != subsKind.Count || said[0].Amount != subsKind.Month.Amount {
		t.Errorf("assistant says %+v, recurring.Page says count %d, month %v", said[0], subsKind.Count, subsKind.Month.Amount)
	}
}
