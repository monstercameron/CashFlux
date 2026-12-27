// SPDX-License-Identifier: MIT

package health

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

var pageCacheDeps = []string{
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Categories.Table(),
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.Budgets.Table(),
	kernel.History.Table(),
}

func cachedPage(r kernel.Reader, now time.Time, build func() (Page, error)) (Page, error) {
	key := dateutil.CalendarDayUTC(now).Format(time.DateOnly)
	return kernel.Cached(r, "health.page", key, pageCacheDeps, clonePage, build)
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func clonePage(in Page) Page {
	out := in
	out.Score = clonePtr(in.Score)
	out.Bands = slices.Clone(in.Bands)
	if in.Factors != nil {
		out.Factors = make([]Factor, len(in.Factors))
		for i, f := range in.Factors {
			f.Missing = slices.Clone(f.Missing)
			out.Factors[i] = f
		}
	}
	if in.NotCounted != nil {
		out.NotCounted = make([]NotCounted, len(in.NotCounted))
		for i, n := range in.NotCounted {
			n.Missing = slices.Clone(n.Missing)
			out.NotCounted[i] = n
		}
	}
	if in.Trials != nil {
		out.Trials = make([]Trial, len(in.Trials))
		for i, tr := range in.Trials {
			if tr.Stops != nil {
				stops := make([]Stop, len(tr.Stops))
				for j, st := range tr.Stops {
					st.Parts = slices.Clone(st.Parts)
					st.Amount = clonePtr(st.Amount)
					stops[j] = st
				}
				tr.Stops = stops
			}
			out.Trials[i] = tr
		}
	}
	out.Kept = cloneKept(in.Kept)
	out.Reserve = cloneReserve(in.Reserve)
	out.Payments = clonePayments(in.Payments)
	out.Budgets = cloneBudgets(in.Budgets)
	out.Cards = cloneCards(in.Cards)
	out.Worth = cloneWorth(in.Worth)
	out.Months = slices.Clone(in.Months)
	out.History = slices.Clone(in.History)
	out.Shocks = cloneShocks(in.Shocks)
	out.Missing = slices.Clone(in.Missing)
	return out
}

func cloneKept(in *Kept) *Kept {
	if in == nil {
		return nil
	}
	out := *in
	out.Loans = clonePtr(in.Loans)
	out.Short = clonePtr(in.Short)
	out.Higher = slices.Clone(in.Higher)
	out.Bills.Missing = slices.Clone(in.Bills.Missing)
	return &out
}

func cloneReserve(in *Reserve) *Reserve {
	if in == nil {
		return nil
	}
	out := *in
	out.Short = clonePtr(in.Short)
	out.Accounts = slices.Clone(in.Accounts)
	return &out
}

func clonePayments(in *Payments) *Payments {
	if in == nil {
		return nil
	}
	out := *in
	out.Short = clonePtr(in.Short)
	out.Debts = slices.Clone(in.Debts)
	return &out
}

func cloneBudgets(in *Budgets) *Budgets {
	if in == nil {
		return nil
	}
	out := *in
	out.Over = slices.Clone(in.Over)
	return &out
}

func cloneCards(in *Cards) *Cards {
	if in == nil {
		return nil
	}
	out := *in
	out.Short = clonePtr(in.Short)
	if in.Cards != nil {
		out.Cards = make([]Card, len(in.Cards))
		for i, c := range in.Cards {
			c.Limit = clonePtr(c.Limit)
			out.Cards[i] = c
		}
	}
	return &out
}

func cloneWorth(in *Worth) *Worth {
	if in == nil {
		return nil
	}
	out := *in
	out.Short = clonePtr(in.Short)
	return &out
}

func cloneShocks(in []Shock) []Shock {
	if in == nil {
		return nil
	}
	out := make([]Shock, len(in))
	for i, s := range in {
		if s.Sizes != nil {
			sizes := make([]Outcome, len(s.Sizes))
			for j, o := range s.Sizes {
				o.Interest = clonePtr(o.Interest)
				sizes[j] = o
			}
			s.Sizes = sizes
		}
		s.Missing = slices.Clone(s.Missing)
		out[i] = s
	}
	return out
}
