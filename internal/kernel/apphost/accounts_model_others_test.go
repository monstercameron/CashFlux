// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/search"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// home holds the tiles of Home and what can be spent against the books.
func (h *amHome) home(b *amBooks, viewer string) {
	h.Helper()
	page, err := h.host.Dashboard.Page(h.ctx, dashboard.View{MemberID: viewer, Tiles: map[string]widgetcfg.Config{
		dashboard.TileWorth: {"months": "6"}, dashboard.TileAccounts: {"count": "10"}}})
	h.must(err)
	h.is("tiles that failed", len(page.Tiles.Failed), 0)
	sums, list, where := b.amounts(viewer), b.inUse(viewer), fmt.Sprintf("Home of %q, ", viewer)
	worth := page.Tiles.Worth
	h.is(where+"net worth", amTotal(worth.Net), sums.net.String())
	h.is(where+"owned", amTotal(worth.Own), sums.own.String())
	h.is(where+"owed", amTotal(worth.Owe), sums.owe.String())
	h.is(where+"cash", amTotal(page.Spendable.Cash), sums.cash.String())
	h.is(where+"overdrawn", amTotal(page.Spendable.Overdrawn), sums.overdrawn.String())
	if page.Spendable.State != dashboard.Unknown { // else it says nothing about cards
		h.is(where+"cards", amTotal(page.Spendable.CardsOwed), sums.cards.String())
	}
	var want, got []string
	for _, a := range list[:min(len(list), 10)] {
		want = append(want, a.ID+" "+amIn(b.now(a), a.Currency))
	}
	for _, row := range page.Tiles.Accounts.Rows {
		got = append(got, row.ID+" "+row.Balance.String())
	}
	h.is(where+"accounts", strings.Join(got, ", "), strings.Join(want, ", "))
	h.is(where+"how many accounts", page.Tiles.Accounts.Total, len(list))
}

// netWorth holds the balance sheet against the books: its totals, its parts by kind and the percent of each account.
func (h *amHome) netWorth(b *amBooks, viewer string) {
	h.Helper()
	page, err := h.host.NetWorth.Page(h.ctx, networth.View{MemberID: viewer, Months: 1, Adjustment: "Corrected"})
	h.must(err)
	sums, where := b.amounts(viewer), fmt.Sprintf("Net worth of %q, ", viewer)
	h.is(where+"net", amTotal(page.Net), sums.net.String())
	h.is(where+"owned", amTotal(page.Own.Total), sums.own.String())
	h.is(where+"owed", amTotal(page.Owe.Total), sums.owe.String())
	h.is(where+"cash", page.Reserve.Cash.Amount, sums.cash.minor)
	own, owe := b.sides(viewer)
	for _, side := range []struct {
		name   string
		shown  networth.Side
		shares []amShare
	}{{"owned", page.Own, own}, {"owed", page.Owe, owe}} {
		var shown []networth.Account
		var sums, percents []int64
		for _, part := range side.shown.Parts {
			sum, last := int64(0), -1
			for _, a := range part.Accounts {
				sum += a.Worth.Amount
				at := slices.IndexFunc(side.shares, func(s amShare) bool { return s.id == a.ID })
				h.is(where+side.name+", the order of "+a.Name, at > last, true)
				h.is(where+side.name+", the kind of "+a.Name, string(a.Kind), b.kind(b.byID(a.ID)))
				last = at
			}
			h.is(where+side.name+", "+string(part.Kind), part.Amount.Amount, sum)
			sums, percents, shown = append(sums, sum), append(percents, part.Percent), append(shown, part.Accounts...)
		}
		if len(sums) > 0 { // the kinds have percentages of their own, which are 100 together too
			h.is(where+side.name+", the percentages", fmt.Sprint(percents), fmt.Sprint(amDivide(100, sums)))
		}
		for _, s := range side.shares {
			at := slices.IndexFunc(shown, func(a networth.Account) bool { return a.ID == s.id })
			if s.code != b.base || s.minor == 0 { // it adds nothing, and is not on that page
				h.is(where+side.name+", what adds nothing", at, -1)
				continue
			}
			if at < 0 {
				h.Errorf("seed %d, %s%s: %s is missing", h.seed, where, side.name, s.id)
				continue
			}
			h.is(where+side.name+", the part of "+shown[at].Name, fmt.Sprint(shown[at].Worth.Amount, shown[at].Percent), fmt.Sprint(s.minor, s.percent))
		}
	}
}

// household holds what belongs to whom against the books. What an account adds is divided to the last coin.
func (h *amHome) household(b *amBooks) {
	h.Helper()
	page, err := h.host.Household.Page(h.ctx, household.View{})
	h.must(err)
	sums := map[string]*amSum{"": {}}
	for _, id := range b.people {
		sums[id] = &amSum{}
	}
	for _, a := range b.inUse("") {
		if a.ExcludeFromNetWorth {
			continue
		}
		who, weights := []string{a.OwnerID}, []int64{100}
		if a.OwnerID == domain.GroupOwnerID {
			who = []string{""}
		}
		if len(a.OwnershipShares) > 0 {
			who, weights = nil, nil
			for _, id := range b.people { // in the order of their ids
				if percent := a.OwnershipShares[id]; percent > 0 {
					who, weights = append(who, id), append(weights, int64(percent))
				}
			}
		}
		worth, ok := b.in(b.now(a), a.Currency, b.base)
		if !ok && b.now(a) != 0 {
			for _, id := range who {
				b.add(sums[id], b.now(a), a.Currency)
			}
			continue
		}
		for i, part := range amDivide(worth, weights) {
			sums[who[i]].minor += part
		}
	}
	h.is("Household, everything", amTotal(page.Worth), b.amounts("").net.String())
	h.is("Household, shared", amTotal(page.Shared), sums[""].String())
	for _, person := range page.People {
		h.is("Household, "+person.Name, amTotal(person.Worth), sums[person.ID].String())
	}
}

// places holds what goals have in accounts, and what is free there, against the books.
func (h *amHome) places(b *amBooks) {
	h.Helper()
	page, err := h.host.Goals.Page(h.ctx, goals.View{Finished: true})
	h.must(err)
	found, billed := 0, slices.ContainsFunc(b.inUse(""), func(a domain.Account) bool { return a.MinPayment.Amount > 0 })
	for _, place := range page.Places {
		if place.AccountID == "" {
			continue
		}
		found++
		a := b.byID(place.AccountID)
		aside, known := b.set(a)
		if !known || a.Archived { // nobody can say what is free, and nothing is in an account that was put away
			continue
		}
		free, over := int64(0), int64(0)
		if place.Free != nil {
			free = place.Free.Amount
		}
		if place.Over != nil {
			over = place.Over.Amount
		}
		h.is("Goals, over in "+a.Name, over, max(0, aside-max(0, b.now(a))))
		leaves := int64(0) // what is entered for a later day of the month is there and still not free
		for _, t := range b.entries[a.ID] {
			if t.Date.After(b.today) && t.Date.Before(mcDay(b.today.Year(), b.today.Month()+1, 1)) {
				leaves += max(0, -t.Amount.Amount)
			}
		}
		if leaves > 0 {
			h.seen["free, less a payment that waits"]++
		}
		if most := max(0, b.now(a)-aside-leaves); billed { // what is still due this month is not free either
			h.is("Goals, free in "+a.Name+" is within what it holds", free >= 0 && free <= most, true)
		} else {
			h.is("Goals, free in "+a.Name, free, most)
		}
	}
	want := 0
	for _, a := range b.accounts {
		if slices.ContainsFunc(b.goals, func(g domain.Goal) bool {
			return slices.ContainsFunc(g.Allocations, func(p domain.GoalAllocation) bool { return p.AccountID == a.ID && p.Amount.Amount != 0 })
		}) {
			want++
		}
	}
	h.is("Goals, how many accounts", found, want)
}

// ledger holds the list of one account against the books, with the balance after each entry.
// Balance corrections are hidden from the default ledger view unless Flow == Correction.
func (h *amHome) ledger(b *amBooks, a domain.Account) {
	h.Helper()
	page, err := h.host.Transactions.Page(h.ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, AccountIDs: []string{a.ID}, Limit: 500})
	h.must(err)
	visible, corrections, corrDays := 0, 0, map[time.Time]bool{}
	for _, t := range b.entries[a.ID] {
		if t.OnlyCorrects() {
			corrections++
			corrDays[mcDay(t.Date.Year(), t.Date.Month(), t.Date.Day())] = true
		} else {
			visible++
		}
	}
	held, where := b.now(a), "Transactions of "+a.Name+", "
	if page.Answer.Balance != nil {
		debt, says := amOwing[a.Type] != "", page.Answer
		h.is(where+"holds, owed, overdrawn", fmt.Sprint(says.Balance.Amount, says.Owed, says.Overdrawn),
			fmt.Sprint(max(held, -held), debt && held <= 0, !debt && held < 0))
	} else if visible > 0 {
		h.Errorf("seed %d, %sno balance", h.seed, where)
	}
	count, last := 0, map[time.Time]bool{}
	for _, group := range page.Groups {
		for _, row := range group.Rows {
			count++
			day := mcDay(row.Day.Year(), row.Day.Month(), row.Day.Day())
			if row.Balance != nil && !last[day] && !corrDays[day] { // first visible row of a day without hidden corrections matches end-of-day balance
				h.is(where+"after "+day.Format(time.DateOnly), max(row.Balance.Amount, -row.Balance.Amount), max(b.held(a, day), -b.held(a, day)))
			}
			last[day] = true
		}
	}
	h.is(where+"how many", count, visible)
	if corrections > 0 {
		corrPage, err := h.host.Transactions.Page(h.ctx, transactions.View{
			Time: transactions.Time{Kind: transactions.AllDays}, AccountIDs: []string{a.ID}, Flow: transactions.Correction, Limit: 500,
		})
		h.must(err)
		corrCount := 0
		for _, group := range corrPage.Groups {
			corrCount += len(group.Rows)
		}
		h.is(where+"corrections", corrCount, corrections)
	}
}

// amSaid is a balance as that page says it: what is owed on a debt has no sign, and an overdrawn account is below zero.
func amSaid(a domain.Account, held int64) int64 {
	if amOwing[a.Type] != "" {
		return max(held, -held)
	}
	return held
}

// debts holds the pages about cards, loans and debts against the books.
func (h *amHome) debts(b *amBooks, viewer string) {
	h.Helper()
	cards, err := h.host.Credit.Page(h.ctx, credit.View{MemberID: viewer})
	h.must(err)
	loan, err := h.host.Loans.Page(h.ctx, loans.View{MemberID: viewer})
	h.must(err)
	plan, err := h.host.Debt.Page(h.ctx, debt.View{})
	h.must(err)
	owed, listed := map[string]int64{}, 0
	for _, c := range cards.Cards {
		owed[c.AccountID] = c.Owed.Amount - c.Favor.Amount
	}
	for _, row := range slices.Concat(loan.Loans, loan.PaidOff) {
		owed[row.AccountID] = row.Owed.Amount - row.Favor.Amount
	}
	var onCards, onLoans amSum
	for _, a := range b.inUse(viewer) {
		kind := b.kind(a)
		if kind != "cards" && kind != "loans" {
			continue
		}
		listed++
		minor, found := owed[a.ID]
		h.is("Credit and Loans, "+a.Name, fmt.Sprint(minor, found), fmt.Sprint(-b.now(a), true))
		if kind == "cards" {
			b.add(&onCards, max(0, -b.now(a)), a.Currency)
		} else if !a.ExcludeFromNetWorth {
			b.add(&onLoans, max(0, -b.now(a)), a.Currency)
		}
	}
	h.is("Credit and Loans, how many", len(owed), listed)
	if len(cards.Cards) > 0 {
		h.is("Credit, owed", amTotal(cards.Answer.Owed), onCards.String())
	}
	if len(loan.Loans) > 0 {
		h.is("Loans, owed", amTotal(loan.Owed), onLoans.String())
	}
	all := b.amounts("").owe // overdrawn accounts are on that page too
	for _, row := range slices.Concat(plan.Planned.Rows, plan.Outside.Rows) {
		h.is("Debt, "+row.Name, row.Owed.Amount, max(0, -b.now(b.byID(row.AccountID))))
	}
	if plan.Answer.Case == debt.NonePlanned {
		h.is("Debt, owed", amTotal(plan.Answer.Owed), all.String())
	}
	h.is("Debt, what the lists come to", plan.Planned.Total.Amount.Amount+plan.Outside.Total.Amount.Amount, all.minor)
}

// ahead holds what the pages about the days to come begin with, and the judgement on health, against the books.
func (h *amHome) ahead(b *amBooks) {
	h.Helper()
	sums := b.amounts("")
	cash, err := h.host.Planning.Cash(h.ctx, 60)
	h.must(err)
	net := amSum{minor: sums.cash.minor - sums.overdrawn.minor, missing: map[string]bool{}}
	for _, missing := range []map[string]bool{sums.cash.missing, sums.overdrawn.missing} {
		for code := range missing {
			net.missing[code] = true
		}
	}
	if cash.State == planning.CashNoAccount { // it has no amount then, and still names what it lacks
		cash.Start.Missing = cash.Missing
	}
	h.is("Planning, cash", amTotal(cash.Start), net.String())
	bills, err := h.host.Recurring.Page(h.ctx, recurring.View{SkipReview: true, SkipGroups: true})
	h.must(err)
	h.is("Bills, cash", amTotal(bills.Forecast.Start), sums.cash.String())
	h.is("Bills, overdrawn", amTotal(bills.Forecast.Overdrawn), sums.overdrawn.String())
	health, err := h.host.Health.Page(h.ctx)
	h.must(err)
	if health.Worth != nil {
		h.seen["health, worth"]++
		h.is("Health, net worth", health.Worth.Now.Amount, sums.net.minor)
	}
	if health.Reserve != nil {
		h.seen["health, reserve"]++
		h.is("Health, cash", health.Reserve.Cash.Amount, sums.cash.minor)
	}
}

// lists holds investments, the own tiles of Studio and what Search finds against the books.
func (h *amHome) lists(b *amBooks, viewer string) {
	h.Helper()
	var total amSum
	invested := map[string]int64{}
	for _, a := range b.accounts {
		if b.kind(a) == "invested" && !a.Archived {
			invested[a.ID] = b.now(a)
			if !a.ExcludeFromNetWorth {
				b.add(&total, b.now(a), a.Currency)
			}
		}
	}
	page, err := h.host.Investments.Page(h.ctx, investments.View{Months: 12})
	h.must(err)
	got := map[string]int64{}
	for _, a := range page.Accounts {
		got[a.ID] = a.Balance.Amount
	}
	h.is("Investments, accounts", fmt.Sprint(got), fmt.Sprint(invested))
	h.is("Investments, total", page.Total.Amount.Amount, total.minor)
	sums := b.amounts(viewer)
	for name, want := range map[string]amSum{"net_worth": sums.net, "assets": sums.own, "liabilities": sums.owe} {
		shown, err := h.host.Studio.Preview(h.ctx, studio.Draft{ID: "custom:x", Title: "X", Kind: studio.Figure, Lines: []studio.Line{{Formula: name}}}, studio.View{MemberID: viewer})
		h.must(err)
		if len(shown.Lines) == 1 {
			h.is("Studio, "+name, shown.Lines[0].Value.Money.Amount, want.minor)
		}
	}
	names, err := h.host.Search.Names(h.ctx)
	h.must(err)
	var found, want []string
	for _, n := range names {
		if n.Kind == search.Account {
			found = append(found, fmt.Sprint(n.ID, n.Name, n.Closed))
		}
	}
	for _, a := range b.accounts {
		want = append(want, fmt.Sprint(a.ID, a.Name, a.Archived))
	}
	slices.SortFunc(found, cmp.Compare[string])
	slices.SortFunc(want, cmp.Compare[string])
	h.is("Search, accounts", strings.Join(found, ", "), strings.Join(want, ", "))
}
