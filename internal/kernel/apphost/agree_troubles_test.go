// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// warned is what a page says about an account that lacks money.
type warned struct {
	kind, id string
	amount   money.Money
	day      string // of the first shortage
}

func (w warned) String() string { return fmt.Sprintf("%s %s %v %s", w.id, w.kind, w.amount, w.day) }

// The kinds, in the order every page has them in.
const (
	overdrawn = "overdrawn"
	short     = "short"
	overLimit = "overLimit"
)

func shortOn(id string, amount money.Money, day time.Time) warned {
	return warned{short, id, amount, day.Format(time.DateOnly)}
}

// onAccounts asks the drawer of every account, because the page itself shows only the first three.
func onAccounts(t *testing.T, host *Host, h parityHousehold) (out []warned) {
	for _, a := range h.data.Accounts {
		for _, c := range answered(host.Accounts.Details(t.Context(), a.ID, 0))(t).Concerns {
			switch c.Kind {
			case accounts.Overdrawn:
				out = append(out, warned{kind: overdrawn, id: a.ID, amount: c.Amount})
			case accounts.WillRunShort:
				out = append(out, shortOn(a.ID, c.Amount, c.Day))
			case accounts.OverLimit:
				out = append(out, warned{kind: overLimit, id: a.ID, amount: c.Amount})
			}
		}
	}
	return out
}

// homeDays is how far ahead Home looks at most.
const homeDays = 14

func onHome(t *testing.T, host *Host, memberID string) (out []warned) {
	for _, n := range answered(host.Dashboard.Page(t.Context(), dashboard.View{MemberID: memberID}))(t).Needs {
		switch n.Kind {
		case dashboard.NeedOverdrawn:
			out = append(out, warned{kind: overdrawn, id: n.RecordID, amount: n.Amount})
		case dashboard.NeedShort:
			out = append(out, shortOn(n.RecordID, n.Amount, n.Day))
		case dashboard.NeedOverLimit:
			out = append(out, warned{kind: overLimit, id: n.RecordID, amount: n.Amount})
		}
	}
	return out
}

func onBills(t *testing.T, host *Host) (out []warned) {
	for _, n := range answered(host.Recurring.Page(t.Context(), recurring.View{SkipReview: true}))(t).Needs {
		switch n.Kind {
		case recurring.AccountOverdrawn:
			out = append(out, warned{kind: overdrawn, id: n.ID, amount: n.Amount.Amount})
		case recurring.AccountShort:
			out = append(out, shortOn(n.ID, n.Amount.Amount, n.Day))
		}
	}
	return out
}

func onInsights(t *testing.T, host *Host) (out []warned) {
	for _, f := range answered(host.Assistant.Insights(t.Context()))(t).Findings {
		for _, one := range append(slices.Clone(f.Each), f) {
			if one.RecordID == "" { // several as one
				continue
			}
			switch one.Says.Kind {
			case assistant.FoundOverdrawn:
				out = append(out, warned{kind: overdrawn, id: one.RecordID, amount: one.Says.Amount})
			case assistant.FoundShort:
				out = append(out, shortOn(one.RecordID, one.Says.Amount, one.Says.Day))
			case assistant.FoundOverLimit:
				out = append(out, warned{kind: overLimit, id: one.RecordID, amount: one.Says.Amount})
			}
		}
	}
	return out
}

// lacking works out by hand which accounts are below zero and which cards are over their limit: what an account began
// with and everything that moved it by today.
func lacking(h parityHousehold) (out []warned) {
	for _, a := range h.data.Accounts {
		balance := a.OpeningBalance.Amount
		for _, txn := range h.data.Transactions {
			if txn.AccountID == a.ID && !txn.Date.After(dateutil.CalendarDayUTC(h.now)) {
				balance += txn.Amount.Amount
			}
		}
		card := a.Type == domain.TypeCreditCard || a.Type == domain.TypeLineOfCredit
		switch {
		case a.Archived:
		case a.Class == domain.ClassAsset && balance < 0:
			out = append(out, warned{kind: overdrawn, id: a.ID, amount: money.New(-balance, a.Currency)})
		case card && a.CreditLimit.Amount > 0 && -balance > a.CreditLimit.Amount:
			out = append(out, warned{kind: overLimit, id: a.ID, amount: money.New(-balance-a.CreditLimit.Amount, a.Currency)})
		}
	}
	return out
}

func only(list []warned, keep func(warned) bool) (out []warned) {
	for _, w := range list {
		if keep(w) {
			out = append(out, w)
		}
	}
	return out
}

// TestEveryPageNamesTheSameAccounts asks the pages that warn about an account which ones are overdrawn, run short or are over
// their limit, and by how much. Where a page says less, the reason stands beside it.
func TestEveryPageNamesTheSameAccounts(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(150) {
		h := troubledHousehold(seed)
		host := opened(t, h)
		sorted := func(list []warned) []warned {
			return slices.SortedFunc(slices.Values(list), func(a, b warned) int { return strings.Compare(a.String(), b.String()) })
		}
		same := func(page string, got, want []warned) {
			t.Helper()
			if got, want := sorted(got), sorted(want); !slices.Equal(got, want) {
				t.Errorf("%s, %s:\n  got  %v\n  want %v", h.name, page, got, want)
			}
		}
		all := onAccounts(t, host, h)
		for _, w := range all {
			seen[w.kind]++
		}
		same("Accounts, by hand", only(all, func(w warned) bool { return w.kind != short }), lacking(h))

		// Home looks as many days ahead as its owner wants to see bills, two weeks at most, and the others a month.
		last := dateutil.CalendarDayUTC(h.now).AddDate(0, 0, homeDays).Format(time.DateOnly)
		reach := func(w warned) bool { return w.day <= last }
		answered(host.Dashboard.Configure(t.Context(), dashboard.TileAttention, dashboard.NeedOptions{BillDays: homeDays}.Settings()))(t)
		same("Home", onHome(t, host, ""), only(all, reach))
		for _, member := range []string{"ana", "ben"} {
			same("Home of "+member, onHome(t, host, member), only(all, func(w warned) bool {
				i := slices.IndexFunc(h.data.Accounts, func(a domain.Account) bool { return a.ID == w.id })
				return reach(w) && h.data.Accounts[i].InViewOf(member)
			}))
		}

		// Bills is about bills: it leaves out cards over their limit, and overdrawn accounts that nothing is paid from.
		bills := onBills(t, host)
		same("Bills", bills, only(all, func(w warned) bool {
			return w.kind == short || w.kind == overdrawn && paysSoon(h, w.id)
		}))
		same("Insights", onInsights(t, host), all)
	}
	if seen[overdrawn] < 50 || seen[short] < 50 || seen[overLimit] < 20 {
		t.Errorf("too little to look at: %v", seen)
	}
}

// paysSoon reports whether a bill is due from an account in the next 30 days, or a payment is entered for one of them. In
// these households nothing was paid, so everything that began by then is open.
func paysSoon(h parityHousehold, id string) bool {
	today := dateutil.CalendarDayUTC(h.now)
	last := today.AddDate(0, 0, 30)
	return slices.ContainsFunc(h.data.Recurring, func(r domain.Recurring) bool {
		return r.AccountID == id && r.Amount.Amount < 0 && !r.NextDue.After(last)
	}) || slices.ContainsFunc(h.data.Transactions, func(txn domain.Transaction) bool {
		return txn.AccountID == id && txn.Date.After(today) && !txn.Date.After(last)
	})
}
