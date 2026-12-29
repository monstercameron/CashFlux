// SPDX-License-Identifier: MIT

package apphost_test

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

// thePage holds everything that the page of accounts says in numbers against the books.
func (h *amHome) thePage(b *amBooks, viewer string) {
	h.Helper()
	page, err := h.host.Accounts.Page(h.ctx, accounts.View{MemberID: viewer, Archived: true})
	h.must(err)
	list, sums, where := b.inUse(viewer), b.amounts(viewer), fmt.Sprintf("Accounts of %q, ", viewer)
	h.is(where+"how many", page.Accounts, len(list))
	o := page.Opening
	for what, pair := range map[string][2]string{
		"owned": {amTotal(o.Owned), sums.own.String()}, "owed": {amTotal(o.Owed), sums.owe.String()},
		"cash": {amTotal(o.Cash), sums.cash.String()}, "cards": {amTotal(o.Cards), sums.cards.String()},
	} {
		h.is(where+what, pair[0], pair[1])
	}
	own, owe := b.sides(viewer)
	h.is(where+"what the picture says is owned", amShares(page.Own), fmt.Sprint(own))
	h.is(where+"what the picture says is owed", amShares(page.Owe), fmt.Sprint(owe))
	var out []string
	old := 0
	for _, a := range list {
		if a.ExcludeFromNetWorth {
			out = append(out, a.Name)
		}
	}
	h.is(where+"left out", fmt.Sprint(slices.Sorted(slices.Values(o.LeftOut))), fmt.Sprint(slices.Sorted(slices.Values(out))))
	for _, by := range []accounts.Grouping{accounts.ByKind, accounts.ByBank, accounts.ByGroup} {
		grouped, err := h.host.Accounts.Page(h.ctx, accounts.View{MemberID: viewer, By: by})
		h.must(err)
		old = h.groups(b, list, grouped, where)
	}
	h.is(where+"how many are old", o.Old, old)
	h.is(where+"mostly old", o.MostlyOld, old*2 > len(list))
	for _, row := range page.Archived {
		h.is(where+"put away, "+row.Name, *row.Amount, *mcAmt(b.now(b.byID(row.AccountID)), b.byID(row.AccountID).Currency))
	}
	h.concerns(b, page, list, where)
}

func amShares(list []accounts.Share) string {
	var out []amShare
	for _, s := range list {
		code := s.Amount.Currency
		if s.NoRate {
			code = "no rate for " + code
		}
		out = append(out, amShare{s.AccountID, s.Amount.Amount, code, int64(s.Percent)})
	}
	return fmt.Sprint(out)
}

// groups checks each row, what each group and each side comes to, and that no account is missing or there twice.
func (h *amHome) groups(b *amBooks, list []domain.Account, page accounts.Page, where string) (old int) {
	h.Helper()
	where += "by " + string(page.By) + ", "
	place, listed := map[string]int{}, 0
	for i, a := range list {
		place[a.ID] = i
	}
	for _, side := range page.Sides {
		var whole amSum
		inAny := false
		sign := int64(1)
		if side.Kind == accounts.YouOwe {
			sign = -1
		}
		for _, group := range side.Groups {
			var sum amSum
			parts, last, counted := map[string]int64{}, -1, false
			for _, row := range group.Rows {
				a := b.byID(row.AccountID)
				held := sign * b.now(a)
				listed++
				if row.Old {
					old++
				}
				h.row(b, a, row, sign, where)
				if side.Kind == accounts.YouOwe {
					h.is(where+"owed "+a.Name, held > 0 || held == 0 && amOwing[a.Type] != "", true)
				} else if at := place[a.ID]; at < last && group.OwnGroupID == "" { // an own group has the order of the household
					h.Errorf("seed %d, %s%s comes after a smaller one in %s", h.seed, where, a.Name, group.ID)
				} else {
					last = at
				}
				if a.ExcludeFromNetWorth {
					continue
				}
				b.add(&sum, held, a.Currency)
				b.add(&whole, held, a.Currency)
				parts[a.Currency] += held
				counted = counted || b.worth[a.Currency] != nil
			}
			h.is(where+"a total of "+group.ID, group.Total != nil, counted)
			inAny = inAny || counted
			if group.Total != nil {
				h.is(where+group.ID, amTotal(*group.Total), sum.String())
			}
			got := map[string]int64{}
			for _, part := range group.Parts {
				got[part.Currency] = part.Amount
			}
			h.is(where+"the parts of "+group.ID, fmt.Sprint(got), fmt.Sprint(parts))
		}
		h.is(where+"a total of "+string(side.Kind), side.Total != nil, inAny)
		if side.Total != nil {
			h.is(where+string(side.Kind), amTotal(*side.Total), whole.String())
		}
	}
	h.is(where+"how many are listed", listed, len(list))
	return old
}

func (h *amHome) row(b *amBooks, a domain.Account, row accounts.Row, sign int64, where string) {
	h.Helper()
	held := b.now(a)
	h.is(where+a.Name, row.Amount.String(), amIn(sign*held, a.Currency))
	converted, rated := b.in(sign*held, a.Currency, b.base)
	h.is(where+a.Name+" in the main currency", row.InBase != nil, rated && a.Currency != b.base)
	if row.InBase != nil {
		h.is(where+a.Name+" in the main currency", row.InBase.Amount, converted)
	}
	h.is(where+a.Name+" in favour", row.InFavor, amOwing[a.Type] != "" && held > 0)
	for i, point := range row.Past {
		h.is(where+a.Name+" a week later", point.Day, b.today.AddDate(0, 0, 7*(i+1-len(row.Past))))
		h.is(where+a.Name+" on "+point.Day.Format(time.DateOnly), point.Amount.Amount, sign*b.held(a, point.Day))
	}
}

// amConcern is what the page warns about, worked out by hand for the kinds that rest on the balance.
func (b *amBooks) concern(a domain.Account) map[accounts.ConcernKind]int64 {
	out, held, kind := map[accounts.ConcernKind]int64{}, b.now(a), b.kind(a)
	owes := amOwing[a.Type] != ""
	switch {
	case !owes && kind != "property" && held < 0:
		out[accounts.Overdrawn] = -held
	case kind == "cards" && a.CreditLimit.Amount > 0 && -held > a.CreditLimit.Amount:
		out[accounts.OverLimit] = -held - a.CreditLimit.Amount
	}
	if aside, _ := b.set(a); !owes && aside > max(0, held) {
		out[accounts.Overbooked] = aside
	}
	return out
}

func (h *amHome) concerns(b *amBooks, page accounts.Page, list []domain.Account, where string) {
	h.Helper()
	order := []accounts.ConcernKind{accounts.Overdrawn, accounts.OverLimit, accounts.WillRunShort, accounts.OtherCurrency, accounts.NoRate, accounts.Overbooked, accounts.Unfinished, accounts.Spare}
	type found struct {
		rank int
		size int64
	}
	var all []found
	covered := !slices.ContainsFunc(list, func(a domain.Account) bool { return b.concern(a)[accounts.Overdrawn] > 0 })
	add := func(kind accounts.ConcernKind, minor int64, code string) {
		size, _ := b.in(minor, code, b.base)
		all = append(all, found{slices.Index(order, kind), size})
	}
	codes, count := map[string]bool{}, 0
	for _, a := range list {
		details, err := h.host.Accounts.Details(h.ctx, a.ID, 3)
		h.must(err)
		want, got := b.concern(a), map[accounts.ConcernKind]int64{}
		short := slices.ContainsFunc(details.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.WillRunShort })
		for _, c := range details.Concerns {
			size := c.Amount.Amount
			switch c.Kind {
			case accounts.NoRate:
				continue
			case accounts.Overdrawn, accounts.OverLimit, accounts.Overbooked:
				got[c.Kind] = size
			}
			if c.Kind == accounts.Overbooked {
				size -= max(0, b.now(a))
			}
			if c.Kind != accounts.Spare || covered && !short { // the money is needed first where an account is or will be short
				add(c.Kind, size, a.Currency)
			}
		}
		h.is(where+"concerns about "+a.Name, fmt.Sprint(got), fmt.Sprint(want))
		if !a.ExcludeFromNetWorth && b.now(a) != 0 && b.worth[a.Currency] == nil {
			codes[a.Currency] = true
			count++
		}
	}
	if count > 0 {
		add(accounts.NoRate, 0, b.base)
	}
	slices.SortFunc(all, func(x, y found) int { return cmp.Or(cmp.Compare(x.rank, y.rank), cmp.Compare(y.size, x.size)) })
	var got []found
	for _, c := range page.Concerns {
		size := c.Amount.Amount
		switch c.Kind {
		case accounts.NoRate:
			h.is(where+"without a rate", fmt.Sprint(c.Count, c.Missing), fmt.Sprint(count, slices.Sorted(maps.Keys(codes))))
			got = append(got, found{rank: slices.Index(order, c.Kind)})
			continue
		case accounts.Overbooked:
			size -= max(0, c.Balance.Amount)
		}
		size, _ = b.in(size, cmp.Or(c.Amount.Currency, b.base), b.base)
		got = append(got, found{slices.Index(order, c.Kind), size})
	}
	h.is(where+"the three worst concerns", fmt.Sprint(got), fmt.Sprint(all[:min(3, len(all))]))
}

// theDrawer holds the drawer of one account against the books.
func (h *amHome) theDrawer(b *amBooks, a domain.Account) {
	h.Helper()
	d, err := h.host.Accounts.Details(h.ctx, a.ID, 3)
	h.must(err)
	where, sign, first := "the drawer of "+a.Name+", ", int64(1), mcDay(b.today.Year(), b.today.Month(), 1)
	if amOwing[a.Type] != "" {
		sign = -1
	}
	h.is(where+"holds", d.Amount.Amount, sign*b.now(a))
	for i, point := range d.Past {
		h.is(where+"the day", point.Day, b.today.AddDate(0, 0, i+1-len(d.Past)))
		h.is(where+point.Day.Format(time.DateOnly), point.Amount.Amount, sign*b.held(a, point.Day))
	}
	var in, out, brought, took int64
	left := 0
	for _, t := range b.entries[a.ID] {
		if t.Date.Before(first) || t.Date.After(b.today) {
			continue
		}
		minor := t.Amount.Amount
		switch {
		case t.TransferAccountID != "":
			brought, took = brought+max(0, minor), took+max(0, -minor)
		case !t.BalanceCheckpointAt.IsZero(), strings.HasPrefix(t.ID, "reconcile-adjust-") && t.CategoryID == "" && len(t.Splits) == 0 && !t.MoneyBack:
			// It only makes the balance right, until somebody says what it was.
		case t.ExcludeFromReports:
			left++
		default:
			in, out = in+max(0, minor), out+max(0, -minor)
		}
	}
	h.is(where+"this month", fmt.Sprint(d.In.Amount, d.Out.Amount, d.Brought.Amount, d.Took.Amount, d.LeftOut), fmt.Sprint(in, out, brought, took, left))
	if d.Change != nil {
		h.is(where+"since last month", d.Change.Amount, b.now(a)-b.held(a, first.AddDate(0, 0, -1)))
	}
	if limit := a.CreditLimit.Amount; limit > 0 {
		h.is(where+"how much of the limit", *d.LimitUsed, amPercent(max(0, -b.now(a)), limit))
	}
	aside, known := b.set(a)
	sum := int64(0)
	for _, part := range d.Aside {
		if !part.NoRate {
			sum += part.Amount.Amount
		}
		known = known || part.NoRate
	}
	h.is(where+"set aside", fmt.Sprint(sum, known), fmt.Sprint(aside, true))
	if len(d.Ahead) > 0 {
		low := slices.MinFunc(d.Ahead, func(x, y accounts.DayBalance) int { return cmp.Compare(x.Amount.Amount, y.Amount.Amount) })
		if d.Low != nil {
			h.is(where+"the lowest day", d.Low.Amount, low.Amount)
		}
	}
}

// amPercent is how much of a limit is used, in whole percent. It never says that nothing is used of a limit that is
// used, that the whole of one is used up or that 30 percent are when it is more, and never the other way round.
func amPercent(owed, limit int64) int {
	percent := (owed*200 + limit) / (2 * limit)
	switch {
	case owed == 0:
		return 0
	case percent == 0:
		return 1
	case percent == 30 && owed*100 > limit*30:
		return 31
	case percent == 100 && owed > limit:
		return 101
	}
	return int(percent)
}

// forms holds the lists of balances to confirm and to choose from, spare money and statements against the books.
func (h *amHome) forms(b *amBooks, a domain.Account) {
	h.Helper()
	checks, err := h.host.Accounts.Checks(h.ctx)
	h.must(err)
	seen := 0
	for _, bank := range checks.Banks {
		for _, row := range bank.Rows {
			account := b.byID(row.AccountID)
			held := b.now(account)
			seen++
			h.is("to confirm, "+row.Name, fmt.Sprint(row.Shown, row.Amount, row.Side() == accounts.StillOwed),
				fmt.Sprint(*mcAmt(held, account.Currency), *mcAmt(max(held, -held), account.Currency), held < 0 && amOwing[account.Type] != ""))
		}
	}
	h.is("how many to confirm", seen, len(b.inUse("")))
	form, err := h.host.Accounts.TransferForm(h.ctx, "", "")
	h.must(err)
	for _, choice := range form.Accounts {
		h.is("to choose, "+choice.Name, *choice.Balance, *mcAmt(b.now(b.byID(choice.AccountID)), b.byID(choice.AccountID).Currency))
	}
	balance, err := h.host.Accounts.Balance(h.ctx, a.ID)
	h.must(err)
	h.is("the balance form of "+a.Name, balance.Now, *mcAmt(b.now(a), a.Currency))
	h.spare(b)
	h.matching(b, a)
	for id, days := range h.said {
		for day, said := range days {
			h.seen["a balance that was said"]++
			h.is("what was said about "+id+" on "+day.Format(time.DateOnly), b.held(b.byID(id), day), said.says(b.entries[id], day))
		}
	}
}

// comes is what has to stay in an account for what is entered for later days: what goes out until the end of the
// month, or more when the account goes lower than that within ninety days.
func (b *amBooks) comes(a domain.Account) int64 {
	leaves, low := int64(0), b.now(a)
	for i := range 91 {
		day := b.today.AddDate(0, 0, i)
		low = min(low, b.held(a, day))
		for _, t := range b.entries[a.ID] {
			if i > 0 && t.Date.Equal(day) && day.Month() == b.today.Month() && day.Year() == b.today.Year() {
				leaves += max(0, -t.Amount.Amount)
			}
		}
	}
	return max(leaves, b.now(a)-low)
}

// spare checks what the rules for spare money suggest: what is above the amount to keep, what goals have there and what
// is still to come. A rule that comes later takes from what is left.
func (h *amHome) spare(b *amBooks) {
	h.Helper()
	list, err := h.host.Accounts.Sweeps(h.ctx)
	h.must(err)
	taken := map[string]int64{}
	for _, s := range list.Suggestions {
		a := b.byID(s.FromAccountID)
		aside, known := b.set(a)
		holds := b.now(a) - taken[a.ID]
		h.is("spare money of "+a.Name, fmt.Sprint(s.Balance.Amount, s.Reserved.Amount, s.Amount.Amount, known), fmt.Sprint(holds, aside, holds-s.Keep.Amount-aside-s.Coming.Amount, true))
		if comes := b.comes(a); slices.ContainsFunc(b.inUse(""), func(a domain.Account) bool { return a.MinPayment.Amount > 0 }) {
			h.is("spare money of "+a.Name+" leaves at least what is entered", s.Coming.Amount >= comes, true) // a debt may ask for more
		} else {
			h.is("spare money of "+a.Name+" leaves what comes", s.Coming.Amount, comes)
		}
		h.is("spare money of "+a.Name+" is above zero", s.Amount.Amount > 0, true)
		taken[a.ID] += s.Amount.Amount
	}
}

// matching checks the comparison with a statement.
func (h *amHome) matching(b *amBooks, a domain.Account) {
	h.Helper()
	day := b.today.AddDate(0, 0, -9)
	r, err := h.host.Accounts.Reconciliation(h.ctx, a.ID, &accounts.Statement{Balance: mcAmt(12345, a.Currency), Day: day})
	h.must(err)
	cleared, open, later, ids := a.OpeningBalance.Amount, int64(0), 0, []string{}
	for _, t := range b.entries[a.ID] {
		switch {
		case !t.BalanceCheckpointAt.IsZero() || t.Cleared && t.Date.After(day):
		case t.Cleared:
			cleared += t.Amount.Amount
		case t.Date.After(day):
			later++
		default:
			open += t.Amount.Amount
			ids = append(ids, t.ID)
		}
	}
	got := []string{}
	for _, row := range r.Open {
		got = append(got, row.ID)
	}
	slices.Sort(ids)
	slices.Sort(got)
	h.is("the statement of "+a.Name, fmt.Sprint(r.Cleared.Amount, r.Difference.Amount, r.Outstanding.Amount, r.DifferenceIfAll.Amount, r.Later, strings.Join(got, " ")),
		fmt.Sprint(cleared, 12345-cleared, open, 12345-cleared-open, later, strings.Join(ids, " ")))
}
