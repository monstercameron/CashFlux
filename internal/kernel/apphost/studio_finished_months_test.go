// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// lateRefunds is a random household with half a year of payments in which money comes back days or months after
// it was spent, some of it for payments of a month that is over by then, and some of it only after today.
func lateRefunds(t *testing.T, rnd *rand.Rand, today time.Time) (e *c52Env, late int) {
	e = newC52Env(t, today)
	e.addMember("ana", "Ana")
	e.addMember("ben", "Ben")
	e.addAccount("a", "Checking", domain.TypeChecking, "USD", 5000_00, "ana", false)
	e.addAccount("c", "Card", domain.TypeCreditCard, "USD", 100_00, "ben", true)
	e.addCategory("food", "Food", categories.Spending)
	e.addCategory("home", "Home", categories.Spending)
	e.addCategory("pay", "Pay", categories.Income)
	people := [][]string{nil, {"ana"}, {"ben"}, {"ana", "ben"}}
	month := lookback.Month(today)
	first := lookback.LastMonths(today, 7).From
	days := lookback.Period{From: first, To: today}.Days()
	for i := range 45 {
		id, day := fmt.Sprint("t", i), first.AddDate(0, 0, rnd.IntN(days))
		amount := int64(1000 + rnd.IntN(30_000))
		account, who := []string{"a", "c"}[rnd.IntN(2)], people[rnd.IntN(4)]
		if i%6 == 0 {
			e.addTxn(transactions.Draft{ID: id, AccountID: "a", Day: day, Payee: "Work", Amount: c52Money(amount*5, "USD"), ComesIn: true, CategoryID: "pay", MemberIDs: who})
			continue
		}
		e.addTxn(transactions.Draft{ID: id, AccountID: account, Day: day, Payee: fmt.Sprint("Shop ", rnd.IntN(5)), Amount: c52Money(amount, "USD"),
			CategoryID: []string{"food", "home"}[rnd.IntN(2)], MemberIDs: who})
		if rnd.IntN(2) == 0 {
			continue
		}
		back := day.AddDate(0, 0, rnd.IntN(70))
		e.addTxn(transactions.Draft{ID: id + "back", AccountID: account, Day: back, Payee: "Money back", Amount: c52Money(1+rnd.Int64N(amount), "USD"),
			ComesIn: true, MoneyBack: true, CategoryID: "food", MemberIDs: people[rnd.IntN(4)]})
		if rnd.IntN(4) > 0 {
			e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf(id + "back"), Kind: transactions.LinkRefund, RecordID: id}))
			if back.Month() != day.Month() && !back.After(e.now) && day.Before(month.From) {
				late++
			}
		}
	}
	return e, late
}

// flowTiles puts every figure, chart and list of the flow of money on a page, and gives their ids.
func (e *c52Env) flowTiles(figures ...string) (ids []string) {
	e.t.Helper()
	e.done(e.host.Pages.Add(e.ctx, pages.Draft{ID: "pg", Name: "Own"}))
	add := func(d studio.Draft) {
		d.ID, d.Time, d.Width, d.Places = "custom:"+d.Title, studio.OnPage, studio.Half, []string{"pg"}
		e.done(e.host.Studio.AddTile(e.ctx, d))
		ids = append(ids, d.ID)
	}
	for _, name := range figures {
		add(studio.Draft{Title: name, Kind: studio.Figure, Lines: []studio.Line{{Formula: name, Compare: true}}})
	}
	add(studio.Draft{Title: "month by month", Kind: studio.Chart, Chart: studio.ChartOf{Over: studio.OfFigure, Formula: "expense", Months: 6}})
	add(studio.Draft{Title: "spending", Kind: studio.Chart, Chart: studio.ChartOf{Over: studio.Spending, Months: 6}})
	add(studio.Draft{Title: "categories", Kind: studio.Records, List: studio.List{Of: studio.Categories, Rows: 10}})
	return ids
}

// flowFigures are the figures of Studio that Reports has too, by name.
func flowFigures(p, byShop reports.Page) map[string]money.Money {
	top := money.Zero("USD")
	for _, l := range byShop.Went.Lines {
		if l.Kind != reports.NoRate && l.Kind != reports.NoValue {
			if l.Amount.IsPositive() {
				top = l.Amount
			}
			break
		}
	}
	return map[string]money.Money{
		"income": p.In.Amount, "expense": p.Out.Amount, "cashflow_net": p.Kept, "assistant_spend_mtd": p.Out.Amount,
		"report_avg_expense": p.Rhythm.Average, "report_median_expense": p.Rhythm.Middle, "report_top_payee_spend": top,
	}
}

// inReports is what Reports says of a time, compared with the one before, and the figures in it.
func (e *c52Env) inReports(member string, of reports.Time) (reports.Page, map[string]money.Money) {
	e.t.Helper()
	view := reports.View{Time: of, Against: reports.TimeBefore}
	if member != "" {
		view.MemberIDs = []string{member}
	}
	page, err := e.host.Reports.Page(e.ctx, view)
	if err != nil {
		e.t.Fatal(err)
	}
	view.By = reports.ByShop
	shops, err := e.host.Reports.Page(e.ctx, view)
	if err != nil {
		e.t.Fatal(err)
	}
	return page, flowFigures(page, shops)
}

// A figure of a month that is over says what Reports says of that month today: money that came back since then
// lowers it. The same holds for the month it is compared with, and for its chart.
func TestStudioFiguresOfFinishedMonthsAgreeWithReports(t *testing.T) {
	t.Parallel()
	late := 0
	for seed := range uint64(8) {
		e, n := lateRefunds(t, rand.New(rand.NewPCG(seed, 24)), c52Day(2026, 9, 16))
		late += n
		names := []string{"report_prev_income", "report_prev_spend", "report_prev_net", "assistant_spend_prev"}
		for name := range flowFigures(reports.Page{}, reports.Page{}) {
			names = append(names, name)
		}
		ids := e.flowTiles(names...)
		for _, member := range []string{"", "ana", "ben"} {
			e.finishedMonths(fmt.Sprintf("seed %d, person %q", seed, member), member, ids)
		}
	}
	if late < 20 {
		t.Errorf("only %d refunds after the end of a month: this sweep proves little", late)
	}
}

func (e *c52Env) finishedMonths(where, member string, ids []string) {
	e.t.Helper()
	months := map[time.Month]map[string]money.Money{}
	for month := time.March; month <= time.September; month++ {
		_, months[month] = e.inReports(member, reports.Time{Kind: reports.Month, From: c52Day(2026, month, 1)})
	}
	for month := time.April; month <= time.August; month++ {
		got, err := e.host.Studio.ShowTiles(e.ctx, ids, studio.View{From: c52Day(2026, month, 1), To: c52Day(2026, month+1, 0), MemberID: member})
		if err != nil {
			e.t.Fatal(err)
		}
		same := func(what string, got, want money.Money) {
			if got != want {
				e.t.Errorf("%s, %s, %s: %v, in Reports %v", where, month, what, got, want)
			}
		}
		now, before := months[month], months[month-1]
		for name, want := range now {
			line := got["custom:"+name].Lines[0]
			same(name, line.Value.Money, want)
			if line.Before != nil {
				same(name+" before", line.Before.Money, before[name])
			}
		}
		if got["custom:expense"].Lines[0].Before == nil {
			e.t.Errorf("%s, %s: spending is compared with nothing", where, month)
		}
		for name, as := range map[string]string{"report_prev_income": "income", "report_prev_spend": "expense", "report_prev_net": "cashflow_net", "assistant_spend_prev": "expense"} {
			same(name, got["custom:"+name].Lines[0].Value.Money, before[as])
		}
		for _, chart := range []string{"month by month", "spending"} {
			for _, p := range got["custom:"+chart].Points {
				if want, ok := months[p.Day.Month()]; ok && p.Value != nil {
					same(chart+" "+p.Day.Month().String(), p.Value.Money, want["expense"])
				}
			}
		}
		sum := money.Zero("USD")
		for _, row := range got["custom:categories"].Rows {
			sum.Amount += row.Amount.Amount
		}
		same("categories", sum, now["expense"])
	}
}
