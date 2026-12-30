// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

// paperGroup is a group of the household's own.
type paperGroup struct {
	ID       string
	Accounts []string
}

// group makes a group, or takes one away. An account is in one group at most.
func (h *notedHousehold) group() {
	if len(h.paper.Groups) > 2 {
		gone := pick(h, h.paper.Groups...)
		if h.does("no group "+gone.ID, func() (kernel.Receipt, error) { return h.h.Accounts.RemoveGroup(h.ctx, gone.ID) }) {
			h.paper.Groups = slices.DeleteFunc(h.paper.Groups, func(g paperGroup) bool { return g.ID == gone.ID })
		}
		return
	}
	now := paperGroup{ID: h.id("g")}
	for _, a := range h.paper.Accounts {
		if !a.Away && h.rnd.IntN(3) == 0 {
			now.Accounts = append(now.Accounts, a.ID)
		}
	}
	draft := accounts.GroupDraft{ID: now.ID, Name: now.ID, AccountIDs: now.Accounts}
	if h.does(fmt.Sprint("group ", now), func() (kernel.Receipt, error) { return h.h.Accounts.AddGroup(h.ctx, draft) }) {
		for i := range h.paper.Groups {
			g := &h.paper.Groups[i]
			g.Accounts = slices.DeleteFunc(slices.Clone(g.Accounts), func(id string) bool { return slices.Contains(now.Accounts, id) })
		}
		h.paper.Groups = append(h.paper.Groups, now)
	}
}

// groupOf is the group of an account, or none.
func (n notebook) groupOf(accountID string) string {
	for _, g := range n.Groups {
		if slices.Contains(g.Accounts, accountID) {
			return g.ID
		}
	}
	return ""
}

// inOrder looks whether the accounts of a group stand as somebody chose them.
func (h *notedHousehold) inOrder(group accounts.Group) {
	h.t.Helper()
	at := slices.IndexFunc(h.paper.Groups, func(g paperGroup) bool { return g.ID == group.Name })
	if at < 0 {
		return
	}
	var stands []string
	for _, row := range group.Rows {
		stands = append(stands, row.AccountID)
	}
	want := slices.DeleteFunc(slices.Clone(h.paper.Groups[at].Accounts), func(id string) bool { return !slices.Contains(stands, id) })
	h.same("order in a group: "+group.Name, stands, want)
}

// compareWeeks looks at the small line beside an account: a balance every seventh day, with what is owed above zero on
// that side of the page.
func (h *notedHousehold) compareWeeks(a paperAccount, row accounts.Row, owe bool) {
	h.t.Helper()
	for i, week := range row.Past {
		has := h.paper.on(a, week.Day)
		if owe {
			has = -has
		}
		h.same("weeks: "+a.ID+week.Day.Format(time.DateOnly), week.Amount.Amount, has)
		if days := int(h.today().Sub(week.Day).Hours()) / 24; days != 7*(len(row.Past)-1-i) {
			h.wrong("%s is %d days before today in the line of %s", week.Day, days, a.ID)
		}
	}
}

// compareElsewhere looks for the balance of one account on the other pages that say it.
func (h *notedHousehold) compareElsewhere(rates table, a paperAccount) {
	h.t.Helper()
	has, matched := h.paper.on(a, h.today()), h.paper.matched(a, h.today())
	h.figure(rates, a, "balance", has)
	h.figure(rates, a, "cleared", matched)
	if a.Kind == "cash" || a.Kind == "cards" {
		page, err := h.h.Accounts.Reconciliation(h.ctx, a.ID, &accounts.Statement{Day: h.today(), Balance: new(money.New(12_34, a.Currency))})
		h.ok(err)
		h.same("matched: "+a.ID, fmt.Sprint(page.Cleared.Amount, page.Difference.Amount), fmt.Sprint(matched, 12_34-matched))
	}
	if !a.Away {
		says, err := h.h.Assistant.Answer(h.ctx, "how much is in "+a.Name)
		h.ok(err)
		if says[0].Name == a.Name {
			h.same("assistant: "+a.ID, says[0].Amount.Amount, max(has, -has))
		}
	}
	page, err := h.h.Debt.Page(h.ctx, debt.View{})
	h.ok(err)
	for _, row := range slices.Concat(page.Planned.Rows, page.Outside.Rows) {
		on := *h.paper.account(row.AccountID)
		h.same("Debt: "+on.ID, row.Owed.Amount, -h.paper.on(on, h.today()))
	}
}

// figure is what Studio says about an account, in the main currency.
func (h *notedHousehold) figure(rates table, a paperAccount, which string, minor int64) {
	h.t.Helper()
	got, err := h.h.Studio.Check(h.ctx, "account_account_"+a.ID+"_"+which)
	h.ok(err)
	want, known := rates.worth(minor, a.Currency)
	if !known {
		h.same("Studio without a rate: "+a.ID, got.Missing, []string{a.Currency})
		return
	}
	if got.Value == nil {
		h.wrong("Studio says nothing about %s: %+v", a.ID, got.Problem)
	}
	amount := got.Value.Money.Amount
	if got.Value.Kind != studio.Amount {
		amount = halfAway(big.NewRat(got.Value.Hundredths*coins(rates.base), 100))
	}
	h.same("Studio, "+which+": "+a.ID, amount, want)
}
