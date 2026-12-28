// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// whoseWorth is what one unit of a currency is worth in dollars. Francs and yen have no rate. All amounts are
// multiples of whoseUnit, so that every percentage and every division among up to three people is exact.
var whoseWorth = map[string]int64{"USD": 1, "EUR": 2, "GBP": 3}

const whoseUnit = 600

// TestRandomHouseholdsShowWhoseEverythingIs makes households with accounts of one person, of everybody, in parts,
// without an owner, put away, left out of net worth, and empty, in currencies of which some have no rate. It keeps
// its own books and holds Accounts, Home, Household, Net worth, Reports, Transactions, Budgets, Studio and
// Notifications against them, for the household and for each member.
//
// CASHFLUX_WHOSE_SEED runs one seed. CASHFLUX_WHOSE_SEEDS says how many to run, and CASHFLUX_WHOSE_FIRST from which on.
func TestRandomHouseholdsShowWhoseEverythingIs(t *testing.T) {
	t.Parallel()
	number := func(name string, otherwise int) int {
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
			return n
		}
		return otherwise
	}
	first, count := number("CASHFLUX_WHOSE_FIRST", 1), number("CASHFLUX_WHOSE_SEEDS", 25)
	if one := number("CASHFLUX_WHOSE_SEED", 0); one > 0 {
		first, count = one, 1
	}
	seen := map[string]int{}
	for seed := first; seed < first+count; seed++ {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			t.Logf("CASHFLUX_WHOSE_SEED=%d", seed)
			h := newWhoseHome(t, seed, seen)
			for _, viewer := range append([]string{""}, h.people...) {
				h.balances(viewer)
				h.flows(viewer)
				h.limits(viewer)
				h.alerts(viewer)
			}
			h.together()
		})
	}
	if count < 25 {
		return
	}
	for _, what := range []string{"parts", "no owner", "shared by a member", "put away", "left out", "empty", "missing now", "missing in a chart only", "missing in a flow",
		"missing in a budget", "several people", "split", "nobody", "over", "low", "overdrawn"} {
		if seen[what] == 0 {
			t.Errorf("no household had this: %s", what)
		}
	}
}

// whoseLine is a part of a payment in the test's own books. who is empty for what is nobody's.
type whoseLine struct {
	paymentID, category, code string
	day                       time.Time
	minor                     int64 // below zero for what was spent
	who                       []string
}

type whoseHome struct {
	*c52Env
	seed     int
	rng      *rand.Rand
	seen     map[string]int
	today    time.Time
	people   []string
	accounts []domain.Account
	payments []domain.Transaction
	lines    []whoseLine
	budgets  []domain.Budget
}

func pickOf[T any](h *whoseHome, of ...T) T { return of[h.rng.IntN(len(of))] }

func (h *whoseHome) amount(most int) int64 { return whoseUnit * int64(1+h.rng.IntN(most)) }

func newWhoseHome(t *testing.T, seed int, seen map[string]int) *whoseHome {
	rng := rand.New(rand.NewPCG(uint64(seed), 8108))
	today := c52Day(2026, time.October, 5+rng.IntN(22))
	h := &whoseHome{c52Env: newC52Env(t, today.Add(15*time.Hour)), seed: seed, rng: rng, seen: seen, today: today}
	h.people = []string{"ana", "ben", "cleo"}[:2+rng.IntN(2)]
	for i := range 5 + rng.IntN(5) {
		h.accounts = append(h.accounts, h.account(i))
	}
	for i := range 45 {
		h.pay(i)
	}
	for i := range 4 {
		h.move(i)
	}
	h.budgets = []domain.Budget{{ID: "b-all", Name: "Everybody", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "food"}}
	for _, id := range h.people {
		h.budgets = append(h.budgets, domain.Budget{ID: "b-" + id, Name: "Of " + id, OwnerID: id, Scope: domain.ScopeIndividual, CategoryID: "fun"})
	}
	for i := range h.budgets {
		h.budgets[i].Period, h.budgets[i].Limit = domain.PeriodMonthly, money.New(h.amount(400), "USD")
	}

	if _, err := h.host.Kernel.Do(h.ctx, kernel.Command{Name: "test.home", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		known := settings.Settings{BaseCurrency: "USD"}
		if err := json.Unmarshal([]byte(`{"EUR": 2, "GBP": 3}`), &known.FXRates); err != nil {
			return err
		}
		if err := kernel.PutSettings(tx, known); err != nil {
			return err
		}
		for _, id := range h.people {
			if err := kernel.Put(tx, kernel.Members, domain.Member{ID: id, Name: "Name of " + id}); err != nil {
				return err
			}
		}
		for id, kind := range map[string]domain.CategoryKind{"food": domain.KindExpense, "fun": domain.KindExpense, "pay": domain.KindIncome} {
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: "Category " + id, Kind: kind}); err != nil {
				return err
			}
		}
		for _, a := range h.accounts {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		for _, p := range h.payments {
			if err := kernel.Put(tx, kernel.Transactions, p); err != nil {
				return err
			}
		}
		for _, b := range h.budgets {
			if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.host.Notifications.Check(h.ctx); err != nil {
		t.Fatal(err)
	}
	return h
}

// account makes an account of any kind, owner, currency and state.
func (h *whoseHome) account(i int) domain.Account {
	a := domain.Account{
		ID: fmt.Sprint("a", i), Name: fmt.Sprint("Account ", i), Class: domain.ClassAsset, Scope: domain.ScopeIndividual, OwnerID: pickOf(h, h.people...),
		Type:     pickOf(h, domain.TypeChecking, domain.TypeSavings, domain.TypeInvestment, domain.TypeCreditCard, domain.TypeLoan),
		Currency: pickOf(h, "USD", "USD", "EUR", "GBP", "CHF", "JPY"), BalanceAsOf: h.today,
	}
	if i == 0 { // payments need a place that is always there
		a.Type, a.Currency = domain.TypeChecking, "USD"
	}
	switch h.rng.IntN(6) {
	case 0:
		a.OwnerID, a.Scope = domain.GroupOwnerID, domain.ScopeShared
	case 1:
		a.OwnerID = ""
		h.seen["no owner"]++
	case 2:
		a.Scope = domain.ScopeShared
		h.seen["shared by a member"]++
	case 3:
		a.OwnerID, a.OwnershipShares = h.people[0], map[string]int{h.people[0]: 60, h.people[1]: 40}
		h.seen["parts"]++
	}
	opening := h.amount(300)
	if a.Type == domain.TypeCreditCard || a.Type == domain.TypeLoan {
		a.Class, a.LiabilitySign, opening = domain.ClassLiability, domain.LiabilityNegativeOwed, -opening
	}
	switch h.rng.IntN(8) {
	case 0:
		opening = 0
		h.seen["empty"]++
	case 1:
		opening = -opening
	}
	a.OpeningBalance = money.New(opening, a.Currency)
	if i > 0 {
		a.Archived, a.ExcludeFromNetWorth = h.rng.IntN(8) == 0, h.rng.IntN(6) == 0
	}
	if a.Archived {
		h.seen["put away"]++
	}
	if a.ExcludeFromNetWorth {
		h.seen["left out"]++
	}
	return a
}

// day is any day from June to a week from today.
func (h *whoseHome) day() time.Time {
	from := c52Day(2026, time.June, 10)
	if h.rng.IntN(2) == 0 {
		from = c52Day(2026, time.October, 1)
	}
	return from.AddDate(0, 0, h.rng.IntN(int(h.today.Sub(from).Hours()/24)+8))
}

// alone is the one person an account belongs to, or empty.
func alone(a domain.Account) string {
	if a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared || len(a.OwnershipShares) > 0 {
		return ""
	}
	return a.OwnerID
}

// pay buys something, gets a pay or gets money back, in one part or two, for nobody, one person or several.
func (h *whoseHome) pay(i int) {
	a := pickOf(h, h.accounts...)
	p := domain.Transaction{ID: fmt.Sprintf("p%02d", i), AccountID: a.ID, Payee: fmt.Sprint("Shop ", h.rng.IntN(5)), Date: h.day(), CategoryID: pickOf(h, "food", "fun"), Reviewed: true}
	parts, sign := []int64{h.amount(20)}, int64(-1)
	if h.rng.IntN(4) == 0 {
		p.CategoryID, sign = "pay", 1
	} else if h.rng.IntN(8) == 0 {
		sign, p.MoneyBack = 1, true
	}
	switch h.rng.IntN(4) {
	case 0:
		p.MemberID = pickOf(h, h.people...)
	case 1:
		p.MemberIDs = slices.Clone(h.people)
		h.seen["several people"]++
	}
	who := p.MemberIDs
	switch {
	case p.MemberID != "":
		who = []string{p.MemberID}
	case len(who) == 0 && alone(a) != "":
		who = []string{alone(a)}
	}
	p.ExcludeFromReports = h.rng.IntN(10) == 0
	split := p.CategoryID != "pay" && sign < 0 && h.rng.IntN(4) == 0
	if split {
		parts = append(parts, h.amount(20))
		h.seen["split"]++
	}
	var total int64
	for n, part := range parts {
		line := whoseLine{paymentID: p.ID, category: p.CategoryID, code: a.Currency, day: p.Date, minor: sign * part, who: who}
		if split {
			one := domain.CategorySplit{CategoryID: []string{"food", "fun"}[n], Amount: money.New(line.minor, a.Currency)}
			if h.rng.IntN(2) == 0 {
				one.MemberID = pickOf(h, h.people...)
				line.who = []string{one.MemberID}
			}
			line.category = one.CategoryID
			p.Splits = append(p.Splits, one)
		}
		if len(line.who) == 0 {
			h.seen["nobody"]++
		}
		total += line.minor
		if !p.ExcludeFromReports {
			h.lines = append(h.lines, line)
		}
	}
	p.Amount = money.New(total, a.Currency)
	h.payments = append(h.payments, p)
}

// move moves money between two accounts, or takes everything out of one, which leaves money in a currency that
// is there no more.
func (h *whoseHome) move(i int) {
	from, to := h.accounts[h.rng.IntN(len(h.accounts))], h.accounts[0]
	day, minor := h.day(), h.amount(100)
	if h.rng.IntN(2) == 0 {
		for _, a := range h.accounts {
			if whoseWorth[a.Currency] == 0 {
				from = a
			}
		}
		if day, minor = h.today, h.held(from, h.tomorrow()); minor <= 0 {
			return
		}
	}
	if from.ID == to.ID {
		return
	}
	received := minor
	if worth := whoseWorth[from.Currency]; worth > 0 {
		received *= worth
	}
	out, in := fmt.Sprintf("m%d-out", i), fmt.Sprintf("m%d-in", i)
	h.payments = append(h.payments,
		domain.Transaction{ID: out, AccountID: from.ID, Date: day, Desc: "Move", Amount: money.New(-minor, from.Currency), TransferAccountID: to.ID, TransferGroupID: out, Reviewed: true},
		domain.Transaction{ID: in, AccountID: to.ID, Date: day, Desc: "Move", Amount: money.New(received, to.Currency), TransferAccountID: from.ID, TransferGroupID: out, Reviewed: true})
}

// held is what is in an account before a day begins, in its own currency; a debt is below zero.
func (h *whoseHome) held(a domain.Account, before time.Time) int64 {
	minor := a.OpeningBalance.Amount
	for _, p := range h.payments {
		if p.AccountID == a.ID && p.Date.Before(before) {
			minor += p.Amount.Amount
		}
	}
	return minor
}

func (h *whoseHome) tomorrow() time.Time { return h.today.AddDate(0, 0, 1) }

// sees says whether an account is in the view of somebody: it is the household's, or theirs, or a part of it is.
func sees(a domain.Account, viewer string) bool {
	return viewer == "" || a.OwnerID == "" || a.OwnerID == domain.GroupOwnerID || a.Scope == domain.ScopeShared || a.OwnerID == viewer || a.OwnershipShares[viewer] > 0
}

// bookedSum is a sum in cents of a dollar with the currencies that are not in it.
type bookedSum struct {
	minor   int64
	missing map[string]bool
}

func (s *bookedSum) add(minor int64, code string, divided int64) {
	if minor == 0 {
		return
	}
	if whoseWorth[code] == 0 {
		if s.missing == nil {
			s.missing = map[string]bool{}
		}
		s.missing[code] = true
		return
	}
	s.minor += minor * whoseWorth[code] / divided
}

func (s bookedSum) codes() []string { return slices.Sorted(maps.Keys(s.missing)) }

// worth is what a viewer owns, owes and has before a day begins, by the test's own books.
func (h *whoseHome) worth(viewer string, before time.Time) (own, owe, net bookedSum) {
	for _, a := range h.accounts {
		if a.Archived || a.ExcludeFromNetWorth || !sees(a, viewer) {
			continue
		}
		minor := h.held(a, before)
		net.add(minor, a.Currency, 1)
		if minor < 0 {
			owe.add(-minor, a.Currency, 1)
		} else {
			own.add(minor, a.Currency, 1)
		}
	}
	return own, owe, net
}

// flow is what a viewer spent and got from a day to another, both included. With divided, what several people paid
// together is shared out, and otherwise each of them has all of it. A viewer of household "none" is nobody.
func (h *whoseHome) flow(viewer, category string, from, to time.Time, divided bool) (out, in bookedSum) {
	for _, l := range h.lines {
		if l.day.Before(from) || l.day.After(to) || category != "" && l.category != category {
			continue
		}
		switch {
		case viewer == "none" && len(l.who) > 0, viewer != "" && viewer != "none" && !slices.Contains(l.who, viewer):
			continue
		}
		parts := int64(1)
		if divided && len(l.who) > 0 {
			parts = int64(len(l.who))
		}
		if l.category == "pay" {
			in.add(l.minor, l.code, parts)
		} else {
			out.add(-l.minor, l.code, parts)
		}
	}
	return out, in
}

func (h *whoseHome) month() time.Time { return c52Day(2026, time.October, 1) }

func (h *whoseHome) must(what string, err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d: %s: %v", h.seed, what, err)
	}
}

func (h *whoseHome) same(viewer, what string, got kernel.Total, want bookedSum) {
	h.t.Helper()
	if got.Amount != money.New(want.minor, "USD") || !slices.Equal(got.Missing, want.codes()) {
		h.t.Errorf("seed %d, view of %q, %s: %v without %v, want %d without %v", h.seed, viewer, what, got.Amount, got.Missing, want.minor, want.codes())
	}
}

func (h *whoseHome) equal(viewer, what string, got, want any) {
	h.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		h.t.Errorf("seed %d, view of %q, %s: %v, want %v", h.seed, viewer, what, got, want)
	}
}

func (h *whoseHome) home(viewer string) dashboard.Page {
	page, err := h.host.Dashboard.Page(h.ctx, dashboard.View{MemberID: viewer, Tiles: map[string]widgetcfg.Config{
		dashboard.TileWorth: {"months": "6"}, dashboard.TileAccounts: {"count": "10"}, dashboard.TileMonth: {}, dashboard.TileCashFlow: {}, dashboard.TileBreakdown: {},
		dashboard.TileRecent: {"count": "10"}, dashboard.TileBudgets: {"count": "10"},
	}})
	h.must("Home", err)
	for tile, err := range page.Tiles.Failed {
		h.t.Errorf("seed %d, view of %q: tile %s: %v", h.seed, viewer, tile, err)
	}
	return page
}

func (h *whoseHome) made(viewer string, d studio.Draft) studio.Shown {
	h.t.Helper()
	d.ID, d.Title = "custom:made", "Made"
	shown, err := h.host.Studio.Preview(h.ctx, d, studio.View{MemberID: viewer})
	h.must("Studio", err)
	if shown.Trouble != nil {
		h.t.Fatalf("seed %d, view of %q: Studio cannot show %+v: %+v", h.seed, viewer, d, shown.Trouble)
	}
	return shown
}

func (h *whoseHome) figure(viewer, name string) kernel.Total {
	h.t.Helper()
	line := h.made(viewer, studio.Draft{Kind: studio.Figure, Lines: []studio.Line{{Formula: name}}}).Lines[0]
	return kernel.Total{Amount: line.Value.Money, Missing: line.Missing}
}

// balances holds what is owned and owed, the lists of accounts and the charts of net worth against the books.
func (h *whoseHome) balances(viewer string) {
	own, owe, net := h.worth(viewer, h.tomorrow())
	h.seen["missing now"] += len(net.missing)
	home := h.home(viewer)
	page, err := h.host.Accounts.Page(h.ctx, accounts.View{MemberID: viewer})
	h.must("Accounts", err)
	if page.Accounts > 0 || len(home.Tiles.Accounts.Rows) > 0 { // without an account the page has no amounts
		h.same(viewer, "Accounts, owned", page.Opening.Owned, own)
		h.same(viewer, "Accounts, owed", page.Opening.Owed, owe)
	}
	h.same(viewer, "Home, owned", home.Tiles.Worth.Own, own)
	h.same(viewer, "Home, owed", home.Tiles.Worth.Owe, owe)
	h.same(viewer, "Home, net worth", home.Tiles.Worth.Net, net)
	h.same(viewer, "Studio, net worth", h.figure(viewer, "net_worth"), net)
	h.same(viewer, "Studio, assets", h.figure(viewer, "assets"), own)
	h.same(viewer, "Studio, liabilities", h.figure(viewer, "liabilities"), owe)
	if viewer != "" {
		_, _, all := h.worth("", h.tomorrow())
		h.same(viewer, "Home, the household's net worth", *home.Tiles.Worth.Household, all)
	}
	var asked []string
	for _, c := range page.Concerns {
		if c.Kind == accounts.NoRate {
			asked = c.Missing
		}
	}
	if len(page.Concerns) < 3 || asked != nil { // it lists the three worst
		h.equal(viewer, "Accounts, the rates that are asked for", asked, net.codes())
	}
	h.same(viewer, "Home, cash to spend", home.Spendable.Cash, bookedSum{page.Opening.Cash.Amount.Amount, setOf(page.Opening.Cash.Missing)})

	want := map[string]string{}
	for _, a := range h.accounts {
		if !a.Archived && sees(a, viewer) {
			want[a.ID] = money.New(h.held(a, h.tomorrow()), a.Currency).String()
		}
	}
	onHome, inAccounts, inStudio := map[string]string{}, map[string]string{}, map[string]string{}
	for _, row := range home.Tiles.Accounts.Rows {
		onHome[row.ID] = row.Balance.String()
	}
	for _, side := range page.Sides {
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				inAccounts[row.AccountID] = row.Amount.String()
				if row.Amount.IsNegative() || side.Kind != accounts.YouOwe {
					continue
				}
				inAccounts[row.AccountID] = row.Amount.Neg().String()
			}
		}
	}
	for _, row := range h.made(viewer, studio.Draft{Kind: studio.Records, List: studio.List{Of: studio.Accounts, Rows: 10}}).Rows {
		inStudio[row.ID] = row.Amount.String()
	}
	h.equal(viewer, "Home, accounts", onHome, want)
	h.equal(viewer, "Accounts, rows", inAccounts, want)
	h.equal(viewer, "Studio, accounts", inStudio, want)

	left, gone := map[string]bool{}, map[string]bool{}
	for _, point := range home.Tiles.Worth.Points {
		before := point.Day
		if point.Now {
			before = h.tomorrow()
		}
		_, _, then := h.worth(viewer, before)
		h.equal(viewer, "Home, net worth of "+point.Day.Format(time.DateOnly), point.Amount.Amount, then.minor)
		for _, a := range h.accounts {
			if !a.Archived && !a.ExcludeFromNetWorth && sees(a, viewer) && whoseWorth[a.Currency] == 0 && h.held(a, before) != 0 {
				left[a.Name] = true
				if !net.missing[a.Currency] {
					gone[a.Currency] = true
				}
			}
		}
	}
	h.seen["missing in a chart only"] += len(gone)
	h.equal(viewer, "Home, accounts without a rate", slices.Sorted(slices.Values(home.Tiles.Worth.NoRate)), slices.Sorted(maps.Keys(left)))

	chart := h.made(viewer, studio.Draft{Kind: studio.Chart, Chart: studio.ChartOf{Over: studio.NetWorth, Months: 6}})
	missing := bookedSum{}
	for i := range 6 {
		end := earlier(c52Day(2026, time.June+time.Month(i), 0), h.today)
		_, _, then := h.worth(viewer, end.AddDate(0, 0, 1))
		for code := range then.missing {
			missing.add(1, code, 1)
		}
	}
	for _, point := range chart.Points {
		if point.Value == nil {
			continue
		}
		_, _, then := h.worth(viewer, point.Day.AddDate(0, 0, 1))
		h.equal(viewer, "Studio, net worth of "+point.Day.Format(time.DateOnly), point.Value.Money.Amount, then.minor)
	}
	if len(chart.Points) > 0 {
		h.equal(viewer, "Studio, what the chart misses", chart.Missing, missing.codes())
	}
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func setOf(codes []string) map[string]bool {
	out := map[string]bool{}
	for _, code := range codes {
		out[code] = true
	}
	return out
}

// flows holds what was spent and came in this month, and the lists of payments, against the books.
func (h *whoseHome) flows(viewer string) {
	out, in := h.flow(viewer, "", h.month(), h.today, false)
	h.seen["missing in a flow"] += len(out.missing) + len(in.missing)
	only := []string{viewer}
	if viewer == "" {
		only = nil
	}
	home := h.home(viewer)
	h.same(viewer, "Home, spent this month", home.Tiles.Month.Spending, out)
	h.same(viewer, "Home, came in this month", home.Tiles.Month.Income, in)
	months := home.Tiles.CashFlow.Months
	for _, month := range months {
		o, i := h.flow(viewer, "", month.Start, earlier(month.End.AddDate(0, 0, -1), h.today), false)
		h.same(viewer, "Home, spent in the month from "+month.Start.Format(time.DateOnly), month.Spending, o)
		h.same(viewer, "Home, came in in the month from "+month.Start.Format(time.DateOnly), month.Income, i)
	}
	h.same(viewer, "Home, the breakdown", home.Tiles.Breakdown.Total, out)

	report, err := h.host.Reports.Page(h.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: h.month()}, MemberIDs: only})
	h.must("Reports", err)
	h.same(viewer, "Reports, spent", report.Out, out)
	h.same(viewer, "Reports, came in", report.In, in)

	page, err := h.host.Transactions.Page(h.ctx, transactions.View{MemberIDs: only})
	h.must("Transactions", err)
	h.equal(viewer, "Transactions, spent", page.Answer.Spent.Amount.Amount-page.Answer.Back.Amount.Amount, out.minor)
	h.equal(viewer, "Transactions, came in", page.Answer.In.Amount.Amount, in.minor)

	h.same(viewer, "Studio, spent", h.figure(viewer, "expense"), out)
	h.same(viewer, "Studio, came in", h.figure(viewer, "income"), in)
	for over, category := range map[studio.ChartKind]string{studio.Spending: "food", studio.Income: "pay"} {
		chart := h.made(viewer, studio.Draft{Kind: studio.Chart, Chart: studio.ChartOf{Over: over, CategoryID: category, Months: 6}})
		for _, point := range chart.Points {
			if point.Value == nil {
				continue
			}
			o, i := h.flow(viewer, category, c52Day(point.Day.Year(), point.Day.Month(), 1), point.Day, false)
			h.equal(viewer, fmt.Sprintf("Studio, %s of %s", over, point.Day.Format(time.DateOnly)), point.Value.Money.Amount, o.minor+i.minor)
		}
	}

	all, err := h.host.Transactions.Page(h.ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, MemberIDs: only, Limit: 500})
	h.must("Transactions of all days", err)
	theirs := map[string]bool{}
	var past []string
	for _, p := range h.payments {
		if viewer == "" || h.paid(p, viewer) {
			theirs[p.ID] = true
			if !p.Date.After(h.today) {
				past = append(past, p.ID)
			}
		}
	}
	for _, id := range all.IDs {
		if !theirs[id] {
			h.t.Errorf("seed %d, view of %q: Transactions lists %s, which is not theirs", h.seed, viewer, id)
		}
	}
	// A transfer is listed once, by either side.
	for id := range theirs {
		if id[0] == 'p' && !slices.Contains(all.IDs, id) {
			h.t.Errorf("seed %d, view of %q: Transactions does not list %s", h.seed, viewer, id)
		}
	}
	recent := home.Tiles.Recent
	h.equal(viewer, "Home, how many recent payments", len(recent), min(10, len(past)))
	for i, row := range recent {
		if !theirs[row.ID] || row.Day.After(h.today) || i > 0 && row.Day.After(recent[i-1].Day) {
			h.t.Errorf("seed %d, view of %q: Home has %s of %v among the recent payments", h.seed, viewer, row.ID, row.Day)
		}
	}
	if len(recent) > 0 {
		for _, p := range h.payments {
			if slices.Contains(past, p.ID) && p.Date.After(recent[len(recent)-1].Day) && !slices.ContainsFunc(recent, func(r dashboard.RecentRow) bool { return r.ID == p.ID }) {
				h.t.Errorf("seed %d, view of %q: Home passes over %s of %v", h.seed, viewer, p.ID, p.Date)
			}
		}
	}
}

// paid says whether any part of a payment is somebody's, by the test's own reading of the rule.
func (h *whoseHome) paid(p domain.Transaction, who string) bool {
	whole := p.MemberIDs
	if p.MemberID != "" {
		whole = []string{p.MemberID}
	}
	if len(whole) == 0 {
		at := slices.IndexFunc(h.accounts, func(a domain.Account) bool { return a.ID == p.AccountID })
		whole = []string{alone(h.accounts[at])}
	}
	if len(p.Splits) == 0 {
		return slices.Contains(whole, who)
	}
	return slices.ContainsFunc(p.Splits, func(s domain.CategorySplit) bool {
		return s.MemberID == who || s.MemberID == "" && slices.Contains(whole, who)
	})
}

// budgeted is what counts for a budget this month: what everybody spent for a shared one, else what its owner did.
func (h *whoseHome) budgeted(b domain.Budget) bookedSum {
	who := b.OwnerID
	if who == domain.GroupOwnerID {
		who = ""
	}
	out, _ := h.flow(who, b.CategoryID, h.month(), h.today, false)
	return out
}

// limits holds the budgets on Budgets, Home and in Studio against the books.
func (h *whoseHome) limits(viewer string) {
	page, err := h.host.Budgets.Page(h.ctx, budgets.View{MemberID: viewer})
	h.must("Budgets", err)
	home := h.home(viewer).Tiles.Budgets
	made := h.made(viewer, studio.Draft{Kind: studio.Records, List: studio.List{Of: studio.Budgets, Rows: 10}})
	want, onPage, onHome, inStudio := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	var unknown []string
	var rates bookedSum
	for _, b := range h.budgets {
		if viewer != "" && b.OwnerID != domain.GroupOwnerID && b.OwnerID != viewer {
			continue
		}
		sum := h.budgeted(b)
		if len(sum.missing) > 0 {
			h.seen["missing in a budget"]++
			unknown = append(unknown, b.Name)
			for code := range sum.missing {
				rates.add(1, code, 1)
			}
			continue
		}
		want[b.ID] = fmt.Sprint(sum.minor, " of ", b.Limit.Amount)
	}
	var gone []string
	for _, line := range page.Budgets {
		if line.State == budgets.Unavailable {
			gone = append(gone, line.Name)
			at := slices.IndexFunc(h.budgets, func(b domain.Budget) bool { return b.ID == line.ID })
			h.equal(viewer, "Budgets, what "+line.Name+" misses", line.Missing, h.budgeted(h.budgets[at]).codes())
			continue
		}
		onPage[line.ID] = fmt.Sprint(line.Spent.Amount, " of ", line.Limit.Amount)
	}
	for _, row := range home.Rows {
		onHome[row.ID] = fmt.Sprint(row.Spent.Amount, " of ", row.Limit.Amount)
	}
	for _, row := range made.Rows {
		inStudio[row.ID] = fmt.Sprint(row.Amount.Amount, " of ", row.Of.Amount)
	}
	h.equal(viewer, "Budgets", onPage, want)
	h.equal(viewer, "Budgets, without figures", slices.Sorted(slices.Values(gone)), slices.Sorted(slices.Values(unknown)))
	h.equal(viewer, "Home, budgets", onHome, want)
	h.equal(viewer, "Home, budgets without figures", slices.Sorted(slices.Values(home.Unavailable)), slices.Sorted(slices.Values(unknown)))
	h.equal(viewer, "Studio, budgets", inStudio, want)
	h.equal(viewer, "Home, the rates that budgets miss", home.Missing, rates.codes())
	h.equal(viewer, "Studio, the rates that budgets miss", made.Missing, rates.codes())
}

// alerts holds the alerts about budgets and balances, and the rates that are asked for, against the books.
func (h *whoseHome) alerts(viewer string) {
	board, err := h.host.Notifications.Alerts(h.ctx, notifications.View{MemberID: viewer})
	h.must("Notifications", err)
	got, want := map[string]bool{}, map[string]bool{}
	short := map[string]bool{} // which ones these are is asked in TestEveryPageNamesTheSameAccounts
	for _, group := range board.Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				if a.Kind == notifications.RunsShort {
					short[a.About.ID] = true
				}
				if a.Kind == notifications.BudgetOver || a.Kind == notifications.BalanceLow || a.Kind == notifications.Overdrawn {
					got[string(a.Kind)+" "+a.About.ID] = true
				}
			}
		}
	}
	for _, b := range h.budgets {
		if sum := h.budgeted(b); (viewer == "" || b.OwnerID == domain.GroupOwnerID || b.OwnerID == viewer) && len(sum.missing) == 0 && sum.minor > b.Limit.Amount {
			want[string(notifications.BudgetOver)+" "+b.ID] = true
			h.seen["over"]++
		}
	}
	for _, a := range h.accounts {
		if a.Archived || a.Class == domain.ClassLiability || viewer != "" && alone(a) != "" && alone(a) != viewer {
			continue
		}
		switch held := h.held(a, h.tomorrow()); {
		case held < 0:
			want[string(notifications.Overdrawn)+" "+a.ID] = true
			h.seen["overdrawn"]++
		case a.Type == domain.TypeInvestment || a.ExcludeFromNetWorth: // only cash that counts can run low
		case short[a.ID]: // that says more than that it is low, and one alert is enough
			h.seen["short"]++
		case held == 0, whoseWorth[a.Currency] > 0 && held*whoseWorth[a.Currency] < 100_00:
			want[string(notifications.BalanceLow)+" "+a.ID] = true
			h.seen["low"]++
		}
	}
	h.equal(viewer, "Notifications", got, want)

	asked := bookedSum{}
	for _, a := range h.accounts {
		if !a.Archived && !(a.ExcludeFromNetWorth && a.Class == domain.ClassLiability) && h.held(a, h.tomorrow()) != 0 {
			asked.add(1, a.Currency, 1)
		}
	}
	for _, p := range h.payments {
		if p.ID[0] == 'p' && !p.ExcludeFromReports && !p.Date.Before(h.today.AddDate(0, 0, -30)) && !p.Date.After(h.today) {
			asked.add(1, p.Amount.Currency, 1)
		}
	}
	h.equal(viewer, "Notifications, the rates", board.Missing, asked.codes())
}

// together holds what only the whole household has against the books: Net worth, and Household with the part of
// each person, which divides accounts by their percentages and payments among those who paid.
func (h *whoseHome) together() {
	own, owe, net := h.worth("", h.tomorrow())
	page, err := h.host.NetWorth.Page(h.ctx, networth.View{Months: 6})
	h.must("Net worth", err)
	h.same("", "Net worth, owned", page.Own.Total, own)
	h.same("", "Net worth, owed", page.Owe.Total, owe)
	h.same("", "Net worth", page.Net, net)
	missing := bookedSum{missing: maps.Clone(net.missing)}
	for i, point := range page.Points {
		before := point.Day
		if i == len(page.Points)-1 {
			before = h.tomorrow()
		}
		_, _, then := h.worth("", before)
		h.equal("", "Net worth of "+point.Day.Format(time.DateOnly), point.Net.Amount, then.minor)
		for code := range then.missing {
			missing.add(1, code, 1)
		}
	}
	h.equal("", "Net worth, what the chart misses", page.Missing, missing.codes())

	home, err := h.host.Household.Page(h.ctx, household.View{})
	h.must("Household", err)
	h.same("", "Household, net worth", home.Worth, net)
	report, err := h.host.Reports.Page(h.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: h.month()}, By: reports.ByMember})
	h.must("Reports by member", err)
	went := map[string]int64{}
	for _, line := range report.Went.Lines {
		if line.Kind != reports.NoRate {
			went[line.ID] = line.Amount.Amount
		}
	}
	for _, person := range home.People {
		h.same(person.ID, "Household, their part", person.Worth, h.part(person.ID))
		out, in := h.flow(person.ID, "", h.month(), h.today, true)
		h.months(person.ID, person.Month, out, in)
		h.equal(person.ID, "Reports, their line", went["member:"+person.ID], out.minor)
	}
	h.same("", "Household, what is shared", home.Shared, h.part(""))
	out, in := h.flow("none", "", h.month(), h.today, true)
	if home.Unassigned == nil {
		h.months("none", household.Flow{}, out, in)
	} else {
		h.months("none", home.Unassigned.Flow, out, in)
	}
	nobody, err := h.host.Reports.Page(h.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: h.month()}, MemberIDs: []string{reports.None}})
	h.must("Reports of nobody", err)
	h.same("none", "Reports, spent", nobody.Out, out)
	h.same("none", "Reports, came in", nobody.In, in)
	list, err := h.host.Transactions.Page(h.ctx, transactions.View{MemberIDs: []string{transactions.None}})
	h.must("Transactions of nobody", err)
	h.equal("none", "Transactions, spent", list.Answer.Spent.Amount.Amount-list.Answer.Back.Amount.Amount, out.minor)
	h.equal("none", "Transactions, came in", list.Answer.In.Amount.Amount, in.minor)
}

func (h *whoseHome) months(who string, got household.Flow, out, in bookedSum) {
	h.t.Helper()
	zero := &kernel.Total{Amount: money.Zero("USD")}
	h.same(who, "Household, spent", *cmp.Or(got.Spent, zero), out)
	h.same(who, "Household, came in", *cmp.Or(got.Income, zero), in)
}

// part is what somebody has of the household's net worth, or what is nobody's in particular.
func (h *whoseHome) part(who string) bookedSum {
	var sum bookedSum
	for _, a := range h.accounts {
		if a.Archived || a.ExcludeFromNetWorth {
			continue
		}
		held, percent := h.held(a, h.tomorrow()), int64(0)
		owner := a.OwnerID
		if owner == domain.GroupOwnerID {
			owner = ""
		}
		switch {
		case len(a.OwnershipShares) > 0:
			percent = int64(a.OwnershipShares[who])
		case owner == who:
			percent = 100
		}
		if percent > 0 {
			sum.add(held*percent, a.Currency, 100)
		}
	}
	return sum
}
