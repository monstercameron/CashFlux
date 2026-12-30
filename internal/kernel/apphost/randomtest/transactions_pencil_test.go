// SPDX-License-Identifier: MIT

package randomtest

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type pencilBudget struct {
	id, owner, code string
	categories      []string
}

func (p *txPencil) household(t *testing.T, list []pencilBudget, method string) *apphost.Host {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return pencilToday.Add(12 * time.Hour) })
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = p.base, map[string]money.Rate{}
	for code, x := range p.rates {
		rate, err := money.NewRate(x.Num().Int64(), x.Denom().Int64())
		if err != nil {
			t.Fatal(err)
		}
		settings.FXRates[code] = rate
	}
	settings.BudgetMethodology = method
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return p.seedHousehold(tx, list)
	}}); err != nil {
		t.Fatal(err)
	}
	return host
}

func (p *txPencil) seedHousehold(tx *kernel.Tx, list []pencilBudget) error {
	var failed []error
	put := func(err error) { failed = append(failed, err) }
	for _, a := range p.accounts {
		out := domain.Account{
			ID: a.id, Name: "A " + a.id, Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: a.currency,
			OpeningBalance: money.New(a.opening, a.currency), Archived: a.archived,
		}
		if a.owner != "" {
			out.OwnerID, out.Scope = a.owner, domain.ScopeIndividual
		}
		if a.debt {
			out.Type, out.Class, out.LiabilitySign = domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed
		}
		put(kernel.Put(tx, kernel.Accounts, out))
	}
	put(kernel.Put(tx, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}))
	put(kernel.Put(tx, kernel.Members, domain.Member{ID: "ben", Name: "Ben"}))
	for id, parent := range p.parents {
		kind := domain.KindExpense
		if p.income[id] {
			kind = domain.KindIncome
		}
		put(kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: id, ParentID: parent, Kind: kind}))
	}
	var ev []string
	for _, e := range p.entries {
		code := p.accounts[e.account].currency
		x := domain.Transaction{
			ID: e.id, AccountID: e.account, Payee: e.payee, Desc: e.payee, Date: e.day,
			Amount: money.New(e.minor, code), Source: domain.TxnSourceManual, Reviewed: true,
			Cleared: e.cleared, ExcludeFromReports: e.leftOut, MoneyBack: e.moneyBack, TransferAccountID: e.to,
		}
		x.SetOwners(e.members)
		if e.pair != "" {
			x.TransferGroupID = "g" + min(e.id, e.pair)
		}
		if e.corrects {
			x.BalanceCheckpointAt = e.day
		}
		if e.split {
			for _, l := range e.lines {
				x.Splits = append(x.Splits, domain.CategorySplit{CategoryID: l.category, MemberID: l.member, Amount: money.New(l.minor, code)})
			}
		} else if e.to == "" && !e.corrects {
			x.CategoryID = e.lines[0].category
		}
		put(kernel.Put(tx, kernel.Transactions, x))
		if e.refundOf != "" {
			put(kernel.Put(tx, kernel.TxnLinks, domain.RefundLink(e.refundOf, e.id, pencilToday.Add(time.Duration(e.createdAt)*time.Second))))
		}
		if e.to == "" && !e.corrects && e.createdAt%3 == 0 {
			ev = append(ev, e.id)
		}
	}
	put(kernel.Put(tx, kernel.Events, domain.Event{ID: "trip", Name: "Trip", Start: pencilToday.AddDate(0, 0, -100), End: pencilToday.AddDate(0, 0, 30)}))
	for i, id := range ev {
		put(kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "ev" + strconv.Itoa(i), Kind: domain.TxnLinkEventTxn, EventID: "trip", TxnIDs: []string{id}, CreatedAt: pencilToday}))
	}
	for _, b := range list {
		scope := domain.ScopeShared
		if b.owner != domain.GroupOwnerID {
			scope = domain.ScopeIndividual
		}
		put(kernel.Put(tx, kernel.Budgets, domain.Budget{
			ID: b.id, Name: b.id, CategoryID: b.categories[0], CategoryIDs: b.categories,
			OwnerID: b.owner, Scope: scope, Period: domain.PeriodMonthly, Limit: money.New(100*pencilDecimals[b.code]+1, b.code),
		}))
	}
	return errors.Join(failed...)
}

func pencilTotalText(x kernel.Total) string { return fmt.Sprint(x.Amount.Amount, x.Missing) }

// TestRandomTransactionsAndPagesMatchPencil compares Transactions against an independent
// rational-arithmetic model and against Reports, Home, Budgets, Categories, Accounts, and Events.
// Set CASHFLUX_PENCIL_SEEDS (default 500), CASHFLUX_PENCIL_SEED, or CASHFLUX_PENCIL_SIZE for more.
func TestRandomTransactionsAndPagesMatchPencil(t *testing.T) {
	seeds, first, size := 500, 1, 0
	for key, at := range map[string]*int{
		"CASHFLUX_PENCIL_SEEDS": &seeds,
		"CASHFLUX_PENCIL_SEED":  &first,
		"CASHFLUX_PENCIL_SIZE":  &size,
	} {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
			*at = n
		}
	}
	failed := 0
	for seed := first; seed < first+seeds && failed < 4; seed++ {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			defer func() {
				if t.Failed() {
					failed++
				}
			}()
			r := rand.New(rand.NewPCG(uint64(seed), 82140))
			n := 1 + r.IntN(60)
			if size > 0 {
				n = size
			}
			p := newTxPencil(r, n)
			list := []pencilBudget{
				{"b-food", domain.GroupOwnerID, p.base, []string{"food"}},
				{"b-ana", "ana", p.base, []string{"fun", "home"}},
				{"b-bakery", domain.GroupOwnerID, oneOf(r, p.base, "KWD", "JPY"), []string{"bakery"}},
				{"b-ben", "ben", p.base, []string{"groceries"}},
			}
			method := oneOf(r, "simple", "zero-based", "envelope", "flex")
			host := p.household(t, list, method)
			p.checkAllPages(t, host, list, method)
		})
	}
}

func (p *txPencil) checkAllPages(t *testing.T, host *apphost.Host, list []pencilBudget, method string) {
	t.Helper()
	ctx := t.Context()
	say := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("base %s rates %v %s\n   %s: page %v, pencil %v", p.base, p.rates, method, what, got, want)
		}
	}
	march := pencilView{from: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), to: time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)}
	sum := pencilTotal(p.find(march))

	tx, err := host.Transactions.Page(ctx, transactions.View{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	a := tx.Answer
	say("Transactions spent and in", fmt.Sprint(a.Spent.Amount.Amount-a.Back.Amount.Amount, " ", a.In.Amount.Amount), fmt.Sprint(sum.spent, " ", sum.in))

	p.checkReportsAndHome(t, host, march, sum, a, say)
	p.checkBudgets(t, host, march, list, method, sum, a, say)
	p.checkCategoriesAndAccounts(t, host, say)
	p.checkEvents(t, host, say)
}

func (p *txPencil) checkReportsAndHome(t *testing.T, host *apphost.Host, march pencilView, sum pencilSum, a transactions.Answer, say func(string, any, any)) {
	t.Helper()
	ctx := t.Context()
	rep, err := host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: march.from}})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Empty {
		say("Reports out and in", fmt.Sprint(rep.Out.Amount.Amount, " ", rep.In.Amount.Amount), fmt.Sprint(sum.spent, " ", sum.in))
		say("Reports missing", strings.Join(rep.Out.Missing, ",")+"/"+strings.Join(rep.In.Missing, ","), strings.Join(a.Spent.Missing, ",")+"/"+strings.Join(a.In.Missing, ","))
	}
	for by, lines := range map[string][]reports.Line{"spent": rep.Went.Lines, "in": rep.Came.Lines} {
		for _, line := range lines {
			id := strings.TrimPrefix(line.ID, "in:")
			if _, ours := p.parents[id]; !ours {
				continue
			}
			mine, err := host.Transactions.Page(ctx, transactions.View{CategoryIDs: []string{id}, Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			v := march
			v.categories = []string{id}
			want, got := pencilTotal(p.find(v)), mine.Answer
			w, g := want.spent, got.Spent.Amount.Amount-got.Back.Amount.Amount
			if by == "in" {
				w, g = want.in, got.In.Amount.Amount
			}
			say("ReportsLine "+by+" "+id, line.Amount.Amount, w)
			say("TransactionsLine "+by+" "+id, g, w)
		}
	}
	if len(p.entries) > 0 {
		year := pencilTotal(p.find(pencilView{from: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), to: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}))
		ry, err := host.Reports.Page(ctx, reports.View{Time: reports.Time{Kind: reports.Year, From: march.from}})
		if err != nil {
			t.Fatal(err)
		}
		if !ry.Empty {
			say("Reports year", fmt.Sprint(ry.Out.Amount.Amount, " ", ry.In.Amount.Amount), fmt.Sprint(year.spent, " ", year.in))
		}
	}
	home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil}})
	if err != nil {
		t.Fatal(err)
	}
	if m := home.Tiles.Month; m != nil {
		say("Home out and in", fmt.Sprint(m.Spending.Amount.Amount, " ", m.Income.Amount.Amount, m.Spending.Missing, m.Income.Missing), fmt.Sprint(sum.spent, " ", sum.in, a.Spent.Missing, a.In.Missing))
	}
}

func (p *txPencil) checkBudgets(t *testing.T, host *apphost.Host, march pencilView, list []pencilBudget, method string, sum pencilSum, a transactions.Answer, say func(string, any, any)) {
	t.Helper()
	ctx := t.Context()
	plan, err := host.Budgets.Page(ctx, budgets.View{})
	if err != nil {
		t.Fatal(err)
	}
	say("Budgets received", pencilTotalText(plan.Received), fmt.Sprint(sum.in, a.In.Missing))
	if len(plan.Spent.Missing)+len(plan.Unbudgeted.Missing) == 0 {
		say("Budgets spent and not budgeted", plan.Spent.Amount.Amount+plan.Unbudgeted.Amount.Amount, sum.spent)
	}
	for _, b := range list {
		mine, err := host.Transactions.Page(ctx, transactions.View{BudgetID: b.id, Limit: 1000})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(plan.Budgets, func(l budgets.Line) bool { return l.ID == b.id })
		if i < 0 {
			continue
		}
		line := plan.Budgets[i]
		if len(line.Missing) > 0 {
			if method != "envelope" {
				say(b.id+" missing", line.Missing, mine.Answer.Spent.Missing)
			}
			continue
		}
		if mine.Answer.Case == transactions.OneBudget {
			say(b.id+" Transactions and Budgets", mine.Answer.Spent.Amount, line.Spent)
		} else {
			say(b.id+" nothing in Transactions", int64(0), line.Spent.Amount)
		}
		if b.code == p.base {
			v := march
			v.categories = b.categories
			if b.owner != domain.GroupOwnerID {
				v.members = []string{b.owner}
			}
			var rows []pencilCount
			for _, c := range p.find(v) {
				if c.kind == "spent" {
					rows = append(rows, c)
				}
			}
			say(b.id+" Budgets vs pencil", line.Spent.Amount, pencilTotal(rows).spent)
		}
	}
}

func (p *txPencil) checkCategoriesAndAccounts(t *testing.T, host *apphost.Host, say func(string, any, any)) {
	t.Helper()
	ctx := t.Context()
	cats, err := host.Categories.Page(ctx, categories.View{})
	if err != nil {
		t.Fatal(err)
	}
	var walk func(list []categories.Category, kind string)
	walk = func(list []categories.Category, kind string) {
		for _, c := range list {
			s := pencilTotal(p.find(pencilView{from: cats.Since, to: cats.Today, categories: []string{c.ID}}))
			got := c.Total.Amount.Amount
			if c.Activity == categories.CameBack {
				got = -got
			}
			want := s.spent
			if kind == "in" {
				want = s.in
			}
			say("Categories "+c.ID, got, want)
			walk(c.In, kind)
		}
	}
	walk(cats.Spending.Categories, "out")
	walk(cats.Income.Categories, "in")
	all := pencilTotal(p.find(pencilView{from: cats.Since, to: cats.Today}))
	say("Categories total", fmt.Sprint(cats.Spending.Total.Amount.Amount, " ", cats.Income.Total.Amount.Amount), fmt.Sprint(all.spent, " ", all.in))

	own, err := host.Accounts.Page(ctx, accounts.View{Archived: true})
	if err != nil {
		t.Fatal(err)
	}
	rows := slices.Clone(own.Archived)
	for _, side := range own.Sides {
		for _, g := range side.Groups {
			rows = append(rows, g.Rows...)
		}
	}
	say("account count", len(rows), len(p.accounts))
	for _, row := range rows {
		holds := p.accounts[row.AccountID].opening
		for _, e := range p.entries {
			if e.account == row.AccountID && !e.later() {
				holds += e.minor
			}
		}
		say("Accounts "+row.AccountID, size64(row.Amount.Amount), size64(holds))
	}
}

func (p *txPencil) checkEvents(t *testing.T, host *apphost.Host, say func(string, any, any)) {
	t.Helper()
	ctx := t.Context()
	trip, err := host.Transactions.Page(ctx, transactions.View{EventID: "trip", Time: transactions.Time{Kind: transactions.AllDays}, Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := host.Events.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ev.Events {
		say("Events "+e.ID,
			fmt.Sprint(-e.Net.Amount.Amount, " ", e.Transactions, e.Net.Missing),
			fmt.Sprint(trip.Answer.Spent.Amount.Amount-trip.Answer.Back.Amount.Amount-trip.Answer.In.Amount.Amount, " ", trip.Count, trip.Answer.Spent.Missing))
	}
}
