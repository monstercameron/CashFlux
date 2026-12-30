// SPDX-License-Identifier: MIT

package apphost

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// noted is a command that ran, with the records and the notebook as they were before it.
type noted struct {
	receipt kernel.Receipt
	change  string // the change that it took back
	records string
	paper   notebook
}

// realID is the id that the app gives the entry.
func (e paperEntry) realID() string {
	if id, side, ok := strings.Cut(e.ID, "/"); ok {
		return transfer.RowID(id, side)
	}
	return e.ID
}

// records is the whole household without the history of changes.
func (h *notedHousehold) records() string {
	h.t.Helper()
	var all map[string]json.RawMessage
	h.ok(json.Unmarshal(h.file(), &all))
	delete(all, "auditEntries")
	var values map[string]json.RawMessage
	if raw, ok := all["appState"]; ok {
		h.ok(json.Unmarshal(raw, &values))
		delete(values, "cashflux:setup:currencyConfirmed") // what somebody has seen of the setup is not in the history
		delete(all, "appState")
		for key, value := range values {
			if !strings.HasPrefix(key, "cashflux:reconcile:draft:") { // neither are the forms of statements, see statements
				all["appState "+key] = value
			}
		}
	}
	out, err := json.Marshal(all)
	h.ok(err)
	return string(out) + h.statements()
}

// statements are the matches with a bank that are not finished, as Accounts offers to go on with them.
func (h *notedHousehold) statements() string {
	h.t.Helper()
	var out strings.Builder
	if !h.forms {
		return ""
	}
	for _, a := range h.paper.Accounts {
		if a.Kind != "cash" && a.Kind != "cards" {
			continue
		}
		now, err := h.h.Accounts.Reconciliation(h.ctx, a.ID, nil)
		if errors.Is(err, kernel.ErrNotFound) {
			continue // being taken back just now
		}
		h.ok(err)
		if now.Resumed {
			fmt.Fprintln(&out, a.ID, now.Statement.Day.Format(time.DateOnly), now.Statement.Balance)
		}
	}
	return out.String()
}

// backAndForth takes back everything since the last day began, looks at each state, and brings it all back.
func (h *notedHousehold) backAndForth() {
	last, lastPaper := h.records(), h.paper.clone()
	var undone []noted
	for len(h.receipts) > 0 {
		s := h.receipts[len(h.receipts)-1]
		h.receipts = h.receipts[:len(h.receipts)-1]
		h.now = h.now.Add(time.Minute)
		now := noted{change: s.receipt.EntryID, records: h.records(), paper: h.paper.clone()}
		h.steps = append(h.steps, "undo "+s.receipt.Command)
		var err error
		if now.receipt, err = h.takeBack(s.receipt, s.receipt.EntryID); err != nil {
			h.wrong("undo %s: %v", s.receipt.Command, err)
		}
		if h.records() != s.records {
			h.wrong("undo %s did not bring back the records: %s", s.receipt.Command, difference(s.records, h.records()))
		}
		h.paper = s.paper.clone()
		h.compare()
		undone = append(undone, now)
	}
	for _, s := range slices.Backward(undone) {
		h.now = h.now.Add(time.Minute)
		h.steps = append(h.steps, "redo")
		if _, err := h.takeBack(s.receipt, s.change); err != nil {
			h.wrong("redo: %v", err)
		}
		if h.records() != s.records {
			h.wrong("the redo did not bring back the records: %s", difference(s.records, h.records()))
		}
		h.paper = s.paper.clone()
		h.compare()
	}
	if h.records() != last {
		h.wrong("after all undone and brought back: %s", difference(last, h.records()))
	}
	h.paper = lastPaper
}

// takeBack uses the message for one half and Activity for the other, which knows a change by its id also to put it back.
func (h *notedHousehold) takeBack(receipt kernel.Receipt, change string) (kernel.Receipt, error) {
	if change == "" || h.forms && len(h.paper.Accounts)%2 == 0 || !h.forms && h.rnd.IntN(2) == 0 {
		h.seen["undone in the message"]++
		return h.h.Kernel.Undo(h.ctx, receipt)
	}
	h.seen["undone in Activity"]++
	plan, err := h.h.Activity.Plan(h.ctx, change)
	if err != nil {
		return kernel.Receipt{}, err
	}
	if len(plan.Also) > 0 {
		return kernel.Receipt{}, fmt.Errorf("the last change would take %d others with it", len(plan.Also))
	}
	return h.h.Activity.Undo(h.ctx, change, plan.Stamp)
}

// difference names the first thing that two exports do not share.
func difference(want, got string) string {
	at := 0
	for at < min(len(want), len(got)) && want[at] == got[at] {
		at++
	}
	from := max(0, at-160)
	return fmt.Sprintf("\n want …%s\n  got …%s", want[from:min(len(want), at+120)], got[from:min(len(got), at+120)])
}

// compare holds every page that shows balances against the notebook.
func (h *notedHousehold) compare() {
	h.t.Helper()
	rates := h.table()
	for _, member := range []string{"", pick(h, "m1", "ben", "cleo")} {
		h.comparePage(rates, member)
		h.compareWorth(rates, member)
	}
	h.comparePeople(rates)
	if len(h.paper.Accounts) > 0 {
		a := pick(h, h.paper.Accounts...)
		h.compareDetails(rates, a)
		h.compareTransactions(a)
		h.compareElsewhere(rates, a)
	}
	h.compareCredit(rates)
}

func (h *notedHousehold) same(what string, app, paper any) {
	h.t.Helper()
	h.seen[strings.SplitN(what, ":", 2)[0]]++
	if a, b := fmt.Sprint(app), fmt.Sprint(paper); a != b {
		h.wrong("%s: the app says %s, the notebook %s", what, a, b)
	}
}

func inAll(t kernel.Total) string { return fmt.Sprint(t.Amount.Amount, t.Missing) }

func (s sum) String() string { return fmt.Sprint(s.Amount, s.Missing) }

// totals are the figures at the top of Accounts.
type totals struct{ owned, owed, net, cash, overdrawn, cards sum }

func (h *notedHousehold) totals(rates table, member string) totals {
	var out totals
	for _, a := range h.paper.Accounts {
		if a.Away || a.LeftOut || !a.sees(member) {
			continue
		}
		has := h.paper.on(a, h.today())
		rates.add(&out.net, has, a.Currency)
		debt := a.Kind == "cards" || a.Kind == "loans"
		if has > 0 || has == 0 && !debt {
			rates.add(&out.owned, has, a.Currency)
		} else {
			rates.add(&out.owed, -has, a.Currency)
			if a.Kind == "cards" {
				rates.add(&out.cards, -has, a.Currency)
			}
		}
		if a.Kind == "cash" && has >= 0 {
			rates.add(&out.cash, has, a.Currency)
		} else if a.Kind == "cash" {
			rates.add(&out.overdrawn, -has, a.Currency)
		}
	}
	return out
}

func (h *notedHousehold) comparePage(rates table, member string) {
	h.t.Helper()
	by := pick(h, accounts.ByKind, accounts.ByBank, accounts.ByGroup)
	page, err := h.h.Accounts.Page(h.ctx, accounts.View{MemberID: member, By: by, Archived: true})
	h.ok(err)
	want := h.totals(rates, member)
	h.same("owned: "+member, inAll(page.Opening.Owned), want.owned)
	h.same("owed: "+member, inAll(page.Opening.Owed), want.owed)
	h.same("cash: "+member, inAll(page.Opening.Cash), want.cash)
	h.same("on cards: "+member, inAll(page.Opening.Cards), want.cards)
	h.compareShares(page.Own, want.owned)
	h.compareShares(page.Owe, want.owed)
	rows, groups := map[string]accounts.Row{}, 0
	for _, side := range page.Sides {
		var whole sum
		for _, group := range side.Groups {
			groups++
			var part sum
			var before *big.Rat
			for _, row := range group.Rows {
				a := *h.paper.account(row.AccountID)
				has := h.paper.on(a, h.today())
				if side.Kind == accounts.YouOwe {
					has = -has
				}
				h.same("row: "+row.AccountID, row.Amount.Amount, has)
				rows[row.AccountID] = row
				h.compareWeeks(a, row, side.Kind == accounts.YouOwe)
				switch page.By {
				case accounts.ByBank:
					h.same("bank: "+row.AccountID, group.Name, a.Bank)
				case accounts.ByGroup:
					h.same("own group: "+row.AccountID, group.Name, h.paper.groupOf(a.ID))
				}
				// The household puts the accounts of its own groups in an order itself.
				if value, ok := rates.exact(has, a.Currency); (ok || has == 0) && page.By != accounts.ByGroup {
					if before != nil && halfAway(value) > halfAway(before) {
						h.wrong("%s stands below a smaller one in %s", a.ID, group.ID)
					}
					before = value
				}
				if converted, ok := rates.worth(has, a.Currency); ok && a.Currency != rates.base {
					h.same("in the main currency: "+row.AccountID, row.InBase.Amount, converted)
				} else {
					h.same("not converted: "+row.AccountID, row.InBase == nil, true)
				}
				if !a.LeftOut {
					rates.add(&part, has, a.Currency)
					rates.add(&whole, has, a.Currency)
				}
			}
			if page.By == accounts.ByGroup {
				h.inOrder(group)
			}
			if group.Total != nil {
				h.same("group: "+group.ID, inAll(*group.Total), part)
			} else if part.Any {
				h.wrong("group %s has no sum, but %v", group.ID, part)
			}
		}
		if side.Total != nil {
			h.same("side: "+string(side.Kind), inAll(*side.Total), whole)
		}
	}
	h.seen[fmt.Sprint("groups by ", page.By)] += groups
	for _, a := range h.paper.Accounts {
		_, listed := rows[a.ID]
		h.same("listed: "+a.ID, listed, !a.Away && a.sees(member))
	}
}

// exact is an amount in the main currency before it is rounded.
func (t table) exact(minor int64, code string) (*big.Rat, bool) {
	rate, ok := t.rates[code]
	if !ok {
		return new(big.Rat), false
	}
	x := new(big.Rat).Mul(big.NewRat(minor, coins(code)), rate)
	return x.Mul(x, big.NewRat(coins(t.base), 1)), true
}

// compareShares looks at the percentages of the picture: they come to 100, none is more than one off, and more money
// never has fewer.
func (h *notedHousehold) compareShares(list []accounts.Share, whole sum) {
	h.t.Helper()
	var amounts int64
	percents, rated := 0, 0
	for i, share := range list {
		if share.NoRate {
			continue
		}
		rated++
		amounts += share.Amount.Amount
		percents += share.Percent
		if whole.Amount > 0 {
			off := new(big.Rat).Sub(big.NewRat(share.Amount.Amount*100, whole.Amount), big.NewRat(int64(share.Percent), 1))
			if off.Abs(off).Cmp(big.NewRat(1, 1)) >= 0 {
				h.wrong("%s has %d percent of %d of %d", share.AccountID, share.Percent, share.Amount.Amount, whole.Amount)
			}
		}
		if i > 0 && (list[i-1].Percent < share.Percent || list[i-1].Amount.Amount < share.Amount.Amount) {
			h.wrong("%s stands after %s and has more", share.AccountID, list[i-1].AccountID)
		}
	}
	h.same("shares", amounts, whole.Amount)
	if rated > 0 && whole.Amount > 0 {
		h.same("percent", percents, 100)
	}
}

func (h *notedHousehold) compareWorth(rates table, member string) {
	h.t.Helper()
	want := h.totals(rates, member)
	page, err := h.h.NetWorth.Page(h.ctx, networth.View{MemberID: member})
	h.ok(err)
	if !page.Empty {
		h.same("Net worth: "+member, inAll(page.Net), want.net)
		h.same("Net worth, owned: "+member, inAll(page.Own.Total), want.owned)
		h.same("Net worth, owed: "+member, inAll(page.Owe.Total), want.owed)
	}
	home, err := h.h.Dashboard.Page(h.ctx, dashboard.View{MemberID: member})
	h.ok(err)
	if !home.Empty {
		h.same("Home, cash: "+member, inAll(home.Spendable.Cash), want.cash)
		h.same("Home, overdrawn: "+member, inAll(home.Spendable.Overdrawn), want.overdrawn)
		if w := home.Tiles.Worth; w != nil {
			h.same("Home, net worth: "+member, inAll(w.Net), want.net)
			h.same("Home, owned: "+member, inAll(w.Own), want.owned)
			h.same("Home, owed: "+member, inAll(w.Owe), want.owed)
		}
	}
}

// comparePeople gives everybody their part of the accounts, in cents that add up.
func (h *notedHousehold) comparePeople(rates table) {
	h.t.Helper()
	page, err := h.h.Household.Page(h.ctx, household.View{})
	h.ok(err)
	h.same("Household", inAll(page.Worth), h.totals(rates, "").net)
	people, off := map[string]*big.Rat{}, map[string]int64{}
	for _, a := range h.paper.Accounts {
		value, ok := rates.worth(h.paper.on(a, h.today()), a.Currency)
		if a.Away || a.LeftOut || !ok {
			continue
		}
		shares := a.Shares
		if len(shares) == 0 {
			shares = map[string]int{a.Owner: 100}
		}
		for who, percent := range shares {
			if people[who] == nil {
				people[who] = new(big.Rat)
			}
			people[who].Add(people[who], big.NewRat(value*int64(percent), 100))
			if percent < 100 {
				off[who]++
			}
		}
	}
	sum := page.Shared.Amount.Amount
	for _, p := range page.People {
		sum += p.Worth.Amount.Amount
		want := cmp.Or(people[p.ID], new(big.Rat))
		away := new(big.Rat).Sub(want, big.NewRat(p.Worth.Amount.Amount, 1))
		if away.Abs(away).Cmp(big.NewRat(off[p.ID], 1)) > 0 {
			h.wrong("%s has %d, the notebook %s", p.ID, p.Worth.Amount.Amount, want.FloatString(2))
		}
	}
	h.same("Household, everybody", sum, page.Worth.Amount.Amount)
}

func (h *notedHousehold) compareDetails(rates table, a paperAccount) {
	h.t.Helper()
	months := pick(h, 6, 12, 0)
	d, err := h.h.Accounts.Details(h.ctx, a.ID, months)
	h.ok(err)
	today, sign := h.today(), int64(1)
	if a.Kind == "cards" || a.Kind == "loans" {
		sign = -1
	}
	has := sign * h.paper.on(a, today)
	h.same("details: "+a.ID, d.Row.Amount.Amount, has)
	for i, day := range d.Past {
		if want := sign * h.paper.on(a, day.Day); day.Amount.Amount != want {
			h.wrong("%s on %s: the app says %d, the notebook %d", a.ID, day.Day.Format(time.DateOnly), day.Amount.Amount, want)
		}
		if i > 0 && !day.Day.Equal(d.Past[i-1].Day.AddDate(0, 0, 1)) {
			h.wrong("%s: after %v comes %v", a.ID, d.Past[i-1].Day, day.Day)
		}
	}
	first := today
	for _, e := range h.paper.Entries {
		if e.Account == a.ID && e.Day.Before(first) {
			first = e.Day
		}
	}
	for _, s := range a.Said {
		if s.Day.Before(first) {
			first = s.Day
		}
	}
	if months > 0 {
		if from := monthsAgo(today, months); from.After(first) {
			first = from
		}
	}
	if len(d.Past) == 0 || d.Past[0].Day.After(first) || !d.Past[len(d.Past)-1].Day.Equal(today) {
		h.wrong("%s: the history of %d months has %d days and begins too late for %v", a.ID, months, len(d.Past), first)
	}
	h.seen[fmt.Sprintf("history over %d months", months)]++
	var in, out, brought, took int64
	for _, e := range h.paper.Entries {
		if e.Account != a.ID || e.Day.After(today) || e.Day.Before(today.AddDate(0, 0, 1-today.Day())) {
			continue
		}
		switch moves := e.Group != "" && !isFee(e); {
		case moves && e.Amount > 0:
			brought += e.Amount
		case moves:
			took -= e.Amount
		case e.LeftOut:
		case e.Amount > 0:
			in += e.Amount
		default:
			out -= e.Amount
		}
	}
	h.same("this month: "+a.ID, fmt.Sprint(d.In.Amount, d.Out.Amount, d.Brought.Amount, d.Took.Amount), fmt.Sprint(in, out, brought, took))
	if a.Limit > 0 {
		owed := max(0, has)
		percent := halfAway(big.NewRat(owed*100, a.Limit))
		if percent == 0 && owed > 0 || percent == 100 && owed > a.Limit || percent == 30 && owed*100 > 30*a.Limit {
			percent++
		}
		h.same("limit used: "+a.ID, *d.LimitUsed, percent)
	}
}

func monthsAgo(day time.Time, months int) time.Time {
	first := time.Date(day.Year(), day.Month()-time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(day.Day(), last)-1)
}

func (h *notedHousehold) compareTransactions(a paperAccount) {
	h.t.Helper()
	page, err := h.h.Transactions.Page(h.ctx, transactions.View{AccountIDs: []string{a.ID}})
	h.ok(err)
	if page.Answer.Case != transactions.OneAccount {
		return
	}
	has := h.paper.on(a, h.today())
	if page.Answer.Owed || page.Answer.Overdrawn {
		has = -has
	}
	h.same("Transactions: "+a.ID, page.Answer.Balance.Amount, has)
}

func (h *notedHousehold) compareCredit(rates table) {
	h.t.Helper()
	page, err := h.h.Credit.Page(h.ctx, credit.View{})
	h.ok(err)
	for _, card := range page.Cards {
		a := *h.paper.account(card.AccountID)
		has := h.paper.on(a, h.today())
		h.same("Credit: "+a.ID, fmt.Sprint(card.Owed.Amount, card.Favor.Amount), fmt.Sprint(max(0, -has), max(0, has)))
	}
}
